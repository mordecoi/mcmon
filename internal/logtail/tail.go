// Package logtail follows a log file across rotations.
package logtail

import (
	"bytes"
	"context"
	"io"
	"os"
	"time"
)

const (
	readSize     = 64 << 10
	historyBytes = 512 << 10 // how far back to look for the initial lines
	maxLine      = 64 << 10  // longer lines are split, so memory stays bounded
)

// Event is one update from the tailer. Err reports a problem that the tailer
// keeps retrying on its own. An Event with a nil Err means the log is readable
// again, even when it has no Lines.
type Event struct {
	Lines []string
	Err   error
}

// Options configures Follow.
type Options struct {
	History int           // existing lines to send first
	Poll    time.Duration // how often to look for new content
}

// Follow sends the last lines of path and then every new one, until ctx is
// cancelled. It then closes the channel.
func Follow(ctx context.Context, path string, opts Options) <-chan Event {
	ch := make(chan Event)
	t := &tailer{ctx: ctx, path: path, opts: opts, ch: ch}
	go func() {
		defer close(ch)
		defer t.close()
		t.run()
	}()
	return ch
}

type tailer struct {
	ctx  context.Context
	path string
	opts Options
	ch   chan<- Event

	file    *os.File
	offset  int64
	partial []byte // text after the last newline, waiting for the rest
	started bool   // the file has been opened at least once
	lastErr string
}

func (t *tailer) run() {
	for {
		replaced, err := t.step()
		if err != nil {
			t.close()
			// Report a problem once, not on every poll.
			if err.Error() != t.lastErr {
				t.lastErr = err.Error()
				if !t.send(Event{Err: err}) {
					return
				}
			}
		}
		if replaced {
			continue // open the new file right away
		}
		select {
		case <-t.ctx.Done():
			return
		case <-time.After(t.opts.Poll):
		}
	}
}

// step opens the file if needed, sends what's new, and checks for rotation.
func (t *tailer) step() (replaced bool, err error) {
	if t.file == nil {
		if err := t.open(); err != nil {
			return false, err
		}
		t.lastErr = ""
		if !t.send(Event{}) {
			return false, nil
		}
	}
	if err := t.readNew(); err != nil {
		return false, err
	}

	current, statErr := os.Stat(t.path)
	if statErr == nil {
		ours, err := t.file.Stat()
		if err != nil {
			return false, err
		}
		if os.SameFile(ours, current) && current.Size() >= t.offset {
			return false, nil
		}
	}
	// The file was renamed, deleted or emptied. Our handle still points at the
	// old one, so pick up anything written since the last read.
	if err := t.readNew(); err != nil {
		return false, err
	}
	if len(t.partial) > 0 {
		t.send(Event{Lines: []string{clean(t.partial)}})
	}
	t.close()
	return statErr == nil, statErr
}

func (t *tailer) open() error {
	f, err := open(t.path)
	if err != nil {
		return err
	}
	t.file, t.offset, t.partial = f, 0, nil
	// Only the first file can hold old lines. A file that appears after a
	// rotation is new, so all of it gets sent.
	if !t.started {
		if err := t.sendHistory(); err != nil {
			return err
		}
		t.started = true
	}
	return nil
}

// sendHistory sends the last lines and leaves the offset at the end of them.
func (t *tailer) sendHistory() error {
	info, err := t.file.Stat()
	if err != nil {
		return err
	}
	start := max(0, info.Size()-historyBytes)
	buf := make([]byte, info.Size()-start)
	n, err := t.file.ReadAt(buf, start)
	if err != nil && err != io.EOF {
		return err
	}
	buf = buf[:n]
	t.offset = start + int64(n)
	if start > 0 {
		// We probably landed in the middle of a line.
		if i := bytes.IndexByte(buf, '\n'); i >= 0 {
			buf = buf[i+1:]
		}
	}
	lines := t.split(buf)
	if len(lines) > t.opts.History {
		lines = lines[len(lines)-t.opts.History:]
	}
	if len(lines) > 0 {
		t.send(Event{Lines: lines})
	}
	return nil
}

// readNew sends everything between the offset and the end of the file.
func (t *tailer) readNew() error {
	buf := make([]byte, readSize)
	for t.ctx.Err() == nil {
		n, err := t.file.ReadAt(buf, t.offset)
		t.offset += int64(n)
		if lines := t.split(buf[:n]); len(lines) > 0 {
			t.send(Event{Lines: lines})
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// split returns the complete lines in data and keeps the rest for later.
func (t *tailer) split(data []byte) []string {
	t.partial = append(t.partial, data...)
	var lines []string
	for {
		i := bytes.IndexByte(t.partial, '\n')
		if i < 0 {
			break
		}
		lines = append(lines, clean(t.partial[:i]))
		t.partial = t.partial[i+1:]
	}
	if len(t.partial) > maxLine {
		lines = append(lines, clean(t.partial))
		t.partial = nil
	}
	return lines
}

func clean(line []byte) string {
	line = bytes.TrimSuffix(line, []byte("\r"))
	return string(bytes.ToValidUTF8(line, []byte("\uFFFD")))
}

func (t *tailer) send(e Event) bool {
	select {
	case t.ch <- e:
		return true
	case <-t.ctx.Done():
		return false
	}
}

func (t *tailer) close() {
	if t.file != nil {
		t.file.Close()
	}
	t.file, t.partial = nil, nil
}
