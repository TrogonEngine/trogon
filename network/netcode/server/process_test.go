package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/netip"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/network/netcode"
	"github.com/trogonengine/trogon/network/netcode/online"
	"github.com/trogonengine/trogon/network/netcode/rollback"
	"github.com/trogonengine/trogon/network/netcode/server"
)

// The parent runs the dedicated server. Each client has a separate clock,
// process, fresh identity, ephemeral UDP port and simulation. Pipes carry
// public setup data and a final summary only. Gameplay uses real sockets.
type seat struct {
	Host   netip.AddrPort
	Keys   []netcode.PublicKey
	Slot   int
	Target uint64
}

type soakReport struct {
	Through, Digest, Lost uint64
	HeapPeak, HeapLast    uint64
	Stats                 rollback.Stats
}

type sample struct {
	soakReport
	target uint64
	sum    core.StateHasher
	gap    bool
}

func newSample(target uint64) *sample { return &sample{target: target, sum: core.NewStateHasher(0)} }

// Accumulate in constant space even for day-long tests. Every confirmed
// state hash at the toy session's eight-tick interval must be present.
func (r *sample) record(h rollback.Hash) {
	if h.Tick > r.target {
		return
	}
	if h.Tick != r.Through+8 {
		r.gap = true
	}
	r.sum.Uint64(h.Tick)
	r.sum.Uint64(h.Hash)
	r.Digest = r.sum.Sum64()
	r.Through = h.Tick
	if h.Tick%120 == 0 || h.Tick == r.target {
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		r.HeapLast = m.HeapAlloc
		r.HeapPeak = max(r.HeapPeak, m.HeapAlloc)
	}
}

const childMode = "TROGON_TEST_UDP_PLAYER"

type playerProcess struct {
	cmd    *exec.Cmd
	in     io.WriteCloser
	out    *json.Decoder
	stderr bytes.Buffer
}

func startPlayer(t *testing.T, ctx context.Context) (*playerProcess, netcode.PublicKey) {
	t.Helper()
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	p := new(playerProcess)
	run, cancel := context.WithCancel(ctx)
	p.cmd = exec.CommandContext(run, bin, "-test.run=^TestDedicatedUDPProcesses$")
	p.cmd.Env = append(os.Environ(), childMode+"=1")
	p.cmd.Stderr = &p.stderr
	p.in, err = p.cmd.StdinPipe()
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	output, err := p.cmd.StdoutPipe()
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	p.out = json.NewDecoder(output)
	if err := p.cmd.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cancel()
		if p.cmd.ProcessState == nil {
			_ = p.cmd.Wait()
		}
		if t.Failed() && p.stderr.Len() > 0 {
			t.Log(p.stderr.String())
		}
	})
	var pub netcode.PublicKey
	if err := p.out.Decode(&pub); err != nil {
		t.Fatalf("client startup: %v", err)
	}
	return p, pub
}

