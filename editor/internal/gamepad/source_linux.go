package gamepad

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/trogonengine/trogon/core"
)

const (
	// maxNodes bounds the event nodes one scan looks at.
	maxNodes = 1024
	// settle is how long a scan waits after a hot-plug notification: a pad
	// brings several nodes, and udev changes their permissions next.
	settle = 20 * time.Millisecond
	// retry is when a pad that could not be opened is tried again, and how
	// often devices are looked for when the kernel cannot notify.
	retry = 2 * time.Second
)

// node is an open event node.
type node interface {
	io.ReadCloser
	axis(code int) (AxisRange, error)
}

// evdevSource reads pads from evdev. It decides what each device is from
// sysfs, which needs no permission, and opens only pads.
type evdevSource struct {
	log   *slog.Logger
	known func(*Device) bool
	dev   string // /dev/input
	sys   string // /sys/class/input
	open  func(path string) (node, error)
}

func newSystemSource(log *slog.Logger, known func(*Device) bool) Source {
	return &evdevSource{log: log, known: known, dev: "/dev/input", sys: "/sys/class/input", open: openNode}
}

// openPad is a pad being read.
type openPad struct {
	node node
	dead bool // reading failed; wait for the node to go away
}

// Run implements [Source].
func (s *evdevSource) Run(ctx context.Context, emit func(Event)) error {
	if _, err := os.Stat(s.dev); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	g := core.NewTaskGroup(ctx, "gamepad.evdev", func(e *core.TaskError) { s.log.Error("gamepad: reader failed", "err", e) })
	ctx = g.Context()
	pads := map[string]*openPad{}
	defer func() {
		for _, p := range pads {
			p.node.Close()
		}
		_ = g.Shutdown(time.Second)
	}()

	// Watch before the first scan, so that no device falls between them.
	notify := make(chan struct{}, 1)
	watching := true
	if err := s.watch(g, notify); err != nil {
		s.log.Info("gamepad: no hot-plug notification; looking for pads every 2 s", "err", err)
		watching = false
	}
	// The readers hand their events to this goroutine, the only one that
	// calls emit.
	type report struct {
		events []Event
		pad    *openPad
		err    error
	}
	reports := make(chan report)
	read := func(id string, p *openPad, axes []uint16) error {
		return g.Go("read "+id, func(ctx context.Context) error {
			r := reader{pad: id, node: p.node, axes: axes}
			for {
				ev, err := r.next()
				select {
				case reports <- report{ev, p, err}:
				case <-ctx.Done():
					return nil
				}
				if err != nil {
					return nil
				}
			}
		})
	}

	// Pads that could not be opened. udev gives the user access a moment
	// after the node appears, so only a refusal that lasts is reported.
	type refusal struct {
		since    time.Time
		reported bool
	}
	denied := map[string]refusal{}
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-notify:
			timer.Reset(settle)
		case r := <-reports:
			for _, e := range r.events {
				emit(e)
			}
			if r.err != nil && !r.pad.dead {
				r.pad.dead = true
				for id, p := range pads {
					if p == r.pad {
						emit(Event{Kind: Disconnected, Pad: id, At: time.Now()})
					}
				}
				timer.Reset(settle)
			}
		case <-timer.C:
			devs := s.scan()
			want := map[string]*Device{}
			selected := Select(devs, s.known)
			for i := range selected {
				want[selected[i].ID] = &selected[i]
			}
			for _, id := range slices.Sorted(maps.Keys(pads)) {
				p := pads[id]
				present := slices.ContainsFunc(devs, func(d Device) bool { return d.ID == id })
				if present && (want[id] != nil || p.dead) {
					continue
				}
				if !p.dead {
					kind := Disconnected
					if present {
						kind = Hidden
					}
					emit(Event{Kind: kind, Pad: id, At: time.Now()})
				}
				p.dead = true
				p.node.Close()
				delete(pads, id)
			}
			maps.DeleteFunc(denied, func(id string, _ refusal) bool { return want[id] == nil })
			for i := range selected {
				d := &selected[i]
				if pads[d.ID] != nil {
					continue
				}
				n, err := s.open(filepath.Join(s.dev, d.Node))
				if err != nil {
					r, again := denied[d.ID]
					if !again {
						r.since = time.Now()
					} else if !r.reported && time.Since(r.since) >= retry {
						r.reported = true
						s.log.Warn("gamepad: a pad is connected but cannot be read; it needs the udev uaccess rule or the input group", "name", d.Name, "node", d.Node, "err", err)
					}
					denied[d.ID] = r
					continue
				}
				delete(denied, d.ID)
				p := &openPad{node: n}
				pads[d.ID] = p
				axes := make(map[uint16]AxisRange)
				var codes []uint16
				for c := range absCount {
					if !d.hasAbs(c) {
						continue
					}
					if r, err := n.axis(c); err == nil {
						axes[uint16(c)] = r
						codes = append(codes, uint16(c))
					}
				}
				emit(Event{Kind: Connected, Pad: d.ID, Device: d, Axes: axes, At: time.Now()})
				if err := read(d.ID, p, codes); err != nil {
					return err
				}
			}
			again := !watching
			for _, r := range denied {
				again = again || !r.reported
			}
			if again {
				timer.Reset(retry)
			}
		}
	}
}

