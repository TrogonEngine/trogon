package assets

import (
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"slices"
)

// ContainerVersion is the version of the bake container layout this
// package writes and reads.
const ContainerVersion = 1

// Container layout constants.
const (
	containerMagic  = "G3BK"
	headerSize      = 64
	tableEntrySize  = 32
	ContainerAlign  = 64 // every chunk starts at a multiple of this offset (rule F4)
	headerCRCOffset = 40
)

// Tag names a chunk: four ASCII bytes, such as "MESH".
type Tag [4]byte

// TagOf returns the tag spelled s. It panics unless s is four bytes.
func TagOf(s string) Tag {
	if len(s) != 4 {
		panic("assets: a tag is four bytes: " + s)
	}
	return Tag([]byte(s))
}

func (t Tag) String() string { return string(t[:]) }

// Chunk is one tagged section of a container.
type Chunk struct {
	Tag  Tag
	Data []byte
}

// Container is the file format every baked asset uses: a 64-byte header
// naming the asset's kind, format version and GUID, a chunk table, and
// chunks aligned to 64 bytes. See the package documentation for the byte
// layout.
//
// The world plugin writes binary baked scenes as containers of
// [KindScene], with chunk tags of its own.
type Container struct {
	Kind          Kind
	FormatVersion uint32
	GUID          GUID
	Chunks        []Chunk
}

// Add appends a chunk. Tags may repeat; readers see chunks in order.
func (c *Container) Add(tag Tag, data []byte) { c.Chunks = append(c.Chunks, Chunk{tag, data}) }

// Chunk returns the data of the first chunk tagged tag.
func (c *Container) Chunk(tag Tag) ([]byte, bool) {
	for _, ch := range c.Chunks {
		if ch.Tag == tag {
			return ch.Data, true
		}
	}
	return nil, false
}

// MustChunk is Chunk that fails with [ErrCorrupt] when the chunk is missing.
func (c *Container) MustChunk(tag Tag) ([]byte, error) {
	if d, ok := c.Chunk(tag); ok {
		return d, nil
	}
	return nil, fmt.Errorf("%w: %s container has no %s chunk", ErrCorrupt, c.Kind, tag)
}

var castagnoli = crc32.MakeTable(crc32.Castagnoli)

func alignUp(n uint64) uint64 { return (n + ContainerAlign - 1) &^ (ContainerAlign - 1) }

// Encode returns the container's bytes. The output depends only on the
// container's contents, so baking the same input twice gives the same bytes.
func (c *Container) Encode() []byte {
	sizes := make([]int, len(c.Chunks))
	for i, ch := range c.Chunks {
		sizes[i] = len(ch.Data)
	}
	return c.encode(sizes, func(i int, dst []byte) { copy(dst, c.Chunks[i].Data) })
}

// encode lets a producer write each chunk directly into its final location.
// The tags and sizes must be in the same order as the writes.
func (c *Container) encode(sizes []int, write func(int, []byte)) []byte {
	tableEnd := uint64(headerSize + tableEntrySize*len(c.Chunks))
	offset := alignUp(tableEnd)
	size := offset
	for _, n := range sizes {
		size = alignUp(size + uint64(n))
	}
	b := make([]byte, size)
	copy(b, containerMagic)
	le := binary.LittleEndian
	le.PutUint16(b[4:], ContainerVersion)
	le.PutUint16(b[6:], uint16(c.Kind))
	le.PutUint32(b[8:], c.FormatVersion)
	le.PutUint32(b[12:], uint32(len(c.Chunks)))
	copy(b[16:32], c.GUID[:])
	le.PutUint64(b[32:], size)
	for i, ch := range c.Chunks {
		e := b[headerSize+tableEntrySize*i:]
		copy(e[0:4], ch.Tag[:])
		end := offset + uint64(sizes[i])
		dst := b[offset:end:end]
		write(i, dst)
		le.PutUint64(e[8:], offset)
		le.PutUint64(e[16:], uint64(len(dst)))
		le.PutUint32(e[24:], crc32.Checksum(dst, castagnoli))
		offset = alignUp(end)
	}
	le.PutUint32(b[headerCRCOffset:], headerCRC(b[:tableEnd]))
	return b
}

// headerCRC is the CRC-32C of the header and chunk table with the CRC field
// itself read as zero.
func headerCRC(p []byte) uint32 {
	var zero [4]byte
	crc := crc32.Update(0, castagnoli, p[:headerCRCOffset])
	crc = crc32.Update(crc, castagnoli, zero[:])
	return crc32.Update(crc, castagnoli, p[headerCRCOffset+4:])
}

