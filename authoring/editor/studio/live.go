package studio

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"io"
	"math"
	"strconv"
	"strings"

	"github.com/trogonengine/trogon/authoring/editor/extension"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/presentation/ui/style"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

//go:embed live.json
var defaultLive []byte

// LiveChange replaces Studio's built-in settings for a release, or overrides
// them for one project (empty Version). A nil project payload removes the override.
type LiveChange struct {
	Version string
	Data    []byte
}

type liveState struct {
	live     <-chan LiveChange
	base     *extension.Registry
	defaults []byte
	override bool
	colors   map[uint32]uint32
}

type tool struct {
	ID, Label string
	Script    []struct {
		Move []float32
		Snap *float32
	}
}

// Scripts operate only on selected transforms after a click. One script is
// one undo step. Loading a project never runs a shell or a plugin binary.
func (t tool) run(c extension.Context) error {
	if len(c.Selection) == 0 {
		return errors.New("select an object first")
	}
	st, ok := world.StoreOf(c.Document.World())
	if !ok {
		return errors.New("scene has no world store")
	}
	var edits []core.Command
	for _, id := range c.Selection {
		obj, ok := st.Lookup(id)
		if !ok {
			return errors.New("select authored objects")
		}
		tr, ok := st.Get(obj, world.TransformComponentID).(*world.Transform)
		if !ok {
			return errors.New("selection has no transform")
		}
		pos := tr.Position
		for _, op := range t.Script {
			for axis := range pos {
				if op.Snap != nil {
					pos[axis] = float32(math.Round(float64(pos[axis])/float64(*op.Snap)) * float64(*op.Snap))
				} else {
					pos[axis] += op.Move[axis]
				}
				if math.IsInf(float64(pos[axis]), 0) {
					return errors.New("transform out of range")
				}
			}
		}
		edits = append(edits, core.SetField(id, world.TransformComponentID, 1, core.Vec3Value(pos)))
	}
	return c.Document.Edit(t.Label, edits...)
}

func compileLive(data []byte, base *extension.Registry) (*extension.Registry, map[uint32]uint32, error) {
	var pack struct {
		Theme      map[string]string
		Extensions []tool
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&pack); err != nil {
		return nil, nil, err
	}
	if dec.Decode(new(any)) != io.EOF || !bytes.HasPrefix(bytes.TrimSpace(data), []byte("{")) {
		return nil, nil, errors.New("expected one Studio settings object")
	}
	palette := map[string]uint32{"accent": theme.Jade, "selection": theme.Selected, "panel": theme.Rail, "status": theme.Coal, "text": theme.Bright, "muted": theme.Quiet}
	colors := map[uint32]uint32{}
	for key, hex := range pack.Theme {
		token, ok := palette[key]
		value, err := strconv.ParseUint(strings.TrimPrefix(hex, "#"), 16, 24)
		if !ok || err != nil || len(hex) != 7 || hex[0] != '#' {
			return nil, nil, fmt.Errorf("invalid Studio colour %q", key)
		}
		colors[token] = uint32(value)
	}
	commands := new(extension.Registry)
	for _, c := range base.List() {
		if err := commands.Register(c); err != nil {
			return nil, nil, err
		}
	}
	if len(pack.Extensions) > 4 {
		return nil, nil, errors.New("at most four live tools fit in the hierarchy")
	}
	for _, t := range pack.Extensions {
		if len(t.Script) == 0 || len(t.Script) > 32 || strings.TrimSpace(t.Label) == "" || len(t.Label) > 64 {
			return nil, nil, fmt.Errorf("invalid tool %q", t.ID)
		}
		for _, op := range t.Script {
			if op.Snap == nil && len(op.Move) != 3 || op.Snap != nil && (*op.Snap <= 0 || op.Move != nil) {
				return nil, nil, fmt.Errorf("%s needs a move vector or a positive snap step", t.ID)
			}
		}
		if err := commands.Register(extension.Command{ID: t.ID, Label: t.Label, Run: t.run}); err != nil {
			return nil, nil, err
		}
	}
	return commands, colors, nil
}

func (e *studio) initLive() {
	e.base, e.defaults = e.commands, defaultLive
	e.applyLive(LiveChange{})
}

func (e *studio) pollLive() {
	if e.game.host != nil || e.drag != nil || e.design.button {
		return
	}
	select {
	case change, ok := <-e.live:
		if !ok {
			e.live = nil
			return
		}
		e.applyLive(change)
	default:
	}
}

func (e *studio) applyLive(change LiveChange) {
	data := change.Data
	if data == nil {
		data = e.defaults
	}
	commands, colors, err := compileLive(data, e.base)
	if err != nil {
		e.fail(fmt.Errorf("Studio settings unchanged: %w", err))
		e.painted = image.Point{}
		return
	}
	if change.Version != "" {
		e.defaults = data
		if e.override {
			return
		}
	} else {
		e.override = change.Data != nil
	}
	e.commands, e.colors = commands, colors
	e.painted = image.Point{}
}

func (p painter) tint(c uint32) uint32 {
	if p.e != nil {
		return p.e.studioColor(c)
	}
	return c
}

func (p painter) tintColor(c color.NRGBA) color.NRGBA {
	if c.A != 255 {
		return c
	}
	return style.RGB(p.tint(uint32(c.R)<<16 | uint32(c.G)<<8 | uint32(c.B)))
}
