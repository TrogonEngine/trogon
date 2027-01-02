package texcodec

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/draw"
	"image/png"
	"math"
	"os"
	"runtime"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// testImage is an RGBA8 image, rows packed.
type testImage struct {
	name string
	pix  []byte
	w, h int
}

func loadPNG(t testing.TB, name string) testImage {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	n := image.NewNRGBA(image.Rect(0, 0, img.Bounds().Dx(), img.Bounds().Dy()))
	draw.Draw(n, n.Bounds(), img, img.Bounds().Min, draw.Src)
	return testImage{name, n.Pix, n.Rect.Dx(), n.Rect.Dy()}
}

// synthetic returns a 64x48 image of smooth gradients, noise, hard edges
// and a varying alpha.
func synthetic() testImage {
	w, h := 64, 48
	pix := make([]byte, 4*w*h)
	s := uint32(12345)
	for y := range h {
		for x := range w {
			s ^= s << 13
			s ^= s >> 17
			s ^= s << 5
			n := int(s%17) - 8
			o := 4 * (y*w + x)
			r, g, b := 4*x, 5*y, 128+2*(x-y)
			if (x/8+y/8)%3 == 0 {
				r, g, b = 255-r/2, g/3, 40
			}
			pix[o] = byte(clamp8(r + n))
			pix[o+1] = byte(clamp8(g + n))
			pix[o+2] = byte(clamp8(b - n))
			pix[o+3] = byte(clamp8(255 - 3*x + y))
		}
	}
	return testImage{"synthetic", pix, w, h}
}

// psnr compares the channels in mask (bit c for channel c).
func psnr(a, b []byte, mask int) float64 {
	var se float64
	n := 0
	for i := range a {
		if mask>>(i%4)&1 == 0 {
			continue
		}
		d := float64(int(a[i]) - int(b[i]))
		se += d * d
		n++
	}
	if se == 0 {
		return math.Inf(1)
	}
	return 10 * math.Log10(255*255/(se/float64(n)))
}

func opaque(img testImage) testImage {
	pix := slices.Clone(img.pix)
	for i := 3; i < len(pix); i += 4 {
		pix[i] = 255
	}
	return testImage{img.name + "-opaque", pix, img.w, img.h}
}

func TestRoundTripPSNR(t *testing.T) {
	images := []testImage{loadPNG(t, "scene.png"), loadPNG(t, "bird.png"), synthetic()}
	for _, c := range []struct {
		f      gfx.TextureFormat
		mask   int
		min    float64
		opaque bool
	}{
		{gfx.FormatETC2RGB8Unorm, 7, 27.5, true},
		{gfx.FormatETC2RGB8UnormSRGB, 7, 27.5, true},
		{gfx.FormatETC2RGBA8Unorm, 15, 28.5, false},
		{gfx.FormatETC2RGBA8UnormSRGB, 15, 28.5, false},
		{gfx.FormatEACR11Unorm, 1, 40, false},
		{gfx.FormatEACRG11Unorm, 3, 40, false},
		{gfx.FormatASTC4x4Unorm, 15, 31.5, false},
		{gfx.FormatASTC4x4UnormSRGB, 15, 31.5, false},
		{gfx.FormatASTC4x4Unorm, 7, 30.5, true},
		{gfx.FormatASTC6x6Unorm, 15, 29.5, false},
		{gfx.FormatASTC6x6UnormSRGB, 7, 28.0, true},
		{gfx.FormatASTC8x8Unorm, 15, 26.5, false},
		{gfx.FormatASTC8x8UnormSRGB, 7, 25.5, true},
	} {
		for _, img := range images {
			if c.opaque {
				img = opaque(img)
			}
			enc, err := Encode(c.f, img.pix, img.w, img.h)
			if err != nil {
				t.Fatalf("%s %s: %v", c.f, img.name, err)
			}
			if uint64(len(enc)) != gfx.LevelBytes(c.f, uint32(img.w), uint32(img.h), 0) {
				t.Fatalf("%s %s: %d bytes", c.f, img.name, len(enc))
			}
			dec, err := Decode(c.f, img.w, img.h, enc)
			if err != nil {
				t.Fatalf("%s %s: decoding its own output: %v", c.f, img.name, err)
			}
			p := psnr(img.pix, dec, c.mask)
			t.Logf("%-22s %-16s %6.2f dB (%.2f bpp)", c.f, img.name, p, float64(8*len(enc))/float64(img.w*img.h))
			if p < c.min {
				t.Errorf("%s %s: PSNR %.2f dB, want at least %.0f", c.f, img.name, p, c.min)
			}
		}
	}
}

