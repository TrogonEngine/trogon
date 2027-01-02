package preview

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"strings"
	"unicode/utf8"

	"github.com/trogonengine/trogon/authoring/editor/internal/framepipe"
	"github.com/trogonengine/trogon/authoring/editor/preview/control"
	"github.com/trogonengine/trogon/foundation/core"
)

// StateTransfer describes an in-memory handoff between two builds in a
// single Play session. The game owns the schema, encoding and validation.
type StateTransfer struct {
	// Schema names the exact meaning and encoding of the data, in 1–255
	// UTF-8 bytes without NUL. Change it when that contract changes.
	Schema string
	// Capture runs between frames. Leave the running game unmodified.
	Capture func() ([]byte, error)
	// Restore runs after app.Start and before the new game's first frame.
	// Decode into temporary values, validate them, then publish.
	Restore func([]byte) error
	// Upgrade is optional and runs only for a different source schema.
	// Return data for Schema, or an error for an unsupported change.
	Upgrade func(from string, data []byte) ([]byte, error)
}

const maxPayload = 1 << 20

// RunWithState opts into whole-game reloads with up to 1 MiB of transient
// game data. A failed handoff leaves the previous game active.
func RunWithState(app *core.App, draw func(*image.RGBA) error, state StateTransfer, workers ...control.Worker) error {
	if !validSchema(state.Schema) || state.Capture == nil || state.Restore == nil {
		return errors.New("preview: state transfer needs a valid schema, Capture and Restore")
	}
	return run(app, draw, &framepipe.State{Capture: state.capture, Restore: state.restore}, workers...)
}

func validSchema(s string) bool {
	return len(s) > 0 && len(s) <= 255 && utf8.ValidString(s) && !strings.ContainsRune(s, 0)
}

func (s StateTransfer) capture() (data []byte, err error) {
	// This is the accepted game. Report a bad callback without tearing down
	// the process or disturbing the next frame's protocol.
	defer func() {
		if v := recover(); v != nil {
			data, err = nil, fmt.Errorf("capture panic: %v", v)
		}
	}()
	payload, err := s.Capture()
	if err != nil {
		return nil, err
	}
	if len(payload) > maxPayload {
		return nil, errors.New("capture exceeds 1 MiB")
	}
	return append([]byte(s.Schema+"\x00"), payload...), nil
}

func (s StateTransfer) restore(data []byte) error {
	schema, payload, ok := bytes.Cut(data, []byte{0})
	from := string(schema)
	if !ok || !validSchema(from) || len(payload) > maxPayload {
		return errors.New("preview: invalid state checkpoint")
	}
	if from != s.Schema {
		if s.Upgrade == nil {
			return fmt.Errorf("preview: incompatible state schema %q for %q", from, s.Schema)
		}
		upgraded, err := s.Upgrade(from, payload)
		if err != nil {
			return fmt.Errorf("preview: upgrade state from %q: %w", from, err)
		}
		if len(upgraded) > maxPayload {
			return errors.New("preview: upgraded state exceeds 1 MiB")
		}
		payload = upgraded
	}
	if err := s.Restore(payload); err != nil {
		return fmt.Errorf("preview: restore state: %w", err)
	}
	return nil
}
