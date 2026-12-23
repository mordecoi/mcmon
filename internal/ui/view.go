package ui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/mordecoi/mcmon/internal/metrics"
)

// The basic 16 colors follow the terminal's own theme.
var (
	red    = lipgloss.NewStyle().Foreground(lipgloss.Red)
	yellow = lipgloss.NewStyle().Foreground(lipgloss.Yellow)
	green  = lipgloss.NewStyle().Foreground(lipgloss.Green)
	cyan   = lipgloss.NewStyle().Foreground(lipgloss.Cyan)
	dim    = lipgloss.NewStyle().Faint(true)
	bold   = lipgloss.NewStyle().Bold(true)

	kindStyles = map[entryKind]lipgloss.Style{
		kindInfo:    lipgloss.NewStyle(),
		kindWarn:    yellow,
		kindError:   red,
		kindCommand: cyan.Bold(true),
		kindReply:   cyan,
	}
)

// layout is how the terminal is divided. A small one, like a phone, drops the
// borders to leave more room for the log.
type layout struct {
	compact             bool
	logWidth, logHeight int
	inputWidth          int
}

func (m Model) layout() layout {
	if m.width < 60 || m.height < 16 {
		// metrics (1), rule (1), log, status (1), input (1)
		return layout{true, max(1, m.width), max(1, m.height-4), max(1, m.width)}
	}
	// metrics (3), log (+2 of border), status (1), input (3)
	return layout{false, m.width - 2, m.height - 9, m.width - 2}
}

// View draws the screen. It has no side effects.
func (m Model) View() tea.View {
	v := tea.NewView(m.content())
	v.AltScreen = true
	v.WindowTitle = "mcmon"
	return v
}

func (m Model) content() string {
	if m.width == 0 {
		return "" // the size arrives in the first message
	}
	l := m.layout()
	parts := []string{m.metricsLine(l), m.view.View(), m.statusLine(), m.input.View()}
	if l.compact {
		parts[0] += "\n" + dim.Render(strings.Repeat("─", m.width))
	} else {
		parts[0] = box(parts[0], m.width, false)
		parts[1] = box(parts[1], m.width, !m.input.Focused())
		parts[3] = box(parts[3], m.width, m.input.Focused())
	}
	// Whatever happens above, never draw outside the terminal.
	lines := strings.Split(strings.Join(parts, "\n"), "\n")
	if len(lines) > m.height {
		lines = lines[len(lines)-m.height:]
	}
	for i := range lines {
		lines[i] = ansi.Truncate(lines[i], m.width, "")
	}
	return strings.Join(lines, "\n")
}

func box(content string, width int, focused bool) string {
	s := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Width(width).BorderForeground(lipgloss.BrightBlack)
	if focused {
		s = s.BorderForeground(lipgloss.Cyan)
	}
	return s.Render(content)
}

func (m Model) metricsLine(l layout) string {
	if !m.hasSnap {
		return dim.Render("reading metrics…")
	}
	s := m.snap
	if l.compact {
		return ansi.Truncate(strings.Join([]string{
			"CPU " + percent(s.CPUPercent),
			"RAM " + usagePercent(s.Memory),
			"DISK " + usagePercent(s.Disk),
		}, "  "), m.width, "…")
	}
	disk := m.deps.DiskName
	if disk == "" {
		disk = "DISK"
	}
	sep := "   "
	// Bars only when there's room for them.
	bar := func(p float64) string { return "" }
	if m.width >= 100 {
		bar = func(p float64) string { return gauge(p, 10) + " " }
	}
	line := " " + bold.Render("CPU ") + bar(s.CPUPercent) + percent(s.CPUPercent) +
		sep + bold.Render("RAM ") + bar(s.Memory.Percent()) + usagePercent(s.Memory) + " " + dim.Render(sizes(s.Memory)) +
		sep + bold.Render(disk+" ") + bar(s.Disk.Percent()) + usagePercent(s.Disk) + " " + dim.Render(sizes(s.Disk))
	return ansi.Truncate(line, m.width-2, "…")
}

func levelStyle(p float64) lipgloss.Style {
	switch {
	case p >= 90:
		return red
	case p >= 75:
		return yellow
	}
	return green
}

func percent(p float64) string { return levelStyle(p).Render(fmt.Sprintf("%3.0f%%", p)) }

func usagePercent(u metrics.Usage) string {
	if u.Total == 0 {
		return dim.Render(" n/a")
	}
	return percent(u.Percent())
}

func sizes(u metrics.Usage) string {
	if u.Total == 0 {
		return ""
	}
	const gib = 1 << 30
	return fmt.Sprintf("%.1f/%.0f GiB", float64(u.Used)/gib, float64(u.Total)/gib)
}

func gauge(p float64, width int) string {
	full := min(width, max(0, int(p/100*float64(width)+0.5)))
	return levelStyle(p).Render(strings.Repeat("█", full)) + dim.Render(strings.Repeat("░", width-full))
}

// statusLine shows current problems, or the available keys when there are none.
func (m Model) statusLine() string {
	var problems []string
	for _, p := range []struct {
		name string
		err  error
	}{{"rcon", m.rconErr}, {"log", m.logErr}, {"metrics", m.metricsErr}} {
		if p.err != nil {
			text := strings.ReplaceAll(sanitize(p.err.Error()), "\n", "; ")
			problems = append(problems, p.name+": "+text)
		}
	}

	left := ""
	if m.sending {
		left = cyan.Render("sending… ")
	}
	if m.unseen > 0 {
		left += yellow.Render(fmt.Sprintf("↓ %d new ", m.unseen))
	}
	switch {
	case len(problems) > 0:
		left += red.Render(strings.Join(problems, " | "))
	case m.input.Focused():
		left += dim.Render("enter send · ↑↓ history · pgup/pgdn scroll · tab log · ctrl+c quit")
	default:
		left += dim.Render("↑↓ scroll · G bottom · tab input · q quit")
	}
	return ansi.Truncate(left, m.width, "…")
}

// render wraps an entry to the log's width.
func (m Model) render(e entry) []string {
	rows := strings.Split(ansi.Wrap(e.text, max(1, m.layout().logWidth), ""), "\n")
	for i := range rows {
		rows[i] = kindStyles[e.kind].Render(rows[i])
	}
	return rows
}

func tickToSample(time.Time) tea.Msg { return sampleMsg{} }