// TestDeterministic encodes the same image twice, serially and on many
// goroutines, and wants the same bytes.
func TestDeterministic(t *testing.T) {
	img := loadPNG(t, "bird.png")
	for _, f := range []gfx.TextureFormat{gfx.FormatETC2RGBA8UnormSRGB, gfx.FormatEACRG11Unorm, gfx.FormatASTC4x4Unorm, gfx.FormatASTC8x8UnormSRGB} {
		a, _ := Encode(f, img.pix, img.w, img.h)
		prev := runtime.GOMAXPROCS(1)
		b, _ := Encode(f, img.pix, img.w, img.h)
		runtime.GOMAXPROCS(max(prev, 4))
		c, _ := Encode(f, img.pix, img.w, img.h)
		runtime.GOMAXPROCS(prev)
		if !bytes.Equal(a, b) || !bytes.Equal(a, c) {
			t.Errorf("%s: output depends on the goroutines", f)
		}
	}
}

// TestUniformExact: one colour survives every format exactly (ASTC as a
// void-extent block), at sizes that leave partial edge blocks.
func TestUniformExact(t *testing.T) {
	for _, f := range []gfx.TextureFormat{gfx.FormatETC2RGBA8Unorm, gfx.FormatASTC4x4UnormSRGB, gfx.FormatASTC6x6Unorm, gfx.FormatASTC8x8Unorm} {
		w, h := 13, 7
		pix := bytes.Repeat([]byte{200, 17, 99, 128}, w*h)
		enc, err := Encode(f, pix, w, h)
		if err != nil {
			t.Fatal(err)
		}
		dec, err := Decode(f, w, h, enc)
		if err != nil {
			t.Fatal(err)
		}
		// ASTC stores the colour exactly; ETC2 to within its modifiers.
		tol := 0
		if f.IsETC2() {
			tol = 3
		}
		for i := range dec {
			if d := int(dec[i]) - int(pix[i]); d < -tol || d > tol {
				t.Fatalf("%s: uniform colour decodes as %v", f, dec[i&^3:i&^3+4])
			}
		}
		if f.IsASTC() && binary.LittleEndian.Uint64(enc)&0x1FF != 0x1FC {
			t.Errorf("%s: uniform block is not void-extent", f)
		}
	}
}

