package ktx2

import (
	"bytes"
	"encoding/binary"
	"errors"
	"reflect"
	"testing"

	"github.com/trogonengine/core/contracts/assets"
)

func testTexture(f assets.TextureFormat) *assets.Texture {
	t := &assets.Texture{Name: "t", Format: f, Width: 24, Height: 16}
	for i := range assets.MaxMips(t.Width, t.Height) {
		w, h := t.MipSize(i)
		m := make([]byte, f.MipBytes(w, h))
		for k := range m {
			m[k] = byte(k*31 + i)
		}
		t.Mips = append(t.Mips, m)
	}
	return t
}

// TestRoundTrip writes every format the engine has, plainly and with
// ZLIB, and reads back the same texture.
func TestRoundTrip(t *testing.T) {
	n := 0
	for f := assets.TexRGBA8; f.Valid(); f++ {
		src := testTexture(f)
		if f.BlockSize() == 6 {
			src = testTexture(f)
			src.Width, src.Height = 24, 18
			src.Mips = testTextureSized(f, 24, 18)
		}
		for _, sc := range []uint32{SupercompressionNone, SupercompressionZLIB} {
			k, err := FromTexture(src)
			if err != nil {
				t.Fatalf("%s: %v", f, err)
			}
			k.Supercompression = sc
			b, err := k.Encode()
			if err != nil {
				t.Fatalf("%s: %v", f, err)
			}
			r, err := Read(b)
			if err != nil {
				t.Fatalf("%s scheme %d: %v", f, sc, err)
			}
			got, err := r.Texture("t")
			if err != nil {
				t.Fatalf("%s: %v", f, err)
			}
			if got.Format != f || got.Width != src.Width || got.Height != src.Height || !reflect.DeepEqual(got.Mips, src.Mips) {
				t.Errorf("%s scheme %d: read back %s %dx%d, %d mips", f, sc, got.Format, got.Width, got.Height, len(got.Mips))
			}
			if err := got.Validate(assets.DefaultLimits()); err != nil {
				t.Errorf("%s: %v", f, err)
			}
			if string(r.KeyValues["KTXwriter"]) != "Trogon Engine assets\x00" {
				t.Errorf("%s: writer %q", f, r.KeyValues["KTXwriter"])
			}
			if sc == SupercompressionNone {
				// Each level starts on a multiple of its block size and 4.
				for i := range len(src.Mips) {
					off := binary.LittleEndian.Uint64(b[80+24*i:])
					if off%uint64(lcm4(f.BlockBytes())) != 0 {
						t.Errorf("%s level %d at %d", f, i, off)
					}
				}
			}
			n++
		}
	}
	if n != 2*20 {
		t.Errorf("%d formats round-tripped", n/2)
	}
}

func testTextureSized(f assets.TextureFormat, w, h uint32) [][]byte {
	var mips [][]byte
	for i := range assets.MaxMips(w, h) {
		m := make([]byte, f.MipBytes(max(w>>i, 1), max(h>>i, 1)))
		for k := range m {
			m[k] = byte(k * 13)
		}
		mips = append(mips, m)
	}
	return mips
}

// handMade is an 8x8 ETC2 RGBA8 sRGB texture with two levels, laid out
// byte by byte from the KTX 2.0 specification rather than by Encode.
func handMade() []byte {
	le := binary.LittleEndian
	var b []byte
	u32 := func(v uint32) { b = le.AppendUint32(b, v) }
	u64 := func(v uint64) { b = le.AppendUint64(b, v) }
	b = append(b, 0xAB, 0x4B, 0x54, 0x58, 0x20, 0x32, 0x30, 0xBB, 0x0D, 0x0A, 0x1A, 0x0A)
	u32(152) // VK_FORMAT_ETC2_R8G8B8A8_SRGB_BLOCK
	u32(1)   // typeSize
	u32(8)   // pixelWidth
	u32(8)   // pixelHeight
	u32(0)   // pixelDepth
	u32(0)   // layerCount
	u32(1)   // faceCount
	u32(2)   // levelCount
	u32(0)   // supercompressionScheme
	// Index: DFD right after the two level entries (80 + 48 = 128), 60
	// bytes; key/value data at 188, 44 bytes; no global data.
	u32(128)
	u32(60)
	u32(188)
	u32(44)
	u64(0)
	u64(0)
	// Level index: the key/value data ends at 232; level 1 (one block,
	// 16 bytes) is aligned up to 240, level 0 (four blocks) follows.
	u64(256)
	u64(64)
	u64(64)
	u64(240)
	u64(16)
	u64(16)
	// DFD: total size, then the basic block of 24 + 2*16 bytes.
	u32(60)
	u32(0)                  // vendorId 0, descriptorType 0
	u32(2 | 56<<16)         // versionNumber 2 (1.3), descriptorBlockSize 56
	u32(161 | 1<<8 | 2<<16) // colorModel ETC2, primaries BT709, transfer sRGB, flags 0
	u32(3 | 3<<8)           // texelBlockDimension 4x4x1x1
	u32(16)                 // bytesPlane0 16
	u32(0)
	u32(0 | 63<<16 | 15<<24) // alpha: bits 0..63
	u32(0)
	u32(0)
	u32(0xFFFFFFFF)
	u32(64 | 63<<16 | 2<<24) // colour: bits 64..127
	u32(0)
	u32(0)
	u32(0xFFFFFFFF)
	// Key/value data, sorted by key: "KTXorientation" "rd\0" (18 bytes,
	// 2 of padding), "KTXwriter" "hand\0" (15 bytes, 1 of padding).
	u32(18)
	b = append(b, "KTXorientation\x00rd\x00\x00\x00"...)
	u32(15)
	b = append(b, "KTXwriter\x00hand\x00\x00"...)
	// Padding to 240, level 1, then level 0.
	b = append(b, make([]byte, 8)...)
	b = append(b, bytes.Repeat([]byte{1}, 16)...)
	b = append(b, bytes.Repeat([]byte{0}, 64)...)
	return b
}

