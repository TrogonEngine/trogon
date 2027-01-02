package game

import (
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/saves"
)

// autosaveEvery is the play time between two saves by the game itself.
const autosaveEvery = time.Minute

// SaveConfig says where the saves are: in dir, or in the player's folder if
// dir is empty. Raise Schema when checkpoint changes.
func SaveConfig(dir string) saves.Config {
	// The module path names the player's folder for this game. Players lose
	// sight of their saves if it changes after a release.
	app := strings.ReplaceAll("github.com/trogonengine/trogon/cmd/newgame/template", "/", ".")
	return saves.Config{App: app, Dir: dir, Schema: 1, MaxPayload: maxModSave + 2<<20}
}

type checkpoint struct {
	Player  []float32       `json:"player"`
	Beacons []bool          `json:"beacons"`
	Mods    json.RawMessage `json:"mods"`
}

// Elapsed includes time spent in previous sessions of the current save.
func (g *Game) Elapsed() float64 {
	if g.rate <= 0 {
		return 0
	}
	return float64(g.ticks) / float64(g.rate)
}

// loadSlot continues the save in SaveSlot, if there is one. Init calls it.
func (g *Game) loadSlot(app *core.App) error {
	if g.Journal == nil {
		return errors.New("saves require the mod runtime")
	}
	g.saves = app.MustResource[*saves.Plugin]()
	load := g.saves.Store().Load
	if g.LoadBackup {
		load = g.saves.Store().LoadBackup
	}
	save, err := load(g.SaveSlot)
	if errors.Is(err, saves.ErrMissing) && !g.LoadBackup {
		return nil
	}
	if d, ok := errors.AsType[*saves.DamagedError](err); ok && d.Backup != nil {
		return fmt.Errorf("%w; start with -backup to load it", err)
	}
	if err != nil {
		return err
	}
	if err = g.decode(save.Payload); err != nil {
		return err
	}
	g.savedAt = g.ticks
	slog.Info("resumed game", "slot", g.SaveSlot, "tick", g.ticks)
	return nil
}

// decode continues from what encode returned. It changes nothing if it fails.
func (g *Game) decode(data []byte) error {
	var snap checkpoint
	if err := jsonv2.Unmarshal(data, &snap, jsonv2.RejectUnknownMembers(true)); err != nil {
		return err
	}
	if len(snap.Player) != 3 || len(snap.Beacons) != len(g.Lit) {
		return errors.New("save does not match the level")
	}
	at := mgl32.Vec3(snap.Player)
	for _, v := range at {
		if !(math.Abs(float64(v)) <= 1e6) {
			return errors.New("invalid saved player location")
		}
	}
	if !g.clear(at, at) {
		return errors.New("invalid saved player location")
	}
	store, _ := world.StoreOf(g.World)
	tr := store.Get(g.Player, world.TransformComponentID).(*world.Transform)
	original, lit := tr.Position, g.Lit
	tr.Position, g.Lit = at, snap.Beacons
	if err := g.RestoreMods(snap.Mods); err != nil {
		tr.Position, g.Lit = original, lit
		return fmt.Errorf("load saved session: %w", err)
	}
	_ = store.Teleport(g.Player)
	return nil
}

// encode returns the game between ticks.
func (g *Game) encode() ([]byte, error) {
	mods, err := g.SaveMods()
	if err != nil {
		return nil, err
	}
	if len(mods) > maxModSave {
		return nil, errors.New("save exceeds the slot budget")
	}
	return json.Marshal(checkpoint{g.checkpointPosition[:], g.Lit, mods})
}

// snapshot encodes the game between ticks. ok is false when there is nothing
// to save: before the first tick, and once the player is defeated, whom
// nothing revives. The last save, in which they live, stays then.
func (g *Game) snapshot() (meta saves.Meta, payload []byte, ok bool, err error) {
	if g.saves == nil || !g.played || !g.alive(playerID) {
		return meta, nil, false, nil
	}
	payload, err = g.encode()
	lit := len(slices.DeleteFunc(slices.Clone(g.Lit), func(lit bool) bool { return !lit }))
	return saves.Meta{
		Name:   fmt.Sprintf("%d of %d beacons", lit, len(g.Lit)),
		Played: time.Duration(g.Elapsed() * float64(time.Second)),
	}, payload, err == nil, err
}

// autosave runs once per frame. The disk works beside the game.
func (g *Game) autosave(*core.SystemCtx) {
	if g.saves == nil || g.saving || float64(g.ticks-g.savedAt) < autosaveEvery.Seconds()*float64(g.rate) {
		return
	}
	g.savedAt = g.ticks
	meta, payload, ok, err := g.snapshot()
	if ok {
		g.saving = true
		err = g.saves.Do(func(s *saves.Store) error {
			_, err := s.Save(saves.Autosave, meta, payload)
			return err
		}, func(err error) {
			g.saving = false
			if err != nil {
				slog.Warn("autosave", "error", err)
			}
		})
	}
	if err != nil {
		slog.Warn("autosave", "error", err)
	}
}

// Shutdown runs after the simulation stops, before the saves are closed.
func (g *Game) Shutdown(*core.App) error {
	// Trogon releases world stores before plugin shutdown. The final fixed
	// tick captured the player alongside the mod simulation.
	meta, payload, ok, err := g.snapshot()
	if err != nil || !ok {
		return err
	}
	if _, err := g.saves.Store().Save(g.SaveSlot, meta, payload); err != nil {
		return err
	}
	slog.Info("saved game", "slot", g.SaveSlot, "tick", g.ticks)
	return nil
}