// watch sends to notify whenever an event node appears, goes away or
// changes its permissions.
func (s *evdevSource) watch(g *core.TaskGroup, notify chan<- struct{}) error {
	fd, err := unix.InotifyInit1(unix.IN_CLOEXEC | unix.IN_NONBLOCK)
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(fd), "inotify")
	if _, err := unix.InotifyAddWatch(fd, s.dev, unix.IN_CREATE|unix.IN_MOVED_TO|unix.IN_ATTRIB|unix.IN_DELETE|unix.IN_ONLYDIR); err != nil {
		f.Close()
		return err
	}
	return g.Go("hotplug", func(ctx context.Context) error {
		defer f.Close()
		defer context.AfterFunc(ctx, func() { f.Close() })()
		buf := make([]byte, 64*(unix.SizeofInotifyEvent+unix.NAME_MAX+1))
		for {
			n, err := f.Read(buf)
			if err != nil {
				if ctx.Err() != nil {
					return nil
				}
				return err
			}
			if !eventNodeChanged(buf[:n]) {
				continue
			}
			select {
			case notify <- struct{}{}:
			default:
			}
		}
	})
}

// eventNodeChanged reports whether inotify records in b name an event node,
// or say that records were lost.
func eventNodeChanged(b []byte) bool {
	for len(b) >= unix.SizeofInotifyEvent {
		mask := binary.NativeEndian.Uint32(b[4:])
		size := int(binary.NativeEndian.Uint32(b[12:]))
		b = b[unix.SizeofInotifyEvent:]
		if mask&unix.IN_Q_OVERFLOW != 0 {
			return true
		}
		if size < 0 || size > len(b) {
			return true
		}
		if _, ok := nodeNumber(strings.TrimRight(string(b[:size]), "\x00")); ok {
			return true
		}
		b = b[size:]
	}
	return false
}

func nodeNumber(name string) (int, bool) {
	s, ok := strings.CutPrefix(name, "event")
	n, err := strconv.ParseUint(s, 10, 31)
	return int(n), ok && err == nil
}

// scan describes every event node, in node order.
func (s *evdevSource) scan() []Device {
	d, err := os.Open(s.dev)
	if err != nil {
		return nil
	}
	defer d.Close()
	names, _ := d.Readdirnames(maxNodes)
	names = slices.DeleteFunc(names, func(n string) bool { _, ok := nodeNumber(n); return !ok })
	slices.SortFunc(names, func(a, b string) int {
		x, _ := nodeNumber(a)
		y, _ := nodeNumber(b)
		return x - y
	})
	var out []Device
	for _, n := range names {
		dev, err := describe(filepath.Join(s.sys, n, "device"))
		if err != nil {
			// Normal for a device that goes away during the scan.
			s.log.Debug("gamepad: skipped a device", "node", n, "err", err)
			continue
		}
		dev.Node = n
		out = append(out, dev)
	}
	return out
}

