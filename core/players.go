package core

import (
	"fmt"
	"slices"
)

// Players gives each local player devices and an [ActionMap] of their own. A
// game for one player does not need it: every device drives a plain ActionMap.
//
// It belongs to the simulation goroutine. What it returns depends only on the
// events of the ticks and on the calls the game makes, so a replay of both
// gives the same players. For rollback, send and record the ActionSnapshot
// values.
type Players struct {
	seats []seat
	in    *InputSnapshot
	snaps []ActionSnapshot
	lost  []int
}

type seat struct {
	actions *ActionMap
	devices DeviceSet
}

// NewPlayers returns n players without devices. Each gets an action map from
// config, which has the format of [ParseActionMap].
func NewPlayers(config []byte, n int) (*Players, error) {
	if n < 1 {
		return nil, fmt.Errorf("players: %d players", n)
	}
	p := &Players{seats: make([]seat, n), snaps: make([]ActionSnapshot, n)}
	for i := range p.seats {
		m, err := ParseActionMap(config)
		if err != nil {
			return nil, err
		}
		m.hear(0, nil)
		p.seats[i].actions = m
	}
	return p, nil
}

// Len returns the number of players, with and without devices.
func (p *Players) Len() int { return len(p.seats) }

// Actions returns the action map of a player, from 0, to change its bindings
// or contexts. [Players.Step] steps it.
func (p *Players) Actions(player int) *ActionMap { return p.seats[player].actions }

// Devices returns what a player plays with, or 0 for a player who has not
// joined. A controller stays with its player while it is disconnected, and
// plays again when it comes back.
func (p *Players) Devices(player int) DeviceSet { return p.seats[player].devices }

// Assign gives a player devices in place of the ones they had. 0 takes the
// player out. A button that is down has to be let go before it acts, so the
// press that joined a player does nothing else.
func (p *Players) Assign(player int, d DeviceSet) error {
	if player < 0 || player >= len(p.seats) || d&^allDevices != 0 {
		return fmt.Errorf("players: no player %d or devices %#x", player, uint16(d))
	}
	for i, s := range p.seats {
		if i != player && s.devices&d != 0 {
			return fmt.Errorf("players: player %d already has one of the devices", i)
		}
	}
	p.seats[player].devices = d
	p.seats[player].actions.hear(d, p.in)
	return nil
}

// Step steps the action map of every player, once per tick as
// [ActionMap.Step], and returns their snapshots by player. The next call uses
// the slice again.
func (p *Players) Step(in *InputSnapshot, capture InputCapture) []ActionSnapshot {
	p.in, p.lost = in, p.lost[:0]
	for i, s := range p.seats {
		p.snaps[i] = s.actions.Step(in, capture)
	}
	for _, ev := range in.Events() {
		if ev.Kind != InputDisconnect {
			continue
		}
		for i, s := range p.seats {
			if s.devices.Has(ev.from()) && !slices.Contains(p.lost, i) {
				p.lost = append(p.lost, i)
			}
		}
	}
	return p.snaps
}

// Lost returns the players who had a controller disconnected in the last
// Step, for the game to pause. The next Step uses the slice again.
func (p *Players) Lost() []int { return p.lost }

// Missing reports whether a player waits for a controller to come back. They
// can also take another one: [Players.Assign] what [Players.Joining] returns.
func (p *Players) Missing(player int) bool {
	d := p.seats[player].devices
	for pad := 1; pad <= MaxPads; pad++ {
		if d&PadDevice(pad) != 0 && p.in != nil && !p.in.pads[pad-1].connected {
			return true
		}
	}
	return false
}

// Joining returns the devices without a player on which a button or a key was
// pressed in the last Step, each as a set of its own and in the order of the
// presses.
func (p *Players) Joining() []DeviceSet {
	if p.in == nil {
		return nil
	}
	var taken DeviceSet
	for _, s := range p.seats {
		taken |= s.devices
	}
	var out []DeviceSet
	for _, ev := range p.in.Events() {
		if d := ev.from(); ev.Kind == InputPress && taken&d == 0 {
			taken |= d
			out = append(out, d)
		}
	}
	return out
}

// LastUsed is [InputSnapshot.LastUsed] for one player.
func (p *Players) LastUsed(player int) (InputDevice, PadFamily) {
	d := p.seats[player].devices
	pad := d.Pad()
	if p.in == nil || pad == 0 {
		return DeviceKeyboard, PadXbox
	}
	if last := int(p.in.last); last != 0 && d.Has(PadDevice(last)) {
		pad = last
	} else if d.Has(KeyboardMouse) {
		return DeviceKeyboard, PadXbox
	}
	return DeviceGamepad, p.in.pads[pad-1].family
}
