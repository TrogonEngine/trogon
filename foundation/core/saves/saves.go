// Package saves keeps a player's saved games: named slots with a picture,
// play time and date, each with the previous good save as a backup.
//
// A [Store] is the folder. Its methods read and write the disk, so a running
// game calls them through [Plugin.Do], which never holds up a frame.
package saves

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/trogonengine/trogon/foundation/core"
)

// The errors a game tells apart, wrapped with more detail.
const (
	// ErrMissing reports an empty slot.
	ErrMissing core.Error = "saves: no save in this slot"
	// ErrDamaged reports a save whose checksum or size is wrong.
	// [Store.Load] returns it in a *[DamagedError].
	ErrDamaged core.Error = "saves: the save is damaged"
	// ErrNewer reports a save of a newer version of the game.
	ErrNewer core.Error = "saves: the save is from a newer version of the game"
	// ErrChanged reports a slot that no longer holds the expected revision.
	ErrChanged core.Error = "saves: the save has changed meanwhile"
	// ErrClosed reports a store used after Close.
	ErrClosed core.Error = "saves: the store is closed"
)

// Autosave is the slot for the saves the game makes by itself.
const Autosave = "auto"

// Manual names the player's own slot n, "manual-1" for 1.
func Manual(n int) string { return "manual-" + strconv.Itoa(n) }

const (
	// DefaultMaxPayload is the payload limit unless Config sets one.
	DefaultMaxPayload = 256 << 20
	maxName           = 256
	maxSlot           = 48

	filePrefix = "slot-"
	fileSuffix = ".save"
	backup     = ".bak"
)

// Config says where the saves are and what the game reads.
type Config struct {
	// App is the game's ID. It names the player's folder for the game, as
	// [core.PreparePaths] does: the saves are in $XDG_DATA_HOME/<App>/saves
	// (~/.local/share by default) on Linux, in Saved Games\<App> on Windows
	// and in ~/Library/Application Support/<App>/Saves on macOS.
	App string
	// Dir is used instead of the player's folder if it is set.
	Dir string
	// Schema is the version of the payloads this game writes. Raise it when
	// they change. Older saves still load, with their version in Info.
	Schema int
	// MaxPayload limits one payload in bytes. Zero means DefaultMaxPayload.
	MaxPayload int64
	// Now is the clock, time.Now by default.
	Now func() time.Time
}

// Meta is what a player sees of a save.
type Meta struct {
	Name   string
	Played time.Duration
	// Picture is scaled down to PictureWidth by PictureHeight. It may be nil.
	Picture image.Image
}

// Info describes a save without its payload.
type Info struct {
	Slot, Name string
	Saved      time.Time
	Played     time.Duration
	Schema     int
	Size       int64
	Picture    []byte // PNG, empty without a picture
	// Revision differs between any two saves. It is a checksum.
	Revision string
	// Err is why the save cannot be loaded: it wraps ErrNewer or ErrDamaged.
	// A listing does not read payloads, so Load can still find damage.
	Err error
	// Backup is the good save before this one. It is set if this one is
	// damaged and there is one.
	Backup *Info
}

// Image decodes the picture. It returns nil without one.
func (i Info) Image() (image.Image, error) {
	if len(i.Picture) == 0 {
		return nil, nil
	}
	c, err := png.DecodeConfig(bytes.NewReader(i.Picture))
	if err != nil {
		return nil, err
	}
	if c.Width > PictureWidth || c.Height > PictureHeight {
		return nil, fmt.Errorf("saves: a picture of %d by %d pixels", c.Width, c.Height)
	}
	return png.Decode(bytes.NewReader(i.Picture))
}

// Save is a loaded save.
type Save struct {
	Info
	Payload []byte
}

// DamagedError is a damaged save. It wraps [ErrDamaged].
type DamagedError struct {
	Slot   string
	Err    error
	Backup *Info // what [Store.LoadBackup] would load, nil if nothing
}

// Error implements the error interface.
func (e *DamagedError) Error() string {
	s := fmt.Sprintf("slot %s: %v", e.Slot, e.Err)
	if e.Backup != nil {
		s += "; the save of " + e.Backup.Saved.Local().Format(time.DateTime) + " is kept as its backup"
	}
	return s
}

