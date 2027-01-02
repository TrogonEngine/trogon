// Package cave is a small platform level, seen from the side, that a
// [playtest.Explorer] plays by itself. The level exists twice: Broken has a
// hole in the floor, a pit too deep to climb out of and a room without a
// door, and Mended has none of them.
package cave

import (
	"encoding/binary"
	"errors"
	"fmt"
	"hash/fnv"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/testing/playtest"
)

// In a level # is rock, S the start and E the exit.
const (
	Broken = `
################################################
#...................#......#...................#
#...................#......#...................#
#...................#......#...................#
#.......####################...................#
#..............................................#
#...##.........................................#
#..............................................#
#.......##.....................................#
#..............................................#
#...##.........................................#
#S............................................E#
################...###########..################
################...###########..################
################...###########..################
################...###########..################
################...###########..################
################...###########..################
##############################..################
`
	Mended = `
################################################
#...................#......#...................#
#...................#......#...................#
#..........................#...................#
#.......####################...................#
#..............................................#
#...##.........................................#
#..............................................#
#.......##.....................................#
#..............................................#
#...##.........................................#
#S............................................E#
################...#############################
################...#############################
################################################
################################################
################################################
################################################
################################################
`
)

// All lengths are in sixteenths of a tile, and speeds in those per tick, so
// the game computes with whole numbers only.
const (
	tile          = 16
	width, height = 12, 14 // of the player
	walk          = 3
	leap          = 9 // climbs two tiles and clears three
	fastest       = 12
)

// Level is a parsed map, with the bottom row first.
type Level struct {
	rows  []string
	start [2]int // the player's lower left corner
	exit  [2]int // in tiles
}

// Parse reads a map.
func Parse(text string) (Level, error) {
	l := Level{rows: strings.Fields(text), exit: [2]int{-1, -1}}
	slices.Reverse(l.rows)
	found := false
	for y, row := range l.rows {
		if len(row) != len(l.rows[0]) {
			return Level{}, errors.New("the rows differ in length")
		}
		if x := strings.IndexByte(row, 'S'); x >= 0 {
			l.start, found = [2]int{x*tile + 2, y * tile}, true
		}
		if x := strings.IndexByte(row, 'E'); x >= 0 {
			l.exit = [2]int{x, y}
		}
	}
	if !found {
		return Level{}, errors.New("no start")
	}
	return l, nil
}

// solid reports whether a tile is rock. Beyond the sides and the top all
// is rock; below the bottom there is nothing.
func (l *Level) solid(x, y int) bool {
	if y < 0 {
		return false
	}
	return x < 0 || y >= len(l.rows) || x >= len(l.rows[y]) || l.rows[y][x] == '#'
}

// state is all that changes while the game runs.
type state struct{ x, y, up int }

// Game is one player in a level.
type Game struct {
	level Level
	state
}

// New starts a game.
func New(l Level) *Game { return &Game{level: l, state: state{x: l.start[0], y: l.start[1]}} }

// Inputs are what the player can hold.
func Inputs() []string {
	return []string{"wait", "left", "right", "jump", "jump left", "jump right"}
}

func (g *Game) blocked(x, y int) bool {
	for _, cx := range [...]int{x, x + width - 1} {
		for _, cy := range [...]int{y, y + height - 1} {
			if g.level.solid(floorDiv(cx), floorDiv(cy)) {
				return true
			}
		}
	}
	return false
}

func floorDiv(a int) int { return a >> 4 } // by tile

// move goes up to n steps along an axis, and reports whether it got there.
func (g *Game) move(dx, dy, n int) bool {
	for range n {
		if g.blocked(g.x+dx, g.y+dy) {
			return false
		}
		g.x, g.y = g.x+dx, g.y+dy
	}
	return true
}

func (g *Game) Reset() { g.state = state{x: g.level.start[0], y: g.level.start[1]} }

func (g *Game) Step(input string) error {
	way, jump := strings.CutPrefix(input, "jump")
	switch strings.TrimSpace(way) {
	case "left":
		g.move(-1, 0, walk)
	case "right":
		g.move(1, 0, walk)
	case "", "wait":
	default:
		return fmt.Errorf("unknown input %q", input)
	}
	if jump && g.OnGround() {
		g.up = leap
	}
	if g.up > 0 {
		if !g.move(0, 1, g.up) {
			g.up = 0
		}
	} else if !g.move(0, -1, -g.up) {
		g.up = 0
		return nil
	}
	g.up = max(g.up-1, -fastest)
	return nil
}

func (g *Game) OnGround() bool { return g.up <= 0 && g.blocked(g.x, g.y-1) }

func (g *Game) Position() playtest.Vec {
	return playtest.Vec{float64(g.x+width/2) / tile, float64(g.y) / tile, 0}
}

// Key is the tile the player's feet are in.
func (g *Game) Key() string { return fmt.Sprint(floorDiv(g.x+width/2), ",", floorDiv(g.y)) }

func (g *Game) Hash() uint64 {
	h := fnv.New64a()
	for _, v := range [...]int{g.x, g.y, g.up} {
		h.Write(binary.LittleEndian.AppendUint64(nil, uint64(v)))
	}
	return h.Sum64()
}

func (g *Game) Snapshot() any    { return g.state }
func (g *Game) Restore(from any) { g.state = from.(state) }

// Explorer returns an explorer for a level with the areas of the cave.
func Explorer(l Level) playtest.Explorer {
	box := func(name string, x0, y0, x1, y1 float64) playtest.Area {
		return playtest.Area{Name: name, Min: playtest.Vec{x0, y0, 0}, Max: playtest.Vec{x1, y1, 0}}
	}
	exit := box("exit", float64(l.exit[0]), float64(l.exit[1]), float64(l.exit[0]+1), float64(l.exit[1]+1))
	exit.Exit = true
	return playtest.Explorer{
		New:    func() playtest.Game { return New(l) },
		Inputs: Inputs(),
		Steps:  40_000,
		Seeds:  []uint64{1, 2, 3, 4},
		Bottom: -3,
		Areas:  []playtest.Area{box("gallery", 8, 15, 20, 18), box("treasure room", 21, 15, 27, 18), exit},
	}
}
