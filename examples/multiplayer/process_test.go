package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/network/netcode"
	"github.com/trogonengine/trogon/network/netcode/online"
	"github.com/trogonengine/trogon/network/netcode/rollback"
)

const lastTick = 480

// Only the one-use invitation travels down the guest's stdin. Once running,
// the two simulations can communicate only through loopback UDP.
type invitation struct {
	Host     netip.AddrPort
	HostKey  netcode.PublicKey
	GuestKey []byte
}

type report struct {
	Arch                   string
	Hashes                 []rollback.Hash
	Joined, Lost, Rejoined time.Duration
}

// TestUDPProcesses runs this test binary twice. Set TROGON_QEMU_AARCH64
// to an emulator executable for a Linux ARM64 guest on a different host.
func TestUDPProcesses(t *testing.T) {
	if testing.Short() {
		t.Skip("real-time UDP session")
	}
	if os.Getenv("TROGON_MULTIPLAYER_GUEST") == "1" {
		runGuest(t)
		return
	}

	emulator := os.Getenv("TROGON_QEMU_AARCH64")
	socket, err := netcode.ListenUDP("127.0.0.1:0")
	if err != nil {
		if emulator == "" && (errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES)) {
			t.Skipf("no loopback UDP here: %v", err)
		}
		t.Fatal(err)
	}
	defer socket.Close()

	binary, args, arch := guestCommand(t, emulator)
	hostKey, guestKey := netcode.GenerateKey(), netcode.GenerateKey()
	seat, err := json.Marshal(invitation{socket.Addr(), hostKey.Public(), guestKey.Bytes()})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	guest := exec.CommandContext(ctx, binary, args...)
	guest.Env = append(os.Environ(), "TROGON_MULTIPLAYER_GUEST=1")
	guest.Stdin = bytes.NewReader(seat)
	var output bytes.Buffer
	guest.Stdout, guest.Stderr = &output, &output
	if err := guest.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if guest.ProcessState == nil {
			cancel()
			_ = guest.Wait()
			t.Logf("guest output: %s", output.Bytes())
		}
	}()

	host := playUDP(t, socket, socket.Addr(), 0, hostKey, []netcode.PublicKey{hostKey.Public(), guestKey.Public()})
	if err := guest.Wait(); err != nil {
		t.Fatalf("guest: %v\n%s", err, output.Bytes())
	}
	var other report
	if err := json.NewDecoder(&output).Decode(&other); err != nil {
		t.Fatal(err)
	}
	if other.Arch != arch {
		t.Fatalf("guest architecture %s, want %s", other.Arch, arch)
	}
	for _, p := range []report{host, other} {
		t.Logf("%s joined %s, lost connection %s, rejoined %s", p.Arch, p.Joined, p.Lost, p.Rejoined)
		if p.Joined <= 0 || p.Lost <= p.Joined || p.Rejoined <= p.Lost {
			t.Fatal("missing connection transition")
		}
		if len(p.Hashes) != lastTick/rollback.DefaultHashEvery {
			t.Fatalf("%s confirmed %d hashes through tick %d", p.Arch, len(p.Hashes), lastTick)
		}
	}
	for i, h := range host.Hashes {
		if h.Tick != uint64(i+1)*rollback.DefaultHashEvery || h != other.Hashes[i] {
			t.Fatalf("confirmed hash %d: host %v, guest %v", i, h, other.Hashes[i])
		}
	}
	t.Logf("%d matching confirmed hashes through tick %d, final %016x", len(host.Hashes), lastTick, host.Hashes[len(host.Hashes)-1].Hash)
}

