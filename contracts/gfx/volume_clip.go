package gfx

import (
	"bytes"
	"compress/flate"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"math/bits"
	"sync"
	"time"

	"github.com/go-gl/mathgl/mgl32"
)

// VolumeClip is a sequence of volumes as the assets module bakes it: smoke
// that burns, a cloud that drifts, or one frame that stands still. Frames
// are compressed apart, so that a player may jump to any of them. A clip may
// be read from several goroutines.
type VolumeClip struct {
	fps    float32
	frames [][]byte
}

// A clip starts with volumeMagic, the frames in a second and the number of
// frames, then the size of each. A frame starts with volumeFrameHead bytes:
// its box, the numbers that the highest codes stand for and the number of
// stored bricks. Compressed parts follow, each after its size: a bit for
// each brick of the box that says whether it is stored, then the points of
// up to volumePartBricks bricks at a time. Those are the differences between
// neighbours along X, one byte plane after the other: density low, density
// high, temperature, emission. Planes of zeros take next to nothing.
const (
	volumeMagic      = "TROGONVL"
	volumeFrameHead  = 12 + 24 + 12 + 4
	volumePartBricks = 256
	maxVolumeFrames  = 1 << 16
)

var errVolumeClip = errors.New("gfx: damaged volume clip")

// EncodeVolumeClip packs frames, in order. next returns nil after the last.
// Precision is the number of bits of density to keep, 6 to 16: fewer make a
// smaller clip.
func EncodeVolumeClip(fps float32, precision int, next func() (*VolumeData, error)) ([]byte, error) {
	if !(fps > 0 && fps <= 1000) || precision < 6 || precision > 16 {
		return nil, errors.New("gfx: a volume clip has 0 to 1000 frames a second and 6 to 16 bits")
	}
	var frames [][]byte
	total := 0
	for {
		d, err := next()
		if err != nil {
			return nil, err
		}
		if d == nil {
			break
		}
		f, err := encodeVolume(d, precision)
		if err != nil {
			return nil, err
		}
		if len(frames) == maxVolumeFrames {
			return nil, errors.New("gfx: a volume clip has too many frames")
		}
		frames = append(frames, f)
		total += len(f)
	}
	if len(frames) == 0 {
		return nil, errors.New("gfx: a volume clip without frames")
	}
	out := make([]byte, 0, 16+4*len(frames)+total)
	out = append(out, volumeMagic...)
	out = binary.LittleEndian.AppendUint32(out, math.Float32bits(fps))
	out = binary.LittleEndian.AppendUint32(out, uint32(len(frames)))
	for _, f := range frames {
		out = binary.LittleEndian.AppendUint32(out, uint32(len(f)))
	}
	for _, f := range frames {
		out = append(out, f...)
	}
	return out, nil
}

func encodeVolume(d *VolumeData, precision int) ([]byte, error) {
	if err := d.Validate(); err != nil {
		return nil, err
	}
	var order []uint32 // of the stored bricks, by their place in the box
	mask := make([]byte, (len(d.Index)+7)/8)
	for i, b := range d.Index {
		if b != 0 {
			mask[i/8] |= 1 << (i % 8)
			order = append(order, b-1)
		}
	}
	le := binary.LittleEndian
	out := make([]byte, 0, volumeFrameHead)
	for _, b := range d.Bricks {
		out = le.AppendUint32(out, b)
	}
	for _, v := range append(append(d.Min[:], d.Max[:]...), d.Density, d.Temperature, d.Emission) {
		out = le.AppendUint32(out, math.Float32bits(v))
	}
	out = le.AppendUint32(out, uint32(len(order)))
	var buf bytes.Buffer
	z, err := flate.NewWriter(&buf, flate.BestCompression)
	if err != nil {
		return nil, err
	}
	part := func(b []byte) error {
		buf.Reset()
		z.Reset(&buf)
		if _, err := z.Write(b); err != nil {
			return err
		}
		if err := z.Close(); err != nil {
			return err
		}
		out = le.AppendUint32(out, uint32(buf.Len()))
		out = append(out, buf.Bytes()...)
		return nil
	}
	if err := part(mask); err != nil {
		return nil, err
	}
	// Whole codes of the wanted precision: 0 stays 0, and the highest stays
	// the highest.
	levels := uint32(1)<<precision - 1
	for len(order) > 0 {
		n := min(len(order), volumePartBricks)
		m := n * VolumeBrickPoints
		planes := make([]byte, 4*m)
		k := 0
		for _, b := range order[:n] {
			var last uint32
			for i, v := range d.Points[int(b)*VolumeBrickPoints : int(b+1)*VolumeBrickPoints] {
				density := v & 0xffff
				if precision < 16 {
					density = ((density*levels + 32767) / 65535 * 65535) / levels
				}
				v = v&^0xffff | density
				if i%(VolumeBrick+1) == 0 {
					last = 0
				}
				step := uint16(v) - uint16(last)
				planes[k], planes[m+k] = byte(step), byte(step>>8)
				planes[2*m+k], planes[3*m+k] = byte(v>>16)-byte(last>>16), byte(v>>24)-byte(last>>24)
				last = v
				k++
			}
		}
		if err := part(planes); err != nil {
			return nil, err
		}
		order = order[n:]
	}
	return out, nil
}

