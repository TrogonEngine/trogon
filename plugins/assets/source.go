package assets

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sync"

	"github.com/trogonengine/trogon/contracts/assets"
	"github.com/trogonengine/trogon/plugins/assets/bake/vfs"
)

// Source supplies baked asset bytes by GUID: the one runtime loader reads
// every asset through it (§11). A release build reads a directory of baked
// files (later, a .pak); a dev build reads through the bake cache, baking
// in-process on demand (plugins/assets/bake), so dev and release load the
// same formats with the same code.
//
// Open is called from loader tasks, concurrently, and must honour ctx. It
// returns an error wrapping [assets.ErrNotFound] for an unknown GUID. The
// returned bytes must not change afterwards: decoded assets alias them.
type Source interface {
	Open(ctx context.Context, g assets.GUID) ([]byte, error)
}

// ChangeSource is a Source whose assets come from files that can change
// while the program runs, such as the dev bake source. The plugin watches
// WatchRoot and hands each debounced batch of changed paths to Changed,
// which re-bakes what they affect and returns the GUIDs whose baked bytes
// changed; the registry then hot-reloads those that are loaded.
type ChangeSource interface {
	Source
	// WatchRoot returns the directory to watch.
	WatchRoot() string
	// Changed reports paths, relative to WatchRoot with forward slashes,
	// that were created, written, renamed or removed.
	Changed(ctx context.Context, paths []string) ([]assets.GUID, error)
}

// DirSource reads baked files named "<guid>.g3b" from one directory,
// confined to it with [os.Root]. It is the release loader until the .pak
// arrives (M6). Its lookups are exact-case on every OS (vfs.FS): a file
// named with the GUID in upper case is not found on Windows or macOS
// either, as it would not be on Linux or in the pak.
type DirSource struct {
	root *os.Root
	fs   *vfs.FS
	lim  assets.Limits
}

// BakedExt is the file extension of a baked asset file.
const BakedExt = ".g3b"

// OpenDirSource opens dir as a DirSource.
func OpenDirSource(dir string, lim assets.Limits) (*DirSource, error) {
	r, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	return &DirSource{root: r, fs: vfs.New(r.FS()), lim: lim}, nil
}

// Open implements [Source].
func (s *DirSource) Open(ctx context.Context, g assets.GUID) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	name := g.String() + BakedExt
	st, err := s.fs.Stat(name)
	if ce := (*vfs.CaseError)(nil); errors.As(err, &ce) {
		return nil, fmt.Errorf("%w: %v", assets.NotFound(g), ce)
	}
	if errors.Is(err, fs.ErrNotExist) {
		return nil, assets.NotFound(g)
	}
	if err != nil {
		return nil, err
	}
	if st.Size() > s.lim.MaxFileBytes {
		return nil, fmt.Errorf("%w: %s is %d bytes", assets.ErrLimit, name, st.Size())
	}
	return s.fs.ReadFile(name)
}

// Close closes the directory.
func (s *DirSource) Close() error { return s.root.Close() }

// MemSource is a Source over baked bytes held in memory, for tests, tools
// and embedded content. It is safe for concurrent use.
type MemSource struct {
	mu    sync.RWMutex
	blobs map[assets.GUID][]byte
}

// NewMemSource returns an empty MemSource.
func NewMemSource() *MemSource { return &MemSource{blobs: map[assets.GUID][]byte{}} }

// Put stores the baked bytes of one asset under the container's GUID.
func (s *MemSource) Put(b []byte) error {
	_, _, g, err := assets.PeekHeader(b)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.blobs[g] = b
	s.mu.Unlock()
	return nil
}

// Open implements [Source].
func (s *MemSource) Open(ctx context.Context, g assets.GUID) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.RLock()
	b, ok := s.blobs[g]
	s.mu.RUnlock()
	if !ok {
		return nil, assets.NotFound(g)
	}
	return b, nil
}
