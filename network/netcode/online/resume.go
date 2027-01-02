package online

import (
	"errors"
	"slices"

	"github.com/trogonengine/trogon/network/netcode"
	"github.com/trogonengine/trogon/network/netcode/rollback"
)

// HostSnapshot contains a confirmed game state and the inputs at its
// boundary. Those inputs seed prediction and late joins after a restart.
type HostSnapshot struct {
	Boundary rollback.Hash
	Inputs   []byte
	State    []byte
}

// HostSnapshotAfter returns an owned copy of the latest confirmed snapshot
// if newer than the given tick and past the input delay. Pass zero for the
// first save, then the tick of the last successful write.
func (g *Game) HostSnapshotAfter(tick uint64) (HostSnapshot, bool) {
	h, data := g.cfg.Session.Snapshot()
	if !g.host() || h.Tick <= tick || h.Tick < g.history.first || h.Tick >= g.history.end {
		return HostSnapshot{}, false
	}
	return HostSnapshot{h, slices.Clone(g.history.at(h.Tick)), slices.Clone(data)}, true
}

// ResumeHost restores a fresh host before its first tick. The application
// must check that the game, roster and rules match the save. Guests start
// fresh sessions and receive a snapshot through the normal join protocol.
func (g *Game) ResumeHost(s HostSnapshot) error {
	if !g.host() || len(s.State) > MaxSnapshotBytes || len(s.Inputs) >= netcode.MaxCommand {
		return errors.New("online: invalid host snapshot")
	}
	commands, rest, err := split(nil, s.Inputs, g.players)
	if err != nil || len(rest) != 0 {
		return errors.New("online: invalid snapshot commands")
	}
	if err := g.cfg.Session.ResumeHost(s.Boundary, commands, s.State, g.cfg.LoadSnapshot); err != nil {
		return err
	}
	g.history.first, g.history.end = s.Boundary.Tick, s.Boundary.Tick
	g.history.push(commands)
	return nil
}
