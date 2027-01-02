package plays

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

// Recording is a run of a game from its start, and what must be true at its
// end. A step that waits for something keeps waiting for it, so that a run
// survives small changes to the game, such as another walking speed.
type Recording struct {
	SchemaVersion int              `json:"schema_version"` // 1
	View          [2]int           `json:"view,omitzero"`  // size of the picture, for steps that point
	Steps         []agent.PlayStep `json:"steps"`
	Expect        []agent.PlayTest `json:"expect"`
}

// Encode returns the file of a recording, with a step on each line.
func (r Recording) Encode() ([]byte, error) {
	r.SchemaVersion = 1
	head, err := json.Marshal(struct {
		SchemaVersion int    `json:"schema_version"`
		View          [2]int `json:"view,omitzero"`
	}{1, r.View})
	if err != nil {
		return nil, err
	}
	out := append(head[:len(head)-1], ",\n \"steps\": ["...)
	if out, err = lines(out, r.Steps); err != nil {
		return nil, err
	}
	out = append(out, ",\n \"expect\": ["...)
	if out, err = lines(out, r.Expect); err != nil {
		return nil, err
	}
	return append(out, "}\n"...), nil
}

func lines[T any](out []byte, list []T) ([]byte, error) {
	for i, v := range list {
		if i > 0 {
			out = append(out, ',')
		}
		data, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		out = append(append(out, "\n  "...), data...)
	}
	return append(out, ']'), nil
}

// Load reads a recording.
func Load(path string) (Recording, error) {
	var r Recording
	data, err := os.ReadFile(path)
	if err != nil {
		return r, err
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return r, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	if r.SchemaVersion != 1 {
		return r, fmt.Errorf("%s: schema_version %d, want 1", filepath.Base(path), r.SchemaVersion)
	}
	return r, nil
}

// Play plays r in app, which has started and has run no tick yet, as fast as
// it goes. It returns an error if a step waited in vain or the game does not
// end as expected. Use it in a test with an App that has no window.
func (r Recording) Play(app *core.App) error {
	g, ok := app.Resource[*agent.Playable]()
	if !ok || g == nil || g.Controls == nil || g.See == nil {
		return errors.New("plays: the game sets no agent.Playable")
	}
	if len(r.Expect) == 0 {
		return errors.New("plays: the recording expects nothing")
	}
	in, hands := app.Input(), &Hands{}
	in.Push(core.InputEvent{Kind: core.InputFocus, Source: core.SourceReplay, X: 1})
	for i := range r.Steps {
		if err := r.step(app, g, hands, r.Steps[i]); err != nil {
			return fmt.Errorf("plays: step %d, tick %d: %w", i, app.Clock().Tick(), err)
		}
	}
	var errs []error
	for i := range r.Expect {
		t, err := Compile(&r.Expect[i])
		if err != nil {
			return fmt.Errorf("plays: expect %d: %w", i, err)
		}
		if ok, err := t.Met(g); err != nil || !ok {
			if err == nil {
				err = fmt.Errorf("plays: at the end %s, want %s %s", t.Unmet(), r.Expect[i].Op, r.Expect[i].Value)
			}
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (r Recording) step(app *core.App, g *agent.Playable, hands *Hands, st agent.PlayStep) error {
	if err := Check(g, &st); err != nil {
		return err
	}
	until, err := Compile(st.Until)
	if err != nil {
		return err
	}
	if Skips(&st) {
		if met, err := until.Met(g); err != nil || met {
			return err
		}
	}
	Tune(g, st.Tune)
	for tick := range st.Ticks {
		if err := hands.Press(app.Input(), g.Controls, core.SourceReplay, r.View, &st, tick == 0); err != nil {
			return err
		}
		for from := app.Clock().Tick(); app.Clock().Tick() == from; {
			if err := (core.ManualDriver{}).Step(app); err != nil {
				return err
			}
		}
		if until != nil {
			if met, err := until.Met(g); err != nil || met {
				return err
			}
		}
	}
	if until != nil {
		return errors.New(until.Unmet())
	}
	return nil
}
