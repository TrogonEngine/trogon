// Package rules is the game Lantern without its pictures and sounds: a keeper
// walks through dark rooms, catches fireflies and hides from shades.
//
// Everything is counted in whole numbers, so a run is the same on every
// computer, and a test can play the game faster than a person.
package rules

import (
	"fmt"
	"math"
	"slices"
)

// Distances are in units, and times in ticks of a 60th of a second.
const (
	Unit     = 256 // one cell
	TickRate = 60

	radius    = 80 // of the keeper and of a shade
	walk      = 17 // units a tick
	sneak     = 9
	prowl     = 7
	hunt      = 14
	touch     = 150 // how near a shade must come
	reach     = 160 // how near the keeper must come to take something
	sightLit  = 7   // cells
	sightDark = 2

	// FullOil is how long a full lantern burns.
	FullOil = 75 * TickRate
	flask   = 40 * TickRate
	search  = 3 * TickRate
	caught  = TickRate
)

// Point is a place, with Y down.
type Point struct{ X, Y int }

type cell struct{ x, y int }

func (p Point) cell() cell   { return cell{p.X / Unit, p.Y / Unit} }
func (c cell) middle() Point { return Point{c.x*Unit + Unit/2, c.y*Unit + Unit/2} }
func (p Point) near(q Point, d int) bool {
	x, y := p.X-q.X, p.Y-q.Y
	return x*x+y*y <= d*d
}

// Level is a map.
type Level struct {
	Name string
	Rows []string
}

// Input is what the player does in a tick. X and Y are from -1 to 1, with Y
// down. Hood covers the lantern.
type Input struct {
	X, Y float32
	Hood bool
}

// Event is something that happened in a tick.
type Event uint8

const (
	Caught  Event = iota // a shade reached the keeper; the level starts again
	Firefly              // caught a firefly
	Oil                  // took a flask
	Open                 // the gate opened
	Seen                 // a shade noticed the keeper
	Dark                 // the oil ran out
	Won                  // the keeper went through the gate
)

// Mood is what a shade is up to.
type Mood uint8

const (
	Prowling  Mood = iota
	Hunting        // it sees the keeper
	Searching      // it goes where it last saw the keeper
)

// Shade is an enemy.
type Shade struct {
	At   Point
	Mood Mood
	goal cell
	wait int
}

// Game is one level being played.
type Game struct {
	Level     Level
	Width     int
	Height    int
	Keeper    Point
	Shades    []Shade
	Flies     []Point // those still free
	Flasks    []Point
	Gate      Point
	Oil       int
	Hooded    bool
	Ticks     int // since the level began, tries included
	Falls     int
	Won       bool
	Down      int // ticks until the keeper stands up again
	Total     int // fireflies in the level
	Events    []Event
	walls     []bool
	start     Point
	dice      uint64
	reached   []int // distance of each cell to the target of the last field, or -1
	queue     []cell
	fields    [fieldSlots]distanceField
	nextField int
}

// New starts a level.
func New(l Level) (*Game, error) {
	g := &Game{Level: l, Height: len(l.Rows), dice: 1}
	if g.Height == 0 {
		return nil, fmt.Errorf("lantern: level %q is empty", l.Name)
	}
	g.Width = len(l.Rows[0])
	g.walls = make([]bool, g.Width*g.Height)
	starts, gates := 0, 0
	for y, row := range l.Rows {
		if len(row) != g.Width {
			return nil, fmt.Errorf("lantern: row %d of level %q has %d cells, want %d", y, l.Name, len(row), g.Width)
		}
		for x := range len(row) {
			c := cell{x, y}
			at := c.middle()
			switch row[x] {
			case '#':
				g.walls[g.index(c)] = true
			case '.':
			case '@':
				g.start, starts = at, starts+1
			case 'o':
				g.Total++
			case '*', 'S':
			case 'D':
				g.Gate, gates = at, gates+1
			default:
				return nil, fmt.Errorf("lantern: level %q has an unknown %q", l.Name, row[x])
			}
			if edge := x == 0 || y == 0 || x == g.Width-1 || y == g.Height-1; edge && row[x] != '#' && row[x] != 'D' {
				return nil, fmt.Errorf("lantern: level %q is open at column %d of row %d", l.Name, x, y)
			}
		}
	}
	if starts != 1 || gates != 1 || g.Total == 0 {
		return nil, fmt.Errorf("lantern: level %q has %d starts, %d gates and %d fireflies", l.Name, starts, gates, g.Total)
	}
	g.reset()
	return g, nil
}

