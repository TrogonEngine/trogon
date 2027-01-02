package bake

import (
	"context"
	"encoding/binary"
	"fmt"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

const avifExt = "EXT_texture_avif"

// Read one ISO BMFF box inside its parent. A zero size extends to the
// end of the parent. Larger sizes use a separate 64-bit length.
func avifBox(b []byte) (name string, payload, rest []byte, err error) {
	if len(b) < 8 {
		return "", nil, nil, corrupt("truncated AVIF box")
	}
	n := uint64(binary.BigEndian.Uint32(b))
	header := uint64(8)
	switch n {
	case 0:
		n = uint64(len(b))
	case 1:
		if len(b) < 16 {
			return "", nil, nil, corrupt("truncated AVIF length")
		}
		header, n = 16, binary.BigEndian.Uint64(b[8:])
	}
	if n < header || n > uint64(len(b)) {
		return "", nil, nil, corrupt("invalid AVIF box size")
	}
	return string(b[4:8]), b[header:n], b[n:], nil
}

func avifChild(b []byte, kind string) ([]byte, error) {
	for len(b) > 0 {
		k, data, next, err := avifBox(b)
		if err != nil {
			return nil, err
		}
		if k == kind {
			return data, nil
		}
		b = next
	}
	return nil, corrupt("missing AVIF %s box", kind)
}

// IsAVIF recognizes a still-image AVIF file type or compatible brand.
func IsAVIF(data []byte) bool {
	if len(data) < 16 || string(data[4:8]) != "ftyp" {
		return false
	}
	_, brands, _, err := avifBox(data)
	if err != nil || len(brands) < 8 || len(brands)%4 != 0 || string(brands[:4]) == "avis" {
		return false
	}
	if string(brands[:4]) == "avif" {
		return true
	}
	for i := 8; i < len(brands); i += 4 {
		if string(brands[i:i+4]) == "avif" {
			return true
		}
	}
	return false
}

// Choose the primary item's spatial extents. Thumbnails and alpha planes
// can have their own entries in the property table. Check every extent
// before the decoder allocates pixels.
func avifSize(data []byte, lim assets.Limits) (int, int, error) {
	if !IsAVIF(data) {
		return 0, 0, corrupt("expected a still AVIF image")
	}
	meta, err := avifChild(data, "meta")
	if err != nil || len(meta) < 4 || meta[0] != 0 {
		return 0, 0, corrupt("invalid AVIF metadata")
	}
	pitm, err := avifChild(meta[4:], "pitm")
	if err != nil || len(pitm) < 6 || pitm[0] > 1 {
		return 0, 0, corrupt("invalid AVIF primary item")
	}
	be := binary.BigEndian
	id := uint32(be.Uint16(pitm[4:]))
	if pitm[0] == 1 {
		if len(pitm) < 8 {
			return 0, 0, corrupt("short AVIF primary item")
		}
		id = be.Uint32(pitm[4:])
	}
	props, err := avifChild(meta[4:], "iprp")
	if err != nil {
		return 0, 0, err
	}
	table, err := avifChild(props, "ipco")
	if err != nil {
		return 0, 0, err
	}
	dims := map[int][2]int{}
	for i := 1; len(table) > 0; i++ {
		kind, p, next, err := avifBox(table)
		if err != nil {
			return 0, 0, err
		}
		table = next
		if i > 32767 {
			return 0, 0, assets.ErrLimit
		}
		if kind != "ispe" {
			continue
		}
		if len(p) != 12 || p[0] != 0 {
			return 0, 0, corrupt("invalid AVIF dimensions")
		}
		w, h := int(be.Uint32(p[4:])), int(be.Uint32(p[8:]))
		if err := checkSize("AVIF", w, h, lim); err != nil {
			return 0, 0, err
		}
		if int64(w) > lim.MaxFileBytes/4/int64(h) {
			return 0, 0, assets.ErrLimit
		}
		dims[i] = [2]int{w, h}
	}
	assoc, err := avifChild(props, "ipma")
	if err != nil || len(assoc) < 8 || assoc[0] > 1 {
		return 0, 0, corrupt("invalid AVIF property associations")
	}
	wideID, wideIndex := assoc[0] == 1, assoc[3]&1 != 0
	entries := be.Uint32(assoc[4:])
	assoc = assoc[8:]
	for range entries {
		if len(assoc) < 3 || wideID && len(assoc) < 5 {
			return 0, 0, corrupt("short AVIF association")
		}
		var item uint32
		if wideID {
			item = be.Uint32(assoc)
			assoc = assoc[4:]
		} else {
			item = uint32(be.Uint16(assoc))
			assoc = assoc[2:]
		}
		count := int(assoc[0])
		assoc = assoc[1:]
		if len(assoc) < count || wideIndex && len(assoc) < count*2 {
			return 0, 0, corrupt("short AVIF property list")
		}
		for range count {
			var index int
			if wideIndex {
				index = int(be.Uint16(assoc) & 32767)
				assoc = assoc[2:]
			} else {
				index = int(assoc[0] & 127)
				assoc = assoc[1:]
			}
			if size, ok := dims[index]; ok && item == id {
				return size[0], size[1], nil
			}
		}
	}
	return 0, 0, corrupt("missing primary AVIF dimensions")
}

// DecodeAVIF decodes a still AVIF to straight RGBA8, with the same
// process or Web Worker that handles the corresponding texture import.
func DecodeAVIF(ctx context.Context, data []byte, lim assets.Limits, decoder Decoder) ([]byte, int, int, error) {
	c := codecs{runExternal: decoder}
	defer c.close()
	return decodeAVIF(ctx, &c, data, lim)
}

func decodeAVIF(ctx context.Context, c *codecs, data []byte, lim assets.Limits) ([]byte, int, int, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, 0, err
	}
	if int64(len(data)) > lim.MaxFileBytes {
		return nil, 0, 0, assets.ErrLimit
	}
	w, h, err := avifSize(data, lim)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("AVIF: %w", err)
	}
	pix, err := c.run(ctx, "avif", struct{ Width, Height int }{w, h}, data, w*h*4)
	return pix, w, h, err
}
