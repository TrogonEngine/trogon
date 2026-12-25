package gamepad

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// tree is a /dev/input and a /sys/class/input in a temporary directory. An
// event node is a pipe the test writes kernel records to.
type tree struct {
	t        *testing.T
	src      *evdevSource
	log      bytes.Buffer
	events   chan Event
	mu       sync.Mutex
	opened   []string
	writers  map[string]*os.File
	nextID   int
	resynced AxisRange // what axis returns after the first reading
}

// pipeNode answers axis queries a pipe cannot.
type pipeNode struct {
	*os.File
	t    *tree
	seen map[int]bool
}

func (n *pipeNode) axis(code int) (AxisRange, error) {
	n.t.mu.Lock()
	defer n.t.mu.Unlock()
	if n.seen[code] {
		return n.t.resynced, nil
	}
	n.seen[code] = true
	return AxisRange{0, -100, 100}, nil
}

func newTree(t *testing.T) *tree {
	t.Helper()
	dir := t.TempDir()
	tr := &tree{t: t, events: make(chan Event, 1024), writers: map[string]*os.File{}}
	tr.src = &evdevSource{
		log:   slog.New(slog.NewTextHandler(&tr.log, &slog.HandlerOptions{Level: slog.LevelWarn})),
		known: func(*Device) bool { return false },
		dev:   filepath.Join(dir, "dev"), sys: filepath.Join(dir, "sys"),
		open: func(path string) (node, error) {
			tr.mu.Lock()
			tr.opened = append(tr.opened, filepath.Base(path))
			tr.mu.Unlock()
			n, err := openNode(path)
			if err != nil {
				return nil, err
			}
			return &pipeNode{n.(evdevNode).File, tr, map[int]bool{}}, nil
		},
	}
	for _, d := range []string{tr.src.dev, tr.src.sys} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return tr
}

// run starts the source; stop ends it and waits, and is also called at the
// end of the test.
func (tr *tree) run() (stop func()) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- tr.src.Run(ctx, func(e Event) { tr.events <- e }) }()
	stop = sync.OnceFunc(func() {
		cancel()
		if err := <-done; err != nil {
			tr.t.Error(err)
		}
	})
	tr.t.Cleanup(stop)
	return stop
}

// plug adds a fixture's device the way the kernel does: sysfs first, then
// the node, with the permissions mode.
func (tr *tree) plug(d Device, mode os.FileMode) {
	tr.t.Helper()
	must := func(err error) {
		tr.t.Helper()
		if err != nil {
			tr.t.Fatal(err)
		}
	}
	tr.nextID++
	dir := filepath.Join(filepath.Dir(tr.src.sys), "devices", fmt.Sprintf("input%d", tr.nextID))
	var key []string
	for i := len(d.Keys) - 1; i >= 0; i-- {
		key = append(key, fmt.Sprintf("%x", d.Keys[i]))
	}
	for name, v := range map[string]string{
		"name": d.Name, "phys": d.Phys,
		"id/bustype": fmt.Sprintf("%04x", d.Bus), "id/vendor": fmt.Sprintf("%04x", d.Vendor),
		"id/product": fmt.Sprintf("%04x", d.Product), "id/version": fmt.Sprintf("%04x", d.Version),
		"capabilities/key": strings.Join(key, " "), "capabilities/abs": fmt.Sprintf("%x", d.Abs),
		"capabilities/rel": fmt.Sprintf("%x", d.Rel), "properties": fmt.Sprintf("%x", d.Props),
	} {
		must(os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755))
		must(os.WriteFile(filepath.Join(dir, name), []byte(v+"\n"), 0o644))
	}
	must(os.MkdirAll(filepath.Join(tr.src.sys, d.Node), 0o755))
	must(os.Symlink(dir, filepath.Join(tr.src.sys, d.Node, "device")))
	node := filepath.Join(tr.src.dev, d.Node)
	// The writer opens first, so that a reader never sees the pipe without
	// one, and the node then appears complete.
	tmp := filepath.Join(filepath.Dir(tr.src.dev), d.Node)
	must(unix.Mkfifo(tmp, 0o600))
	w, err := os.OpenFile(tmp, os.O_RDWR, 0)
	must(err)
	tr.writers[d.Node] = w
	tr.t.Cleanup(func() { w.Close() })
	must(os.Chmod(tmp, mode))
	must(os.Rename(tmp, node))
}

