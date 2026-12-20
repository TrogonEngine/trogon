package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/worlds/life"
)

func scheduled(t *testing.T, opts life.Options) *game {
	t.Helper()
	residents, err := readSchedule("scenes/schedule.json")
	if err != nil {
		t.Fatal(err)
	}
	g, err := newCampaign(12, opts, residents)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func TestTwoDays(t *testing.T) {
	g := scheduled(t, life.Options{Routines: true})
	home, work := g.net.Landmarks[0].Cell, g.net.Landmarks[1].Cell
	for day := range 2 {
		actor, _ := g.town.Lookup("NIA")
		if actor.Position != home || working(actor) || !actor.Travelling || activity(actor) != "to landmark/0" {
			t.Fatal(day, actor)
		}
		for _, station := range g.net.Route(home, work)[1:] {
			g.town.Step(1)
			actor, _ = g.town.Lookup("NIA")
			if working(actor) || actor.Position != station {
				t.Fatal(day, "activity during travel", actor)
			}
		}
		g.town.Step(1)
		actor, _ = g.town.Lookup("NIA")
		if !working(actor) || actor.Position != work || activity(actor) != "post" {
			t.Fatal(day, "never arrived", actor)
		}
		g.town.Advance(uint32(16*3600 - g.town.Time()%life.Day))
		actor, _ = g.town.Lookup("NIA")
		if actor.Activity != "break" || working(actor) {
			t.Fatal(day, actor)
		}
		g.town.Advance(3 * 3600)
		actor, _ = g.town.Lookup("NIA")
		if actor.Activity != "rest" || actor.Position != home {
			t.Fatal(day, actor)
		}
		g.town.Advance(13 * 3600)
	}
}

func TestScheduleDiagnostics(t *testing.T) {
	for _, item := range []struct{ at, place, want string }{{"25:10", "home", "25:10"}, {"08:22", "nowhere", "nowhere"}, {"11:15", "", "destination"}} {
		path := filepath.Join(t.TempDir(), "schedule.json")
		input := fmt.Sprintf(`[{"id":"TOM","shifts":[{"at":%q,"activity":"work","place":%q}]}]`, item.at, item.place)
		if err := os.WriteFile(path, []byte(input), 0600); err != nil {
			t.Fatal(err)
		}
		people, err := readSchedule(path)
		if err == nil {
			_, err = newCampaign(12, allOptions, people)
		}
		if err == nil || !strings.Contains(err.Error(), item.want) || !strings.Contains(err.Error(), "TOM") {
			t.Fatal(item, err)
		}
	}
}

func TestRoamingAndClosedGates(t *testing.T) {
	opts := life.Options{Roaming: true}
	g := scheduled(t, opts)
	a := playerAgent{game: g}
	for _, l := range g.net.Landmarks[1:] {
		if _, err := a.perform(action{Op: "close", Target: l.Name}); err != nil {
			t.Fatal(err)
		}
	}
	g.town.Advance(240)
	actor, _ := g.town.Lookup("NIA")
	if actor.Position != g.player || g.walkTo("landmark/1") == nil {
		t.Fatal("closed gate crossed")
	}
	other := scheduled(t, opts)
	if err := other.decode(encoded(t, g)); err != nil {
		t.Fatal(err)
	}
	if other.walkTo("landmark/1") == nil {
		t.Fatal("gate lost on restore")
	}
	for _, l := range g.net.Landmarks[1:3] {
		for _, copy := range []*game{g, other} {
			if err := copy.town.SetRoadBlocked(l.Cell, false); err != nil {
				t.Fatal(err)
			}
		}
	}
	visited := map[cell]bool{}
	for range 1200 {
		g.town.Step(1)
		other.town.Step(1)
		actor, _ = g.town.Lookup("NIA")
		b, _ := other.town.Lookup("NIA")
		dx, dz := actor.Position.X-actor.Previous.X, actor.Position.Z-actor.Previous.Z
		if dx*dx+dz*dz > 1 || g.town.RoadBlocked(actor.Position) || !g.net.Road(actor.Position) || actor != b {
			t.Fatal("invalid or divergent move", actor, b)
		}
		for _, l := range g.net.Landmarks[1:] {
			if actor.Position == l.Cell {
				visited[l.Cell] = true
			}
		}
	}
	if len(visited) != 2 {
		t.Fatal("did not explore both open locations", visited)
	}
}

func TestWarningDuringShiftChange(t *testing.T) {
	opts := life.Options{Routines: true}
	g := scheduled(t, opts)
	g.town.Advance(4*3600 - 10)
	nia, _ := g.town.Lookup("NIA")
	g.player, g.previous = nia.Position, nia.Position
	g.warnNearby()
	nia, _ = g.town.Lookup("NIA")
	far, _ := g.town.Lookup("TOM")
	if nia.Activity != "shelter" || far.Activity == "shelter" {
		t.Fatal(nia, far)
	}
	g.town.Advance(30)
	other := scheduled(t, opts)
	if err := other.decode(encoded(t, g)); err != nil {
		t.Fatal(err)
	}
	for range 180 {
		g.town.Step(1)
		other.town.Step(1)
	}
	nia, _ = other.town.Lookup("NIA")
	if nia.Activity != "lunch" || nia.Travelling || !bytes.Equal(encoded(t, other), encoded(t, g)) {
		t.Fatal("missed new shift", nia)
	}
}

func TestLetterJournal(t *testing.T) {
	for _, roam := range []bool{false, true} {
		opts := life.Options{Errands: true, Roaming: roam}
		g := start(t, opts)
		if err := g.offer(); err != nil {
			t.Fatal(err)
		}
		if err := g.decide(false); err != nil || len(g.town.Errands()) != 0 {
			t.Fatal("refused letter became active", err)
		}
		if err := g.offer(); err != nil {
			t.Fatal(err)
		}
		if err := g.decide(true); err != nil {
			t.Fatal(err)
		}
		resumed := start(t, opts)
		if err := resumed.decode(encoded(t, g)); err != nil {
			t.Fatal(err)
		}
		job, _ := resumed.active()
		if resumed.town.DeliverNear(job, resumed.player) == nil {
			t.Fatal("delivered from a distance")
		}
		for range 12 {
			if err := resumed.walkTo(job.To); err != nil {
				t.Fatal(err)
			}
			resumed.talk()
			if resumed.rewards == 1 {
				break
			}
		}
		if resumed.rewards != 1 || resumed.town.DeliverNear(job, resumed.player) == nil {
			t.Fatal("wrong reward")
		}
		issuer, _ := resumed.town.Lookup(job.From)
		if _, err := resumed.town.Offer(job.From, issuer.Position); err == nil || !strings.Contains(err.Error(), "closed today") {
			t.Fatal("repeat", err)
		}
		if len(resumed.journal) != 3 || resumed.journal[0].Event != "declined" || resumed.journal[2].Event != "delivered" {
			t.Fatal(resumed.journal)
		}
	}
}

func TestLetterUnavailableAndAbandon(t *testing.T) {
	g := start(t, life.Options{Errands: true})
	if err := g.offer(); err != nil {
		t.Fatal(err)
	}
	for _, l := range g.net.Landmarks[1:] {
		if err := g.town.SetRoadBlocked(l.Cell, true); err != nil {
			t.Fatal(err)
		}
	}
	if err := g.decide(true); err == nil || !strings.Contains(err.Error(), "no eligible") {
		t.Fatal(err)
	}
	for _, l := range g.net.Landmarks[1:] {
		if err := g.town.SetRoadBlocked(l.Cell, false); err != nil {
			t.Fatal(err)
		}
	}
	g.talk()
	if err := g.abandon(); err != nil {
		t.Fatal(err)
	}
	if _, ok := g.active(); ok || g.rewards != 0 || g.journal[1].Event != "abandoned" {
		t.Fatal("abandoned delivery was paid")
	}
}

func TestOffscreenCampaign(t *testing.T) {
	a, b := scheduled(t, allOptions), scheduled(t, allOptions)
	for _, g := range []*game{a, b} {
		g.talk()
		g.drop()
		if err := g.walkTo("landmark/1"); err != nil {
			t.Fatal(err)
		}
		g.town.SetRegion(g.visibleRegion())
	}
	a.wait()
	for range 4 * 3600 {
		b.town.Advance(1)
	}
	for _, g := range []*game{a, b} {
		if err := g.walkTo("hub"); err != nil {
			t.Fatal(err)
		}
		g.town.SetRegion(g.visibleRegion())
	}
	if !slices.Equal(a.town.Errands(), b.town.Errands()) || !bytes.Equal(encoded(t, a), encoded(t, b)) {
		t.Fatal("offscreen time diverged")
	}
}

func BenchmarkDay(b *testing.B) {
	for _, count := range []int{100, 1000} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			people := make([]life.Resident, count)
			for i := range people {
				people[i] = cast[1]
				people[i].ID = fmt.Sprintf("resident-%04d", i)
			}
			g, err := newCampaign(12, life.Options{Routines: true}, people)
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				g.town.Advance(life.Day)
			}
		})
	}
}

// Walkers start at different homes and independently pick their next stop.
// Time one simulated minute including initial searches.
func BenchmarkRoamingMinute(b *testing.B) {
	for _, count := range []int{100, 1000} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			people := make([]life.Resident, count)
			for i := range people {
				people[i] = life.Resident{ID: fmt.Sprintf("walker-%04d", i), Home: cast[i%len(cast)].Home, RestSeconds: uint16(5 + i%30)}
			}
			g, err := newCampaign(12, life.Options{Roaming: true}, people)
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				g.town.Advance(60)
			}
		})
	}
}