func TestHandMade(t *testing.T) {
	b := handMade()
	if len(b) != 320 {
		t.Fatalf("hand-made file is %d bytes", len(b))
	}
	f, err := Read(b)
	if err != nil {
		t.Fatal(err)
	}
	if f.VkFormat != 152 || f.Width != 8 || f.Height != 8 || len(f.Levels) != 2 || len(f.Levels[0]) != 64 || f.Levels[1][0] != 1 {
		t.Fatalf("read %+v", f)
	}
	if string(f.KeyValues["KTXorientation"]) != "rd\x00" || string(f.KeyValues["KTXwriter"]) != "hand\x00" {
		t.Errorf("key/values %q", f.KeyValues)
	}
	d, err := ParseDFD(f.DFD)
	if err != nil {
		t.Fatal(err)
	}
	if d.Model != ModelETC2 || d.Transfer != TransferSRGB || d.BlockDim != [4]uint8{3, 3} || d.BytesPlane[0] != 16 || len(d.Samples) != 2 ||
		d.Samples[0].Channel != 15 || d.Samples[1].BitOffset != 64 || d.Samples[1].BitLength != 63 {
		t.Errorf("descriptor %+v", d)
	}
	tex, err := f.Texture("hand")
	if err != nil || tex.Format != assets.TexETC2RGBA8SRGB || tex.Validate(assets.DefaultLimits()) != nil {
		t.Fatalf("texture %+v: %v", tex, err)
	}
	// What the package writes for the same format is the same descriptor.
	dfd, _ := BasicDFD(152, false)
	if !bytes.Equal(dfd, f.DFD) {
		t.Errorf("BasicDFD(152):\n%x\nhand-made:\n%x", dfd, f.DFD)
	}
	// And the whole file, but for the key/value data.
	tex.Mips = f.Levels
	k, _ := FromTexture(tex)
	k.KeyValues = f.KeyValues
	out, err := k.Encode()
	if err != nil || !bytes.Equal(out, b) {
		t.Errorf("Encode differs from the hand-made file (%v):\n%x\n%x", err, out, b)
	}
}

func TestReadErrors(t *testing.T) {
	good := handMade()
	le := binary.LittleEndian
	for _, c := range []struct {
		name string
		edit func(b []byte) []byte
		want error
	}{
		{"truncated", func(b []byte) []byte { return b[:len(b)-1] }, assets.ErrCorrupt},
		{"identifier", func(b []byte) []byte { b[1] = 'k'; return b }, assets.ErrCorrupt},
		{"zstd", func(b []byte) []byte { le.PutUint32(b[44:], 2); return b }, assets.ErrUnsupported},
		{"basis", func(b []byte) []byte { le.PutUint32(b[44:], 1); return b }, assets.ErrUnsupported},
		{"uastc", func(b []byte) []byte { le.PutUint32(b[12:], 0); return b }, assets.ErrUnsupported},
		{"level size", func(b []byte) []byte { le.PutUint32(b[20:], 16); return b }, assets.ErrCorrupt},
		{"dfd size", func(b []byte) []byte { le.PutUint32(b[128:], 61); return b }, assets.ErrCorrupt},
		{"dfd version", func(b []byte) []byte { b[136] = 1; return b }, assets.ErrCorrupt},
		{"faces", func(b []byte) []byte { le.PutUint32(b[36:], 2); return b }, assets.ErrCorrupt},
		{"kvd length", func(b []byte) []byte { le.PutUint32(b[188:], 400); return b }, assets.ErrCorrupt},
		{"level past end", func(b []byte) []byte { le.PutUint64(b[104:], 310); return b }, assets.ErrCorrupt},
	} {
		b := c.edit(bytes.Clone(good))
		if _, err := Read(b); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
		}
	}
	// A transfer function that contradicts the format.
	f, _ := Read(good)
	f.DFD[14] = TransferLinear
	if _, err := f.Texture("x"); !errors.Is(err, assets.ErrCorrupt) {
		t.Errorf("linear transfer on an sRGB format: %v", err)
	}
	// Formats the engine lacks, and arrays, read but do not import.
	f, _ = Read(good)
	f.Layers = 2
	if _, err := f.Texture("x"); !errors.Is(err, assets.ErrUnsupported) {
		t.Errorf("array: %v", err)
	}
}
