//go:build linux

// Command fakeim is a scripted Wayland input method for IME tests (U7b,
// M4a.16). KWin starts it with --inputmethod and relays its
// zwp_input_method_v1 requests to the focused client as text-input-v3.
//
// FAKEIM_CONTROL names a FIFO of commands, one per line:
//
//	preedit <cursor> <text>   show text as the preedit, cursor in bytes
//	commit <text>             commit text, replacing the preedit
//	cancel                    empty the preedit without committing
//	delete <index> <length>   delete surrounding text with the next commit
//
// FAKEIM_LOG names a file that receives one line per event the compositor
// sends: activate, deactivate, surrounding, content_type, reset and
// commit_state. Tests read it to wait for focus and check the state the
// client reported.
package main

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"github.com/trogonengine/trogon/foundation/core"
)

const (
	displayID = 1

	// zwp_input_method_context_v1 requests.
	ctxCommitString   = 1
	ctxPreeditString  = 2
	ctxPreeditCursor  = 4
	ctxDeleteSurround = 5
)

type im struct {
	c *conn

	mu      sync.Mutex
	logf    *os.File
	method  uint32 // zwp_input_method_v1
	context uint32 // active zwp_input_method_context_v1, 0 when none
	serial  uint32 // last commit_state serial
}

func (m *im) log(format string, args ...any) {
	m.mu.Lock()
	defer m.mu.Unlock()
	line := fmt.Sprintf(format, args...)
	if m.logf != nil {
		fmt.Fprintln(m.logf, line)
		_ = m.logf.Sync()
	}
	log.Print(line)
}

func main() {
	log.SetFlags(log.Lmicroseconds)
	log.SetPrefix("fakeim: ")
	c, err := connect()
	if err != nil {
		log.Fatal(err)
	}
	log.Fatal(run(c, os.Getenv("FAKEIM_LOG"), os.Getenv("FAKEIM_CONTROL")))
}

// run serves the connection until it fails, logging events to logPath and
// reading commands from the FIFO at controlPath when they are set.
func run(c *conn, logPath, controlPath string) error {
	m := &im{c: c}
	if logPath != "" {
		f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			return err
		}
		defer f.Close()
		m.logf = f
	}
	registry := c.newID()
	if err := c.send(displayID, 1, registry); err != nil { // wl_display.get_registry
		return err
	}
	if controlPath != "" {
		// Keep a writer open between commands. A nonblocking FIFO lets
		// Close interrupt the scanner when the compositor disconnects.
		f, err := os.OpenFile(controlPath, os.O_RDWR|syscall.O_NONBLOCK, 0)
		if err != nil {
			return err
		}
		group := core.NewTaskGroup(context.Background(), "fakeim", nil)
		defer group.Shutdown(0)
		defer f.Close()
		if err := group.Go("control", func(context.Context) error {
			m.control(f)
			return nil
		}); err != nil {
			return err
		}
	}
	for {
		msg, err := c.read()
		if err != nil {
			return fmt.Errorf("connection: %w", err)
		}
		m.handle(registry, msg)
	}
}

// connect uses the socket KWin passes in WAYLAND_SOCKET, or WAYLAND_DISPLAY.
func connect() (*conn, error) {
	if fd := os.Getenv("WAYLAND_SOCKET"); fd != "" {
		n, err := strconv.Atoi(fd)
		if err != nil {
			return nil, fmt.Errorf("WAYLAND_SOCKET: %w", err)
		}
		fc, err := net.FileConn(os.NewFile(uintptr(n), "wayland"))
		if err != nil {
			return nil, err
		}
		return &conn{c: fc.(*net.UnixConn), nextID: displayID}, nil
	}
	name := os.Getenv("WAYLAND_DISPLAY")
	if name == "" {
		name = "wayland-0"
	}
	if !strings.HasPrefix(name, "/") {
		name = os.Getenv("XDG_RUNTIME_DIR") + "/" + name
	}
	uc, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: name, Net: "unix"})
	if err != nil {
		return nil, err
	}
	return &conn{c: uc, nextID: displayID}, nil
}

func (m *im) handle(registry uint32, msg message) {
	d := &decoder{b: msg.args}
	m.mu.Lock()
	method, context := m.method, m.context
	m.mu.Unlock()
	switch {
	case msg.object == displayID && msg.opcode == 0: // error
		obj, code, text := d.uint(), d.uint(), d.string()
		log.Fatalf("protocol error on %d: %d %s", obj, code, text)
	case msg.object == displayID: // delete_id
	case msg.object == registry && msg.opcode == 0: // global
		name, iface, version := d.uint(), d.string(), d.uint()
		if iface == "zwp_input_method_v1" && method == 0 {
			id := m.c.newID()
			if err := m.c.send(registry, 0, name, iface, uint32(1), id); err != nil {
				log.Fatal(err)
			}
			m.mu.Lock()
			m.method = id
			m.mu.Unlock()
			m.log("bound %s v%d", iface, min(version, 1))
		}
	case msg.object == method && msg.opcode == 0: // activate
		id := d.uint()
		m.mu.Lock()
		m.context, m.serial = id, 0
		m.mu.Unlock()
		m.log("activate")
	case msg.object == method && msg.opcode == 1: // deactivate
		id := d.uint()
		m.mu.Lock()
		if m.context == id {
			m.context = 0
		}
		m.mu.Unlock()
		_ = m.c.send(id, 0) // zwp_input_method_context_v1.destroy
		m.log("deactivate")
	case context != 0 && msg.object == context:
		switch msg.opcode {
		case 0:
			text, cursor, anchor := d.string(), d.uint(), d.uint()
			m.log("surrounding %q %d %d", text, cursor, anchor)
		case 1:
			m.log("reset")
		case 2:
			hint, purpose := d.uint(), d.uint()
			m.log("content_type %#x %d", hint, purpose)
		case 4:
			serial := d.uint()
			m.mu.Lock()
			m.serial = serial
			m.mu.Unlock()
			m.log("commit_state %d", serial)
		case 5:
			m.log("preferred_language %s", d.string())
		}
	}
	if d.err != nil {
		log.Printf("decode: %v", d.err)
	}
}

// control reads commands until the FIFO is closed.
func (m *im) control(f *os.File) {
	s := bufio.NewScanner(f)
	for s.Scan() {
		if err := m.command(s.Text()); err != nil {
			m.log("error %v", err)
		}
	}
}

func (m *im) command(line string) error {
	verb, rest, _ := strings.Cut(line, " ")
	m.mu.Lock()
	ctx, serial := m.context, m.serial
	m.mu.Unlock()
	if ctx == 0 {
		return fmt.Errorf("no active context for %q", line)
	}
	m.log("command %s", line)
	switch verb {
	case "preedit":
		at, text, _ := strings.Cut(rest, " ")
		cursor, err := strconv.Atoi(at)
		if err != nil {
			return err
		}
		if err := m.c.send(ctx, ctxPreeditCursor, int32(cursor)); err != nil {
			return err
		}
		return m.c.send(ctx, ctxPreeditString, serial, text, text)
	case "commit":
		return m.c.send(ctx, ctxCommitString, serial, rest)
	case "cancel":
		return m.c.send(ctx, ctxPreeditString, serial, "", "")
	case "delete":
		var index, length int
		if _, err := fmt.Sscan(rest, &index, &length); err != nil {
			return err
		}
		return m.c.send(ctx, ctxDeleteSurround, int32(index), uint32(length))
	}
	return fmt.Errorf("unknown command %q", verb)
}
