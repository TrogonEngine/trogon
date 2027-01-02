package starter

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/trogonengine/trogon/actors/animation/entity"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/content/mods/scripting"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Durable marks contain the portable component snapshot. The richer
// closures used by play.back and play.try stay in the running game.
const (
	checkpointMagic = "Trogon standalone checkpoint\n"
	checkpointLimit = 32 << 20
)

type checkpointPaths struct{ input, output string }

type checkpointSession struct {
	output string
	resume *componentMark
	last   [sha256.Size]byte // only replace the file we loaded or last wrote
}

type componentMark struct {
	Scene, World, Mark string
	SceneDigest        [sha256.Size]byte
	Tick, Seed         uint64
	TickRate           int
	Pitch              float32
	PitchSet           bool
	data               []byte
}

func (p checkpointPaths) open(attached, preview bool) (*checkpointSession, error) {
	if p.input == "" && p.output == "" {
		return nil, nil
	}
	if preview {
		return nil, errors.New("standalone checkpoints cannot replace a Studio preview")
	}
	if p.output != "" && !attached {
		return nil, errors.New("-checkpoint-out requires -agent")
	}
	s := &checkpointSession{}
	var err error
	if p.output != "" {
		if s.output, err = filepath.Abs(p.output); err != nil {
			return nil, err
		}
	}
	if p.input != "" {
		in, err := filepath.Abs(p.input)
		if err != nil {
			return nil, err
		}
		data, err := readMarkFile(in)
		if err != nil {
			return nil, err
		}
		if s.resume, err = parseMark(data); err != nil {
			return nil, err
		}
		if in == s.output {
			s.last = sha256.Sum256(data)
		}
	}
	return s, nil
}

func readMarkFile(name string) ([]byte, error) {
	info, err := os.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > checkpointLimit {
		return nil, errors.New("checkpoint must be a regular file up to 32 MiB")
	}
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, checkpointLimit+1))
	if err == nil && len(data) > checkpointLimit {
		err = errors.New("checkpoint exceeds 32 MiB")
	}
	return data, err
}

func parseMark(data []byte) (*componentMark, error) {
	if len(data) < len(checkpointMagic)+sha256.Size || !bytes.HasPrefix(data, []byte(checkpointMagic)) {
		return nil, errors.New("not a standalone checkpoint")
	}
	body := data[:len(data)-sha256.Size]
	if sha256.Sum256(body) != [sha256.Size]byte(data[len(body):]) {
		return nil, errors.New("checkpoint checksum mismatch")
	}
	header, snapshot, ok := bytes.Cut(body[len(checkpointMagic):], []byte{'\n'})
	var m componentMark
	if !ok || len(header) > 16<<10 || json.Unmarshal(header, &m) != nil || !fs.ValidPath(m.Scene) ||
		strings.Contains(m.Scene, "\\") || !strings.HasSuffix(m.Scene, ".scene") ||
		m.Tick > 1<<63-1 || m.TickRate < 1 || m.Pitch < -maxPitch || m.Pitch > maxPitch {
		return nil, errors.New("invalid checkpoint metadata")
	}
	m.data = snapshot
	return &m, nil
}

// Only hash source scenes when checkpointing is explicitly enabled. Never
// associate a running world with a newer, manually edited scene file.
func (g *game) sourceDigest(name string, clips []string) ([sha256.Size]byte, error) {
	var digest [sha256.Size]byte
	if g.checkpoint == nil {
		return digest, nil
	}
	f, err := os.OpenInRoot(g.root, name)
	if err != nil {
		return digest, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return digest, err
	}
	for _, clip := range clips {
		file, err := os.OpenInRoot(g.root, filepath.Join("animations", clip+".clip"))
		if err != nil {
			return digest, err
		}
		h.Write([]byte{0})
		io.WriteString(h, clip)
		h.Write([]byte{0})
		n, err := io.Copy(h, io.LimitReader(file, entity.MaxBytes+1))
		file.Close()
		if err != nil {
			return digest, err
		}
		if n > entity.MaxBytes {
			return digest, fmt.Errorf("animation %q exceeds 8 MiB", clip)
		}
	}
	h.Sum(digest[:0])
	return digest, nil
}

