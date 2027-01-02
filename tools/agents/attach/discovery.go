package attach

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
)

// Runtime is published only for a host explicitly shared by this user.
// Directory stays local to the bridge and is never a tool argument.
type Runtime struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Directory string `json:"-"`
}

type registration struct {
	Name      string
	Directory string
}

func runtimeIndex() (string, error) {
	base, err := os.UserCacheDir()
	return filepath.Join(base, "Trogon", "runtimes"), err
}

func directoryID(dir string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(dir)))[:16] }

// Register returns a cleanup function for the lifetime of the host.
func Register(dir, name string) (func(), error) {
	index, err := runtimeIndex()
	if err != nil {
		return nil, err
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if err = os.MkdirAll(index, 0700); err != nil {
		return nil, err
	}
	file := filepath.Join(index, directoryID(abs)+".json")
	b, err := json.Marshal(registration{name, abs})
	if err != nil {
		return nil, err
	}
	if err = core.WriteFileAtomic(file, b); err != nil {
		return nil, err
	}
	return func() { _ = os.Remove(file) }, nil
}

// Runtimes only consults this user's explicit registrations. A crashed
// game's socket can survive its process, so verify liveness before listing.
func Runtimes() []Runtime {
	out := []Runtime{}
	index, err := runtimeIndex()
	if err != nil {
		return out
	}
	entries, _ := os.ReadDir(index)
	for _, e := range entries {
		if !e.Type().IsRegular() || filepath.Ext(e.Name()) != ".json" {
			continue
		}
		info, err := e.Info()
		if err != nil || info.Size() > 8192 {
			continue
		}
		b, err := os.ReadFile(filepath.Join(index, e.Name()))
		var item registration
		if err != nil || json.Unmarshal(b, &item) != nil || !filepath.IsAbs(item.Directory) {
			continue
		}
		id := directoryID(item.Directory)
		if id+".json" != e.Name() {
			continue
		}
		c, err := net.DialTimeout("unix", Socket(item.Directory), 80*time.Millisecond)
		if err != nil {
			continue
		}
		c.Close()
		out = append(out, Runtime{id, item.Name, item.Directory})
	}
	return out
}

// ClientFile maps the configured local identity to its own credential.
func ClientFile(dir, id string) string {
	switch id {
	case AgentID:
		return TokenFile(dir)
	case "codex", "claude":
		return filepath.Join(dir, id+".json")
	}
	return ""
}