// Unwrap returns what is wrong.
func (e *DamagedError) Unwrap() error { return e.Err }

// Store is a folder of saves. One process at a time can open it. Its methods
// are safe for concurrent use.
type Store struct {
	cfg  Config
	dir  string
	mu   sync.Mutex
	lock *core.InstanceLock // nil once closed
}

// Open opens the folder of saves and creates it if needed. The error wraps
// [core.ErrInstanceLocked] while another process has it open.
func Open(cfg Config) (*Store, error) {
	if cfg.Schema < 0 || cfg.MaxPayload < 0 {
		return nil, errors.New("saves: a negative schema or limit")
	}
	cfg.MaxPayload = cmp.Or(cfg.MaxPayload, DefaultMaxPayload)
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	dir := cfg.Dir
	if dir == "" {
		paths, err := core.PreparePaths(cfg.App, nil)
		if err != nil {
			return nil, fmt.Errorf("saves: %w", err)
		}
		dir = paths.Saves
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("saves: %w", err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("saves: %w", err)
	}
	lock, err := core.LockInstance(dir)
	if err != nil {
		return nil, fmt.Errorf("saves: %w", err)
	}
	s := &Store{cfg: cfg, dir: dir, lock: lock}
	// A crash while writing leaves a temporary file. Nothing else writes
	// here now.
	files, err := os.ReadDir(dir)
	for _, f := range files {
		if strings.HasPrefix(f.Name(), "."+filePrefix) && strings.Contains(f.Name(), ".tmp.") {
			err = errors.Join(err, os.Remove(filepath.Join(dir, f.Name())))
		}
	}
	if err != nil {
		return nil, errors.Join(fmt.Errorf("saves: %w", err), lock.Unlock())
	}
	return s, nil
}

// Dir returns the folder.
func (s *Store) Dir() string { return s.dir }

// Close lets other processes open the folder. Calling it again does nothing.
func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lock == nil {
		return nil
	}
	lock := s.lock
	s.lock = nil
	return lock.Unlock()
}

func validSlot(slot string) bool {
	return slot != "" && len(slot) <= maxSlot && slot[0] != '-' &&
		strings.Trim(slot, "abcdefghijklmnopqrstuvwxyz0123456789-") == ""
}

// begin takes the lock for one call on slot.
func (s *Store) begin(slot string) error {
	if !validSlot(slot) {
		return fmt.Errorf("saves: invalid slot %q: use up to %d of a-z, 0-9 and -", slot, maxSlot)
	}
	s.mu.Lock()
	if s.lock == nil {
		s.mu.Unlock()
		return ErrClosed
	}
	return nil
}

func (s *Store) path(slot string) string { return filepath.Join(s.dir, filePrefix+slot+fileSuffix) }

// open opens a save and returns its size.
func open(name string) (*os.File, int64, error) {
	info, err := os.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, 0, ErrMissing
	}
	if err != nil {
		return nil, 0, err
	}
	if !info.Mode().IsRegular() {
		return nil, 0, damaged("not a regular file")
	}
	f, err := os.Open(name)
	return f, info.Size(), err
}

// peek reads a file up to its payload.
func (s *Store) peek(slot, name string) (Info, error) {
	f, size, err := open(name)
	if err != nil {
		return Info{}, err
	}
	defer f.Close()
	info, _, err := readInfo(f, size, s.cfg.Schema)
	info.Slot = slot
	return info, err
}

// read reads and checks a whole file.
func (s *Store) read(slot, name string) (info Info, payload, data []byte, err error) {
	f, size, err := open(name)
	if err != nil {
		return Info{}, nil, nil, err
	}
	defer f.Close()
	if size > s.limit() {
		// A newer version may allow more. Its save is not damaged.
		info, _, err := readInfo(f, size, s.cfg.Schema)
		if err = cmp.Or(err, info.Err); err == nil {
			err = damaged("the file is too large")
		}
		return Info{}, nil, nil, err
	}
	data = make([]byte, size)
	if _, err := io.ReadFull(f, data); err != nil {
		return Info{}, nil, nil, fmt.Errorf("%w: %w", ErrDamaged, err)
	}
	info, payload, err = readAll(data, s.cfg.Schema)
	info.Slot = slot
	return info, payload, data, err
}