func (g *game) saveCheckpoint(id string) error {
	s := g.checkpoint
	if s == nil || s.output == "" {
		return errors.New("standalone checkpoint output is disabled")
	}
	w := g.world
	if w == nil || !w.Alive() || g.covered() {
		return errors.New("a standalone checkpoint needs an active scene with menus closed")
	}
	if b, ok := w.Resource[*scripting.Bindings](); ok && b.StateDigest() != new(scripting.Bindings).StateDigest() {
		return errors.New("standalone checkpoints cannot preserve private script state")
	}
	st, ok := world.StoreOf(w)
	if !ok {
		return errors.New("no live component store")
	}
	animations, _ := w.Resource[*entity.Player]()
	digest, err := g.sourceDigest(g.scene, animations.Names())
	if err != nil {
		return err
	}
	if digest != g.sceneDigest {
		return errors.New("the saved scene or a linked animation changed since this world opened")
	}
	m := componentMark{
		Scene: g.scene, World: w.Name(), Mark: id, SceneDigest: g.sceneDigest,
		Tick: w.Tick(), TickRate: w.App().Clock().TickRate(), Seed: w.Seed(),
		Pitch: g.walk.pitch, PitchSet: g.walk.set,
	}
	header, err := json.Marshal(m)
	if err != nil {
		return err
	}
	data := append([]byte(checkpointMagic), header...)
	data = append(data, '\n')
	start := len(data)
	data = world.AppendWorld(data, st, core.SnapshotPersist)
	if len(header) > 16<<10 || len(data)+sha256.Size > checkpointLimit {
		return errors.New("checkpoint exceeds the size limit")
	}
	if err := world.CheckWorld(st.Types(), data[start:], core.SnapshotPersist); err != nil {
		return err
	}
	sum := sha256.Sum256(data)
	data = append(data, sum[:]...)
	if err := core.WriteFileAtomicChecked(s.output, data, func() error {
		old, err := readMarkFile(s.output)
		if errors.Is(err, fs.ErrNotExist) && s.last == [sha256.Size]byte{} {
			return nil
		}
		if err != nil {
			return err
		}
		if sha256.Sum256(old) != s.last {
			return errors.New("checkpoint output already exists or changed externally. Choose a new file")
		}
		return nil
	}); err != nil {
		return err
	}
	s.last = sha256.Sum256(data)
	return nil
}

// Called only as part of App.Start. Decode into an empty world and
// publish the world and clock together after validation succeeds.
func (g *game) resumeCheckpoint(a *core.App, scene *project.Saved) error {
	m := g.checkpoint.resume
	if m.World != project.PlayWorld(scene.GUID) || m.Scene != g.scene || m.SceneDigest != g.sceneDigest || m.TickRate != a.Clock().TickRate() {
		return errors.New("checkpoint does not match the saved scene or tick rate")
	}
	for _, other := range a.Worlds() {
		if other.Mode() == core.WorldPlay && !other.StepOnly() {
			return errors.New("multiple scenes share the game clock")
		}
	}
	w, err := a.CreateWorld(core.WorldConfig{Name: m.World, Mode: core.WorldPlay, Seed: m.Seed})
	if err != nil {
		return err
	}
	st, _ := world.StoreOf(w)
	if err := world.LoadWorld(st, m.data, core.SnapshotPersist); err != nil {
		return errors.Join(fmt.Errorf("checkpoint: %w", err), a.DestroyWorld(w))
	}
	if err := scene.BindAnimations(w); err != nil {
		return errors.Join(err, a.DestroyWorld(w))
	}
	g.world = w
	g.walk.pitch, g.walk.set = m.Pitch, m.PitchSet
	a.Clock().Restore(m.Tick)
	return nil
}