// unplug removes a device: reads fail first, then the node goes.
func (tr *tree) unplug(node string) {
	tr.t.Helper()
	tr.writers[node].Close()
	if err := errors.Join(os.RemoveAll(filepath.Join(tr.src.sys, node)), os.Remove(filepath.Join(tr.src.dev, node))); err != nil {
		tr.t.Fatal(err)
	}
}

func record(typ, code uint16, value int32) []byte {
	b := make([]byte, timevalSize, recordSize)
	b = binary.NativeEndian.AppendUint16(b, typ)
	b = binary.NativeEndian.AppendUint16(b, code)
	return binary.NativeEndian.AppendUint32(b, uint32(value))
}

func (tr *tree) write(node string, b ...[]byte) {
	tr.t.Helper()
	if _, err := tr.writers[node].Write(bytes.Join(b, nil)); err != nil {
		tr.t.Fatal(err)
	}
}

func (tr *tree) next() Event {
	tr.t.Helper()
	select {
	case e := <-tr.events:
		return e
	case <-time.After(5 * time.Second):
		tr.t.Fatal("no event")
		return Event{}
	}
}

func (tr *tree) expect(kind EventKind, node string, ids map[string]string) {
	tr.t.Helper()
	e := tr.next()
	if e.Kind == Connected {
		ids[e.Device.Node] = e.Pad
	}
	if e.Kind != kind || e.Pad != ids[node] || ids[node] == "" {
		tr.t.Fatalf("got %+v, want kind %d of %s", e, kind, node)
	}
}

// TestHotPlug: pads that come and go are noticed, and no other device is
// ever opened.
func TestHotPlug(t *testing.T) {
	tr := newTree(t)
	ids := map[string]string{}
	xbox, dualsense := fixture(t, "xbox")[0], fixture(t, "dualsense")
	keyboards, mouse := fixture(t, "keyboard-with-axes"), fixture(t, "mouse")[0]
	for _, d := range append(keyboards, mouse) {
		tr.plug(d, 0o600)
	}
	tr.plug(xbox, 0o600)
	stop := tr.run()
	tr.expect(Connected, "event5", ids)
	tr.write("event5", record(evKey, btnSouth, 1), record(evSyn, synReport, 0))
	if e := tr.next(); e.Kind != Changed || e.Pad != ids["event5"] || e.Type != evKey || e.Code != btnSouth || e.Value != 1 || e.At.IsZero() {
		t.Fatalf("%+v", e)
	}

	// udev opens the node to the user a moment after it appears.
	dualsense[0].Phys, dualsense[1].Phys, dualsense[2].Phys = "x", "x", "x"
	for _, d := range dualsense {
		tr.plug(d, 0)
	}
	time.Sleep(3 * settle)
	if err := os.Chmod(filepath.Join(tr.src.dev, "event6"), 0o600); err != nil {
		t.Fatal(err)
	}
	if os.Getuid() != 0 {
		tr.mu.Lock()
		if len(tr.opened) < 2 || tr.opened[len(tr.opened)-1] != "event6" {
			t.Errorf("opened %v before the permission came", tr.opened)
		}
		tr.mu.Unlock()
	}
	tr.expect(Connected, "event6", ids)

	tr.unplug("event5")
	tr.expect(Disconnected, "event5", ids)
	tr.plug(xbox, 0o600) // the same pad again, under the same name
	old := ids["event5"]
	tr.expect(Connected, "event5", ids)
	if ids["event5"] == old {
		t.Error("a replugged pad has the old identity")
	}
	stop()
	for _, n := range tr.opened {
		if n != "event5" && n != "event6" {
			t.Errorf("opened %s, which is no pad", n)
		}
	}
	if tr.log.Len() != 0 {
		t.Errorf("warned about a normal hot-plug: %s", &tr.log)
	}
}

