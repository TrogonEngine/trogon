package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/network/netcode"
	"github.com/trogonengine/trogon/network/netcode/online"
)

// saver writes saves beside the ticks, one at a time. Its methods are for the
// goroutine that runs the ticks.
type saver struct {
	tasks *core.TaskGroup
	done  chan error
	busy  bool
}

func newSaver() *saver {
	return &saver{tasks: core.NewTaskGroup(context.Background(), "netcode.server", nil), done: make(chan error, 1)}
}

// start begins a save. None may be under way.
func (s *saver) start(write func() error) {
	s.busy = true
	err := s.tasks.Go("save", func(context.Context) error {
		err := errors.New("the save panicked")
		defer func() { s.done <- err }()
		err = write()
		return nil // the ticks report it
	})
	if err != nil {
		s.done <- err
	}
}

// poll reports whether a save has just ended, and how.
func (s *saver) poll() (finished bool, err error) {
	select {
	case err = <-s.done:
		s.busy = false
		return true, err
	default:
		return false, nil
	}
}

// wait ends the save under way, if any, and returns its error.
func (s *saver) wait() error {
	if !s.busy {
		return nil
	}
	s.busy = false
	return <-s.done
}

// Allow for the base64 encoding of a full snapshot and all 256 public keys.
const maxSaveBytes = 6 << 20

type matchFile struct {
	Protocol []byte
	TickRate int
	Match    online.Match
	Keys     []netcode.PublicKey
	Snapshot online.HostSnapshot
}

func saveMatch(path, protocol string, rate int, cfg online.Config, snapshot online.HostSnapshot) error {
	data, err := json.Marshal(matchFile{[]byte(protocol), rate, cfg.Match, cfg.Keys, snapshot})
	if err != nil {
		return err
	}
	return core.WriteFileAtomic(path, data)
}

func resume(path, protocol string, rate int, cfg online.Config, game *online.Game) (uint64, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		// A missing parent would make the first save fail during play.
		_, err = os.Stat(filepath.Dir(path))
		return 0, err
	}
	if err != nil {
		return 0, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxSaveBytes+1))
	if err != nil {
		return 0, err
	}
	if len(data) > maxSaveBytes {
		return 0, errors.New("save exceeds size limit")
	}
	var file matchFile
	if err := json.Unmarshal(data, &file); err != nil {
		return 0, err
	}
	if string(file.Protocol) != protocol || file.TickRate != rate || file.Match != cfg.Match || !slices.Equal(file.Keys, cfg.Keys) {
		return 0, errors.New("save belongs to a different protocol, tick rate, match or roster")
	}
	if err := game.ResumeHost(file.Snapshot); err != nil {
		return 0, err
	}
	return file.Snapshot.Boundary.Tick, nil
}
