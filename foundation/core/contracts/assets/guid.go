package assets

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"uuid"
)

// GUID is an asset's stable identity. A source file's GUID lives in its
// .meta sidecar, so renaming or moving the file breaks no reference;
// scenes, prefabs and materials store GUIDs, never paths (§7, rule K6).
//
// A GUID is a UUID. Source GUIDs are random (version 4). The assets an
// importer derives from one source (the meshes, materials and textures of a
// .glb) get GUIDs from [DeriveGUID], so they are the same on every
// re-import and every machine.
//
// The zero GUID refers to nothing.
type GUID uuid.UUID

// NewGUID returns a new random GUID.
func NewGUID() GUID { return GUID(uuid.NewV4()) }

// ParseGUID parses the textual form of a GUID, in any form [uuid.Parse]
// accepts.
func ParseGUID(s string) (GUID, error) {
	u, err := uuid.Parse(s)
	if err != nil {
		return GUID{}, fmt.Errorf("assets: bad GUID %q: %w", s, err)
	}
	return GUID(u), nil
}

// MustParseGUID is ParseGUID for constants; it panics on a bad string.
func MustParseGUID(s string) GUID {
	g, err := ParseGUID(s)
	if err != nil {
		panic(err)
	}
	return g
}

// IsZero reports whether g is the zero GUID.
func (g GUID) IsZero() bool { return g == GUID{} }

// String returns the lowercase hex-and-dash form.
func (g GUID) String() string { return uuid.UUID(g).String() }

// UUID returns g as a [uuid.UUID], the form core.UUIDValue takes.
func (g GUID) UUID() uuid.UUID { return uuid.UUID(g) }

// Compare orders GUIDs by their bytes.
func (g GUID) Compare(o GUID) int { return uuid.UUID(g).Compare(uuid.UUID(o)) }

// MarshalText implements encoding.TextMarshaler.
func (g GUID) MarshalText() ([]byte, error) { return uuid.UUID(g).MarshalText() }

// UnmarshalText implements encoding.TextUnmarshaler.
func (g *GUID) UnmarshalText(b []byte) error {
	u, err := uuid.Parse(string(b))
	if err != nil {
		return fmt.Errorf("assets: bad GUID %q: %w", b, err)
	}
	*g = GUID(u)
	return nil
}

// DeriveGUID returns the GUID of a sub-asset: the asset an importer emits
// from the source parent under kind and name, such as the texture
// "image/0/srgb" of a .glb. The result is a version 8 UUID made from the
// SHA-256 of the three inputs, so the same inputs give the same GUID on
// every machine and every re-import, and a reference to a sub-asset
// survives re-importing its source.
func DeriveGUID(parent GUID, kind Kind, name string) GUID {
	h := sha256.New()
	h.Write([]byte("god3.asset.v1\x00"))
	h.Write(parent[:])
	var k [2]byte
	binary.LittleEndian.PutUint16(k[:], uint16(kind))
	h.Write(k[:])
	h.Write([]byte(name))
	var sum [sha256.Size]byte
	h.Sum(sum[:0])
	var g GUID
	copy(g[:], sum[:16])
	g[6] = g[6]&0x0f | 0x80 // version 8
	g[8] = g[8]&0x3f | 0x80 // RFC 9562 variant
	return g
}