// Clone returns a copy that goes on by itself.
func (g *Game) Clone() *Game {
	c := *g
	c.Shades, c.Flies, c.Flasks, c.Events = slices.Clone(g.Shades), slices.Clone(g.Flies), slices.Clone(g.Flasks), slices.Clone(g.Events)
	c.reached, c.queue = nil, nil
	c.fields, c.nextField = [fieldSlots]distanceField{}, 0
	return &c // the walls never change
}

// reset puts everything back where the level begins.
func (g *Game) reset() {
	g.Keeper, g.Oil, g.Down, g.Hooded = g.start, FullOil, 0, false
	g.Shades, g.Flies, g.Flasks = g.Shades[:0], g.Flies[:0], g.Flasks[:0]
	for y, row := range g.Level.Rows {
		for x := range len(row) {
			c := cell{x, y}
			switch row[x] {
			case 'o':
				g.Flies = append(g.Flies, c.middle())
			case '*':
				g.Flasks = append(g.Flasks, c.middle())
			case 'S':
				g.Shades = append(g.Shades, Shade{At: c.middle(), goal: c})
			}
		}
	}
}

func (g *Game) index(c cell) int { return c.y*g.Width + c.x }

// Wall reports whether a cell is a wall. The shut gate is one too.
func (g *Game) Wall(x, y int) bool { return g.solid(cell{x, y}) }

func (g *Game) solid(c cell) bool {
	if c.x < 0 || c.y < 0 || c.x >= g.Width || c.y >= g.Height {
		return true
	}
	return g.walls[g.index(c)] || c == g.Gate.cell() && len(g.Flies) > 0
}

// Lit reports whether the lantern gives light.
func (g *Game) Lit() bool { return !g.Hooded && g.Oil > 0 }

// Step plays one tick.
func (g *Game) Step(in Input) {
	g.Events = g.Events[:0]
	if g.Won {
		return
	}
	g.Ticks++
	if g.Down > 0 {
		if g.Down--; g.Down == 0 {
			g.reset()
		}
		return
	}
	g.Hooded = in.Hood
	if g.Lit() {
		if g.Oil--; g.Oil == 0 {
			g.happen(Dark)
		}
	}
	speed := float64(walk)
	if in.Hood {
		speed = sneak
	}
	x, y := float64(in.X), float64(in.Y)
	if length := math.Sqrt(float64(x*x) + float64(y*y)); length > 1 {
		x, y = x/length, y/length
	} else if !(length > .15) { // also when it is no number
		x, y = 0, 0
	}
	g.Keeper = g.move(g.Keeper, int(math.Round(x*speed)), int(math.Round(y*speed)))
	g.take()
	for i := range g.Shades {
		g.shade(&g.Shades[i])
		if g.Shades[i].At.near(g.Keeper, touch) {
			g.Falls++
			g.Down = caught
			g.happen(Caught)
			return
		}
	}
	if len(g.Flies) == 0 && g.Keeper.cell() == g.Gate.cell() {
		g.Won = true
		g.happen(Won)
	}
}

func (g *Game) happen(e Event) { g.Events = append(g.Events, e) }

// take picks up what lies at the keeper's feet.
func (g *Game) take() {
	pick := func(list []Point) ([]Point, bool) {
		for i, p := range list {
			if p.near(g.Keeper, reach) {
				return append(list[:i], list[i+1:]...), true
			}
		}
		return list, false
	}
	var ok bool
	if g.Flies, ok = pick(g.Flies); ok {
		g.happen(Firefly)
		if len(g.Flies) == 0 {
			g.happen(Open)
		}
	}
	if g.Oil > FullOil-flask/4 {
		return // leave the flask for later
	}
	if g.Flasks, ok = pick(g.Flasks); ok {
		g.Oil = min(FullOil, g.Oil+flask)
		g.happen(Oil)
	}
}

// move goes along each axis by itself, so that one slides along a wall.
func (g *Game) move(p Point, x, y int) Point {
	if q := (Point{p.X + x, p.Y}); g.free(q) {
		p = q
	}
	if q := (Point{p.X, p.Y + y}); g.free(q) {
		p = q
	}
	return p
}

func (g *Game) free(p Point) bool {
	for _, d := range [4]Point{{-radius, -radius}, {radius, -radius}, {-radius, radius}, {radius, radius}} {
		if g.solid(Point{p.X + d.X, p.Y + d.Y}.cell()) {
			return false
		}
	}
	return true
}

