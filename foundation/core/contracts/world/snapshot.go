package world

import (
	"encoding/binary"
	"fmt"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
)

// The binary world encoding: the one serializer behind save games, PIE
// snapshots, sim.snapshot, workspace forks and baked scenes (blueprint
// §7: one serializer, three uses, so each use tests the others). The
// classes a use stores are its core.ClassMask: core.SavePersist,
// core.SnapshotPersist, core.BakedPersist, core.ScenePersist.
//
// Layout, all integers little-endian or unsigned varints:
//
//	magic        "G3WD"
//	format       uvarint, BinaryFormat
//	classes      one byte, the ClassMask
//	spawns       uvarint, the store's spawn counter
//	entities     uvarint count, then per entity in ascending stable-ID order:
//	  id         16 bytes
//	  components uvarint count, then per component in ascending ID order:
//	    id       uvarint component ID
//	    version  uvarint schema version
//	    size     uvarint byte length
//	    fields   the generated AppendState output (core.AppendField)
//
// A component is written when it has at least one field whose class is in
// the mask, or no fields at all (a tag): derived-only components are
// recomputed, editor-only ones live only in scene files. Floats are
// canonical, entities and components sorted, so the same world state always
// gives the same bytes: save, load, save is byte-identical.

// BinaryFormat is the version of the binary world encoding.
const BinaryFormat = 1

// binaryMagic starts every encoded world.
const binaryMagic = "G3WD"

// Limits a decoder checks before it allocates (blueprint §15.15).
const (
	// MaxEntities is the most entities one encoded world may hold.
	MaxEntities = 1 << 24
	// MaxComponentBytes is the largest encoded scalar-only component.
	MaxComponentBytes = 1 << 16
	// MaxArrayComponentBytes caps the worst-case size of an array schema.
	MaxArrayComponentBytes = 32 << 20
)

// ErrSnapshot reports malformed or incompatible encoded world data.
const ErrSnapshot core.Error = "world: bad world data"

// Stored reports whether a use with mask m stores component ct; see
// [ComponentType.Stored].
func Stored(ct *ComponentType, m core.ClassMask) bool { return ct.Stored(m) }

// AppendWorld appends the encoding of every entity in s to dst, with the
// fields whose class is in m, and returns the extended buffer. It
// allocates only when dst grows.
func AppendWorld(dst []byte, s Store, m core.ClassMask) []byte {
	dst = append(dst, binaryMagic...)
	dst = binary.AppendUvarint(dst, BinaryFormat)
	dst = append(dst, byte(m))
	dst = binary.AppendUvarint(dst, s.SpawnCounter())
	n := s.Len()
	dst = binary.AppendUvarint(dst, uint64(n))
	types := s.Types()
	rd := newComponentReader(s, m)
	for i := range n {
		e, id := rd.entity(i)
		dst = append(dst, id[:]...)
		dst = binary.AppendUvarint(dst, uint64(rd.count(e)))
		for j := rd.next(0); j < types.Len(); j = rd.next(j + 1) {
			ct := types.At(j)
			p := rd.get(e, j, ct)
			if p == nil {
				continue
			}
			dst = binary.AppendUvarint(dst, uint64(ct.ID()))
			dst = binary.AppendUvarint(dst, uint64(ct.Schema().Version))
			// Most components need only one byte for their length.
			// Write those payloads directly at their final offset.
			at := len(dst)
			dst = ct.AppendState(p, append(dst, 0), m)
			size := len(dst) - at - 1
			if size < 1<<7 {
				dst[at] = byte(size)
			} else {
				dst = expandSize(dst, at, size, ct)
			}
		}
	}
	return dst
}

// expandSize makes room for the remaining bytes of a multi-byte length.
// Preserve the wire envelope allowed by the registered component.
func expandSize(dst []byte, at, size int, ct *ComponentType) []byte {
	var tmp [binary.MaxVarintLen32]byte
	w := binary.PutUvarint(tmp[:], uint64(size))
	if w > 4 || w == 4 && ct.byteLimit < 1<<21 {
		panic(fmt.Sprintf("world: component %q encodes to %d bytes", ct.Name(), size))
	}
	dst = append(dst, tmp[1:w]...)
	copy(dst[at+w:], dst[at+1:])
	copy(dst[at:], tmp[:w])
	return dst
}

