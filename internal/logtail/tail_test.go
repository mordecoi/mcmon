package logtail

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

type follower struct {
	t    *testing.T
	path string
	ch   <-chan Event
	stop context.CancelFunc
}

func follow(t *testing.T, path string, history int) *follower {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	return &follower{t, path, Follow(ctx, path, Options{History: history, Poll: 5 * time.Millisecond}), cancel}
}

// expect reads events until it has collected exactly the wanted lines.
func (f *follower) expect(want ...string) {
	f.t.Helper()
	var got []string
	timeout := time.After(3 * time.Second)
	for len(got) < len(want) {
		select {
		case e := <-f.ch:
			got = append(got, e.Lines...)
		case <-timeout:
			f.t.Fatalf("timed out with %q, want %q", got, want)
		}
	}
	if !slices.Equal(got, want) {
		f.t.Fatalf("got %q, want %q", got, want)
	}
}

func (f *follower) expectQuiet() {
	f.t.Helper()
	timeout := time.After(60 * time.Millisecond)
	for {
		select {
		case e := <-f.ch:
			if len(e.Lines) > 0 {
				f.t.Fatalf("unexpected lines %q", e.Lines)
			}
		case <-timeout:
			return
		}
	}
}

func (f *follower) expectErr(want bool) {
	f.t.Helper()
	timeout := time.After(3 * time.Second)
	for {
		select {
		case e := <-f.ch:
			if (e.Err != nil) == want {
				return
			}
		case <-timeout:
			f.t.Fatalf("timed out waiting for an event with error = %v", want)
		}
	}
}

func appendTo(t *testing.T, path, s string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(s); err != nil {
		t.Fatal(err)
	}
}

func logFile(t *testing.T, content string) string {
	p := filepath.Join(t.TempDir(), "latest.log")
	appendTo(t, p, content)
	return p
}

func TestHistoryThenNewLines(t *testing.T) {
	p := logFile(t, "1\r\n2\r\n3\r\n")
	f := follow(t, p, 2)
	f.expect("2", "3")
	appendTo(t, p, "4\n5\n")
	f.expect("4", "5")
}

func TestPartialLineWaits(t *testing.T) {
	p := logFile(t, "old\nhal")
	f := follow(t, p, 10)
	f.expect("old")
	f.expectQuiet()
	appendTo(t, p, "f\n")
	f.expect("half")
}

func TestRotationByRename(t *testing.T) {
	p := logFile(t, "a\n")
	f := follow(t, p, 10)
	f.expect("a")
	// Written just before the rename: must not get lost.
	appendTo(t, p, "b\n")
	if err := os.Rename(p, p+".old"); err != nil {
		t.Fatal(err)
	}
	appendTo(t, p, "c\nd\n")
	f.expect("b", "c", "d")
	appendTo(t, p, "e\n")
	f.expect("e")
}

func TestTruncation(t *testing.T) {
	p := logFile(t, "a long first line\n")
	f := follow(t, p, 10)
	f.expect("a long first line")
	if err := os.WriteFile(p, []byte("b\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.expect("b")
}

func TestMissingFileRecovers(t *testing.T) {
	p := filepath.Join(t.TempDir(), "latest.log")
	f := follow(t, p, 10)
	f.expectErr(true)
	appendTo(t, p, "")
	f.expectErr(false)
	appendTo(t, p, "hi\n")
	f.expect("hi")
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	f.expectErr(true)
	appendTo(t, p, "back\n")
	f.expect("back")
}

func TestLargeFileOnlySendsTheTail(t *testing.T) {
	var b strings.Builder
	for i := range 100_000 {
		fmt.Fprintf(&b, "line %d of a log that is bigger than the history window\n", i)
	}
	f := follow(t, logFile(t, b.String()), 1)
	f.expect("line 99999 of a log that is bigger than the history window")
	f.expectQuiet()
}

func TestInvalidUTF8(t *testing.T) {
	f := follow(t, logFile(t, "caf\xe9\n"), 10)
	f.expect("caf\uFFFD")
}

func TestCancelClosesChannel(t *testing.T) {
	f := follow(t, logFile(t, "a\nb\n"), 10)
	f.stop()
	timeout := time.After(3 * time.Second)
	for {
		select {
		case _, ok := <-f.ch:
			if !ok {
				return
			}
		case <-timeout:
			t.Fatal("channel was not closed")
		}
	}
}
