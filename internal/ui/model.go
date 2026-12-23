// Package ui is the terminal interface. It adapts the domain packages, which
// know nothing about Bubble Tea, into messages.
package ui

import (
	"context"
	"time"

	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"

	"github.com/mordecoi/mcmon/internal/logtail"
	"github.com/mordecoi/mcmon/internal/metrics"
)

// maxEntries limits how much of the log stays in memory.
const maxEntries = 2000

// Sender runs a server command and returns the reply.
type Sender interface {
	Send(command string) (string, error)
}

// Sampler reads the host's usage.
type Sampler interface {
	Sample(ctx context.Context) (metrics.Snapshot, error)
}

// Deps is everything the UI needs from the outside.
type Deps struct {
	RCON            Sender
	Metrics         Sampler
	Log             <-chan logtail.Event
	MetricsInterval time.Duration
	DiskName        string
}

type entryKind int

const (
	kindInfo entryKind = iota
	kindWarn
	kindError
	kindCommand
	kindReply
)

// entry is one line of the log pane, before wrapping.
type entry struct {
	kind entryKind
	text string
	rows int // screen rows it takes at the current width
}

// Model holds all the state.
type Model struct {
	deps          Deps
	width, height int

	snap       metrics.Snapshot
	hasSnap    bool
	metricsErr error

	entries  []entry
	rows     []string // entries, wrapped and styled
	lastKind entryKind
	unseen   int // log lines that arrived while scrolled up
	view     viewport.Model
	logErr   error

	input   textinput.Model
	sending bool
	rconErr error
	history []string
	histPos int    // len(history) means "not browsing"
	draft   string // what was typed before browsing the history
}

// New returns the initial model.
func New(deps Deps) Model {
	in := textinput.New()
	in.Prompt = "> "
	in.Placeholder = "server command, e.g. list"
	in.CharLimit = 1000 // the longest command RCON accepts
	styles := in.Styles()
	styles.Cursor.Blink = false // blinking would redraw constantly over SSH
	in.SetStyles(styles)
	in.Focus()

	return Model{deps: deps, input: in, view: viewport.New()}
}

// Init starts both async patterns: metrics are polled, log lines are pushed.
func (m Model) Init() tea.Cmd {
	return tea.Batch(m.sample(), m.waitForLog())
}

func (m Model) sample() tea.Cmd {
	s := m.deps.Metrics
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		snap, err := s.Sample(ctx)
		return metricsMsg{snap, err}
	}
}

// waitForLog blocks on the channel for one event. Update calls it again after
// each event to wait for the next.
func (m Model) waitForLog() tea.Cmd {
	ch := m.deps.Log
	return func() tea.Msg {
		e, ok := <-ch
		if !ok {
			return nil
		}
		return logMsg(e)
	}
}

func (m Model) send(command string) tea.Cmd {
	r := m.deps.RCON
	return func() tea.Msg {
		reply, err := r.Send(command)
		return replyMsg{reply, err}
	}
}
