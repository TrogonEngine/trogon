package together_test

import (
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/cmd/internal/together"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/network/netcode"
)

var update = flag.Bool("update", false, "record testdata/session.bin again, after a change that is meant to change the simulation")

const (
	recordedSeed  = 42
	recordedTicks = 1200
)

// tick is what a recording holds of one: the commands of the two players, the
// state hash, and a short hash of all components of each type.
type tick struct {
	commands [2][4]byte
	hash     uint64
	parts    []uint16
}

// hashable is a component as the generator makes them.
type hashable interface{ HashState(*core.StateHasher) }

// parts hashes the components of each type, in ID order.
func parts(s world.Store) (names []string, hashes []uint16) {
	for i := range s.Types().Len() {
		c := s.Types().At(i).Schema()
		h, any := core.NewStateHasher(0), false
		for j := range s.Len() {
			if v, ok := s.Get(s.At(j), c.ID).(hashable); ok {
				any = true
				v.HashState(&h)
			}
		}
		if any {
			names, hashes = append(names, c.Name), append(hashes, uint16(h.Sum64()))
		}
	}
	return names, hashes
}

// replay simulates both players on one machine, with the commands that command
// returns, and gives each tick to see.
func replay(t *testing.T, command func(tick uint64, player int) [4]byte, see func(tick uint64, names []string, now tick)) {
	t.Helper()
	p := newParty(t, recordedSeed, 2, netcode.Link{})
	m := p.turnOn(0)
	w, _ := m.app.World(together.WorldName)
	s, _ := world.StoreOf(w)
	first := m.s.Known() + 1 // nobody has a command before it
	if err := m.s.Receive(1, first, slice(command(first, 1))); err != nil {
		t.Fatal(err)
	}
	if err := m.app.SetTickDriver(func(_ int, ticks core.Ticks) error {
		now := m.s.Tick() + 1
		// The command of the tick that Step asks for, and the other's.
		next := now + first - 1
		if next > first {
			if err := m.s.Receive(1, next, slice(command(next, 1))); err != nil {
				return err
			}
		}
		if at, ok, err := m.s.Step(ticks, slice(command(next, 0))); err != nil || !ok || at != next {
			return fmt.Errorf("tick %d: %d, %t, %w", next, at, ok, err)
		}
		names, hashes := parts(s)
		r := tick{hash: w.StateHash(), parts: hashes}
		for i := range r.commands {
			copy(r.commands[i][:], m.s.Command(i))
		}
		see(now, names, r)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for range recordedTicks {
		if err := m.app.FrameUpdate(time.Second / 60); err != nil {
			t.Fatal(err)
		}
	}
	if st := m.s.Stats(); st.Rollbacks != 0 || m.s.Tick() != recordedTicks {
		t.Fatalf("at tick %d after %+v", m.s.Tick(), st)
	}
}

func slice(b [4]byte) []byte {
	if b == [4]byte{} {
		return nil // as in the ticks before the first command
	}
	return b[:]
}

// A recorded session has the same state after every tick on every processor.
// Where it differs, the test names the first tick and component. The recording
// was made on amd64, so a run on arm64 compares the two.
func TestRecorded(t *testing.T) {
	file := filepath.Join("testdata", "session.bin")
	if *update {
		record(t, file)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	head, body, _ := bytes.Cut(data, []byte("\n"))
	want := strings.Fields(string(head))
	size := 8 + 8 + 2*len(want)
	if len(body) != recordedTicks*size {
		t.Fatalf("%s has %d bytes for %d ticks of %d components", file, len(body), recordedTicks, len(want))
	}
	at := func(n uint64) []byte { return body[(n-1)*uint64(size):][:size] }
	replay(t, func(tick uint64, player int) (c [4]byte) {
		if tick <= recordedTicks {
			copy(c[:], at(tick)[player*4:])
		}
		return c
	}, func(n uint64, names []string, now tick) {
		if strings.Join(names, " ") != string(head) {
			t.Fatalf("the world has components %v, the recording %v", names, want)
		}
		b := at(n)
		for i, h := range now.parts {
			if r := binary.LittleEndian.Uint16(b[16+2*i:]); r != h {
				t.Errorf("tick %d: %s differs on %s: %04x, recorded %04x", n, names[i], runtime.GOARCH, h, r)
			}
		}
		if r := binary.LittleEndian.Uint64(b[8:]); r != now.hash {
			t.Errorf("tick %d: state hash %016x on %s, recorded %016x", n, now.hash, runtime.GOARCH, r)
		}
		if t.Failed() {
			t.Fatal("run the test with -update if the simulation was meant to change")
		}
	})
}

// record makes the recording with two guides at the controls.
func record(t *testing.T, file string) {
	t.Helper()
	var out []byte
	p := newParty(t, recordedSeed, 2, netcode.Link{Delay: 30 * time.Millisecond})
	p.turnOn(0)
	p.turnOn(1)
	// What the players do comes from a game over the network.
	given := map[uint64][2][4]byte{}
	for m := p.all[0]; m.s.Tick() < recordedTicks+10; {
		p.play(frame)
		var c [2][4]byte
		for i := range c {
			copy(c[i][:], m.s.Command(i))
		}
		given[m.s.Tick()] = c
	}
	replay(t, func(tick uint64, player int) [4]byte { return given[tick][player] }, func(n uint64, names []string, now tick) {
		if n == 1 {
			out = append([]byte(strings.Join(names, " ")), '\n')
		}
		out = append(append(out, now.commands[0][:]...), now.commands[1][:]...)
		out = binary.LittleEndian.AppendUint64(out, now.hash)
		for _, h := range now.parts {
			out = binary.LittleEndian.AppendUint16(out, h)
		}
	})
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, out, 0o644); err != nil {
		t.Fatal(err)
	}
}
