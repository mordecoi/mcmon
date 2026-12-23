package ui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/mordecoi/mcmon/internal/logtail"
	"github.com/mordecoi/mcmon/internal/metrics"
)

type fakeSender struct{ sent []string }

func (f *fakeSender) Send(c string) (string, error) {
	f.sent = append(f.sent, c)
	if c == "fail" {
		return "", errors.New("connection refused")
	}
	return "§areply to " + c, nil
}

type fakeSampler struct{}

func (fakeSampler) Sample(context.Context) (metrics.Snapshot, error) {
	return metrics.Snapshot{
		CPUPercent: 42,
		Memory:     metrics.Usage{Used: 8 << 30, Total: 32 << 30},
		Disk:       metrics.Usage{Used: 95 << 30, Total: 100 << 30},
	}, nil
}

func newModel(t *testing.T, w, h int) (Model, *fakeSender) {
	t.Helper()
	s := &fakeSender{}
	m := New(Deps{RCON: s, Metrics: fakeSampler{}, Log: make(chan logtail.Event), MetricsInterval: time.Second, DiskName: `C:\`})
	m, _ = step(m, tea.WindowSizeMsg{Width: w, Height: h})
	m, _ = step(m, m.sample()())
	return m, s
}

func step(m Model, msg tea.Msg) (Model, tea.Cmd) {
	next, cmd := m.Update(msg)
	return next.(Model), cmd
}

func press(m Model, key rune) (Model, tea.Cmd) { return step(m, tea.KeyPressMsg{Code: key}) }

func typeText(m Model, s string) Model {
	for _, r := range s {
		m, _ = step(m, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	return m
}

func screen(m Model) string { return ansi.Strip(m.content()) }

func contains(t *testing.T, m Model, want string) {
	t.Helper()
	if !strings.Contains(screen(m), want) {
		t.Errorf("screen doesn't contain %q:\n%s", want, screen(m))
	}
}

func numbered(from, to int) logMsg {
	var e logMsg
	for i := from; i < to; i++ {
		e.Lines = append(e.Lines, fmt.Sprintf("line-%d.", i))
	}
	return e
}

func isQuit(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	_, ok := cmd().(tea.QuitMsg)
	return ok
}

func TestFitsEverySize(t *testing.T) {
	for w := 1; w <= 130; w += 7 {
		for h := 1; h <= 50; h += 3 {
			m, _ := newModel(t, w, h)
			m, _ = step(m, logMsg{Lines: []string{strings.Repeat("palabra ñandú 漢字 ", 20)}, Err: errors.New("multi\nline error")})
			m = typeText(m, strings.Repeat("x", 150))
			lines := strings.Split(screen(m), "\n")
			if len(lines) > h {
				t.Fatalf("%dx%d: %d lines", w, h, len(lines))
			}
			if h >= 5 && len(lines) != h {
				t.Fatalf("%dx%d: only %d lines", w, h, len(lines))
			}
			for _, l := range lines {
				if ansi.StringWidth(l) > w {
					t.Fatalf("%dx%d: line is %d wide", w, h, ansi.StringWidth(l))
				}
			}
		}
	}
}

func TestMetrics(t *testing.T) {
	m, _ := newModel(t, 120, 30)
	for _, want := range []string{"42%", "25%", "8.0/32 GiB", `C:\`, "95%"} {
		contains(t, m, want)
	}
	m, _ = newModel(t, 40, 14)
	contains(t, m, "CPU  42%  RAM  25%  DISK  95%")
}

func TestSendCommand(t *testing.T) {
	m, s := newModel(t, 80, 24)
	m = typeText(m, "list")
	m, cmd := press(m, tea.KeyEnter)
	if len(s.sent) != 0 {
		t.Fatal("Update called Send itself")
	}
	contains(t, m, "sending")

	// A second Enter while waiting must not send or lose the text.
	m = typeText(m, "seed")
	m, second := press(m, tea.KeyEnter)
	if second != nil || m.input.Value() != "seed" {
		t.Error("second command should wait in the input")
	}

	m, _ = step(m, cmd())
	contains(t, m, "> list")
	contains(t, m, "  reply to list") // without the color code
	if strings.Contains(screen(m), "sending") {
		t.Error("still shows sending")
	}
}

func TestRCONErrorShowsAndClears(t *testing.T) {
	m, _ := newModel(t, 80, 24)
	m, cmd := press(typeText(m, "fail"), tea.KeyEnter)
	m, _ = step(m, cmd())
	if !strings.Contains(ansi.Strip(m.statusLine()), "rcon: connection refused") {
		t.Errorf("status = %q", ansi.Strip(m.statusLine()))
	}
	m, cmd = press(typeText(m, "list"), tea.KeyEnter)
	m, _ = step(m, cmd())
	if strings.Contains(ansi.Strip(m.statusLine()), "refused") {
		t.Error("error was not cleared")
	}
}

func TestLogErrorClears(t *testing.T) {
	m, _ := newModel(t, 80, 24)
	m, _ = step(m, logMsg{Err: errors.New("no such file")})
	contains(t, m, "log: no such file")
	m, cmd := step(m, logMsg{})
	if strings.Contains(screen(m), "no such file") {
		t.Error("error was not cleared")
	}
	if cmd == nil {
		t.Error("stopped listening to the log")
	}
}

func TestFollowAndScroll(t *testing.T) {
	m, _ := newModel(t, 80, 24)
	m, _ = step(m, numbered(0, 100))
	contains(t, m, "line-99.")

	m, _ = press(m, tea.KeyPgUp)
	before := m.view.View()
	m, _ = step(m, numbered(100, 105))
	if m.view.View() != before {
		t.Error("the text moved while scrolled up")
	}
	contains(t, m, "↓ 5 new")

	// Dropping old lines must not move it either.
	m, _ = step(m, numbered(105, maxEntries+20))
	if m.view.View() != before && m.view.YOffset() != 0 {
		t.Error("the text moved when old lines were dropped")
	}
	if len(m.entries) != maxEntries {
		t.Errorf("kept %d entries", len(m.entries))
	}

	m, _ = press(m, tea.KeyTab)
	m, _ = press(m, tea.KeyEnd)
	contains(t, m, fmt.Sprintf("line-%d.", maxEntries+19))
	if m.unseen != 0 {
		t.Error("unseen counter was not reset")
	}
}

func TestTrimKeepsPosition(t *testing.T) {
	m, _ := newModel(t, 80, 24)
	m, _ = step(m, numbered(0, maxEntries))
	m, _ = press(m, tea.KeyPgUp)
	before := m.view.View()
	m, _ = step(m, numbered(maxEntries, maxEntries+50))
	if m.view.View() != before {
		t.Error("the text moved when old lines were dropped")
	}
}

func TestHistory(t *testing.T) {
	m, _ := newModel(t, 80, 24)
	for _, c := range []string{"one", "two"} {
		var cmd tea.Cmd
		m, cmd = press(typeText(m, c), tea.KeyEnter)
		m, _ = step(m, cmd())
	}
	m = typeText(m, "draft")
	for i, want := range []string{"two", "one", "one"} {
		if m, _ = press(m, tea.KeyUp); m.input.Value() != want {
			t.Errorf("up %d = %q, want %q", i, m.input.Value(), want)
		}
	}
	for i, want := range []string{"two", "draft", "draft"} {
		if m, _ = press(m, tea.KeyDown); m.input.Value() != want {
			t.Errorf("down %d = %q, want %q", i, m.input.Value(), want)
		}
	}
}

func TestQuitKeys(t *testing.T) {
	m, _ := newModel(t, 80, 24)
	next, cmd := step(m, tea.KeyPressMsg{Code: 'q', Text: "q"})
	if isQuit(cmd) || next.input.Value() != "q" {
		t.Error("q must be typed while the input has the focus")
	}
	m, _ = press(m, tea.KeyTab)
	if _, cmd = step(m, tea.KeyPressMsg{Code: 'q', Text: "q"}); !isQuit(cmd) {
		t.Error("q must quit while the log has the focus")
	}
	if _, cmd = step(m, tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}); !isQuit(cmd) {
		t.Error("ctrl+c must always quit")
	}
}

func TestLevels(t *testing.T) {
	kind := kindInfo
	for _, tc := range []struct {
		line string
		want entryKind
	}{
		{"[12:00:00] [Server thread/INFO]: Done", kindInfo},
		{"[23Dec2026 12:00:00.123] [Server thread/ERROR] [some.mod/]: boom", kindError},
		{"\tat com.example.Mod.tick(Mod.java:1)", kindError},
		{"[12:00:01] [Server thread/WARN]: slow", kindWarn},
		{"[12:00:02] [Server thread/INFO]: ok", kindInfo},
	} {
		if kind = kindOf(tc.line, kind); kind != tc.want {
			t.Errorf("%q = %v, want %v", tc.line, kind, tc.want)
		}
	}
}

func TestSanitize(t *testing.T) {
	got := sanitize("\x1b[2J\x1b]0;title\x07<Steve>\thi\x00 §cred\u009b1m")
	if want := "<Steve>    hi red1m"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
