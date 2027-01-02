//go:build !js

package websocket

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"sync"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
)

const dialLimit = 10 * time.Second

// Client is a player's connection to a [Server], and the transport of the
// player's endpoint.
type Client struct {
	inbox inbox
	tasks *core.TaskGroup

	mu     sync.Mutex
	link   *link
	err    error
	closed bool
}

// Dial opens a connection to a ws or wss address. It does not wait: what is
// sent before the connection is open is lost, and the endpoint sends it again.
// See [Client.Err] for one that could not be opened.
func Dial(address string) (*Client, error) {
	u, err := parse(address)
	if err != nil {
		return nil, err
	}
	c := &Client{tasks: core.NewTaskGroup(context.Background(), "netcode.websocket", nil)}
	return c, c.tasks.Go("read", func(ctx context.Context) error { c.run(ctx, u); return nil })
}

func parse(address string) (*url.URL, error) {
	u, err := url.Parse(address)
	if err != nil {
		return nil, fmt.Errorf("websocket: %w", err)
	}
	if u.Scheme != "ws" && u.Scheme != "wss" || u.Hostname() == "" || u.Fragment != "" {
		return nil, fmt.Errorf("websocket: %q is no ws or wss address", address)
	}
	return u, nil
}

func (c *Client) run(ctx context.Context, u *url.URL) {
	l, err := connect(ctx, u)
	if err == nil {
		c.mu.Lock()
		if c.closed {
			l.finish()
		}
		c.link = l
		err = c.tasks.Go("write", func(context.Context) error { l.write(); return nil })
		c.mu.Unlock()
		if err != nil {
			_ = l.conn.Close()
		} else {
			err = l.read(func(b []byte) { c.inbox.put(ServerAddr(), b) })
			l.finish()
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err == nil {
		c.err = fmt.Errorf("websocket: %w", err)
	}
}

func connect(ctx context.Context, u *url.URL) (*link, error) {
	ctx, cancel := context.WithTimeout(ctx, dialLimit)
	defer cancel()
	port := u.Port()
	if port == "" {
		port = map[string]string{"ws": "80", "wss": "443"}[u.Scheme]
	}
	host := net.JoinHostPort(u.Hostname(), port)
	var conn net.Conn
	var err error
	if u.Scheme == "wss" {
		conn, err = (&tls.Dialer{Config: &tls.Config{NextProtos: []string{"http/1.1"}, MinVersion: tls.VersionTLS12}}).DialContext(ctx, "tcp", host)
	} else {
		conn, err = (&net.Dialer{}).DialContext(ctx, "tcp", host)
	}
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	l, err := shake(conn, u)
	if !stop() && err == nil {
		err = ctx.Err()
	}
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	return l, nil
}

func shake(conn net.Conn, u *url.URL) (*link, error) {
	var nonce [16]byte
	_, _ = rand.Read(nonce[:]) // never fails
	key := base64.StdEncoding.EncodeToString(nonce[:])
	request := &http.Request{Method: http.MethodGet, URL: u, Host: u.Host, Header: http.Header{
		"Connection": {"Upgrade"}, "Upgrade": {"websocket"}, "Sec-Websocket-Version": {"13"}, "Sec-Websocket-Key": {key},
	}}
	if err := request.Write(conn); err != nil {
		return nil, err
	}
	r := bufio.NewReader(conn)
	response, err := http.ReadResponse(r, request)
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusSwitchingProtocols {
		return nil, errors.New("the server answers " + response.Status)
	}
	if response.Header.Get("Sec-WebSocket-Accept") != acceptKey(key) || !hasToken(response.Header, "Upgrade", "websocket") {
		return nil, errProtocol
	}
	return newLink(conn, r, true), nil
}

// Send implements [netcode.Transport]. All goes to the server.
func (c *Client) Send(_ time.Duration, _ netip.AddrPort, b []byte) error {
	c.mu.Lock()
	l, err := c.link, c.err
	c.mu.Unlock()
	switch {
	case err != nil:
		return err
	case l == nil:
		return ErrWaiting
	}
	return l.send(opBinary, b)
}

// Receive implements [netcode.Transport].
func (c *Client) Receive(_ time.Duration, b []byte) (int, netip.AddrPort, bool) {
	return c.inbox.take(b)
}

// Open reports whether the connection is open.
func (c *Client) Open() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.link != nil && c.err == nil
}

// Err returns why the connection ended or could not be opened, or nil. A
// Client does not connect again: dial once more, with a new endpoint.
func (c *Client) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

// Close sends what waits and closes the connection. Close the endpoint first,
// so that the server is told.
func (c *Client) Close() error {
	c.mu.Lock()
	c.closed = true
	if c.err == nil {
		c.err = ErrClosed
	}
	if c.link != nil {
		c.link.finish()
	}
	c.mu.Unlock()
	return c.tasks.Shutdown(2 * writeLimit)
}
