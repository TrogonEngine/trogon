package main

import (
	"math"
	"time"

	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/state"
)

// dive is the game: some numbers that change. The screens know them by the
// names in data, and follow the signals.
type dive struct {
	time time.Duration

	air, power, depth, heading, card state.Signal[float64]

	near     state.Signal[bool]
	contacts state.Signal[screen.Items]
}

func newDive() *dive {
	d := &dive{
		air: state.NewSignal(1.0), power: state.NewSignal(1.0), depth: state.NewSignal(0.0),
		heading: state.NewSignal(0.0), card: state.NewSignal(0.0), near: state.NewSignal(false), contacts: state.NewSignal(screen.Items{}),
	}
	d.step(0)
	return d
}

func (d *dive) step(dt time.Duration) {
	d.time += dt
	t := d.time.Seconds()
	d.air.Set(math.Max(0, .92-math.Mod(t, 90)/90))
	d.power.Set(.55 + .3*math.Sin(t/7))
	d.depth.Set(math.Round((34.2+4*math.Sin(t/9))*10) / 10)
	heading := math.Mod(38+30*math.Sin(t/5)+360, 360)
	d.heading.Set(heading)
	d.card.Set(-heading) // the card turns the other way
	d.near.Set(math.Mod(t, 12) < 8)
	d.contacts.Set(screen.Items{
		{"x": .55 * math.Sin(t/11), "y": -.5},
		{"x": -.4, "y": .3 + .2*math.Cos(t/6)},
		{"x": .7, "y": .25 * math.Sin(t/8)},
	})
}

func (d *dive) data(actions map[string]func()) screen.Data {
	return screen.Data{Actions: actions, Values: map[string]any{
		"dive.air": d.air, "dive.power": d.power, "dive.depth": d.depth, "dive.heading": d.heading, "dive.card": d.card,
		"dive.near": d.near, "dive.contacts": d.contacts,
	}}
}
