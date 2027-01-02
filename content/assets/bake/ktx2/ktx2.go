// Package ktx2 reads and writes KTX 2.0 texture containers (Khronos, KTX
// File Format Specification 2.0) for 2D textures and their mip chains.
//
// Levels may be stored plainly, with Zstandard (scheme 2) or with ZLIB
// (scheme 3). Basis Universal data, including UASTC inside a Zstandard
// frame, requires a transcoder and returns [assets.ErrUnsupported].
//
// [File.Texture] and [FromTexture] convert to and from the engine's baked
// texture for the formats both know: RGBA8, BC1/4/5/7, ETC2, EAC and ASTC
// 4x4, 6x6 and 8x8, sRGB where the format has it.
package ktx2

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"io"
	"slices"

	"github.com/klauspost/compress/zstd"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// Identifier is the 12 bytes a KTX 2.0 file starts with.
var Identifier = [12]byte{0xAB, 'K', 'T', 'X', ' ', '2', '0', 0xBB, '\r', '\n', 0x1A, '\n'}

// Supercompression schemes.
const (
	SupercompressionNone      = 0
	SupercompressionBasisLZ   = 1
	SupercompressionZstandard = 2
	SupercompressionZLIB      = 3
)

// File is a decoded KTX 2.0 file. Levels hold the plain data of each mip
// level, largest first: every face, layer and depth slice of the level,
// as the specification orders them.
type File struct {
	VkFormat         uint32
	TypeSize         uint32
	Width, Height    uint32
	Depth            uint32 // 0 for a 2D texture
	Layers           uint32 // 0 when not an array
	Faces            uint32 // 1, or 6 for a cube map
	Supercompression uint32
	// DFD is the data format descriptor, dfdTotalSize included.
	DFD []byte
	// KeyValues holds the key/value data, keys sorted on write.
	KeyValues map[string][]byte
	Levels    [][]byte
}

// MaxBytes bounds the total size of the decoded levels.
const MaxBytes = 1 << 30

const headerBytes = 12 + 9*4 + 4*4 + 2*8 // identifier, header, index

func corrupt(format string, args ...any) error {
	return fmt.Errorf("%w: ktx2: %s", assets.ErrCorrupt, fmt.Sprintf(format, args...))
}

// Read decodes a KTX 2.0 file. The levels are copies; nothing aliases b.
func Read(b []byte) (*File, error) {
	return read(b, nil)
}

// ReadTexture checks the baker's source limits before inflating any
// level. It accepts a source up to twice the target size for resampling.
func ReadTexture(name string, b []byte, lim assets.Limits) (*assets.Texture, error) {
	f, err := read(b, &lim)
	if err != nil {
		return nil, err
	}
	return f.Texture(name)
}

