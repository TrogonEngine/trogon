package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/trogonengine/core"
	"github.com/trogonengine/worlds"
)

type progress struct {
	Seed             uint64
	Player, Previous cell
	Walking          int
	Rewards          uint64
	Selection        int
	Town             json.RawMessage
	Journal          []entry `json:"journal,omitempty"`
}

type slot struct {
	Data progress
	Hash [32]byte
}

func (g *game) encode() ([]byte, error) {
	town, err := g.town.Save()
	if err != nil {
		return nil, err
	}
	p := progress{Seed: g.net.Seed, Player: g.player, Previous: g.previous, Walking: g.walking,
		Rewards: g.rewards, Selection: g.selected, Town: town, Journal: g.journal}
	data, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	return json.Marshal(slot{p, sha256.Sum256(data)})
}

// Restore into a new session. No partial mutation of the running game,
// even if a valid town is paired with an invalid player position.
func (g *game) decode(data []byte) error {
	var s slot
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	p := s.Data
	raw, err := json.Marshal(p)
	if err != nil || sha256.Sum256(raw) != s.Hash {
		return errors.New("damaged slot")
	}
	if p.Seed != g.net.Seed {
		return errors.New("wrong world seed")
	}
	if p.Selection < 0 || p.Selection >= len(tools) {
		return errors.New("invalid player data")
	}
	next, err := newCampaign(g.net.Seed, g.options, g.residents)
	if err != nil {
		return err
	}
	h, b, ok := next.net.Ground(p.Player)
	if !ok || next.blocked[p.Player] || (b == worlds.Water && h < -40) {
		return errors.New("invalid player cell")
	}
	if err := next.town.Restore(p.Town); err != nil {
		return err
	}
	if err := next.checkInventory(); err != nil {
		return err
	}
	next.journal = p.Journal
	if err := next.validateJournal(); err != nil {
		return err
	}
	next.player = p.Player
	if _, _, ok := next.net.Ground(p.Previous); !ok || !nearby(p.Previous, p.Player) || (p.Previous.X != p.Player.X && p.Previous.Z != p.Player.Z) || p.Walking < 0 || p.Walking > stepTicks {
		return errors.New("invalid player step")
	}
	next.previous = p.Previous
	next.walking = p.Walking
	next.rewards = p.Rewards
	next.selected = p.Selection

	*g = *next
	return nil
}

func (g *game) save(path string) error {
	data, err := g.encode()
	if err != nil {
		return err
	}
	return core.WriteFileAtomicChecked(path, data, func() error {
		probe := *g
		if err := probe.load(path); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("existing slot: %w", err)
		}
		return nil
	})
}

// Pineford has four residents and two tools. Even the full campaign
// fits in a few KiB. Refuse unrelated files before reading them into RAM.
const maxSlotBytes = 256 << 10

func (g *game) load(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() > maxSlotBytes {
		return errors.New("expected a regular Pineford slot of at most 256 KiB")
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxSlotBytes+1))
	if len(data) > maxSlotBytes {
		return errors.New("slot too large")
	}
	if err != nil {
		return err
	}
	return g.decode(data)
}
