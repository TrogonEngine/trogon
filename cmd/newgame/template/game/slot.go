package game

import (
	"crypto/sha256"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"path/filepath"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/world"
)

const maxSlot = maxModSave + 2<<20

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

func readSlot(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxSlot {
		return nil, fmt.Errorf("expected a regular save of at most %d MiB", maxSlot>>20)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxSlot+1))
	if len(b) > maxSlot {
		return nil, errors.New("oversized save")
	}
	return b, err
}

// createSlot makes the temporary file that becomes the save at path.
func createSlot(path string) (*os.File, error) {
	return os.CreateTemp(filepath.Dir(path), ".ferry-save-*")
}

// publish moves the finished file at from to path, where no file may be yet.
// It reserves the name first instead of making a hard link, which FAT and
// exFAT do not have.
func publish(from, path string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if err = f.Close(); err == nil {
		err = os.Rename(from, path)
	}
	if err != nil {
		return errors.Join(err, os.Remove(path))
	}
	return nil
}

// Called once during initialization, before starting the simulation.
func (g *Game) loadSlot() error {
	if g.Journal == nil {
		return errors.New("-save requires the mod runtime")
	}
	// Shutdown writes a new file beside the save. Find out now whether it
	// can, while the player has no progress to lose.
	f, err := createSlot(g.SavePath)
	if err != nil {
		return fmt.Errorf("cannot save to %s: %w", g.SavePath, err)
	}
	if err := errors.Join(f.Close(), os.Remove(f.Name())); err != nil {
		return err
	}
	data, err := readSlot(g.SavePath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(data) == 0 {
		// The first save was cut short after it reserved the name.
		g.slotHash = sha256.Sum256(nil)
		return nil
	}
	var snap checkpoint
	if err = jsonv2.Unmarshal(data, &snap, jsonv2.RejectUnknownMembers(true)); err != nil {
		return err
	}
	if len(snap.Player) != 3 || len(snap.Beacons) != len(g.Lit) {
		return errors.New("save does not match the level")
	}
	at := mgl32.Vec3(snap.Player)
	if !(math.Abs(float64(at[0])) <= 1e6 && math.Abs(float64(at[2])) <= 1e6 && (at[1] == 0 || at[1] == 3)) || !g.clear(at, at) {
		return errors.New("invalid saved player location")
	}
	store, _ := world.StoreOf(g.World)
	tr := store.Get(g.Player, world.TransformComponentID).(*world.Transform)
	original, lit := tr.Position, g.Lit
	tr.Position, g.Lit = at, snap.Beacons
	if err = g.RestoreMods(snap.Mods); err != nil {
		tr.Position, g.Lit = original, lit
		return fmt.Errorf("load saved session: %w", err)
	}
	_ = store.Teleport(g.Player)
	g.slotHash = sha256.Sum256(data)
	slog.Info("resumed game", "tick", g.ticks)
	return nil
}

// Shutdown runs after the simulation stops, before the mod manager closes.
// Skip failed starts. Never replace an unreadable or externally modified slot.
func (g *Game) Shutdown(*core.App) error {
	if g.SavePath == "" || !g.played {
		return nil
	}
	if !g.alive(playerID) {
		// Nothing revives the player: keep the last save, in which they live.
		slog.Info("kept the last save, the player was defeated", "tick", g.ticks)
		return nil
	}
	mods, err := g.SaveMods()
	if err != nil {
		return err
	}
	// Trogon releases world stores before plugin shutdown. The final
	// fixed tick captured the player alongside the mod simulation.
	data, err := json.Marshal(checkpoint{g.checkpointPosition[:], g.Lit, mods})
	if err != nil {
		return err
	}
	if len(data) > maxSlot || len(mods) > maxModSave {
		return errors.New("save exceeds the slot budget")
	}
	f, err := createSlot(g.SavePath)
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	existing, err := readSlot(g.SavePath)
	if errors.Is(err, os.ErrNotExist) && g.slotHash == ([32]byte{}) {
		err = publish(f.Name(), g.SavePath)
	} else if err == nil && sha256.Sum256(existing) == g.slotHash {
		err = os.Rename(f.Name(), g.SavePath)
	} else {
		return errors.New("save changed during play, refusing to replace it")
	}
	if err != nil {
		return err
	}
	slog.Info("saved game", "tick", g.ticks)
	return nil
}
