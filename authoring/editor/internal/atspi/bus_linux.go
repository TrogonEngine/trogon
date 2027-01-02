// Package atspi publishes Studio controls on the Linux accessibility bus.
// Only the worker owns the bus. D-Bus readers see immutable trees.
package atspi

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/trogonengine/trogon/authoring/editor/studio"
)

const (
	prefix                      = "org.a11y.atspi."
	registry                    = prefix + "Registry"
	accessible                  = prefix + "Accessible"
	application                 = prefix + "Application"
	properties                  = "org.freedesktop.DBus.Properties"
	cache                       = prefix + "Cache"
	base        dbus.ObjectPath = "/org/a11y/atspi/accessible"
	root                        = base + "/root"
	window                      = base + "/window"
	cachePath   dbus.ObjectPath = "/org/a11y/atspi/cache"
)

type activateFunc func(context.Context, uint64, string) bool

type bridge struct {
	activate activateFunc
	conn     *dbus.Conn
	name     string
	desktop  ref
	appID    atomic.Int32
	current  atomic.Pointer[tree]
}

// Start installs a non-blocking snapshot sink before Studio opens. Coalesce
// fast repaints, including while a slow or missing registry is starting.
func Start(cfg *studio.Config) func() {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	frames := make(chan studio.AccessibilitySnapshot, 1)
	cfg.Accessibility = func(s studio.AccessibilitySnapshot) {
		select {
		case <-done:
			return
		case <-frames:
		default:
		}
		frames <- s // one producer, Studio's UI thread
	}
	var activate activateFunc
	if cfg.AccessibilityActions != nil {
		activate = cfg.AccessibilityActions.Activate
	}
	go func() {
		defer close(done)
		if err := serve(ctx, frames, activate); err != nil && ctx.Err() == nil {
			fmt.Fprintln(os.Stderr, "Studio accessibility unavailable:", err)
		}
	}()
	return func() {
		cancel()
		select {
		case <-done:
		case <-time.After(time.Second):
		}
	}
}

func address(ctx context.Context) (string, error) {
	if addr := os.Getenv("AT_SPI_BUS_ADDRESS"); addr != "" {
		return addr, nil
	}
	addr := os.Getenv("DBUS_SESSION_BUS_ADDRESS")
	if dir := os.Getenv("XDG_RUNTIME_DIR"); addr == "" && dir != "" {
		addr = "unix:path=" + filepath.Join(dir, "bus")
	}
	if addr == "" {
		return "", errors.New("no session bus")
	}
	session, err := dbus.Connect(addr, dbus.WithContext(ctx))
	if err != nil {
		return "", err
	}
	defer session.Close()
	var out string
	err = session.Object("org.a11y.Bus", "/org/a11y/bus").CallWithContext(ctx, "org.a11y.Bus.GetAddress", 0).Store(&out)
	return out, err
}

func serve(ctx context.Context, frames <-chan studio.AccessibilitySnapshot, activate activateFunc) error {
	setup, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	addr, err := address(setup)
	if err != nil {
		return err
	}
	conn, err := dbus.Connect(addr, dbus.WithContext(ctx))
	if err != nil {
		return err
	}
	defer conn.Close()
	b := &bridge{activate: activate, conn: conn, name: conn.Names()[0], desktop: ref{registry, root}}
	b.current.Store(b.build(studio.AccessibilitySnapshot{}))
	if err = b.export(); err != nil {
		return err
	}
	socket := conn.Object(registry, root)
	self := ref{b.name, root}
	if err = socket.CallWithContext(setup, prefix+"Socket.Embed", 0, self).Store(&b.desktop); err != nil {
		return fmt.Errorf("register with AT-SPI: %w", err)
	}
	// Closing our unique connection on shutdown also unregisters the app
	// when the registry has already gone away.
	var previous studio.AccessibilitySnapshot
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-conn.Context().Done():
			if ctx.Err() != nil {
				return nil
			}
			return errors.New("accessibility bus disconnected")
		case s := <-frames:
			if !same(previous, s) {
				previous = s
				b.publish(b.build(s))
			} else if s.Revision != previous.Revision && b.activate != nil {
				// A repaint can refresh the action target even when it
				// leaves every visible label unchanged.
				next := *b.current.Load()
				next.revision = s.Revision
				b.current.Store(&next)
				previous = s
			}
		}
	}
}
