package main

import (
	"errors"
	"fmt"
	"slices"

	"github.com/trogonengine/worlds/life"
)

const journalLimit = 32

type entry struct {
	Second uint64
	Event  string
	Letter life.Errand
}

func (g *game) record(event string, j life.Errand) {
	if len(g.journal) == journalLimit {
		g.journal = slices.Delete(g.journal, 0, 1)
	}
	g.journal = append(g.journal, entry{g.town.Time(), event, j})
}

func (g *game) validateJournal() error {
	if len(g.journal) > journalLimit || (!g.options.Errands && len(g.journal) != 0) {
		return errors.New("invalid journal size")
	}
	var last uint64
	for _, row := range g.journal {
		j := row.Letter
		_, from := g.town.Lookup(j.From)
		_, to := g.town.Lookup(j.To)
		if !from || !to || j.From == j.To || j.ItemID != "" || j.Done || row.Second < last || row.Second > g.town.Time() || j.Day > row.Second/life.Day {
			return errors.New("invalid journal entry")
		}
		switch row.Event {
		case "accepted", "declined", "abandoned", "delivered":
		default:
			return errors.New("invalid journal event")
		}
		last = row.Second
	}
	return nil
}

func (g *game) offer() error {
	if _, active := g.active(); active {
		return errors.New("finish the current delivery first")
	}
	for _, r := range cast {
		a, _ := g.town.Lookup(r.ID)
		if !nearby(g.player, a.Position) {
			continue
		}
		j, err := g.town.Offer(r.ID, g.player)
		if err != nil {
			return err
		}
		g.pending = &j
		g.say(fmt.Sprintf("%s to %s  /  E Accept   X Decline", j.From, j.To))
		return nil
	}
	return errors.New("approach a villager to talk")
}

func (g *game) decide(accept bool) error {
	if g.pending == nil {
		return errors.New("no pending offer")
	}
	j := *g.pending
	g.pending = nil
	if !accept {
		g.record("declined", j)
		g.say("Letter declined")
		return nil
	}
	// A resident may have left, or the gate or day may have changed.
	if err := g.town.Accept(j, g.player); err != nil {
		return err
	}
	g.record("accepted", j)
	g.say(fmt.Sprintf("%s: Please take this letter to %s", j.From, j.To))
	return nil
}

func (g *game) abandon() error {
	j, ok := g.active()
	if !ok {
		return errors.New("no active letter")
	}
	if err := g.town.Abandon(j); err != nil {
		return err
	}
	g.record("abandoned", j)
	g.say("Letter returned")
	return nil
}