func TestErrors(t *testing.T) {
	if _, err := Encode(gfx.FormatBC1RGBAUnorm, make([]byte, 64), 4, 4); err == nil {
		t.Error("BC1 accepted")
	}
	if _, err := Encode(gfx.FormatASTC4x4Unorm, make([]byte, 60), 4, 4); err == nil {
		t.Error("short image accepted")
	}
	if _, err := Decode(gfx.FormatASTC4x4Unorm, 4, 4, make([]byte, 15)); err == nil {
		t.Error("short level accepted")
	}
	// Block mode 0 is reserved.
	if _, err := Decode(gfx.FormatASTC4x4Unorm, 4, 4, make([]byte, 16)); !errors.Is(err, ErrInvalidBlock) {
		t.Errorf("reserved block mode: %v", err)
	}
	// An HDR void-extent block.
	hdr := make([]byte, 16)
	binary.LittleEndian.PutUint64(hdr, 0xFFFFFFFFFFFFFFFC)
	if _, err := Decode(gfx.FormatASTC4x4Unorm, 4, 4, hdr); !errors.Is(err, ErrInvalidBlock) {
		t.Errorf("HDR void extent: %v", err)
	}
	// A 6x6 weight grid in a 4x4 block.
	var blk bits128
	blk.put(0, 11, int(modeFor[6][6][2]))
	b := make([]byte, 16)
	binary.LittleEndian.PutUint64(b, blk[0])
	if _, err := Decode(gfx.FormatASTC4x4Unorm, 4, 4, b); !errors.Is(err, ErrInvalidBlock) {
		t.Errorf("grid larger than block: %v", err)
	}
	// An HDR endpoint mode (CEM 2) on an otherwise valid block.
	blk = bits128{}
	blk.put(0, 11, int(modeFor[4][4][2]))
	blk.put(13, 4, 2)
	binary.LittleEndian.PutUint64(b, blk[0])
	binary.LittleEndian.PutUint64(b[8:], blk[1])
	if _, err := Decode(gfx.FormatASTC4x4Unorm, 4, 4, b); !errors.Is(err, ErrInvalidBlock) {
		t.Errorf("HDR endpoint mode: %v", err)
	}
}

// TestUnquantTables checks the unquantization tables against values the
// specification's procedure gives.
func TestUnquantTables(t *testing.T) {
	for _, c := range []struct {
		got, want []int
		name      string
	}{
		{colorUnquant[4], []int{0, 255, 51, 204, 102, 153}, "colour 6"},
		{colorUnquant[7], []int{0, 255, 69, 186, 23, 232, 92, 163, 46, 209, 116, 139}, "colour 12"},
		{colorUnquant[6], []int{0, 255, 28, 227, 56, 199, 84, 171, 113, 142}, "colour 10"},
		{weightUnquant[4], []int{0, 64, 12, 52, 25, 39}, "weight 6"},
		{weightUnquant[7], []int{0, 64, 17, 47, 5, 59, 23, 41, 11, 53, 28, 36}, "weight 12"},
		{weightUnquant[1], []int{0, 32, 64}, "weight 3"},
		{weightUnquant[3], []int{0, 16, 32, 48, 64}, "weight 5"},
		{weightUnquant[2], []int{0, 21, 43, 64}, "weight 4"},
		{weightUnquant[5], []int{0, 9, 18, 27, 37, 46, 55, 64}, "weight 8"},
	} {
		if !slices.Equal(c.got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, c.got, c.want)
		}
	}
	// Every table spans its range and hits both ends.
	for q := 4; q < 21; q++ {
		if slices.Min(colorUnquant[q]) != 0 || slices.Max(colorUnquant[q]) != 255 || len(colorUnquant[q]) != iseLevels[q] {
			t.Errorf("colour level %d: %v", iseLevels[q], colorUnquant[q])
		}
		sorted := slices.Sorted(slices.Values(colorUnquant[q]))
		if len(slices.Compact(sorted)) != iseLevels[q] {
			t.Errorf("colour level %d has repeated values", iseLevels[q])
		}
	}
	for q := range 12 {
		if slices.Min(weightUnquant[q]) != 0 || slices.Max(weightUnquant[q]) != 64 {
			t.Errorf("weight level %d: %v", iseLevels[q], weightUnquant[q])
		}
	}
}

