package game

import (
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/core/contracts/world"
)

type modSave struct {
	Journal json.RawMessage `json:"journal"`
	Patrols json.RawMessage `json:"patrols"`
	Speed   float64         `json:"speed"`
	Reach   float64         `json:"reach"`
}

// SaveMods is the mod-specific chunk of a save. The game owns the level,
// player, beacon state, simulation clock and input. Call between ticks.
func (g *Game) SaveMods() ([]byte, error) {
	if g.Journal == nil {
		return nil, errors.New("mod gameplay is inactive")
	}
	journal, err := g.Journal.Save()
	if err != nil {
		return nil, err
	}
	patrols, err := g.Patrols.Save()
	if err != nil {
		return nil, err
	}
	return json.Marshal(modSave{Journal: journal, Patrols: patrols, Speed: g.rules.values["speed"], Reach: g.rules.values["reach"]})
}

// RestoreMods checks the entire chunk before committing. Call after loading
// player position and beacon state, so standing in a place or next to an NPC
// doesn't cause a spurious arrival when play resumes.
func (g *Game) RestoreMods(data []byte) error {
	if g.Journal == nil {
		return errors.New("mod gameplay is inactive")
	}
	if len(data) > 18<<20 {
		return errors.New("mod save exceeds 18 MiB")
	}
	var chunk modSave
	if err := jsonv2.Unmarshal(data, &chunk, jsonv2.RejectUnknownMembers(true)); err != nil {
		return err
	}
	fields := ModAPI()["tick"]
	for name, v := range map[string]float64{"speed": chunk.Speed, "reach": chunk.Reach} {
		if v < fields[name].Min || v > fields[name].Max {
			return errors.New("invalid saved player settings")
		}
	}
	store, ok := world.StoreOf(g.World)
	if !ok {
		return errors.New("missing game world")
	}
	player, ok := store.Get(g.Player, world.TransformComponentID).(*world.Transform)
	if !ok {
		return errors.New("missing player transform")
	}
	transforms := make([]*world.Transform, len(g.Walkers))
	for i, w := range g.Walkers {
		tr, ok := store.Get(w.Entity, world.TransformComponentID).(*world.Transform)
		if !ok {
			return errors.New("missing walker transform")
		}
		transforms[i] = tr
	}

	plane, err := patrolMap()
	if err != nil {
		return err
	}
	patrols, err := plane.New(g.rules.manager)
	if err != nil {
		return err
	}
	if err = patrols.Restore(chunk.Patrols); err != nil {
		return err
	}
	// Journal.Restore is atomic and is the last operation that can fail.
	if err = g.Journal.Restore(chunk.Journal); err != nil {
		return err
	}
	g.Patrols, g.rules.patrols = patrols, patrols
	g.rules.values["speed"], g.rules.values["reach"] = chunk.Speed, chunk.Reach
	g.rules.values["lit"] = 0
	for _, lit := range g.Lit {
		if lit {
			g.rules.values["lit"]++
		}
	}
	for i := range g.Places {
		p := &g.Places[i]
		p.inside = player.Position.Sub(p.position).Len() <= float32(p.Location.Radius)
	}
	for i, tr := range transforms {
		a := g.Patrols.At(i)
		tr.Position = mgl32.Vec3{float32(a.X), float32(a.Y), float32(a.Z)}
		g.Walkers[i].inside = player.Position.Sub(tr.Position).Len() <= float32(a.Radius)+.5
	}
	return nil
}
