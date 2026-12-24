package server

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/netcode"
	"github.com/trogonengine/trogon/netcode/online"
)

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
