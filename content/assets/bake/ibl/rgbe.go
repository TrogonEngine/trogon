package ibl

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"strconv"
	"strings"
)

const (
	maxSourceBytes = 128 << 20
	maxHeaderBytes = 64 << 10
	maxWidth       = 8192
)

// Keep RGBE packed until sampling. Even the largest permitted panorama
// needs only 128 MiB of pixel storage. Flat rows borrow the input.
type panorama struct {
	rows  [][]byte
	width int
	flipX bool
}

// header accepts the common Y-major Radiance orientation, with either
// sign on each axis. Preserve the stored linear radiance. Metadata such as
// EXPOSURE does not apply a second exposure correction.
func header(data []byte) (width, height int, flipX, flipY bool, pixels []byte, err error) {
	head := data[:min(len(data), maxHeaderBytes)]
	line := func() string {
		b, rest, ok := bytes.Cut(head, []byte{'\n'})
		if !ok {
			head = nil
			return ""
		}
		head = rest
		return strings.TrimSuffix(string(b), "\r")
	}
	if magic := line(); magic != "#?RADIANCE" && magic != "#?RGBE" {
		err = fmt.Errorf("ibl: expected a Radiance HDR file")
		return
	}
	format := false
	for s := line(); s != ""; s = line() {
		if strings.HasPrefix(s, "FORMAT=") {
			if format || s != "FORMAT=32-bit_rle_rgbe" {
				err = fmt.Errorf("ibl: unsupported or repeated Radiance format")
				return
			}
			format = true
		}
	}
	res := strings.Fields(line())
	if !format || len(res) != 4 || (res[0] != "-Y" && res[0] != "+Y") || (res[2] != "+X" && res[2] != "-X") {
		err = fmt.Errorf("ibl: missing format or invalid Y-major Radiance resolution")
		return
	}
	w, ew := strconv.ParseUint(res[3], 10, 16)
	h, eh := strconv.ParseUint(res[1], 10, 16)
	if ew != nil || eh != nil || w == 0 || w > maxWidth || w != 2*h {
		err = fmt.Errorf("ibl: expected a 2:1 panorama up to 8192x4096")
		return
	}
	return int(w), int(h), res[2] == "-X", res[0] == "+Y", data[min(len(data), maxHeaderBytes)-len(head):], nil
}

func decode(data []byte) (*panorama, error) {
	if len(data) > maxSourceBytes {
		return nil, fmt.Errorf("ibl: HDR input exceeds 128 MiB")
	}
	w, h, flipX, flipY, src, err := header(data)
	if err != nil {
		return nil, err
	}
	rle := w >= 8 && len(src) >= 4 && src[0] == 2 && src[1] == 2 && src[2] < 128
	if !rle && len(src) != w*h*4 {
		return nil, fmt.Errorf("ibl: invalid flat RGBE byte count")
	}
	p := &panorama{rows: make([][]byte, h), width: w, flipX: flipX}
	for y := range h {
		row := y
		if flipY {
			row = h - 1 - y
		}
		if !rle {
			p.rows[row], src = src[:w*4], src[w*4:]
			continue
		}
		if len(src) < 4 || src[0] != 2 || src[1] != 2 || int(binary.BigEndian.Uint16(src[2:])) != w {
			return nil, fmt.Errorf("ibl: bad RGBE scanline %d", y)
		}
		// Allocate only when this row is reached. A large declared size
		// followed by a short stream cannot reserve an entire panorama.
		p.rows[row] = make([]byte, w*4)
		src, err = scanline(p.rows[row], src[4:])
		if err != nil {
			return nil, fmt.Errorf("ibl: scanline %d: %w", y, err)
		}
	}
	if len(src) != 0 {
		return nil, fmt.Errorf("ibl: trailing RGBE data")
	}
	return p, nil
}

// A Radiance scanline has four separate R, G, B and exponent streams.
// Counts 1..128 are literals, 129..255 repeat the next byte 1..127 times.
func scanline(dst, src []byte) ([]byte, error) {
	for channel := range 4 {
		for i := channel; i < len(dst); {
			if len(src) < 2 || src[0] == 0 {
				return nil, fmt.Errorf("missing or empty run in channel %d", channel)
			}
			n := int(src[0])
			src = src[1:]
			repeat := n > 128
			if repeat {
				n -= 128
			}
			if i+4*(n-1) >= len(dst) || !repeat && n > len(src) {
				return nil, fmt.Errorf("invalid run length in channel %d", channel)
			}
			if repeat {
				for range n {
					dst[i] = src[0]
					i += 4
				}
				src = src[1:]
			} else {
				for _, x := range src[:n] {
					dst[i] = x
					i += 4
				}
				src = src[n:]
			}
		}
	}
	return src, nil
}

func radiance(b []byte) vec {
	if b[3] == 0 {
		return vec{}
	}
	scale := math.Ldexp(1, int(b[3])-136)
	return vec{float64(b[0]) * scale, float64(b[1]) * scale, float64(b[2]) * scale}
}

// The equator runs -X, -Z, +X, +Z, -X. Interpolate in linear light across
// the longitude seam, clamping latitude at the two polar rows.
func (p *panorama) sample(d vec) vec {
	u := .5 + math.Atan2(d[2], d[0])/(2*math.Pi)
	if p.flipX {
		u = 1 - u
	}
	h := len(p.rows)
	x := u*float64(p.width) - .5
	y := math.Acos(max(-1, min(1, d[1])))*float64(h)/math.Pi - .5
	i, j := int(math.Floor(x)), int(math.Floor(y))
	fx, fy := x-float64(i), y-float64(j)
	if i < 0 {
		i = p.width - 1
	}
	k := i + 1
	if k == p.width {
		k = 0
	}
	row := func(b []byte) vec {
		return radiance(b[4*i:]).Mul(1 - fx).Add(radiance(b[4*k:]).Mul(fx))
	}
	return row(p.rows[max(j, 0)]).Mul(1 - fy).Add(row(p.rows[min(j+1, h-1)]).Mul(fy))
}
