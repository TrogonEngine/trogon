//god3:sim

package nav

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
)

// meshReader takes values off the front of an encoded mesh. Past the end
// it gives zeros and sets short.
type meshReader struct {
	b     []byte
	short bool
}

func (r *meshReader) take(n int) []byte {
	if n < 0 || n > len(r.b) {
		r.short, r.b = true, nil
		return nil
	}
	out := r.b[:n]
	r.b = r.b[n:]
	return out
}

func (r *meshReader) u8() uint8 {
	if b := r.take(1); b != nil {
		return b[0]
	}
	return 0
}

func (r *meshReader) u16() uint16 {
	if b := r.take(2); b != nil {
		return binary.LittleEndian.Uint16(b)
	}
	return 0
}

func (r *meshReader) i32() int32 {
	if b := r.take(4); b != nil {
		return int32(binary.LittleEndian.Uint32(b))
	}
	return 0
}

func (r *meshReader) f64() float64 {
	if b := r.take(8); b != nil {
		return math.Float64frombits(binary.LittleEndian.Uint64(b))
	}
	return 0
}

func (r *meshReader) vec() Vec3 { return Vec3{r.f64(), r.f64(), r.f64()} }

func (r *meshReader) text() string { return string(r.take(int(r.i32()))) }

// count reads a number of things that take at least size bytes each.
func (r *meshReader) count(size int) int {
	n := int(r.i32())
	if n < 0 || n > len(r.b)/size {
		r.short, r.b = true, nil
		return 0
	}
	return n
}

// UnmarshalBinary replaces the mesh by the one that MarshalBinary encoded.
// It refuses bytes that MarshalBinary would not have written. The mesh can
// be rebaked like the one it came from; a PathCache starts over with it.
func (m *Mesh) UnmarshalBinary(data []byte) error {
	r := meshReader{b: data}
	if string(r.take(4)) != "TNAV" {
		return fmt.Errorf("not a navigation mesh")
	}
	var c MeshConfig
	c.Bounds = Bounds{Min: r.vec(), Max: r.vec()}
	for _, v := range [...]*float64{&c.CellSize, &c.CellHeight, &c.AgentRadius, &c.AgentHeight, &c.MaxClimb, &c.MaxSlope, &c.MaxEdgeError} {
		*v = r.f64()
	}
	c.TileSize = int(r.i32())
	st, err := c.setup()
	if err != nil {
		return err
	}
	if x, z := r.i32(), r.i32(); x != st.tilesX || z != st.tilesZ {
		return fmt.Errorf("%d by %d tiles do not fit the bounds", x, z)
	}
	n := Mesh{st: &st, line: &lineage{}}
	for range r.count(4) {
		n.kinds = append(n.kinds, r.text())
	}
	if len(n.kinds) == 0 || len(n.kinds) > math.MaxUint8 || n.kinds[0] != "" {
		return fmt.Errorf("invalid kinds of ground")
	}
	n.tiles = make([]meshTile, st.tilesX*st.tilesZ)
	for i := range n.tiles {
		if n.tiles[i].data, err = n.readTile(&r, int32(i)); err != nil {
			return fmt.Errorf("tile %d: %w", i, err)
		}
	}
	n.number()
	for i := range n.tiles {
		n.link(int32(i))
	}
	var links []MeshLink
	for range r.count(4) {
		l := MeshLink{Kind: r.text(), From: r.vec(), To: r.vec(), Cost: r.f64()}
		flags := r.u8()
		l.TwoWay, l.Disabled = flags&linkTwoWay != 0, flags&linkDisabled != 0
		links = append(links, l)
	}
	if r.short || len(r.b) > 0 {
		return fmt.Errorf("the bytes end too early or too late")
	}
	if n, err = n.WithLinks(links); err != nil {
		return err
	}
	// Neighbours and the ways between polygons were found again above. This
	// compares them, and all else that has only one right form.
	if again, err := n.MarshalBinary(); err != nil || !bytes.Equal(again, data) {
		return fmt.Errorf("the bytes contradict themselves")
	}
	*m = n
	return nil
}

func (m *Mesh) readTile(r *meshReader, i int32) (*tileData, error) {
	st := m.st
	td := &tileData{tx: i % st.tilesX, tz: i / st.tilesX}
	td.ox, td.oz, td.w, td.d = st.tileCells(td.tx, td.tz)
	verts := make([][3]int32, r.count(12))
	for k := range verts {
		v := [3]int32{r.i32(), r.i32(), r.i32()}
		if v[0] < 0 || v[0] > td.w || v[1] < 0 || v[1] > maxCells+1 || v[2] < 0 || v[2] > td.d {
			return nil, fmt.Errorf("vertex %d lies outside it", k)
		}
		verts[k] = v
	}
	polys := make([]tilePoly, r.count(2))
	if len(verts) > 0xffff || len(polys) >= portalFlag {
		return nil, fmt.Errorf("too many vertices or polygons")
	}
	for k := range polys {
		p := &polys[k]
		if p.n, p.kind = r.u8(), r.u8(); p.n < 3 || p.n > maxPolyVerts || int(p.kind) >= len(m.kinds) {
			return nil, fmt.Errorf("invalid polygon %d", k)
		}
		for j := range int(p.n) {
			p.v[j] = r.u16()
			r.take(2) // the neighbour
			if int(p.v[j]) >= len(verts) {
				return nil, fmt.Errorf("invalid polygon %d", k)
			}
		}
		for j := range int(p.n) { // convex, counter-clockwise from above
			a, b, c := verts[p.v[j]], verts[p.v[(j+1)%int(p.n)]], verts[p.v[(j+2)%int(p.n)]]
			if iarea2(a, b, c) < 0 {
				return nil, fmt.Errorf("polygon %d is not convex", k)
			}
		}
	}
	td.setPolys(verts, polys)
	// Skip the ways to other polygons, which link finds again.
	n := r.count(6)
	r.take(4 * len(polys))
	for range n {
		r.take(5)
		if r.u8() == 1 {
			r.take(8)
		}
	}
	return td, nil
}