// TestSteamTakesOver: when Steam's virtual pad appears, the physical one is
// closed and reported hidden, and it is read again when Steam quits.
func TestSteamTakesOver(t *testing.T) {
	tr := newTree(t)
	ids := map[string]string{}
	devs := fixture(t, "steam-virtual")
	physical, virtual := devs[0], devs[3]
	tr.plug(physical, 0o600)
	tr.run()
	tr.expect(Connected, "event5", ids)
	tr.plug(virtual, 0o600)
	tr.expect(Hidden, "event5", ids)
	tr.expect(Connected, "event20", ids)
	tr.write("event5", record(evKey, btnSouth, 1))
	tr.write("event20", record(evKey, btnEast, 1))
	if e := tr.next(); e.Pad != ids["event20"] || e.Code != btnEast {
		t.Fatalf("%+v", e)
	}
	tr.unplug("event20")
	tr.expect(Disconnected, "event20", ids)
	// The pipe still holds the press nobody read.
	tr.expect(Connected, "event5", ids)
}

// TestKernelDroppedEvents: after SYN_DROPPED, events up to the next report
// are not trusted and the axes are read again.
func TestKernelDroppedEvents(t *testing.T) {
	tr := newTree(t)
	ids := map[string]string{}
	tr.plug(fixture(t, "xbox")[0], 0o600)
	tr.run()
	tr.expect(Connected, "event5", ids)
	tr.mu.Lock()
	tr.resynced = AxisRange{70, -100, 100}
	tr.mu.Unlock()
	split := record(evKey, btnEast, 1)
	tr.write("event5", record(evKey, btnSouth, 1), record(evSyn, synReport, 0),
		record(evSyn, synDropped, 0), record(evKey, btnSouth, 0), record(evSyn, synReport, 0), split[:5])
	tr.write("event5", split[5:]) // a record in two reads
	if e := tr.next(); e.Kind != Changed || e.Code != btnSouth || e.Value != 1 {
		t.Fatalf("%+v", e)
	}
	if e := tr.next(); e.Kind != Resynced || e.Axes[absX].Value != 70 || len(e.Axes) != 8 {
		t.Fatalf("%+v", e)
	}
	if e := tr.next(); e.Kind != Changed || e.Code != btnEast {
		t.Fatalf("%+v", e)
	}
}

// TestUnreadablePad: a pad whose node stays closed to the user is reported
// once in the log.
func TestUnreadablePad(t *testing.T) {
	if testing.Short() || os.Getuid() == 0 {
		t.Skip("takes 4 s, and root can read every node")
	}
	tr := newTree(t)
	tr.plug(fixture(t, "xbox")[0], 0)
	stop := tr.run()
	time.Sleep(2*retry + 10*settle)
	stop()
	if n := strings.Count(tr.log.String(), "cannot be read"); n != 1 {
		t.Errorf("%d warnings: %s", n, &tr.log)
	}
}

func TestNoInputDirectory(t *testing.T) {
	src := &evdevSource{log: slog.New(slog.DiscardHandler), dev: filepath.Join(t.TempDir(), "none")}
	if err := src.Run(t.Context(), func(Event) {}); err != nil {
		t.Fatal(err)
	}
}