// TestISE round-trips every level at lengths that end in partial trit and
// quint groups.
func TestISE(t *testing.T) {
	s := uint32(7)
	for q := range iseLevels {
		for n := 1; n <= 18; n++ {
			if 17+iseBits(n, q) > 128 {
				continue
			}
			vals := make([]int, n)
			for i := range vals {
				s = s*1664525 + 1013904223
				vals[i] = int(s>>8) % iseLevels[q]
			}
			var blk bits128
			iseWrite(&blk, 17, n, q, vals)
			got := make([]int, n)
			iseRead(&blk, 17, n, q, got)
			if !slices.Equal(got, vals) {
				t.Fatalf("level %d, %d values: %v, want %v", iseLevels[q], n, got, vals)
			}
			// Nothing written outside the sequence.
			var mask bits128
			mask.put(0, 17, -1)
			end := 17 + iseBits(n, q)
			for p := end; p < 128; p += 32 {
				mask.put(p, min(32, 128-p), -1)
			}
			if blk[0]&mask[0] != 0 || blk[1]&mask[1] != 0 {
				t.Fatalf("level %d, %d values: bits outside the sequence", iseLevels[q], n)
			}
		}
	}
	for v := range 243 {
		tr := tritDecode[tritEncode[v]]
		if int(tr[0])+3*int(tr[1])+9*int(tr[2])+27*int(tr[3])+81*int(tr[4]) != v {
			t.Fatalf("trits %d", v)
		}
	}
	for v := range 125 {
		qu := quintDecode[quintEncode[v]]
		if int(qu[0])+5*int(qu[1])+25*int(qu[2]) != v {
			t.Fatalf("quints %d", v)
		}
	}
}

func TestBlockModes(t *testing.T) {
	n := 0
	for gw := range 13 {
		for gh := range 13 {
			for q := range 12 {
				m := int(modeFor[gw][gh][q])
				if m == 0 {
					continue
				}
				n++
				bm, ok := decodeBlockMode(m)
				if !ok || bm.gw != gw || bm.gh != gh || bm.q != q || bm.dual {
					t.Errorf("mode %#x decodes to %+v", m, bm)
				}
			}
		}
	}
	// 4x4, 6x6 and 8x8 grids all have modes (8x8 at two levels only).
	if modeFor[4][4][8] == 0 || modeFor[6][6][2] == 0 || modeFor[8][8][0] == 0 || modeFor[8][8][3] != 0 {
		t.Error("missing or impossible modes")
	}
	t.Logf("%d single-plane block modes", n)
}

// TestPartitions: the selection function gives every partition of a
// two-, three- and four-partition block somewhere, for most seeds, and
// one partition for one.
func TestPartitions(t *testing.T) {
	for parts := 2; parts <= 4; parts++ {
		full := 0
		for seed := range 1024 {
			var seen [4]bool
			for y := range 8 {
				for x := range 8 {
					p := partitionOf(seed, x, y, parts, false)
					if p >= parts {
						t.Fatalf("partition %d of %d", p, parts)
					}
					seen[p] = true
				}
			}
			if !slices.Contains(seen[:parts], false) {
				full++
			}
		}
		if want := []int{2: 700, 3: 400, 4: 400}[parts]; full < want {
			t.Errorf("%d partitions: only %d seeds use them all", parts, full)
		}
	}
}

// TestETC1Block decodes a hand-made individual-mode block.
func TestETC1Block(t *testing.T) {
	// Left half colour (0x8, 0x4, 0x2) table 0, right half (0x1, 0xF, 0x7)
	// table 7, no flip; texel indices 0 (+2), 1 (+8), 2 (-2), 3 (-8) for
	// the left and (+47, +183, -47, -183) for the right, in texel order.
	hi := uint32(0x8<<28 | 0x1<<24 | 0x4<<20 | 0xF<<16 | 0x2<<12 | 0x7<<8 | 0<<5 | 7<<2)
	var lo uint32
	for i := range 16 {
		k := i & 3
		lo |= uint32(k>>1)<<(16+i) | uint32(k&1)<<i
	}
	b := putBlock(hi, lo)
	var px [16][4]byte
	decodeETC2RGB(b[:], px[:])
	mods := [2][4]int{{2, 8, -2, -8}, {47, 183, -47, -183}}
	base := [2]rgb{{0x88, 0x44, 0x22}, {0x11, 0xFF, 0x77}}
	for y := range 4 {
		for x := range 4 {
			s := x >> 1
			want := addRGB(base[s], mods[s][y])
			got := px[y*4+x]
			if got != [4]byte{byte(want[0]), byte(want[1]), byte(want[2]), 255} {
				t.Errorf("texel (%d, %d) = %v, want %v", x, y, got, want)
			}
		}
	}
}