func runGuest(t *testing.T) {
	t.Helper()
	var seat invitation
	if err := json.NewDecoder(os.Stdin).Decode(&seat); err != nil {
		t.Fatal(err)
	}
	if !seat.Host.Addr().IsLoopback() {
		t.Fatal("expected a loopback host")
	}
	key, err := netcode.NewPrivateKey(seat.GuestKey)
	if err != nil {
		t.Fatal(err)
	}
	socket, err := netcode.ListenUDP("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer socket.Close()
	got := playUDP(t, socket, seat.Host, 1, key, []netcode.PublicKey{seat.HostKey, key.Public()})
	if err := json.NewEncoder(os.Stdout).Encode(got); err != nil {
		t.Fatal(err)
	}
}

func guestCommand(t *testing.T, emulator string) (binary string, args []string, arch string) {
	t.Helper()
	var err error
	binary, err = os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	arch = runtime.GOARCH
	args = []string{"-test.run=^TestUDPProcesses$"}
	if emulator != "" {
		arch = "arm64"
		target := filepath.Join(t.TempDir(), "guest.test")
		build := exec.CommandContext(t.Context(), "go", "test", "-c", "-o", target, ".")
		build.Env = append(os.Environ(), "GOOS=linux", "GOARCH=arm64", "CGO_ENABLED=0")
		if out, err := build.CombinedOutput(); err != nil {
			t.Fatalf("build ARM64 guest: %v\n%s", err, out)
		}
		binary, args = emulator, append([]string{target}, args...)
	}
	return binary, args, arch
}

// outage drains incoming packets while disconnected, so old packets
// cannot make a timeout look like a successful reconnect.
type outage struct {
	netcode.Transport
	down bool
}

func (o *outage) Send(now time.Duration, to netip.AddrPort, b []byte) error {
	if o.down {
		return nil
	}
	return o.Transport.Send(now, to, b)
}

func (o *outage) Receive(now time.Duration, b []byte) (int, netip.AddrPort, bool) {
	for {
		n, addr, ok := o.Transport.Receive(now, b)
		if !ok || !o.down {
			return n, addr, ok
		}
	}
}

func playUDP(t *testing.T, socket *netcode.UDP, host netip.AddrPort, local int, key netcode.PrivateKey, keys []netcode.PublicKey) report {
	t.Helper()
	wire := &outage{Transport: socket}
	link, err := netcode.OverLink(wire, uint64(42+local), netcode.Link{Delay: 50 * time.Millisecond, Loss: 0.05})
	if err != nil {
		t.Fatal(err)
	}
	end, err := netcode.NewEndpoint(link, netcode.Config{
		Key: key, Protocol: "race", Timeout: time.Second,
		Authorize: func(k netcode.PublicKey) bool { return local == 0 && k == keys[1] },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer end.Close()
	r := &race{}
	app := core.NewApp(store.NewPlugin(), r)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	if err := r.start(app, local); err != nil {
		t.Fatal(err)
	}
	out := report{Arch: runtime.GOARCH}
	game, err := online.New(online.Config{
		Match:   online.Match{Build: 1, Rules: 60, Content: 1},
		Session: r.session, Endpoint: end, Local: local, Keys: keys, Host: host,
		OnHash: func(h rollback.Hash) {
			if h.Tick <= lastTick {
				out.Hashes = append(out.Hashes, h)
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	var now time.Duration
	if err := app.SetTickDriver(game.Driver(func() time.Duration { return now }, func() []byte { return []byte{1} })); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	ticker := time.NewTicker(time.Second / 60)
	defer ticker.Stop()
	var atRejoin uint64
	for {
		<-ticker.C
		now = time.Since(start)
		if now > 20*time.Second {
			t.Fatalf("timed out at tick %d, confirmed %d", r.session.Tick(), r.session.Confirmed())
		}
		// Only the host cuts the link. Both peers must detect the outage.
		wire.down = local == 0 && out.Joined > 0 && now-out.Joined >= time.Second && now-out.Joined < 3500*time.Millisecond
		app.Clock().RequestTicks(1)
		if err := app.FrameUpdate(0); err != nil {
			t.Fatal(err)
		}
		connected := game.Connected(1 - local)
		switch {
		case connected && out.Joined == 0:
			out.Joined = now
		case !connected && out.Joined > 0 && out.Lost == 0:
			out.Lost = now
		case connected && out.Lost > 0 && out.Rejoined == 0:
			out.Rejoined = now
			atRejoin = r.distance[1]
		}
		// The host stays long enough for the last delayed packets to arrive.
		if r.session.Confirmed() >= lastTick && (local == 1 || r.session.Confirmed() >= lastTick+60) {
			if local == 0 && r.distance[1] <= atRejoin {
				t.Fatal("guest input never resumed after reconnection")
			}
			if r.distance[0] == 0 || r.distance[1] == 0 {
				t.Fatalf("both runners must move, got %v", r.distance)
			}
			return out
		}
	}
}