// TestUinput drives the real kernel path with a virtual pad made through
// /dev/uinput. It is opt-in, and it grabs the pad before sending anything,
// so the kernel delivers its events to this test alone and never to the
// desktop.
func TestUinput(t *testing.T) {
	if os.Getenv("GAMEPAD_UINPUT") == "" {
		t.Skip("set GAMEPAD_UINPUT=1 to create a virtual pad on this machine")
	}
	u, err := os.OpenFile("/dev/uinput", os.O_WRONLY|unix.O_NONBLOCK, 0)
	if err != nil {
		t.Skipf("this user cannot write /dev/uinput: %v", err)
	}
	defer u.Close()
	const (
		uiSetEvBit  = 0x40045564
		uiSetKeyBit = 0x40045565
		uiSetAbsBit = 0x40045567
		uiDevCreate = 0x5501
		eviocGrab   = 0x40044590
	)
	ioctl := func(f *os.File, req uint, v int) {
		t.Helper()
		c, err := f.SyscallConn()
		if err != nil {
			t.Fatal(err)
		}
		var ioErr error
		if err := c.Control(func(fd uintptr) { ioErr = unix.IoctlSetInt(int(fd), req, v) }); err != nil || ioErr != nil {
			t.Fatalf("ioctl %#x: %v %v", req, err, ioErr)
		}
	}
	name := fmt.Sprintf("gamepad test %d", os.Getpid())
	var dev struct { // struct uinput_user_dev
		Name                          [80]byte
		Bus, Vendor, Product, Version uint16
		Effects                       uint32
		Max, Min, Fuzz, Flat          [absCount]int32
	}
	copy(dev.Name[:], name)
	dev.Bus, dev.Vendor, dev.Product, dev.Version = 6, 0x1234, 0x0099, 1
	ioctl(u, uiSetEvBit, evKey)
	ioctl(u, uiSetEvBit, evAbs)
	ioctl(u, uiSetKeyBit, btnSouth)
	ioctl(u, uiSetKeyBit, btnEast)
	for _, a := range []int{absX, absY} {
		ioctl(u, uiSetAbsBit, a)
		dev.Min[a], dev.Max[a] = -500, 1500
	}
	if err := binary.Write(u, binary.NativeEndian, dev); err != nil {
		t.Fatal(err)
	}

	src := newSystemSource(slog.New(slog.DiscardHandler), func(*Device) bool { return false }).(*evdevSource)
	open := src.open
	src.open = func(path string) (node, error) {
		// Only the pad this test made: a real one is left alone.
		d, err := describe(filepath.Join(src.sys, filepath.Base(path), "device"))
		if err != nil || d.Name != name {
			return nil, errors.New("not the test's pad")
		}
		n, err := open(path)
		if err == nil {
			ioctl(n.(evdevNode).File, eviocGrab, 1)
		}
		return n, err
	}
	tr := &tree{t: t, src: src, events: make(chan Event, 1024)}
	tr.run()
	ioctl(u, uiDevCreate, 0)
	e := tr.next()
	if e.Kind != Connected || e.Device.Name != name {
		t.Fatalf("%+v", e)
	}
	if a := e.Axes[absX]; a.Min != -500 || a.Max != 1500 {
		t.Errorf("axis range %+v", a)
	}
	if _, err := u.Write(bytes.Join([][]byte{record(evKey, btnSouth, 1), record(evAbs, absX, 1500), record(evSyn, synReport, 0)}, nil)); err != nil {
		t.Fatal(err)
	}
	if e := tr.next(); e.Type != evKey || e.Code != btnSouth || e.Value != 1 {
		t.Errorf("%+v", e)
	}
	if e := tr.next(); e.Type != evAbs || e.Code != absX || e.Value != 1500 {
		t.Errorf("%+v", e)
	}
	u.Close() // destroys the pad
	if e := tr.next(); e.Kind != Disconnected {
		t.Errorf("%+v", e)
	}
}

// TestAxisStructFits: the struct the axis query borrows can hold what the
// kernel writes, with its first three fields where value, minimum and
// maximum land.
func TestAxisStructFits(t *testing.T) {
	var b bytes.Buffer
	if err := binary.Write(&b, binary.NativeEndian, unix.Termios{Iflag: 1, Oflag: 2, Cflag: 3}); err != nil {
		t.Fatal(err)
	}
	if b.Len() < 24 {
		t.Fatalf("Termios is %d bytes; struct input_absinfo is 24", b.Len())
	}
	for i := range 3 {
		if v := binary.NativeEndian.Uint32(b.Bytes()[4*i:]); v != uint32(i+1) {
			t.Errorf("word %d is %d", i, v)
		}
	}
}
