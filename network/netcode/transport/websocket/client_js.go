//go:build js

package websocket

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"syscall/js"
	"time"
)

// Client is a player's connection to a server, and the transport of the
// player's endpoint.
type Client struct {
	inbox  inbox
	socket js.Value
	on     []js.Func
	err    error
}

// Dial opens a connection to a ws or wss address, or to a path of the page's
// own host, such as "/play". It does not wait: what is sent before the
// connection is open is lost, and the endpoint sends it again. See
// [Client.Err] for one that could not be opened.
func Dial(address string) (c *Client, err error) {
	u, err := url.Parse(address)
	if err != nil {
		return nil, fmt.Errorf("websocket: %w", err)
	}
	if page := js.Global().Get("location"); u.Host == "" && page.Truthy() {
		u.Scheme, u.Host = "ws", page.Get("host").String()
		if page.Get("protocol").String() == "https:" {
			u.Scheme = "wss"
		}
	}
	if u.Scheme != "ws" && u.Scheme != "wss" || u.Hostname() == "" || u.Fragment != "" {
		return nil, fmt.Errorf("websocket: %q is no ws or wss address", address)
	}
	// The browser refuses some addresses, such as ws from an https page.
	defer func() {
		switch e := recover().(type) {
		case nil:
		case js.Error:
			c, err = nil, fmt.Errorf("websocket: %w", e)
		default:
			panic(e)
		}
	}()
	c = &Client{socket: js.Global().Get("WebSocket").New(u.String())}
	c.socket.Set("binaryType", "arraybuffer")
	c.listen("message", func(event js.Value) {
		data := event.Get("data")
		if data.Type() != js.TypeObject {
			return // text
		}
		b := js.Global().Get("Uint8Array").New(data)
		var buf [len(packet{}.b) + 1]byte
		c.inbox.put(ServerAddr(), buf[:js.CopyBytesToGo(buf[:], b)])
	})
	// Browsers say nothing about the reason, to keep pages from probing a
	// network. Not all of them send a close event as well.
	c.listen("error", func(js.Value) {
		if c.err == nil {
			c.err = errors.New("websocket: no connection, or it broke")
		}
	})
	c.listen("close", func(event js.Value) {
		if c.err == nil {
			c.err = fmt.Errorf("websocket: the connection ended with code %d", event.Get("code").Int())
		}
		for _, f := range c.on {
			f.Release()
		}
		c.on = nil
	})
	return c, nil
}

func (c *Client) listen(event string, f func(js.Value)) {
	fn := js.FuncOf(func(_ js.Value, args []js.Value) any { f(args[0]); return nil })
	c.on = append(c.on, fn)
	c.socket.Call("addEventListener", event, fn)
}

// Send implements [netcode.Transport]. All goes to the server.
func (c *Client) Send(_ time.Duration, _ netip.AddrPort, b []byte) error {
	if c.err != nil {
		return c.err
	}
	if !c.Open() || c.socket.Get("bufferedAmount").Int()+len(b) > maxWaiting {
		return ErrWaiting
	}
	array := js.Global().Get("Uint8Array").New(len(b))
	js.CopyBytesToJS(array, b)
	c.socket.Call("send", array)
	return nil
}

// Receive implements [netcode.Transport].
func (c *Client) Receive(_ time.Duration, b []byte) (int, netip.AddrPort, bool) {
	return c.inbox.take(b)
}

// Open reports whether the connection is open.
func (c *Client) Open() bool { return c.socket.Get("readyState").Int() == 1 }

// Err returns why the connection ended or could not be opened, or nil. A
// Client does not connect again: dial once more, with a new endpoint.
func (c *Client) Err() error { return c.err }

// Close sends what waits and closes the connection. Close the endpoint first,
// so that the server is told.
func (c *Client) Close() error {
	if errors.Is(c.err, ErrClosed) {
		return nil
	}
	c.err = ErrClosed
	c.socket.Call("close")
	return nil
}
