package texcodec

import (
	"encoding/binary"
	"fmt"
	"math/bits"
)

// bc7Mode is the bit layout of one BC7 mode: bits a field, or endpoint
// value, takes.
type bc7Mode struct {
	subsets, partition, rotation, selector int
	color, alpha                           int
	endBit, subsetBit                      bool // a low bit per endpoint, or shared by a subset's two
	index, index2                          int
}

// DecodeBC7 decodes a 16-byte BC7 block, in any mode, to its texels, row by
// row. A block in the reserved mode is an [ErrInvalidBlock].
func DecodeBC7(block []byte) (px [16][4]byte, err error) {
	b := bits128{binary.LittleEndian.Uint64(block), binary.LittleEndian.Uint64(block[8:])}
	mode := bits.TrailingZeros8(block[0])
	if mode == 8 {
		return px, fmt.Errorf("%w: BC7 mode 8 is reserved", ErrInvalidBlock)
	}
	m := [8]bc7Mode{
		{subsets: 3, partition: 4, color: 4, endBit: true, index: 3},
		{subsets: 2, partition: 6, color: 6, subsetBit: true, index: 3},
		{subsets: 3, partition: 6, color: 5, index: 2},
		{subsets: 2, partition: 6, color: 7, endBit: true, index: 2},
		{subsets: 1, rotation: 2, selector: 1, color: 5, alpha: 6, index: 2, index2: 3},
		{subsets: 1, rotation: 2, color: 7, alpha: 8, index: 2, index2: 2},
		{subsets: 1, color: 7, alpha: 7, endBit: true, index: 4},
		{subsets: 2, partition: 6, color: 5, alpha: 5, endBit: true, index: 2},
	}[mode]
	pos := mode + 1
	read := func(n int) int {
		pos += n
		return b.get(pos-n, n)
	}
	partition, rotation, selector := read(m.partition), read(m.rotation), read(m.selector)
	ends := 2 * m.subsets
	var e [6][4]int
	for c := range 4 {
		n := m.color
		if c == 3 {
			n = m.alpha
		}
		for i := range ends {
			e[i][c] = read(n)
		}
	}
	var low [6]int
	extra := 0
	if m.endBit || m.subsetBit {
		extra = 1
	}
	for i := range ends {
		if m.endBit || m.subsetBit && i%2 == 0 {
			low[i] = read(1)
		} else if m.subsetBit {
			low[i] = low[i-1]
		}
	}
	for i := range ends {
		for c := range 3 {
			e[i][c] = expand(e[i][c]<<extra|low[i], m.color+extra)
		}
		if m.alpha > 0 {
			e[i][3] = expand(e[i][3]<<extra|low[i], m.alpha+extra)
		} else {
			e[i][3] = 255
		}
	}
	// The first texel of each subset stores its index without the top bit,
	// which is zero.
	var subset [16]int
	var anchor [3]int
	if m.subsets > 1 {
		table := bc7Subsets2
		if m.subsets == 3 {
			table = bc7Subsets3
			anchor[1], anchor[2] = hexDigit(bc7Anchor3a[partition]), hexDigit(bc7Anchor3b[partition])
		} else {
			anchor[1] = hexDigit(bc7Anchor2[partition])
		}
		for i := range subset {
			subset[i] = hexDigit(table[16*partition+i])
		}
	}
	var index, index2 [16]int
	for i := range index {
		n := m.index
		if i == anchor[subset[i]] {
			n--
		}
		index[i] = read(n)
	}
	if m.index2 > 0 {
		index2[0] = read(m.index2 - 1)
		for i := 1; i < 16; i++ {
			index2[i] = read(m.index2)
		}
	}
	for i := range px {
		s := 2 * subset[i]
		wc := bc7Weight(index[i], m.index)
		wa := wc
		if m.index2 > 0 {
			wa = bc7Weight(index2[i], m.index2)
			if selector == 1 {
				wc, wa = wa, wc
			}
		}
		for c := range 4 {
			w := wc
			if c == 3 {
				w = wa
			}
			px[i][c] = byte(((64-w)*e[s][c] + w*e[s+1][c] + 32) >> 6)
		}
		if rotation > 0 {
			px[i][3], px[i][rotation-1] = px[i][rotation-1], px[i][3]
		}
	}
	return px, nil
}

