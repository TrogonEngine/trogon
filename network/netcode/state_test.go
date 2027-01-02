package netcode

import (
	"bytes"
	"errors"
	"net/netip"
	"testing"
)

func TestStates(t *testing.T) {
	p := newPair(t, 5, Link{Duplicate: .5}, nil)
	var last []byte
	p.connect()
	p.ta.sent = func(_ netip.AddrPort, b []byte) { last = bytes.Clone(b) }
	big := bytes.Repeat([]byte{7}, MaxState)
	p.step(func() {
		for _, s := range [][]byte{{1}, big} {
			if err := p.a.SendState(s); err != nil {
				t.Fatal(err)
			}
			if len(last) > MTU || last[0] != kindState {
				t.Fatalf("a packet of %d bytes and kind %d", len(last), last[0])
			}
		}
		for _, s := range [][]byte{nil, append(big, 0)} {
			if err := p.a.SendState(s); !errors.Is(err, ErrStateSize) {
				t.Errorf("%d bytes: %v", len(s), err)
			}
		}
	})
	p.step(nil)
	for _, want := range [][]byte{{1}, big} {
		if got, ok := p.b.RecvState(); !ok || !bytes.Equal(got, want) {
			t.Fatalf("got %d bytes, %v, want %d", len(got), ok, len(want))
		}
	}
	if _, ok := p.b.RecvState(); ok {
		t.Fatal("a repeated packet was taken twice")
	}

	p.step(func() {
		if p.a.SendVoice([]byte("hello")) != nil || p.a.SendState([]byte("world")) != nil || p.a.SendVoice(make([]byte, MaxVoice+1)) == nil {
			t.Error("SendVoice")
		}
	})
	p.step(nil)
	state, _ := p.b.RecvState()
	if voice, _ := p.b.RecvVoice(); string(voice) != "hello" || string(state) != "world" {
		t.Errorf("voice %q and state %q", voice, state)
	}

	// The kind is authenticated: nobody can turn a state into a data packet.
	was := p.eb.Stats()
	for _, change := range []func([]byte){
		func(b []byte) { b[0] = kindData },
		func(b []byte) { b[len(b)-1] ^= 1 },
	} {
		_ = p.a.SendState([]byte("something that is longer than the least data packet"))
		bad := bytes.Clone(last)
		change(bad)
		p.eb.advance(p.now)
		p.eb.handle(addrA, bad)
	}
	if n := p.eb.Stats().Forged - was.Forged; n != 2 {
		t.Errorf("%d of 2 forged states were refused", n)
	}
	p.step(nil)
	p.b.RecvState()
	p.b.RecvState()

	// Nobody takes them: the newest stay.
	for i := range StateWindow + 10 {
		p.step(func() { _ = p.a.SendState([]byte{byte(i)}) })
	}
	p.step(nil)
	if got, _ := p.b.RecvState(); got[0] != 10 {
		t.Errorf("the oldest state left is %d, want 10", got[0])
	}
	p.a.Close()
	if err := p.a.SendState([]byte{1}); !errors.Is(err, ErrNotConnected) {
		t.Errorf("after Close: %v", err)
	}
}