func (g *Game) shade(s *Shade) {
	if g.sees(s.At) {
		if s.Mood != Hunting {
			g.happen(Seen)
		}
		s.Mood, s.goal, s.wait = Hunting, g.Keeper.cell(), search
	} else if s.Mood == Hunting {
		s.Mood = Searching
	}
	speed := prowl
	if s.Mood == Hunting {
		speed = hunt
	}
	if s.At.cell() == s.goal && s.At.near(s.goal.middle(), speed) {
		if s.Mood == Searching && s.wait > 0 {
			s.wait--
			return
		}
		if s.Mood != Hunting {
			s.Mood = Prowling
			s.goal = g.stroll(s.At.cell())
		}
	}
	g.toward(s, speed)
}

// sees reports whether a shade at p notices the keeper: near by at any time,
// and far off by the light of the lantern.
func (g *Game) sees(p Point) bool {
	far := sightDark
	if g.Lit() {
		far = sightLit
	}
	return p.near(g.Keeper, far*Unit) && g.Clear(p, g.Keeper)
}

// Clear reports whether nothing stands between two points.
func (g *Game) Clear(a, b Point) bool {
	x, y := b.X-a.X, b.Y-a.Y
	n := max(abs(x), abs(y))/(Unit/8) + 1
	for i := range n {
		if g.solid(Point{a.X + x*i/n, a.Y + y*i/n}.cell()) {
			return false
		}
	}
	return true
}

func abs(x int) int { return max(x, -x) }

// stroll picks a cell to walk to, out of those up to eight steps away.
func (g *Game) stroll(from cell) cell {
	g.field(from)
	for range 32 {
		// xorshift64
		g.dice ^= g.dice << 13
		g.dice ^= g.dice >> 7
		g.dice ^= g.dice << 17
		c := cell{from.x - 8 + int(g.dice%17), from.y - 8 + int(g.dice>>20%17)}
		if !g.solid(c) && c != g.Gate.cell() {
			if d := g.reached[g.index(c)]; d > 0 && d <= 8 {
				return c
			}
		}
	}
	return from
}

const fieldSlots = 8

// Walls are fixed, but the gate opens on the last pickup and closes on
// restart. A field can serve any shade while that obstacle is unchanged.
type distanceField struct {
	goal, gate cell
	closed     bool
	steps      []int
}

// Keep a small ring of recent goals. No searches or cached arrays are
// part of a checkpoint. A clone fills its own cache on demand.
func (g *Game) field(to cell) {
	gate, closed := g.Gate.cell(), len(g.Flies) > 0
	for i := range g.fields {
		f := &g.fields[i]
		if f.steps != nil && f.goal == to && f.gate == gate && f.closed == closed {
			g.reached = f.steps
			return
		}
	}
	f := &g.fields[g.nextField]
	g.nextField = (g.nextField + 1) % len(g.fields)
	if f.steps == nil {
		f.steps = make([]int, len(g.walls))
	}
	f.goal, f.gate, f.closed = to, gate, closed
	g.reached = f.steps
	for i := range g.reached {
		g.reached[i] = -1
	}
	g.reached[g.index(to)] = 0
	g.queue = append(g.queue[:0], to)
	for i := 0; i < len(g.queue); i++ {
		c := g.queue[i]
		for _, n := range [4]cell{{c.x + 1, c.y}, {c.x - 1, c.y}, {c.x, c.y + 1}, {c.x, c.y - 1}} {
			if !g.solid(n) && g.reached[g.index(n)] < 0 {
				g.reached[g.index(n)] = g.reached[g.index(c)] + 1
				g.queue = append(g.queue, n)
			}
		}
	}
}

// toward walks a shade on its way to its goal, from the middle of one cell to
// that of the next, so that it never catches on a corner.
func (g *Game) toward(s *Shade, speed int) {
	g.field(s.goal)
	c := s.At.cell()
	next, best := c, g.reached[g.index(c)]
	for _, n := range [4]cell{{c.x + 1, c.y}, {c.x - 1, c.y}, {c.x, c.y + 1}, {c.x, c.y - 1}} {
		if !g.solid(n) && g.reached[g.index(n)] >= 0 && g.reached[g.index(n)] < best {
			next, best = n, g.reached[g.index(n)]
		}
	}
	to := next.middle()
	if s.Mood == Hunting && next == c {
		to = g.Keeper
	}
	// Turn only in the middle of a cell.
	middle := c.middle()
	if to.X != s.At.X && to.Y != s.At.Y && next != c {
		to = middle
	}
	s.At.X += min(max(to.X-s.At.X, -speed), speed)
	s.At.Y += min(max(to.Y-s.At.Y, -speed), speed)
}