// expand widens an n-bit value to 8 bits by repeating its top bits.
func expand(v, n int) int {
	v <<= 8 - n
	return v | v>>n
}

// bc7Weight is the blend weight, out of 64, of an n-bit index.
func bc7Weight(i, n int) int {
	top := 1<<n - 1
	return (64*i + top/2) / top
}

func hexDigit(c byte) int {
	if c >= 'a' {
		return int(c-'a') + 10
	}
	return int(c - '0')
}

// The subset of each texel, 16 digits for each of the 64 partitions.
const (
	bc7Subsets2 = "" +
		"0011001100110011" + "0001000100010001" + "0111011101110111" + "0001001100110111" +
		"0000000100010011" + "0011011101111111" + "0001001101111111" + "0000000100110111" +
		"0000000000010011" + "0011011111111111" + "0000000101111111" + "0000000000010111" +
		"0001011111111111" + "0000000011111111" + "0000111111111111" + "0000000000001111" +
		"0000100011101111" + "0111000100000000" + "0000000010001110" + "0111001100010000" +
		"0011000100000000" + "0000100011001110" + "0000000010001100" + "0111001100110001" +
		"0011000100010000" + "0000100010001100" + "0110011001100110" + "0011011001101100" +
		"0001011111101000" + "0000111111110000" + "0111000110001110" + "0011100110011100" +
		"0101010101010101" + "0000111100001111" + "0101101001011010" + "0011001111001100" +
		"0011110000111100" + "0101010110101010" + "0110100101101001" + "0101101010100101" +
		"0111001111001110" + "0001001111001000" + "0011001001001100" + "0011101111011100" +
		"0110100110010110" + "0011110011000011" + "0110011010011001" + "0000011001100000" +
		"0100111001000000" + "0010011100100000" + "0000001001110010" + "0000010011100100" +
		"0110110010010011" + "0011011011001001" + "0110001110011100" + "0011100111000110" +
		"0110110011001001" + "0110001100111001" + "0111111010000001" + "0001100011100111" +
		"0000111100110011" + "0011001111110000" + "0010001011101110" + "0100010001110111"

	bc7Subsets3 = "" +
		"0011001102212222" + "0001001122112221" + "0000200122112211" + "0222002200110111" +
		"0000000011221122" + "0011001100220022" + "0022002211111111" + "0011001122112211" +
		"0000000011112222" + "0000111111112222" + "0000111122222222" + "0012001200120012" +
		"0112011201120112" + "0122012201220122" + "0011011211221222" + "0011200122002220" +
		"0001001101121122" + "0111001120012200" + "0000112211221122" + "0022002200221111" +
		"0111011102220222" + "0001000122212221" + "0000001101220122" + "0000110022102210" +
		"0122012200110000" + "0012001211222222" + "0110122112210110" + "0000011012211221" +
		"0022110211020022" + "0110011020022222" + "0011012201220011" + "0000200022112221" +
		"0000000211221222" + "0222002200120011" + "0011001200220222" + "0120012001200120" +
		"0000111122220000" + "0120120120120120" + "0120201212010120" + "0011220011220011" +
		"0011112222000011" + "0101010122222222" + "0000000021212121" + "0022112200221122" +
		"0022001100220011" + "0220122102201221" + "0101222222220101" + "0000212121212121" +
		"0101010101012222" + "0222011102220111" + "0002111200021112" + "0000211221122112" +
		"0222011101110222" + "0002111211120002" + "0110011001102222" + "0000000021122112" +
		"0110011022222222" + "0022001100110022" + "0022112211220022" + "0000000000002112" +
		"0002000100020001" + "0222122202221222" + "0101222222222222" + "0111201122012220"
)

// The first texel, in hexadecimal, of the second of two subsets and of the
// second and third of three, for each partition.
const (
	bc7Anchor2  = "fffffffffffffffff282288f28228822ff6828ff28222ff66268ff22fffff22f"
	bc7Anchor3a = "33ff83ff88666533338f336a588685ff8f356a8ff3f5ffff3f55585a5a8dfc33"
	bc7Anchor3b = "f883ff38fffffff8f8f3f8f83f6affa8f3faa89a6f8f3668f3ffffffffff3ff8"
)
