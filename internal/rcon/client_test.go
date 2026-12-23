package rcon

import (
	"errors"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	gorcon "github.com/gorcon/rcon"
)

// fakeServer speaks enough RCON to stand in for Minecraft.
type fakeServer struct {
	ln    net.Listener
	mu    sync.Mutex
	conns []net.Conn
	seen  []string
	// reply returns the packets to answer with. nil means hang up.
	reply func(cmd string) []string
}

func start(t *testing.T, addr string, reply func(string) []string) *fakeServer {
	t.Helper()
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	s := &fakeServer{ln: ln, reply: reply}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			s.mu.Lock()
			s.conns = append(s.conns, c)
			s.mu.Unlock()
			go s.serve(c)
		}
	}()
	t.Cleanup(s.stop)
	return s
}

func (s *fakeServer) serve(c net.Conn) {
	defer c.Close()
	for {
		var p gorcon.Packet
		if _, err := p.ReadFrom(c); err != nil {
			return
		}
		if p.Type == gorcon.SERVERDATA_AUTH {
			id := p.ID
			if p.Body() != "secret" {
				id = -1
			}
			gorcon.NewPacket(gorcon.SERVERDATA_AUTH_RESPONSE, id, "").WriteTo(c)
			continue
		}
		s.mu.Lock()
		s.seen = append(s.seen, p.Body())
		s.mu.Unlock()
		chunks := s.reply(p.Body())
		if chunks == nil {
			return
		}
		for _, body := range chunks {
			gorcon.NewPacket(gorcon.SERVERDATA_RESPONSE_VALUE, p.ID, body).WriteTo(c)
		}
	}
}

func (s *fakeServer) stop() {
	s.ln.Close()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.conns {
		c.Close()
	}
}

func (s *fakeServer) commands() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.seen...)
}

func echo(cmd string) []string { return []string{"ran " + cmd} }

func newClient(t *testing.T, addr, password string) *Client {
	c := New(addr, password, time.Second)
	t.Cleanup(func() { c.Close() })
	return c
}

func mustSend(t *testing.T, c *Client, cmd, want string) {
	t.Helper()
	got, err := c.Send(cmd)
	if err != nil || got != want {
		t.Fatalf("Send(%q) = %.60q, %v; want %.60q", cmd, got, err, want)
	}
}

func TestSendReusesConnection(t *testing.T) {
	s := start(t, "127.0.0.1:0", echo)
	c := newClient(t, s.ln.Addr().String(), "secret")
	mustSend(t, c, "list", "ran list")
	mustSend(t, c, "seed", "ran seed")
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.conns) != 1 {
		t.Errorf("opened %d connections, want 1", len(s.conns))
	}
}

func TestSurvivesServerRestart(t *testing.T) {
	s := start(t, "127.0.0.1:0", echo)
	addr := s.ln.Addr().String()
	c := newClient(t, addr, "secret")
	mustSend(t, c, "list", "ran list")

	s.stop()
	if _, err := c.Send("list"); err == nil {
		t.Fatal("expected an error while the server is down")
	}
	start(t, addr, echo)
	mustSend(t, c, "list", "ran list")
}

// If the server restarted between commands, the first one must just work.
func TestFirstCommandAfterRestart(t *testing.T) {
	s := start(t, "127.0.0.1:0", echo)
	addr := s.ln.Addr().String()
	c := newClient(t, addr, "secret")
	mustSend(t, c, "list", "ran list")
	s.stop()
	start(t, addr, echo)
	mustSend(t, c, "list", "ran list")
}

func TestFailedCommandIsNotResent(t *testing.T) {
	s := start(t, "127.0.0.1:0", func(string) []string { return nil })
	c := newClient(t, s.ln.Addr().String(), "secret")
	if _, err := c.Send("stop"); err == nil {
		t.Fatal("expected an error")
	}
	if got := s.commands(); len(got) != 1 {
		t.Errorf("server received %q, want one command", got)
	}
}

func TestLongReplies(t *testing.T) {
	full := strings.Repeat("a", maxReplyChunk)
	s := start(t, "127.0.0.1:0", func(cmd string) []string {
		switch cmd {
		case "help":
			return []string{full, full, "end"}
		case "exact":
			return []string{full}
		}
		return echo(cmd)
	})
	c := newClient(t, s.ln.Addr().String(), "secret")
	mustSend(t, c, "help", full+full+"end")
	mustSend(t, c, "list", "ran list") // not a leftover piece of help
	mustSend(t, c, "exact", full)
	mustSend(t, c, "list", "ran list")
}

func TestPasswordErrors(t *testing.T) {
	s := start(t, "127.0.0.1:0", echo)
	addr := s.ln.Addr().String()
	if _, err := newClient(t, addr, "wrong").Send("list"); err == nil || !strings.Contains(err.Error(), "password") {
		t.Errorf("wrong password: err = %v", err)
	}
	if _, err := newClient(t, addr, "").Send("list"); !errors.Is(err, ErrNoPassword) {
		t.Errorf("no password: err = %v", err)
	}
}

func TestHungServerTimesOut(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	s := start(t, "127.0.0.1:0", func(string) []string { <-release; return nil })
	c := New(s.ln.Addr().String(), "secret", 100*time.Millisecond)
	defer c.Close()
	begin := time.Now()
	if _, err := c.Send("list"); err == nil {
		t.Fatal("expected a timeout")
	}
	if d := time.Since(begin); d > 2*time.Second {
		t.Errorf("took %s", d)
	}
}

func TestConcurrentSends(t *testing.T) {
	s := start(t, "127.0.0.1:0", echo)
	c := newClient(t, s.ln.Addr().String(), "secret")
	var wg sync.WaitGroup
	for _, cmd := range []string{"a", "b", "c", "d", "e", "f"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if got, err := c.Send(cmd); err != nil || got != "ran "+cmd {
				t.Errorf("Send(%q) = %q, %v", cmd, got, err)
			}
		}()
	}
	wg.Wait()
}
