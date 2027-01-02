package assets

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sync"

	"github.com/trogonengine/trogon/content/assets/bake/vfs"
	"github.com/trogonengine/trogon/content/assets/pak"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// Source supplies baked asset bytes by GUID: the one runtime loader reads
// every asset through it (§11). A release build reads a .pak
// ([PakSource]) or a directory of baked files; a dev build reads through
// the bake cache, baking on demand (github.com/trogonengine/trogon/content/assets/bake), so
// dev and release load the same formats with the same code.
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
// confined to it with [os.Root]. Lookups are case-sensitive on every OS.
// The filename must match the spelling produced by GUID.String.
type DirSource struct {
	root *os.Root
	fs   *vfs.FS
	lim  assets.Limits
}

// BakedExt is the file extension of a baked asset file.
const BakedExt = ".g3b"

// OpenDirSource opens dir as a DirSource. Pass [assets.DefaultLimits]
// from the Core asset contract for the standard file size limit.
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

// PakSource reads baked assets from a .pak (package pak): the release
// loader. Entries are read on demand, never the whole pak at start
// (§15.16), and each read is checked against the entry's checksum and
// the limits table before it allocates.
type PakSource struct {
	p     *pak.Reader
	lim   assets.Limits
	close func() error
}

// OpenPakBytes opens a pak held in memory, such as one embedded in the
// binary with //go:embed.
func OpenPakBytes(b []byte, lim assets.Limits) (*PakSource, error) {
	p, err := pak.OpenBytes(b, pakLimits(lim))
	if err != nil {
		return nil, err
	}
	return &PakSource{p: p, lim: lim}, nil
}

// OpenPakFile opens the pak file at path, a sidecar next to the binary.
func OpenPakFile(path string, lim assets.Limits) (*PakSource, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	p, err := pak.Open(f, st.Size(), pakLimits(lim))
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &PakSource{p: p, lim: lim, close: f.Close}, nil
}

func pakLimits(lim assets.Limits) pak.Limits {
	l := pak.DefaultLimits()
	if lim.MaxFileBytes > 0 {
		l.MaxEntryBytes = lim.MaxFileBytes
	}
	return l
}

// Pak returns the reader behind the source.
func (s *PakSource) Pak() *pak.Reader { return s.p }

// Open implements [Source].
func (s *PakSource) Open(ctx context.Context, g assets.GUID) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return s.p.Read(g)
}

// Close closes the pak file, if the source opened one.
func (s *PakSource) Close() error {
	if s.close == nil {
		return nil
	}
	return s.close()
}