// TestETC2Modes: the encoder reaches every mode, and each decodes the
// block that chose it well.
func TestETC2Modes(t *testing.T) {
	mode := func(b []byte) string {
		hi := binary.BigEndian.Uint32(b)
		if hi&2 == 0 {
			return "individual"
		}
		r, g, bl := int(hi>>27&31), int(hi>>19&31), int(hi>>11&31)
		switch {
		case r+sign3(hi>>24&7) < 0 || r+sign3(hi>>24&7) > 31:
			return "T"
		case g+sign3(hi>>16&7) < 0 || g+sign3(hi>>16&7) > 31:
			return "H"
		case bl+sign3(hi>>8&7) < 0 || bl+sign3(hi>>8&7) > 31:
			return "planar"
		}
		return "differential"
	}
	blocks := map[string][16][4]byte{}
	var grad, two, three, split [16][4]byte
	for y := range 4 {
		for x := range 4 {
			grad[y*4+x] = [4]byte{byte(20 + 50*x), byte(200 - 30*y), byte(10*x + 20*y), 255}
			two[y*4+x] = [4]byte{30, 200, 40, 255}
			if (x+y)%2 == 0 {
				two[y*4+x] = [4]byte{220, 20, 140, 255}
			}
			// One colour and a pair of close ones: T mode's shape.
			three[y*4+x] = [4]byte{10, 30, 220, 255}
			if x >= 2 {
				three[y*4+x] = [4]byte{byte(200 + 20*(y&1)), byte(180 + 20*(y&1)), 30, 255}
			}
			split[y*4+x] = [4]byte{byte(60 + 10*(x&1)), 60, byte(60 + 10*(y&1)), 255}
			if y >= 2 {
				split[y*4+x] = [4]byte{byte(140 + 10*(x&1)), 70, 160, 255}
			}
		}
	}
	blocks["gradient"], blocks["checker"], blocks["three"], blocks["split"] = grad, two, three, split
	seen := map[string]bool{}
	for name, px := range blocks {
		var b [8]byte
		encodeETC2RGB(b[:], px[:])
		var d [16][4]byte
		decodeETC2RGB(b[:], d[:])
		p := psnr(flat(px), flat(d), 7)
		t.Logf("%-8s %-12s %.1f dB", name, mode(b[:]), p)
		seen[mode(b[:])] = true
		if p < 30 {
			t.Errorf("%s: %.1f dB in %s mode", name, p, mode(b[:]))
		}
	}
	img := opaque(loadPNG(t, "scene.png"))
	enc, _ := Encode(gfx.FormatETC2RGB8Unorm, img.pix, img.w, img.h)
	for i := 0; i < len(enc); i += 8 {
		seen[mode(enc[i:])] = true
	}
	for _, m := range []string{"individual", "differential", "T", "H", "planar"} {
		if !seen[m] {
			t.Errorf("the encoder never chose %s mode", m)
		}
	}
}

func flat(px [16][4]byte) []byte {
	out := make([]byte, 0, 64)
	for _, p := range px {
		out = append(out, p[:]...)
	}
	return out
}

