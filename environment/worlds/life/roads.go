package life

import (
	"cmp"
	"errors"
	"slices"

	"github.com/trogonengine/trogon/environment/procedural"
)

func compareCell(a, b procedural.Cell) int {
	if a.Z != b.Z {
		return cmp.Compare(a.Z, b.Z)
	}
	return cmp.Compare(a.X, b.X)
}

// RoadBlocked reports a campaign closure. The shared network remains immutable.
func (t *Town) RoadBlocked(c procedural.Cell) bool {
	_, found := slices.BinarySearchFunc(t.data.Closed, c, compareCell)
	return found
}

// SetRoadBlocked closes or reopens a road tile, e.g. a gate. Existing walks
// replan from their current cell. It is safe to repeat the same change.
func (t *Town) SetRoadBlocked(c procedural.Cell, blocked bool) error {
	if !t.opts.Routines && !t.opts.Roaming && !t.opts.Errands {
		return ErrDisabled
	}
	if !t.net.Road(c) {
		return errors.New("life: closure is not on a road")
	}
	i, found := slices.BinarySearchFunc(t.data.Closed, c, compareCell)
	if found == blocked {
		return nil
	}
	if blocked {
		t.data.Closed = slices.Insert(t.data.Closed, i, c)
	} else {
		t.data.Closed = slices.Delete(t.data.Closed, i, i+1)
		if len(t.data.Closed) == 0 {
			t.data.Closed = nil
		}
	}
	t.walks = nil
	t.idleUntil = 0
	for i := range t.data.People {
		p := &t.data.People[i]
		p.route, p.stuck, p.until = nil, false, 0
		if len(p.Shelters) != 0 && t.data.Second < p.ResponseUntil {
			t.planRefuge(p)
		}
	}
	t.assignStations(true)
	return nil
}

// Route returns the current road path, including both ends, or nil if cut off.
func (t *Town) Route(from, to procedural.Cell) []procedural.Cell {
	if t.net == nil {
		return nil
	}
	if len(t.data.Closed) == 0 {
		return t.net.Route(from, to)
	}
	return t.net.RouteAvoiding(from, to, t.RoadBlocked)
}

func (t *Town) validateClosures() error {
	for i, c := range t.data.Closed {
		if (!t.opts.Routines && !t.opts.Roaming && !t.opts.Errands) || !t.net.Road(c) || i > 0 && compareCell(t.data.Closed[i-1], c) >= 0 {
			return errors.New("life: invalid road closures")
		}
	}
	return nil
}

// The generated region bounds the differences to at most maxRoadCells.
// Check the entire walk, so a detour cannot leave the allowed radius.
func inRange(home, cell procedural.Cell, radius uint16) bool {
	x, z := int64(cell.X)-int64(home.X), int64(cell.Z)-int64(home.Z)
	return x*x+z*z <= int64(radius)*int64(radius)
}

func (t *Town) walkPath(p *person, dest procedural.Cell, free bool) []procedural.Cell {
	if !free || p.RoamRadius == 0 {
		return t.residentPath(p.At, dest)
	}
	home, _ := t.net.Landmark(p.Home)
	return t.pathFor(walkKey{from: p.At, to: dest, home: home.Cell, radius: p.RoamRadius})
}

// A shift or emergency can end outside the roaming radius. Follow the
// road home until the first in-range cell, then resume bounded roaming.
func (t *Town) returnToRange(p *person, seconds uint64) uint64 {
	home, _ := t.net.Landmark(p.Home)
	if inRange(home.Cell, p.At, p.RoamRadius) {
		return seconds
	}
	if len(p.route) == 0 {
		path := t.residentPath(p.At, home.Cell)
		if len(path) < 2 {
			// The walk ends before any closure further into the range.
			path = t.net.RouteAvoiding(p.At, home.Cell, func(c procedural.Cell) bool {
				return !inRange(home.Cell, c, p.RoamRadius) && t.RoadBlocked(c)
			})
		}
		i := slices.IndexFunc(path, func(c procedural.Cell) bool { return inRange(home.Cell, c, p.RoamRadius) })
		if i < 1 || t.RoadBlocked(path[i]) {
			p.stuck = true
			return 0
		}
		p.Stop, p.route = p.Home, path[1:i+1]
	}
	seconds -= p.walk(seconds)
	if len(p.route) == 0 {
		p.Stop = ""
	}
	return seconds
}
