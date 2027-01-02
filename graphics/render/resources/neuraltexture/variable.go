package neuraltexture

import (
	"cmp"
	"encoding/binary"
	"fmt"
	"slices"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

const variableFlag = 16
const (
	meanBlock = iota
	latentBlock
	literalBlock
)

var recordBytes = [3]int{4, blockBytes, inputs}

func directoryOffset(entry []byte) int { return int(binary.LittleEndian.Uint32(entry)&0x3fffffff) * 4 }

func validDirectory(data []byte, count int) bool {
	at := jointHeader + 4*count
	if at > len(data) {
		return false
	}
	for i := range count {
		entry := data[jointHeader+4*i:]
		mode := entry[3] >> 6
		if int(mode) >= len(recordBytes) || directoryOffset(entry) != at {
			return false
		}
		at += recordBytes[mode]
	}
	return at == len(data)
}

func (d *Decoder) stride() int {
	if d.variable {
		return 4
	}
	return blockBytes
}

func (d *Decoder) block(mip []byte, i int) []byte {
	if !d.variable {
		return mip[i*blockBytes : (i+1)*blockBytes]
	}
	entry := mip[i*4:]
	at := directoryOffset(entry)
	return d.encoded[at : at+recordBytes[entry[3]>>6]]
}

func opaqueBlock(b []byte) bool {
	switch len(b) {
	case 4:
		return b[3] == 255
	case blockBytes:
		return b[3] == 255 && b[7] == 0
	default:
		for j := 3; j < len(b); j += 4 {
			if b[j] != 255 {
				return false
			}
		}
		return true
	}
}

type upgrade struct {
	score float64
	index int
	mode  byte
}

// CompressVariable distributes maxBytes across the mip chain, including
// the model and directory. A block costs 8, 20 or 68 bytes for its mean,
// neural code or exact texels. Prefer the greatest reduction in squared
// error per byte. Ties follow mip and block order.
func CompressVariable(t *gfx.TextureData, maxBytes int) ([]byte, error) {
	packed, err := Compress(t)
	if err != nil {
		return nil, err
	}
	n := (len(packed) - jointHeader) / blockBytes
	size := jointHeader + n*8
	if maxBytes < size {
		return nil, fmt.Errorf("neuraltexture: variable budget needs at least %d bytes", size)
	}
	d, err := Open(packed)
	if err != nil {
		return nil, err
	}
	var upgrades []upgrade
	modes := make([]byte, n)
	d.visitBlocks(t, func(i int, record, raw []byte) {
		var mean, latent int
		for j, v := range raw {
			a := int(v) - int(record[j%4])
			b := int(v) - int(d.value(record, j))
			mean += a * a
			latent += b * b
		}
		if mean == 0 {
			return
		}
		// Remove any middle point above the mean-to-literal chord.
		if 5*(mean-latent) > mean {
			upgrades = append(upgrades, upgrade{float64(mean-latent) / 12, i, latentBlock})
			if latent > 0 {
				upgrades = append(upgrades, upgrade{float64(latent) / 48, i, literalBlock})
			}
		} else {
			upgrades = append(upgrades, upgrade{float64(mean) / 60, i, literalBlock})
		}
	})
	slices.SortFunc(upgrades, func(a, b upgrade) int {
		if c := cmp.Compare(b.score, a.score); c != 0 {
			return c
		}
		return cmp.Compare(a.index, b.index)
	})
	for _, u := range upgrades {
		extra := recordBytes[u.mode] - recordBytes[modes[u.index]]
		if extra <= maxBytes-size {
			size += extra
			modes[u.index] = u.mode
		}
		if maxBytes-size < 12 {
			break
		}
	}
	return d.packRecords(t, modes, size), nil
}

func (d *Decoder) visitBlocks(t *gfx.TextureData, fn func(i int, record, literal []byte)) {
	i := 0
	var raw [inputs]byte
	for l, p := range t.Mips {
		mw, mh := gfx.MipSize(t.Width, t.Height, uint32(l))
		w, h := int(mw), int(mh)
		cols := (w + side - 1) / side
		for b := range blocks(mw, mh) {
			for j := range side * side {
				x, y := min(w-1, b%cols*side+j%side), min(h-1, b/cols*side+j/side)
				copy(raw[j*4:j*4+4], p[(y*w+x)*4:])
			}
			fn(i, d.block(d.info.Mips[l], b), raw[:])
			i++
		}
	}
}

func (d *Decoder) packRecords(t *gfx.TextureData, modes []byte, size int) []byte {
	n := len(modes)
	packed := d.encoded
	data := make([]byte, size)
	copy(data[:jointHeader], packed)
	data[18] = variableFlag
	at := jointHeader + n*4
	d.visitBlocks(t, func(i int, record, raw []byte) {
		mode := modes[i]
		binary.LittleEndian.PutUint32(data[jointHeader+i*4:], uint32(at/4)|uint32(mode)<<30)
		if mode == literalBlock {
			record = raw
		}
		at += copy(data[at:], record[:recordBytes[mode]])
	})
	return data
}