// TestEAC decodes hand-made blocks: an 8-bit alpha block and an R11
// block with multiplier 0.
func TestEAC(t *testing.T) {
	// Base 128, multiplier 2, table 13 (-1 -2 -3 -10 0 1 2 9): texel i
	// takes index i%8.
	v := uint64(128)<<56 | 2<<52 | 13<<48
	for i := range 16 {
		v |= uint64(i%8) << (45 - 3*i)
	}
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], v)
	var px [16][4]byte
	decodeEACAlpha(b[:], px[:], 3)
	for i := range 16 {
		want := 128 + 2*eacModifiers[13][i%8]
		if got := int(px[texel(i)][3]); got != want {
			t.Errorf("alpha texel %d = %d, want %d", i, got, want)
		}
	}
	// R11 with multiplier 0: base*8 + 4 + modifier.
	v = uint64(255)<<56 | 0<<52 | 0<<48 | 7<<45
	binary.BigEndian.PutUint64(b[:], v)
	decodeEAC11(b[:], px[:], 0)
	if got, want := int(px[0][0]), (min(255*8+4+14, 2047)*255+1023)/2047; got != want {
		t.Errorf("R11 = %d, want %d", got, want)
	}
}

// TestASTCOppositeColours: a block of two colours keeps both, also where
// they differ by as much up in one channel as down in another.
func TestASTCOppositeColours(t *testing.T) {
	for _, c := range [][2][4]byte{
		{{255, 0, 0, 255}, {0, 255, 0, 255}},
		{{255, 0, 0, 255}, {0, 0, 255, 255}},
		{{255, 255, 0, 255}, {255, 0, 255, 255}},
		{{200, 100, 50, 255}, {100, 200, 50, 255}},
		{{255, 255, 255, 0}, {0, 0, 0, 255}},
		{{255, 0, 0, 0}, {0, 0, 0, 255}},
		{{101, 100, 100, 255}, {100, 101, 100, 255}},
		{{0, 0, 90, 255}, {90, 0, 0, 0}},
	} {
		for f, n := range map[gfx.TextureFormat]int{gfx.FormatASTC4x4Unorm: 4, gfx.FormatASTC6x6UnormSRGB: 6, gfx.FormatASTC8x8Unorm: 8} {
			var pix []byte
			for i := range n * n {
				pix = append(pix, c[i%n*2/n][:]...)
			}
			enc, err := Encode(f, pix, n, n)
			if err != nil {
				t.Fatal(err)
			}
			dec, err := Decode(f, n, n, enc)
			if err != nil {
				t.Fatal(err)
			}
			for i := range dec {
				if d := int(dec[i]) - int(pix[i]); d < -4 || d > 4 {
					t.Errorf("%s: %v beside %v decode as %v and %v", f, c[0], c[1], dec[:4], dec[4*n-4:4*n])
					break
				}
			}
		}
	}
}

// TestDecodeBC7 decodes pseudo-random blocks of every mode, which between
// them use every partition. The checksums are of what the BC7 decoder of
// the Pillow library makes of the same blocks.
func TestDecodeBC7(t *testing.T) {
	seed := uint64(1)
	for mode, want := range [8]uint32{0x88fc2a08, 0x2bff0f0c, 0x12b6fac7, 0xc176451e, 0x7ac4c003, 0x25238728, 0x32b19f1c, 0x3dd384c6} {
		sum := crc32.NewIEEE()
		for range 1024 {
			var b [16]byte
			for i := range 2 {
				seed ^= seed << 13
				seed ^= seed >> 7
				seed ^= seed << 17
				binary.LittleEndian.PutUint64(b[8*i:], seed)
			}
			b[0] = b[0]&^(2<<mode-1) | 1<<mode
			px, err := DecodeBC7(b[:])
			if err != nil {
				t.Fatal(err)
			}
			for _, p := range px {
				sum.Write(p[:])
			}
		}
		if got := sum.Sum32(); got != want {
			t.Errorf("mode %d: checksum %#08x, want %#08x", mode, got, want)
		}
	}
	if _, err := DecodeBC7(make([]byte, 16)); !errors.Is(err, ErrInvalidBlock) {
		t.Errorf("reserved mode: %v", err)
	}
}