func read(b []byte, lim *assets.Limits) (*File, error) {
	if len(b) < headerBytes || !bytes.Equal(b[:12], Identifier[:]) {
		return nil, corrupt("not a KTX 2.0 file")
	}
	le := binary.LittleEndian
	u32 := func(off int) uint32 { return le.Uint32(b[off:]) }
	f := &File{
		VkFormat: u32(12), TypeSize: u32(16), Width: u32(20), Height: u32(24), Depth: u32(28),
		Layers: u32(32), Faces: u32(36), Supercompression: u32(44),
	}
	levels := max(u32(40), 1)
	dfdOff, dfdLen, kvdOff, kvdLen := u32(48), u32(52), u32(56), u32(60)
	sgdOff, sgdLen := le.Uint64(b[64:]), le.Uint64(b[72:])
	switch {
	case f.Width == 0:
		return nil, corrupt("width 0")
	case f.Faces != 1 && f.Faces != 6:
		return nil, corrupt("%d faces", f.Faces)
	case levels > 32:
		return nil, corrupt("%d levels", levels)
	case f.Supercompression == SupercompressionBasisLZ || f.VkFormat == 0:
		return nil, fmt.Errorf("%w: ktx2: Basis Universal data (supercompression %d, vkFormat %d) needs a transcoder",
			assets.ErrUnsupported, f.Supercompression, f.VkFormat)
	case f.Supercompression != SupercompressionNone && f.Supercompression != SupercompressionZstandard && f.Supercompression != SupercompressionZLIB:
		return nil, fmt.Errorf("%w: ktx2: supercompression scheme %d", assets.ErrUnsupported, f.Supercompression)
	}
	remaining := uint64(MaxBytes)
	if lim != nil {
		if int64(len(b)) > lim.MaxFileBytes || uint64(max(f.Width, f.Height)) > 2*uint64(lim.MaxTextureSize) {
			return nil, fmt.Errorf("%w: ktx2: %dx%d, %d source bytes", assets.ErrLimit, f.Width, f.Height, len(b))
		}
		remaining = min(remaining, uint64(lim.MaxFileBytes))
		if _, err := f.textureFormat(); err != nil {
			return nil, err
		}
	}
	span := func(off, n uint64, what string) ([]byte, error) {
		if off > uint64(len(b)) || n > uint64(len(b))-off {
			return nil, corrupt("%s at %d+%d is outside the file of %d bytes", what, off, n, len(b))
		}
		return b[off : off+n], nil
	}
	if dfdLen < 4 {
		return nil, corrupt("no data format descriptor")
	}
	dfd, err := span(uint64(dfdOff), uint64(dfdLen), "data format descriptor")
	if err != nil {
		return nil, err
	}
	if le.Uint32(dfd) != dfdLen {
		return nil, corrupt("dfdTotalSize %d, dfdByteLength %d", le.Uint32(dfd), dfdLen)
	}
	f.DFD = slices.Clone(dfd)
	if _, err := ParseDFD(f.DFD); err != nil {
		return nil, err
	}
	kvd, err := span(uint64(kvdOff), uint64(kvdLen), "key/value data")
	if err != nil {
		return nil, err
	}
	if f.KeyValues, err = parseKVD(kvd); err != nil {
		return nil, err
	}
	if _, err := span(sgdOff, sgdLen, "supercompression global data"); err != nil {
		return nil, err
	}
	index, err := span(80, uint64(levels)*24, "level index")
	if err != nil {
		return nil, err
	}
	// Check every index entry and the total output budget before reserving
	// storage. In particular a tiny file can point many entries at one frame.
	for i := range int(levels) {
		e := index[24*i:]
		off, n, plain := le.Uint64(e), le.Uint64(e[8:]), le.Uint64(e[16:])
		if _, err := span(off, n, fmt.Sprintf("level %d", i)); err != nil {
			return nil, err
		}
		if n == 0 || plain == 0 || plain > MaxBytes {
			return nil, corrupt("level %d is %d bytes", i, plain)
		}
		if want, ok := f.levelBytes(i); ok && plain != want {
			return nil, corrupt("level %d holds %d bytes, want %d", i, plain, want)
		}
		if plain > remaining {
			return nil, fmt.Errorf("%w: ktx2: decoded mip chain exceeds byte budget at level %d", assets.ErrLimit, i)
		}
		remaining -= plain
		if f.Supercompression == SupercompressionNone && n != plain {
			return nil, corrupt("level %d: byteLength %d, uncompressedByteLength %d", i, n, plain)
		}
	}
	var decoder *zstd.Decoder
	if f.Supercompression == SupercompressionZstandard {
		decoder, err = zstd.NewReader(nil, zstd.WithDecoderConcurrency(1),
			zstd.WithDecoderMaxMemory(MaxBytes), zstd.WithDecodeAllCapLimit(true))
		if err != nil {
			return nil, err
		}
		defer decoder.Close()
	}
	for i := range int(levels) {
		e := index[24*i:]
		off, n, plain := le.Uint64(e), le.Uint64(e[8:]), le.Uint64(e[16:])
		data := b[off : off+n]
		var out []byte
		switch f.Supercompression {
		case SupercompressionNone:
			out = slices.Clone(data)
		case SupercompressionZstandard:
			// Enforce the index's exact output capacity even for frames
			// whose Zstandard headers omit the content size.
			out, err = decoder.DecodeAll(data, make([]byte, 0, plain))
		case SupercompressionZLIB:
			out, err = inflate(data, plain)
		}
		if err != nil {
			return nil, corrupt("level %d: %v", i, err)
		}
		if uint64(len(out)) != plain {
			return nil, corrupt("level %d decoded to %d bytes, want %d", i, len(out), plain)
		}
		f.Levels = append(f.Levels, out)
	}
	return f, nil
}