// LoadWorld decodes data written by [AppendWorld] into s, which must be
// empty, checking that it was written with mask m. Known field values and
// reference types are checked before the first spawn. Entities are spawned in
// stable-ID order, components added with their defaults and then decoded,
// and the hierarchy is propagated. A mask with runtime fields is for a world
// that ran: systems write fields unchecked, and rounding alone takes a unit
// quaternion past 1, so its numbers may be out of the schema's bounds, but not
// NaN or infinite. Unknown components, a component at
// another schema version, a field of a class m does not store, an unsorted
// or duplicate ID, or truncated data fail with [ErrSnapshot] (wrapping
// the field error where there is one), and s may then hold part of the
// data: load into a fresh store.
func LoadWorld(s Store, data []byte, m core.ClassMask) error {
	if s.Len() != 0 {
		return fmt.Errorf("%w: LoadWorld needs an empty store", ErrSnapshot)
	}
	r, n, spawns, err := checkWorld(s.Types(), data, m)
	if err != nil {
		return err
	}
	reserveEntities(s, int(n))
	if err := r.entities(s, s.Types(), n, m, nil); err != nil {
		return err
	}
	s.SetSpawnCounter(spawns)
	s.HierarchyChanged()
	s.Propagate()
	return nil
}

// CheckWorld reports what would stop [LoadWorld] from loading data into a
// store with these types, without loading it. A system can write a NaN, or an
// enum value or flag bit without a name, and [AppendWorld] writes it too:
// check a save before it replaces the last good one.
func CheckWorld(types *Types, data []byte, m core.ClassMask) error {
	_, _, _, err := checkWorld(types, data, m)
	return err
}

// checkWorld returns a reader at the first entity, the number of entities and
// the spawn counter.
func checkWorld(types *Types, data []byte, m core.ClassMask) (r reader, n, spawns uint64, err error) {
	r.b = data
	if len(data) < len(binaryMagic) || string(data[:len(binaryMagic)]) != binaryMagic {
		return r, 0, 0, fmt.Errorf("%w: not world data", ErrSnapshot)
	}
	r.off = len(binaryMagic)
	if v := r.uvarint(); v != BinaryFormat {
		return r, 0, 0, r.errf("format %d; this build reads %d", v, BinaryFormat)
	}
	if got := core.ClassMask(r.byte()); r.err == nil && got != m {
		return r, 0, 0, r.errf("written with class mask %#x, loading as %#x", got, m)
	}
	spawns = r.uvarint()
	n = r.uvarint()
	if n > MaxEntities {
		return r, 0, 0, r.errf("%d entities; the limit is %d", n, MaxEntities)
	}
	// The generated DecodeState checks storage and class, but cannot
	// resolve references or see the current enum and flag descriptions.
	// Validate one consistent catalog snapshot, including forward links.
	check := newSnapshotCheck(types, m)
	return r, n, spawns, r.entities(nil, types, n, m, &check)
}

// entities walks the same bounded encoding twice. The receiver is a copy,
// so checking fields and installing components begin at the same offset.
// With check it leaves s alone.
func (r reader) entities(s Store, types *Types, n uint64, m core.ClassMask, check *snapshotCheck) error {
	var prev uuid.UUID
	// After validation, borrow one entity's field encodings at a time.
	// Knowing its complete layout avoids moving a row for each component.
	var columns []*ComponentType
	var fields [][]byte
	for i := uint64(0); i < n && r.err == nil; i++ {
		var id uuid.UUID
		copy(id[:], r.bytes(16))
		if r.err != nil {
			break
		}
		if i > 0 && id.Compare(prev) <= 0 {
			return r.errf("entity %s out of order", id)
		}
		prev = id
		columns, fields = columns[:0], fields[:0]
		if check != nil && check.targets != nil {
			if f := check.targets[id]; f != nil {
				return r.errf("field %q requires %s, got entity (%s)", f.Name, f.Reference, id)
			}
			check.targets[id] = nil
		}
		nc := r.uvarint()
		var prevComp uint64
		for j := uint64(0); j < nc && r.err == nil; j++ {
			cid := r.uvarint()
			ver := r.uvarint()
			size := r.uvarint()
			if r.err != nil {
				break
			}
			if cid <= prevComp {
				return r.errf("entity %s: component %d out of order", id, cid)
			}
			prevComp = cid
			ct, ok := types.ByID(core.ComponentID(cid))
			if !ok || uint64(ct.ID()) != cid {
				return r.errf("entity %s: unknown component %d", id, cid)
			}
			if size > ct.byteLimit {
				return r.errf("entity %s: component %d is %d bytes", id, cid, size)
			}
			src := r.bytes(int(size))
			if r.err != nil {
				break
			}
			if uint64(ct.Schema().Version) != ver {
				return r.errf("entity %s: component %q at version %d; this build has version %d", id, ct.Name(), ver, ct.Schema().Version)
			}
			if check != nil {
				if err := check.component(ct, src, m); err != nil {
					return fmt.Errorf("%w: entity %s: component %q: %w", ErrSnapshot, id, ct.Name(), err)
				}
				continue
			}
			columns = append(columns, ct)
			fields = append(fields, src)
		}
		if check != nil || r.err != nil {
			continue
		}
		e, err := spawnLoaded(s, id, columns)
		if err != nil {
			return fmt.Errorf("%w: %w", ErrSnapshot, err)
		}
		for j, ct := range columns {
			p := s.Get(e, ct.ID())
			if p == nil {
				if p, err = s.Add(e, ct.ID()); err != nil {
					return fmt.Errorf("%w: %w", ErrSnapshot, err)
				}
			}
			if err := ct.DecodeState(p, fields[j], m); err != nil {
				return fmt.Errorf("%w: entity %s: %w", ErrSnapshot, id, err)
			}
		}
	}
	if r.err != nil {
		return r.err
	}
	if r.off != len(r.b) {
		return r.errf("%d trailing bytes", len(r.b)-r.off)
	}
	return nil
}

