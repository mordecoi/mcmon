package ui

import (
	"regexp"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// Update handles one message. It never blocks: slow work is returned as a Cmd.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.resize(msg.Width, msg.Height)
		return m, nil

	case metricsMsg:
		m.snap, m.hasSnap, m.metricsErr = msg.snap, true, msg.err
		return m, tea.Tick(m.deps.MetricsInterval, tickToSample)

	case sampleMsg:
		return m, m.sample()

	case logMsg:
		m.logErr = msg.Err
		m.addLog(msg.Lines)
		return m, m.waitForLog()

	case replyMsg:
		m.sending = false
		m.rconErr = msg.err
		if msg.err != nil {
			m.add(entry{kind: kindError, text: "rcon: " + sanitize(msg.err.Error())})
		} else {
			m.addReply(msg.reply)
		}
		return m, nil

	case tea.KeyPressMsg:
		return m.handleKey(msg)
	}

	// Pasted text and the input's own messages.
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func (m Model) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "tab":
		if m.input.Focused() {
			m.input.Blur()
			return m, nil
		}
		return m, m.input.Focus()
	case "pgup":
		m.view.PageUp()
		return m, nil
	case "pgdown":
		m.view.PageDown()
		m.checkBottom()
		return m, nil
	}
	if m.input.Focused() {
		return m.handleInputKey(msg)
	}

	// Letters only work as shortcuts while the log has the focus.
	switch msg.String() {
	case "q":
		return m, tea.Quit
	case "esc", "enter", "i":
		return m, m.input.Focus()
	case "up", "k":
		m.view.ScrollUp(1)
	case "down", "j":
		m.view.ScrollDown(1)
	case "home", "g":
		m.view.GotoTop()
	case "end", "G":
		m.view.GotoBottom()
	}
	m.checkBottom()
	return m, nil
}

func (m Model) handleInputKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "enter":
		command := strings.TrimSpace(m.input.Value())
		// One command at a time. The text stays in the box until it can be sent.
		if command == "" || m.sending {
			return m, nil
		}
		m.sending = true
		m.input.Reset()
		if n := len(m.history); n == 0 || m.history[n-1] != command {
			m.history = append(m.history, command)
		}
		m.histPos = len(m.history)
		m.draft = ""
		m.add(entry{kind: kindCommand, text: "> " + sanitize(command)})
		m.view.GotoBottom()
		m.checkBottom()
		return m, m.send(command)
	case "up":
		m.browse(-1)
		return m, nil
	case "down":
		m.browse(1)
		return m, nil
	case "esc":
		m.input.Reset()
		m.histPos = len(m.history)
		return m, nil
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

// browse moves through the command history, keeping unsent text at the end.
func (m *Model) browse(step int) {
	pos := m.histPos + step
	if pos < 0 || pos > len(m.history) {
		return
	}
	if m.histPos == len(m.history) {
		m.draft = m.input.Value()
	}
	m.histPos = pos
	if pos == len(m.history) {
		m.input.SetValue(m.draft)
	} else {
		m.input.SetValue(m.history[pos])
	}
	m.input.CursorEnd()
}

func (m *Model) addLog(lines []string) {
	if len(lines) == 0 {
		return
	}
	batch := make([]entry, len(lines))
	for i, line := range lines {
		line = sanitize(line)
		m.lastKind = kindOf(line, m.lastKind)
		batch[i] = entry{kind: m.lastKind, text: line}
	}
	m.add(batch...)
	if !m.view.AtBottom() {
		m.unseen += len(lines)
	}
}

func (m *Model) addReply(reply string) {
	reply = strings.TrimRight(sanitize(reply), "\n ")
	if reply == "" {
		reply = "(no output)"
	}
	var batch []entry
	for line := range strings.SplitSeq(reply, "\n") {
		batch = append(batch, entry{kind: kindReply, text: "  " + line})
	}
	m.add(batch...)
}

// add appends entries. It follows the log if it was already at the bottom, and
// otherwise keeps the same lines on screen.
func (m *Model) add(batch ...entry) {
	follow := m.view.AtBottom()
	offset := m.view.YOffset()

	for _, e := range batch {
		rows := m.render(e)
		e.rows = len(rows)
		m.entries = append(m.entries, e)
		m.rows = append(m.rows, rows...)
	}
	if extra := len(m.entries) - maxEntries; extra > 0 {
		gone := 0
		for _, e := range m.entries[:extra] {
			gone += e.rows
		}
		m.entries = append([]entry(nil), m.entries[extra:]...)
		m.rows = append([]string(nil), m.rows[gone:]...)
		offset -= gone
	}

	m.view.SetContentLines(m.rows)
	if follow {
		m.view.GotoBottom()
	} else {
		m.view.SetYOffset(max(0, offset))
	}
}

// resize recomputes the layout and wraps everything again.
func (m *Model) resize(width, height int) {
	follow := m.view.AtBottom()
	m.width, m.height = width, height
	l := m.layout()
	m.view.SetWidth(l.logWidth)
	m.view.SetHeight(l.logHeight)
	m.input.SetWidth(max(1, l.inputWidth-ansi.StringWidth(m.input.Prompt)-1))

	m.rows = nil
	for i := range m.entries {
		rows := m.render(m.entries[i])
		m.entries[i].rows = len(rows)
		m.rows = append(m.rows, rows...)
	}
	m.view.SetContentLines(m.rows)
	if follow {
		m.view.GotoBottom()
	}
	m.checkBottom()
}

func (m *Model) checkBottom() {
	if m.view.AtBottom() {
		m.unseen = 0
	}
}

// kindOf reads the level from a log line like "[12:00:00] [Server thread/WARN]:".
// Lines that don't start with "[" (stack traces) keep the previous level.
func kindOf(line string, previous entryKind) entryKind {
	if !strings.HasPrefix(line, "[") {
		return previous
	}
	switch {
	case strings.Contains(line, "/ERROR]"), strings.Contains(line, "/FATAL]"):
		return kindError
	case strings.Contains(line, "/WARN]"):
		return kindWarn
	}
	return kindInfo
}

// Minecraft's own color codes, like §a.
var colorCodes = regexp.MustCompile(`§[0-9a-fk-orxA-FK-ORX]`)

// sanitize removes anything that could move the cursor or change colors. Log
// lines include chat, so any player could otherwise write escape codes to our
// terminal.
func sanitize(s string) string {
	s = colorCodes.ReplaceAllString(ansi.Strip(s), "")
	s = strings.ReplaceAll(s, "\t", "    ")
	return strings.Map(func(r rune) rune {
		if r != '\n' && (r < 0x20 || r >= 0x7f && r < 0xa0) {
			return -1
		}
		return r
	}, s)
}