func inflate(data []byte, plain uint64) ([]byte, error) {
	zr, err := zlib.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	// Read through the checksum, stopping at the first excess byte.
	return io.ReadAll(io.LimitReader(zr, int64(plain)+1))
}

// levelBytes returns the plain size of level i, when the format is known.
func (f *File) levelBytes(i int) (uint64, bool) {
	vf, ok := formats[f.VkFormat]
	if !ok {
		return 0, false
	}
	w, h := max(f.Width>>i, 1), max(max(f.Height, 1)>>i, 1)
	d := max(max(f.Depth, 1)>>i, 1)
	block := uint64(vf.tex.BlockSize())
	size := uint64(vf.tex.BlockBytes())
	for _, factor := range [...]uint64{
		(uint64(w) + block - 1) / block, (uint64(h) + block - 1) / block,
		uint64(d), uint64(max(f.Layers, 1)), uint64(f.Faces),
	} {
		if factor > MaxBytes/size {
			return MaxBytes + 1, true
		}
		size *= factor
	}
	return size, true
}

func parseKVD(b []byte) (map[string][]byte, error) {
	kv := map[string][]byte{}
	for len(b) > 0 {
		if len(b) < 4 {
			return nil, corrupt("truncated key/value data")
		}
		n := binary.LittleEndian.Uint32(b)
		if uint64(n) > uint64(len(b)-4) {
			return nil, corrupt("key/value pair of %d bytes", n)
		}
		pair := b[4 : 4+n]
		k := bytes.IndexByte(pair, 0)
		if k <= 0 {
			return nil, corrupt("key/value pair without a key")
		}
		kv[string(pair[:k])] = slices.Clone(pair[k+1:])
		b = b[min(len(b), 4+int(n+3)&^3):]
	}
	return kv, nil
}

// Encode stores the levels plainly or compresses each one independently
// with Zstandard or ZLIB. A nil DFD is generated from the format ([BasicDFD]).
func (f *File) Encode() ([]byte, error) {
	if len(f.Levels) == 0 || len(f.Levels) > 32 {
		return nil, fmt.Errorf("ktx2: %d levels", len(f.Levels))
	}
	var encoder *zstd.Encoder
	switch f.Supercompression {
	case SupercompressionNone, SupercompressionZLIB:
	case SupercompressionZstandard:
		var err error
		encoder, err = zstd.NewWriter(nil, zstd.WithEncoderConcurrency(1))
		if err != nil {
			return nil, err
		}
		defer encoder.Close()
	default:
		return nil, fmt.Errorf("%w: ktx2: writing supercompression %d", assets.ErrUnsupported, f.Supercompression)
	}
	dfd := f.DFD
	if dfd == nil {
		var err error
		if dfd, err = BasicDFD(f.VkFormat, f.Supercompression != SupercompressionNone); err != nil {
			return nil, err
		}
	}
	remaining := MaxBytes
	for i, l := range f.Levels {
		if len(l) == 0 || len(l) > remaining {
			return nil, fmt.Errorf("ktx2: invalid level %d size %d, %d bytes remaining", i, len(l), remaining)
		}
		remaining -= len(l)
		if want, ok := f.levelBytes(i); ok && uint64(len(l)) != want {
			return nil, fmt.Errorf("ktx2: level %d has %d bytes, want %d", i, len(l), want)
		}
	}
	var kvd []byte
	keys := slices.Sorted(func(yield func(string) bool) {
		for k := range f.KeyValues {
			if !yield(k) {
				return
			}
		}
	})
	for _, k := range keys {
		v := f.KeyValues[k]
		kvd = binary.LittleEndian.AppendUint32(kvd, uint32(len(k)+1+len(v)))
		kvd = append(append(append(kvd, k...), 0), v...)
		for len(kvd)%4 != 0 {
			kvd = append(kvd, 0)
		}
	}
	n := len(f.Levels)
	dfdOff := headerBytes + 24*n
	kvdOff := dfdOff + len(dfd)
	out := make([]byte, kvdOff+len(kvd))
	copy(out, Identifier[:])
	le := binary.LittleEndian
	for i, v := range []uint32{f.VkFormat, f.TypeSize, f.Width, f.Height, f.Depth, f.Layers, f.Faces, uint32(n), f.Supercompression,
		uint32(dfdOff), uint32(len(dfd)), uint32(kvdOff), uint32(len(kvd))} {
		le.PutUint32(out[12+4*i:], v)
	}
	if len(kvd) == 0 {
		le.PutUint32(out[56:], 0)
	}
	copy(out[dfdOff:], dfd)
	copy(out[kvdOff:], kvd)
	// Levels go smallest first, each aligned to its block size and 4
	// (lcm), or unaligned when supercompressed.
	align := 1
	if f.Supercompression == SupercompressionNone {
		align = 4
		if vf, ok := formats[f.VkFormat]; ok {
			align = lcm4(vf.tex.BlockBytes())
		}
	}
	for i := n - 1; i >= 0; i-- {
		data := f.Levels[i]
		switch f.Supercompression {
		case SupercompressionZstandard:
			data = encoder.EncodeAll(data, nil)
		case SupercompressionZLIB:
			var z bytes.Buffer
			zw, _ := zlib.NewWriterLevel(&z, zlib.BestCompression)
			_, _ = zw.Write(data)
			_ = zw.Close()
			data = z.Bytes()
		}
		for len(out)%align != 0 {
			out = append(out, 0)
		}
		e := out[headerBytes+24*i:]
		le.PutUint64(e, uint64(len(out)))
		le.PutUint64(e[8:], uint64(len(data)))
		le.PutUint64(e[16:], uint64(len(f.Levels[i])))
		out = append(out, data...)
	}
	return out, nil
}