// describe reads an input device's directory in sysfs.
func describe(dir string) (Device, error) {
	id, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return Device{}, err
	}
	d := Device{ID: id}
	attr := func(name string) string {
		f, err := os.Open(filepath.Join(id, name))
		if err != nil {
			return ""
		}
		defer f.Close()
		b, _ := io.ReadAll(io.LimitReader(f, 1024))
		return strings.TrimSpace(string(b))
	}
	d.Name, d.Phys = attr("name"), attr("phys")
	for name, v := range map[string]*uint16{"bustype": &d.Bus, "vendor": &d.Vendor, "product": &d.Product, "version": &d.Version} {
		n, err := strconv.ParseUint(attr("id/"+name), 16, 16)
		if err != nil {
			return Device{}, fmt.Errorf("gamepad: %s/id/%s: %w", id, name, err)
		}
		*v = uint16(n)
	}
	var abs, rel, props [1]uint64
	for name, out := range map[string][]uint64{"capabilities/key": d.Keys[:], "capabilities/abs": abs[:], "capabilities/rel": rel[:], "properties": props[:]} {
		if err := parseBits(attr(name), strconv.IntSize, out); err != nil {
			return Device{}, err
		}
	}
	d.Abs, d.Rel, d.Props = abs[0], rel[0], props[0]
	return d, nil
}

// evdevNode is a device file.
type evdevNode struct{ *os.File }

func openNode(path string) (node, error) {
	// Non-blocking, so that Close ends a pending read.
	f, err := os.OpenFile(path, os.O_RDONLY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	return evdevNode{f}, nil
}

// axis asks the kernel for an axis's value and range: EVIOCGABS, which
// fills a struct input_absinfo of six 32-bit integers (value, minimum,
// maximum, fuzz, flat, resolution).
//
// x/sys/unix has no call for it, and its only getter that takes any request
// and a large enough struct is the one for terminals: the 24 bytes land in
// the first fields of a 44-byte Termios. The request itself carries the
// size the kernel writes, so it cannot write past it.
func (n evdevNode) axis(code int) (AxisRange, error) {
	raw, err := n.SyscallConn()
	if err != nil {
		return AxisRange{}, err
	}
	const evIOCGABS = 2<<30 | 24<<16 | 'E'<<8 | 0x40
	var t *unix.Termios
	var ioErr error
	if err := raw.Control(func(fd uintptr) { t, ioErr = unix.IoctlGetTermios(int(fd), evIOCGABS+uint(code)) }); err != nil {
		return AxisRange{}, err
	}
	if ioErr != nil {
		return AxisRange{}, ioErr
	}
	return AxisRange{Value: int32(t.Iflag), Min: int32(t.Oflag), Max: int32(t.Cflag)}, nil
}

// reader decodes a pad's struct input_event records: a timeval of two
// longs, then the type and code (16 bits each) and the value (32).
type reader struct {
	pad  string
	node node
	axes []uint16
	buf  [64 * 24]byte
	have int
	lost bool // the kernel's buffer overflowed; skip to the next report
}

const (
	timevalSize = strconv.IntSize / 8 * 2
	recordSize  = timevalSize + 8
)

// next waits for events and returns them.
func (r *reader) next() ([]Event, error) {
	n, err := r.node.Read(r.buf[r.have:])
	if err != nil {
		return nil, err
	}
	now := time.Now()
	b := r.buf[:r.have+n]
	var out []Event
	for ; len(b) >= recordSize; b = b[recordSize:] {
		typ := binary.NativeEndian.Uint16(b[timevalSize:])
		code := binary.NativeEndian.Uint16(b[timevalSize+2:])
		value := int32(binary.NativeEndian.Uint32(b[timevalSize+4:]))
		switch {
		case typ == evSyn && code == synDropped:
			r.lost = true
		case typ == evSyn && code == synReport && r.lost:
			r.lost = false
			axes := map[uint16]AxisRange{}
			for _, c := range r.axes {
				if a, err := r.node.axis(int(c)); err == nil {
					axes[c] = a
				}
			}
			out = append(out, Event{Kind: Resynced, Pad: r.pad, Axes: axes, At: now})
		case r.lost:
		case typ == evKey || typ == evAbs:
			out = append(out, Event{Kind: Changed, Pad: r.pad, Type: typ, Code: code, Value: value, At: now})
		}
	}
	r.have = copy(r.buf[:], b)
	return out, nil
}