func (s *Store) limit() int64 { return s.cfg.MaxPayload + maxHeader + maxPicture + 1<<10 }

// backupOf returns the backup of slot if it looks good.
func (s *Store) backupOf(slot string) *Info {
	info, err := s.peek(slot, s.path(slot)+backup)
	if err != nil || info.Err != nil {
		return nil
	}
	return &info
}

// explain adds the slot and, for a damaged save, its backup. A slot with
// nothing left but the backup counts as damaged.
func (s *Store) explain(slot string, err error) error {
	missing := errors.Is(err, ErrMissing)
	if !missing && !errors.Is(err, ErrDamaged) {
		return fmt.Errorf("slot %s: %w", slot, err)
	}
	b := s.backupOf(slot)
	if missing {
		if b == nil {
			return fmt.Errorf("slot %s: %w", slot, ErrMissing)
		}
		err = damaged("its file is gone")
	}
	return &DamagedError{Slot: slot, Err: err, Backup: b}
}

// List returns every save, the newest first. It does not read payloads. A
// save that cannot be loaded is listed with [Info.Err] set.
func (s *Store) List() ([]Info, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lock == nil {
		return nil, ErrClosed
	}
	files, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, fmt.Errorf("saves: %w", err)
	}
	var slots []string
	for _, f := range files {
		name, ok := strings.CutPrefix(f.Name(), filePrefix)
		slot, isSave := strings.CutSuffix(strings.TrimSuffix(name, backup), fileSuffix)
		if ok && isSave && validSlot(slot) {
			slots = append(slots, slot)
		}
	}
	slices.Sort(slots)
	var list []Info
	for _, slot := range slices.Compact(slots) {
		info, err := s.peek(slot, s.path(slot))
		if err != nil {
			info = Info{Slot: slot, Err: s.explain(slot, err)}
			if d, ok := errors.AsType[*DamagedError](info.Err); ok {
				info.Backup = d.Backup
			}
		}
		list = append(list, info)
	}
	when := func(i Info) time.Time {
		if i.Backup != nil {
			return i.Backup.Saved
		}
		return i.Saved
	}
	slices.SortStableFunc(list, func(a, b Info) int { return when(b).Compare(when(a)) })
	return list, nil
}

// Load reads a save. The error wraps [ErrMissing], [ErrNewer] or, in a
// *[DamagedError] that offers the backup, [ErrDamaged]. The game checks
// Info.Schema for payloads of its own older versions.
func (s *Store) Load(slot string) (Save, error) {
	if err := s.begin(slot); err != nil {
		return Save{}, err
	}
	defer s.mu.Unlock()
	info, payload, _, err := s.read(slot, s.path(slot))
	if err = cmp.Or(err, info.Err); err != nil {
		return Save{}, s.explain(slot, err)
	}
	return Save{info, payload}, nil
}

// LoadBackup reads the good save before the one in slot. The next Save to a
// slot that is damaged leaves its backup as it is.
func (s *Store) LoadBackup(slot string) (Save, error) {
	if err := s.begin(slot); err != nil {
		return Save{}, err
	}
	defer s.mu.Unlock()
	info, payload, _, err := s.read(slot, s.path(slot)+backup)
	if err = cmp.Or(err, info.Err); err != nil {
		return Save{}, fmt.Errorf("backup of slot %s: %w", slot, err)
	}
	return Save{info, payload}, nil
}