func lcm4(n int) int {
	switch {
	case n <= 0:
		return 4
	case n%4 == 0:
		return n
	case n%2 == 0:
		return 2 * n
	}
	return 4 * n
}

// FromTexture returns t as a KTX 2.0 file with its mip chain, uncompressed
// by any supercompression scheme. The writer key names the engine.
func FromTexture(t *assets.Texture) (*File, error) {
	vk, ok := VkFormatOf(t.Format)
	if !ok {
		return nil, fmt.Errorf("%w: ktx2: texture format %s", assets.ErrUnsupported, t.Format)
	}
	return &File{
		VkFormat: vk, TypeSize: 1, Width: t.Width, Height: t.Height, Faces: 1,
		KeyValues: map[string][]byte{"KTXwriter": []byte("Trogon Engine assets\x00")},
		Levels:    slices.Clone(t.Mips),
	}, nil
}

// Texture returns the file as a baked texture named name. It is an
// [assets.ErrUnsupported] error for a format the engine has no texture
// format for, a cube map, an array or a 3D texture.
func (f *File) Texture(name string) (*assets.Texture, error) {
	format, err := f.textureFormat()
	if err != nil {
		return nil, err
	}
	d, err := ParseDFD(f.DFD)
	if err != nil {
		return nil, err
	}
	if d.Transfer == TransferSRGB != format.SRGB() {
		return nil, corrupt("vkFormat %d with transfer function %d", f.VkFormat, d.Transfer)
	}
	return &assets.Texture{Name: name, Format: format, Width: f.Width, Height: max(f.Height, 1), Mips: f.Levels}, nil
}

func (f *File) textureFormat() (assets.TextureFormat, error) {
	vf, ok := formats[f.VkFormat]
	switch {
	case !ok:
		return 0, fmt.Errorf("%w: ktx2: vkFormat %d", assets.ErrUnsupported, f.VkFormat)
	case f.Faces != 1 || f.Layers > 1 || f.Depth > 1:
		return 0, fmt.Errorf("%w: ktx2: %d faces, %d layers, depth %d: only 2D textures import", assets.ErrUnsupported, f.Faces, f.Layers, f.Depth)
	}
	return vf.tex, nil
}

// VkFormatOf returns the VkFormat of a texture format.
func VkFormatOf(t assets.TextureFormat) (uint32, bool) {
	for vk, vf := range formats {
		if vf.tex == t {
			return vk, true
		}
	}
	return 0, false
}

// TextureFormatOf returns the engine's texture format for a VkFormat.
func TextureFormatOf(vk uint32) (assets.TextureFormat, bool) {
	vf, ok := formats[vk]
	return vf.tex, ok
}