// OpenVolumeClip reads what EncodeVolumeClip wrote. It keeps data, which must
// not change.
func OpenVolumeClip(data []byte) (*VolumeClip, error) {
	if len(data) < 16 || string(data[:8]) != volumeMagic {
		return nil, errors.New("gfx: not a volume clip")
	}
	le := binary.LittleEndian
	c := &VolumeClip{fps: math.Float32frombits(le.Uint32(data[8:]))}
	n := le.Uint32(data[12:])
	if !(c.fps > 0 && c.fps <= 1000) || n == 0 || n > maxVolumeFrames || uint64(len(data)) < 16+4*uint64(n) {
		return nil, errVolumeClip
	}
	sizes, rest := data[16:16+4*n], data[16+4*n:]
	for i := range n {
		size := uint64(le.Uint32(sizes[4*i:]))
		if size > uint64(len(rest)) || size < volumeFrameHead {
			return nil, errVolumeClip
		}
		c.frames = append(c.frames, rest[:size:size])
		rest = rest[size:]
	}
	return c, nil
}

// Frames is the number of frames, 1 or more.
func (c *VolumeClip) Frames() int { return len(c.frames) }

// Rate is the number of frames in a second.
func (c *VolumeClip) Rate() float32 { return c.fps }

// Duration is how long the clip plays.
func (c *VolumeClip) Duration() time.Duration {
	return time.Duration(float64(len(c.frames)) / float64(c.fps) * float64(time.Second))
}

// Frame unpacks a frame. It takes some milliseconds for a large one: call it
// away from the thread that draws. It reuses the memory of old, which may be
// nil.
func (c *VolumeClip) Frame(i int, old *VolumeData) (*VolumeData, error) {
	if i < 0 || i >= len(c.frames) {
		return nil, fmt.Errorf("gfx: frame %d of a volume clip of %d", i, len(c.frames))
	}
	le, b := binary.LittleEndian, c.frames[i]
	d := old
	if d == nil {
		d = &VolumeData{}
	}
	*d = VolumeData{Label: "volume clip", Index: d.Index, Points: d.Points}
	for a := range 3 {
		d.Bricks[a] = le.Uint32(b[4*a:])
	}
	f := func(k int) float32 { return math.Float32frombits(le.Uint32(b[12+4*k:])) }
	d.Min, d.Max = mgl32.Vec3{f(0), f(1), f(2)}, mgl32.Vec3{f(3), f(4), f(5)}
	d.Density, d.Temperature, d.Emission = f(6), f(7), f(8)
	if d.box() != nil {
		return nil, errVolumeClip
	}
	cells := int(d.Bricks[0] * d.Bricks[1] * d.Bricks[2])
	stored := int(le.Uint32(b[volumeFrameHead-4:]))
	b = b[volumeFrameHead:]
	// Deflate makes data at most 1032 times smaller, so that a short file
	// cannot ask for much memory.
	if stored > cells || uint64(stored)*VolumeBrickPoints*4 > uint64(len(b))*1100 {
		return nil, errVolumeClip
	}
	next := func() ([]byte, error) {
		if len(b) < 4 {
			return nil, errVolumeClip
		}
		n := uint64(le.Uint32(b))
		if n > uint64(len(b)-4) {
			return nil, errVolumeClip
		}
		p := b[4 : 4+n]
		b = b[4+n:]
		return p, nil
	}
	p, err := next()
	if err != nil {
		return nil, err
	}
	mask := make([]byte, (cells+7)/8)
	if err := inflate(mask, p); err != nil {
		return nil, err
	}
	d.Index = resized(d.Index, cells)
	count := 0
	for i := range d.Index {
		d.Index[i] = 0
		if mask[i/8]>>(i%8)&1 != 0 {
			count++
			d.Index[i] = uint32(count)
		}
	}
	if cells%8 != 0 && bits.Len8(mask[len(mask)-1]) > cells%8 || count != stored {
		return nil, errVolumeClip
	}
	d.Points = resized(d.Points, stored*VolumeBrickPoints)
	var wait sync.WaitGroup
	fails := make([]error, (stored+volumePartBricks-1)/volumePartBricks)
	for k := range fails {
		p, err := next()
		if err != nil {
			fails[k] = err
			break
		}
		points := d.Points[k*volumePartBricks*VolumeBrickPoints:]
		points = points[:min(len(points), volumePartBricks*VolumeBrickPoints)]
		wait.Go(func() { fails[k] = unpackVolume(points, p) })
	}
	wait.Wait()
	if err := errors.Join(fails...); err != nil {
		return nil, err
	}
	return d, d.Validate()
}

func unpackVolume(points []uint32, packed []byte) error {
	m := len(points)
	planes := make([]byte, 4*m)
	if err := inflate(planes, packed); err != nil {
		return err
	}
	low, high, heat, glow := planes[:m], planes[m:2*m], planes[2*m:3*m], planes[3*m:]
	const row = VolumeBrick + 1
	for at := 0; at < m; at += row {
		var d uint16
		var t, e byte
		for i := at; i < at+row; i++ {
			d += uint16(low[i]) | uint16(high[i])<<8
			t += heat[i]
			e += glow[i]
			points[i] = uint32(d) | uint32(t)<<16 | uint32(e)<<24
		}
	}
	return nil
}

func resized(s []uint32, n int) []uint32 {
	if cap(s) < n {
		return make([]uint32, n)
	}
	return s[:n]
}

var inflaters = sync.Pool{New: func() any { return flate.NewReader(nil) }}

// inflate fills out exactly.
func inflate(out, packed []byte) error {
	z := inflaters.Get().(io.ReadCloser)
	defer inflaters.Put(z)
	if err := z.(flate.Resetter).Reset(bytes.NewReader(packed), nil); err != nil {
		return err
	}
	if _, err := io.ReadFull(z, out); err != nil {
		return errVolumeClip
	}
	var more [1]byte
	if n, err := z.Read(more[:]); n != 0 || err != io.EOF {
		return errVolumeClip
	}
	return nil
}