// PeekHeader reads only the fixed header of a container: its kind, format
// version and GUID. It checks the magic and container version but no
// checksum.
func PeekHeader(b []byte) (kind Kind, formatVersion uint32, guid GUID, err error) {
	if len(b) < headerSize || string(b[:4]) != containerMagic {
		return 0, 0, GUID{}, fmt.Errorf("%w: not a bake container", ErrCorrupt)
	}
	le := binary.LittleEndian
	if v := le.Uint16(b[4:]); v != ContainerVersion {
		return 0, 0, GUID{}, fmt.Errorf("%w: container version %d (this binary reads %d)", ErrVersion, v, ContainerVersion)
	}
	copy(guid[:], b[16:32])
	return Kind(le.Uint16(b[6:])), le.Uint32(b[8:]), guid, nil
}

// DecodeContainer parses a container and verifies its checksums, sizes and
// alignment. The chunks' Data slices alias b; b must not change while they
// are in use. It never panics on malformed input.
func DecodeContainer(b []byte, lim Limits) (*Container, error) {
	kind, fv, guid, err := PeekHeader(b)
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > lim.MaxFileBytes {
		return nil, fmt.Errorf("%w: %d-byte container (limit %d)", ErrLimit, len(b), lim.MaxFileBytes)
	}
	le := binary.LittleEndian
	if s := le.Uint64(b[32:]); s != uint64(len(b)) {
		return nil, fmt.Errorf("%w: container says %d bytes, have %d", ErrCorrupt, s, len(b))
	}
	if !kind.Valid() {
		return nil, fmt.Errorf("%w: unknown kind %d", ErrCorrupt, uint16(kind))
	}
	for _, x := range b[44:headerSize] {
		if x != 0 {
			return nil, fmt.Errorf("%w: reserved header bytes are not zero", ErrCorrupt)
		}
	}
	chunks := le.Uint32(b[12:])
	if int64(chunks) > int64(lim.MaxChunks) {
		return nil, fmt.Errorf("%w: %d chunks (limit %d)", ErrLimit, chunks, lim.MaxChunks)
	}
	if headerSize+tableEntrySize*int64(chunks) > int64(len(b)) {
		return nil, fmt.Errorf("%w: chunk table runs past the end", ErrCorrupt)
	}
	n := int(chunks)
	tableEnd := headerSize + tableEntrySize*n
	if got, want := headerCRC(b[:tableEnd]), le.Uint32(b[headerCRCOffset:]); got != want {
		return nil, fmt.Errorf("%w: header checksum %08x, want %08x", ErrCorrupt, got, want)
	}
	c := &Container{Kind: kind, FormatVersion: fv, GUID: guid, Chunks: make([]Chunk, n)}
	next := alignUp(uint64(tableEnd))
	for i := range n {
		e := b[headerSize+tableEntrySize*i:]
		if le.Uint32(e[4:]) != 0 || le.Uint32(e[28:]) != 0 {
			return nil, fmt.Errorf("%w: chunk %d has reserved bits set", ErrCorrupt, i)
		}
		off, size := le.Uint64(e[8:]), le.Uint64(e[16:])
		if off != next || size > uint64(len(b)) || off > uint64(len(b))-size {
			return nil, fmt.Errorf("%w: chunk %d at %d+%d is out of place", ErrCorrupt, i, off, size)
		}
		data := b[off : off+size : off+size]
		if got, want := crc32.Checksum(data, castagnoli), le.Uint32(e[24:]); got != want {
			return nil, fmt.Errorf("%w: chunk %d (%s) checksum %08x, want %08x", ErrCorrupt, i, string(e[0:4]), got, want)
		}
		c.Chunks[i] = Chunk{Tag: Tag(e[0:4]), Data: data}
		next = alignUp(off + size)
	}
	if next != uint64(len(b)) {
		return nil, fmt.Errorf("%w: %d bytes after the last chunk", ErrCorrupt, uint64(len(b))-next)
	}
	return c, nil
}

// Equal reports whether two containers have the same header and chunks.
func (c *Container) Equal(o *Container) bool {
	return c.Kind == o.Kind && c.FormatVersion == o.FormatVersion && c.GUID == o.GUID &&
		slices.EqualFunc(c.Chunks, o.Chunks, func(a, b Chunk) bool {
			return a.Tag == b.Tag && string(a.Data) == string(b.Data)
		})
}
