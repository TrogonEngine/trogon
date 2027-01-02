package plugin

import (
	"bufio"
	"encoding/binary"
	"errors"
	"io"

	"github.com/trogonengine/trogon/foundation/core"
)

// ErrRequest indicates an invalid request or incompatible host.
var ErrRequest = errors.New("plugin: invalid TGP1 request")

// Handler answers one application operation. A returned error rejects the
// request with its message and keeps the session open. The payload is not
// reused, so a handler may keep it.
type Handler func(operation uint32, payload []byte) ([]byte, error)

// Serve is the child side of a process plugin written in Go. Pass os.Stdin
// and os.Stdout, which then belong to the protocol: log to os.Stderr. It
// answers the handshake, calls handle for each application operation in
// order and returns nil after the host's shutdown request. Exit with a
// non-zero status on any other result.
//
// A plugin compiled into the game should implement core.Plugin instead.
func Serve(in io.Reader, out io.Writer, handle Handler) error {
	order := binary.LittleEndian
	w := bufio.NewWriter(out)
	var header [16]byte
	for started := false; ; started = true {
		if _, err := io.ReadFull(in, header[:]); err != nil {
			return err
		}
		op, n := order.Uint32(header[8:]), order.Uint32(header[12:])
		if string(header[:4]) != "TGP1" || n > MaxPayload || (op < FirstOperation && n != 0) || (op == hello) == started {
			return ErrRequest
		}
		payload := make([]byte, n)
		if _, err := io.ReadFull(in, payload); err != nil {
			return err
		}
		var status uint32
		var reply []byte
		if op >= FirstOperation {
			var err error
			if reply, err = handle(op, payload); err != nil {
				status, reply = 1, []byte(err.Error())
			}
		}
		if len(reply) > MaxPayload {
			return errors.New("plugin: oversized reply")
		}
		order.PutUint32(header[8:], status)
		order.PutUint32(header[12:], uint32(len(reply)))
		w.Write(header[:])
		w.Write(reply)
		if err := w.Flush(); err != nil {
			return err
		}
		if op == shutdown {
			return nil
		}
	}
}

// ServeApp runs ordinary core plugins in an isolated Go service. The child
// owns a separate App. The handler can advance that app or call its plugins
// using local references. Only request and reply bytes cross the boundary.
// The host sees a successful handshake only after all plugins initialize.
func ServeApp(in io.Reader, out io.Writer, app *core.App, handle Handler) (err error) {
	if app == nil || handle == nil {
		return errors.New("plugin: ServeApp needs an app and handler")
	}
	if err = app.Start(); err != nil {
		return err
	}
	defer func() { err = errors.Join(err, app.Shutdown()) }()
	return Serve(in, out, handle)
}