// Save writes a save in one step and keeps the one it replaces as the backup.
// On an error, such as a full disk, the slot still has a good save. It
// refuses to replace a save of a newer version of the game with [ErrNewer].
func (s *Store) Save(slot string, m Meta, payload []byte) (Info, error) {
	if len(m.Name) > maxName || !utf8.ValidString(m.Name) || m.Played < 0 {
		return Info{}, fmt.Errorf("saves: slot %s: invalid name or play time", slot)
	}
	if int64(len(payload)) > s.cfg.MaxPayload {
		return Info{}, fmt.Errorf("saves: slot %s: a payload of %d bytes, the limit is %d", slot, len(payload), s.cfg.MaxPayload)
	}
	picture, err := shrink(m.Picture)
	if err != nil {
		return Info{}, fmt.Errorf("saves: slot %s: picture: %w", slot, err)
	}
	h := header{Name: m.Name, Saved: s.cfg.Now().UTC(), Played: m.Played.Milliseconds(), Schema: s.cfg.Schema}
	data, err := encode(h, picture, payload)
	if err != nil {
		return Info{}, err
	}
	return s.Import(slot, data, Any)
}

// Any stands for whatever revision a slot has, if any.
const Any = "*"

// Import puts an exported save into slot, like Save. It fails with
// [ErrChanged] unless the slot has the revision replaces: "" for an empty
// slot, or [Any].
func (s *Store) Import(slot string, data []byte, replaces string) (Info, error) {
	if err := s.begin(slot); err != nil {
		return Info{}, err
	}
	defer s.mu.Unlock()
	info, _, err := readAll(data, s.cfg.Schema)
	if err = cmp.Or(err, info.Err); err != nil {
		return Info{}, fmt.Errorf("slot %s: new save: %w", slot, err)
	}
	info.Slot = slot
	name := s.path(slot)
	old, _, oldData, err := s.read(slot, name)
	bad := errors.Is(err, ErrDamaged)
	if err != nil && !bad && !errors.Is(err, ErrMissing) {
		return Info{}, fmt.Errorf("slot %s: %w", slot, err)
	}
	if replaces != Any && (bad || old.Revision != replaces) {
		return Info{}, fmt.Errorf("slot %s: %w", slot, ErrChanged)
	}
	if old.Err != nil {
		return Info{}, fmt.Errorf("slot %s: %w", slot, old.Err)
	}
	// Stage the new save before rotating the backup so a failed write
	// preserves both generations. Never back up a damaged save.
	var rotateBackup func() error
	if err == nil && old.Revision != info.Revision {
		rotateBackup = func() error {
			if err := core.WriteFileAtomic(name+backup, oldData); err != nil {
				return fmt.Errorf("backup: %w", err)
			}
			return nil
		}
	}
	if err := core.WriteFileAtomicChecked(name, data, rotateBackup); err != nil {
		return Info{}, fmt.Errorf("slot %s: %w", slot, err)
	}
	return info, nil
}

// ImportBackup makes an exported save the backup of slot.
func (s *Store) ImportBackup(slot string, data []byte) error {
	if err := s.begin(slot); err != nil {
		return err
	}
	defer s.mu.Unlock()
	if _, _, err := readAll(data, s.cfg.Schema); err != nil {
		return fmt.Errorf("backup of slot %s: %w", slot, err)
	}
	return core.WriteFileAtomic(s.path(slot)+backup, data)
}

// Export returns the whole save as bytes for Import, here or elsewhere.
func (s *Store) Export(slot string) ([]byte, Info, error) {
	if err := s.begin(slot); err != nil {
		return nil, Info{}, err
	}
	defer s.mu.Unlock()
	info, _, data, err := s.read(slot, s.path(slot))
	if err != nil {
		return nil, Info{}, s.explain(slot, err)
	}
	return data, info, nil
}

// Inspect checks an exported save. Like List it reports a newer one with
// [Info.Err] and no error.
func (s *Store) Inspect(data []byte) (Info, error) {
	info, _, err := readAll(data, s.cfg.Schema)
	return info, err
}

// Revision returns the revision of an exported save of any version of the
// game. A cloud that keeps only files reads it from them.
func Revision(data []byte) (string, error) {
	info, _, err := readAll(data, math.MaxInt)
	return info.Revision, err
}

// Delete removes a save and its backup for good. An empty slot is no error.
func (s *Store) Delete(slot string) error {
	if err := s.begin(slot); err != nil {
		return err
	}
	defer s.mu.Unlock()
	// The backup goes first: alone it would look like a damaged save.
	for _, name := range []string{s.path(slot) + backup, s.path(slot)} {
		if err := os.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("saves: %w", err)
		}
	}
	return nil
}
