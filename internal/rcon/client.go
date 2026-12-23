// Package rcon sends commands to a Minecraft server and recovers from restarts.
package rcon

import (
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	// Aliased because this package is also called rcon.
	gorcon "github.com/gorcon/rcon"
)

// ErrNoPassword is returned by Send when no password was configured.
var ErrNoPassword = errors.New("no RCON password configured")

// Minecraft splits replies longer than this many characters into several packets.
const maxReplyChunk = 4096

// Client is a reconnecting RCON client, safe for concurrent use.
type Client struct {
	address  string
	password string
	timeout  time.Duration

	mu   sync.Mutex // guards the fields below, and keeps commands one at a time
	raw  net.Conn   // the socket under conn, used to check that it's still alive
	conn *gorcon.Conn
}

// New returns a client. It doesn't connect until the first Send.
func New(address, password string, timeout time.Duration) *Client {
	return &Client{address: address, password: password, timeout: timeout}
}

// Send runs a command and returns the server's reply.
//
// A command that fails halfway is never resent: the server may already have run
// it, and running "stop" or "give" twice is worse than reporting an error. The
// connection is dropped instead, so the next Send starts with a new one.
func (c *Client) Send(command string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.password == "" {
		return "", ErrNoPassword
	}
	if c.conn != nil && !c.alive() {
		c.drop()
	}
	if c.conn == nil {
		if err := c.connect(); err != nil {
			return "", err
		}
	}

	reply, err := c.conn.Execute(command)
	if errors.Is(err, gorcon.ErrCommandEmpty) || errors.Is(err, gorcon.ErrCommandTooLong) {
		return "", err // rejected before anything was sent
	}
	if err == nil {
		reply, err = c.readRest(reply)
	}
	if err != nil {
		c.drop()
		return "", fmt.Errorf("lost RCON connection, the command may or may not have run: %w", err)
	}
	return reply, nil
}

// Close closes the connection, if there is one.
func (c *Client) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.drop()
}

func (c *Client) connect() error {
	raw, err := net.DialTimeout("tcp", c.address, c.timeout)
	if err != nil {
		return fmt.Errorf("connecting to RCON: %w", err)
	}
	conn, err := gorcon.Open(raw, c.password, gorcon.SetDeadline(c.timeout))
	if err != nil {
		raw.Close()
		if errors.Is(err, gorcon.ErrAuthFailed) {
			return errors.New("the server rejected the RCON password")
		}
		return fmt.Errorf("logging in to RCON: %w", err)
	}
	c.raw, c.conn = raw, conn
	return nil
}

func (c *Client) drop() error {
	if c.conn == nil {
		return nil
	}
	err := c.conn.Close()
	c.raw, c.conn = nil, nil
	return err
}

// alive reports whether an idle connection can still be used. Nothing should be
// waiting to be read between commands, so a short read must time out. EOF means
// the server went away, and data means a late reply that would be mistaken for
// the next command's.
func (c *Client) alive() bool {
	if err := c.raw.SetReadDeadline(time.Now().Add(5 * time.Millisecond)); err != nil {
		return false
	}
	_, err := c.raw.Read(make([]byte, 1))
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

// readRest collects the remaining packets of a long reply. The protocol doesn't
// mark the last one, so a full-sized packet means "look for another one".
func (c *Client) readRest(first string) (string, error) {
	var b strings.Builder
	b.WriteString(first)
	for chunk := first; len(chunk) >= maxReplyChunk; {
		if err := c.raw.SetReadDeadline(time.Now().Add(300 * time.Millisecond)); err != nil {
			return "", err
		}
		var p gorcon.Packet
		n, err := p.ReadFrom(c.raw)
		var netErr net.Error
		if n == 0 && errors.As(err, &netErr) && netErr.Timeout() {
			break // the reply was an exact multiple of the packet size
		}
		if err != nil {
			return "", err
		}
		chunk = p.Body()
		b.WriteString(chunk)
	}
	return b.String(), nil
}