func TestDedicatedUDPProcesses(t *testing.T) {
	if os.Getenv(childMode) == "1" {
		if err := playClient(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			t.Fatal(err)
		}
		return
	}
	if testing.Short() {
		t.Skip("real-time dedicated UDP session")
	}
	players, duration := 3, 4*time.Second
	if s := os.Getenv("TROGON_SOAK_PLAYERS"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 2 || n > 8 {
			t.Fatal("TROGON_SOAK_PLAYERS expects 2–8")
		}
		players = n
	}
	if s := os.Getenv("TROGON_SOAK_DURATION"); s != "" {
		d, err := time.ParseDuration(s)
		if err != nil || d < 4*time.Second || d > 24*time.Hour {
			t.Fatal("TROGON_SOAK_DURATION expects 4s–24h")
		}
		duration = d
	}
	// Check availability before launching any processes. The existing
	// loopback test's helper skips restricted CI runners.
	_ = listen(t)
	target := (uint64(duration)*server.DefaultTickRate/uint64(time.Second) + 7) / 8 * 8
	ctx, stop := context.WithTimeout(t.Context(), duration+25*time.Second)
	defer stop()
	identity := netcode.GenerateKey()
	keys := make([]netcode.PublicKey, players+1)
	keys[0] = identity.Public()
	clients := make([]*playerProcess, players)
	for i := range clients {
		clients[i], keys[i+1] = startPlayer(t, ctx)
	}
	host := newSample(target)
	last := make([]uint64, players+1)
	counts := make([]uint64, players+1)
	ready := make(chan netip.AddrPort, 1)
	done := make(chan struct{})
	var serverErr error
	go func() {
		defer close(done)
		defer stop()
		serverErr = server.Run(ctx, server.Config{
			Listen: "127.0.0.1:0", Key: identity, Players: keys[1:], Protocol: "soak", Timeout: 3 * time.Second,
			Game: func(slots int) (*core.App, *rollback.Session, error) {
				a, s, p, err := newGame(slots, 0)
				if err == nil {
					p.confirmed = func(slot int, tick uint64) {
						if tick <= target {
							last[slot] = tick
							counts[slot]++
						}
					}
				}
				return a, s, err
			},
			Ready:  func(addr netip.AddrPort) { ready <- addr },
			Online: func(c *online.Config) { c.OnHash = host.record; c.Match = online.Match{Build: 1} },
		})
	}()
	select {
	case addr := <-ready:
		defer func() {
			stop()
			<-done
			if serverErr != nil {
				t.Errorf("host: %v", serverErr)
			}
		}()
		for i, p := range clients {
			if err := json.NewEncoder(p.in).Encode(seat{Host: addr, Keys: keys, Slot: i + 1, Target: target}); err != nil {
				t.Fatal(err)
			}
			_ = p.in.Close()
		}
	case <-done:
		t.Fatalf("server exited before ready: %v", serverErr)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	reports := make([]soakReport, players)
	for i, p := range clients {
		if err := p.out.Decode(&reports[i]); err != nil {
			t.Fatalf("player %d: %v", i+1, err)
		}
		if err := p.cmd.Wait(); err != nil {
			t.Fatalf("player %d: %v", i+1, err)
		}
	}
	stop()
	<-done // join before reading host diagnostics
	if host.Through != target || host.gap {
		t.Fatalf("host coverage %d/%d, gap %t", host.Through, target, host.gap)
	}
	t.Logf("host through tick %d, %d confirmed checks, sampled heap peak %d B and last %d B", host.Through, target/8, host.HeapPeak, host.HeapLast)
	for i, r := range reports {
		slot := i + 1
		if r.Through != target || r.Digest != host.Digest {
			t.Errorf("player %d disagrees through tick %d", slot, r.Through)
		}
		if last[slot]+60 < target || counts[slot] < target/2 {
			t.Errorf("player %d only %d confirmed inputs, last tick %d", slot, counts[slot], last[slot])
		}
		t.Logf("player %d: %d inputs, %d rollbacks, %d replayed ticks, %d UDP queue drops, sampled heap peak %d B and last %d B", slot, counts[slot], r.Stats.Rollbacks, r.Stats.Replayed, r.Lost, r.HeapPeak, r.HeapLast)
	}
}

func playClient() error {
	key := netcode.GenerateKey()
	out := json.NewEncoder(os.Stdout)
	if err := out.Encode(key.Public()); err != nil {
		return err
	}
	var cfg seat
	if err := json.NewDecoder(os.Stdin).Decode(&cfg); err != nil {
		return err
	}
	if !cfg.Host.Addr().IsLoopback() || cfg.Slot < 1 || cfg.Slot >= len(cfg.Keys) {
		return fmt.Errorf("invalid local seat")
	}
	udp, err := netcode.ListenUDP("127.0.0.1:0")
	if err != nil {
		return err
	}
	defer udp.Close()
	// Each outgoing connection sees a different seeded delay and loss.
	wire, err := netcode.OverLink(udp, uint64(cfg.Slot), netcode.Link{Delay: time.Duration(cfg.Slot) * 4 * time.Millisecond, Loss: .03})
	if err != nil {
		return err
	}
	end, err := netcode.NewEndpoint(wire, netcode.Config{Key: key, Protocol: "soak", Timeout: 3 * time.Second})
	if err != nil {
		return err
	}
	defer end.Close()
	a, s, _, err := newGame(len(cfg.Keys), cfg.Slot)
	if err != nil {
		return err
	}
	defer a.Shutdown()
	r := newSample(cfg.Target)
	g, err := online.New(online.Config{Session: s, Endpoint: end, Local: cfg.Slot, Keys: cfg.Keys, Host: cfg.Host, Match: online.Match{Build: 1}, OnHash: r.record})
	if err != nil {
		return err
	}
	start := time.Now()
	now := func() time.Duration { return time.Since(start) }
	if err := a.SetTickDriver(g.Driver(now, func() []byte { return []byte{byte(cfg.Slot), byte(s.Tick() / 5)} })); err != nil {
		return err
	}
	clock := time.NewTicker(time.Second / server.DefaultTickRate)
	defer clock.Stop()
	for r.Through < cfg.Target {
		<-clock.C
		a.Clock().RequestTicks(1)
		if err := a.FrameUpdate(0); err != nil {
			return err
		}
	}
	if r.gap {
		return fmt.Errorf("missing confirmed hashes through %d", r.Through)
	}
	r.Stats = s.Stats()
	r.Lost = udp.Dropped()
	return out.Encode(r.soakReport)
}