type snapshotCheck struct {
	assets  map[uuid.UUID]string
	targets map[uuid.UUID]*core.FieldSchema // nil for a local entity, field for an asset reference
}

func newSnapshotCheck(types *Types, m core.ClassMask) snapshotCheck {
	var check snapshotCheck
	if index := types.assets.Load(); index != nil {
		check.assets = *index
	}
	// Entity-only links can be checked against the catalog directly. Track
	// local IDs only if this build and mask permit an asset reference.
	for _, ct := range types.list {
		for i := range ct.schema.Fields {
			f := &ct.schema.Fields[i]
			if m.Has(f.Class) && f.Reference != "" && f.Reference != "entity" {
				check.targets = make(map[uuid.UUID]*core.FieldSchema)
				return check
			}
		}
	}
	return check
}

func (c *snapshotCheck) component(ct *ComponentType, src []byte, m core.ClassMask) error {
	d := core.NewSchemaFieldDecoder(src, ct.Schema())
	if m.Has(core.Runtime) {
		d = core.NewSchemaFieldDecoder(src, &ct.state)
	}
	for d.Next() {
		f, ok := ct.Schema().Field(d.Field())
		if !ok {
			continue // retired field, as in DecodeState
		}
		if !f.Class.Persisted() || !m.Has(f.Class) {
			return core.ClassNotStored(ct.Name(), f.ID, f.Class)
		}
		if ct.ID() == SiblingOrderComponentID && f.ID == 1 && !validSiblingValue(d.Value()) {
			return fmt.Errorf("invalid sibling order key")
		}
		if f.Reference == "" {
			continue
		}
		if f.Kind != core.KindUUID && !(f.Kind == core.KindArray && f.Element == core.KindUUID) {
			return fmt.Errorf("field %q: reference must be a UUID", f.Name)
		}
		for id := range uuids(d.Value()) {
			if id == (uuid.UUID{}) {
				continue
			}
			kind := c.assets[id]
			if f.Reference != "entity" {
				if before, seen := c.targets[id]; seen && before == nil {
					kind = "entity"
				} else {
					c.targets[id] = f
				}
			}
			if kind != "" && kind != f.Reference {
				return fmt.Errorf("field %q requires %s, got %s (%s)", f.Name, f.Reference, kind, id)
			}
		}
	}
	return d.Err()
}

// Clone copies the classes in m of src into dst, which must be empty,
// through the binary encoding: a world fork (Play-in-Editor from an edit
// world with core.SnapshotPersist, an agent workspace) takes the same path
// as a save. buf is scratch, returned grown for reuse.
func Clone(dst, src Store, m core.ClassMask, buf []byte) ([]byte, error) {
	buf = AppendWorld(buf[:0], src, m)
	return buf, LoadWorld(dst, buf, m)
}

// reader reads the binary encoding with bounds checks.
type reader struct {
	b   []byte
	off int
	err error
}

func (r *reader) errf(format string, args ...any) error {
	if r.err == nil {
		r.err = fmt.Errorf("%w: at byte %d: %s", ErrSnapshot, r.off, fmt.Sprintf(format, args...))
	}
	return r.err
}

func (r *reader) uvarint() uint64 {
	if r.err != nil {
		return 0
	}
	v, n := binary.Uvarint(r.b[r.off:])
	if n <= 0 {
		r.errf("bad varint")
		return 0
	}
	r.off += n
	return v
}

func (r *reader) byte() byte {
	b := r.bytes(1)
	if b == nil {
		return 0
	}
	return b[0]
}

func (r *reader) bytes(n int) []byte {
	if r.err != nil {
		return nil
	}
	if n < 0 || len(r.b)-r.off < n {
		r.errf("truncated")
		return nil
	}
	b := r.b[r.off : r.off+n]
	r.off += n
	return b
}
