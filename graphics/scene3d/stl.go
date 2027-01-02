package scene3d

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// DecodeSTL reads a binary or ASCII STL. Values stay in source units.
// A binary header may begin with "solid", so check the record count first.
func DecodeSTL(ctx context.Context, data []byte) (*Object, error) {
	if len(data) > maxFile {
		return nil, errors.New("scene3d: STL exceeds 64 MiB")
	}
	g := &Geometry{}
	add := func(n Vec3, points [3]Vec3) error {
		if len(g.indices) > 2_000_000-3 {
			return errors.New("scene3d: STL vertex budget exceeded")
		}
		for _, v := range []Vec3{n, points[0], points[1], points[2]} {
			if !finite(v.LenSqr()) {
				return errors.New("scene3d: invalid STL vector")
			}
		}
		if n.LenSqr() == 0 {
			n = points[1].Sub(points[0]).Cross(points[2].Sub(points[0]))
			if !finite(n.LenSqr()) {
				return errors.New("scene3d: invalid STL normal")
			}
		}
		n = unit(n, Vec3{0, 1, 0})
		t := perpendicular(n)
		for _, p := range points {
			g.indices = append(g.indices, uint32(len(g.indices)))
			g.vertex(p, n, Vec2{}, t, 1)
		}
		return nil
	}
	name := "STL"
	if len(data) >= 84 && uint64(binary.LittleEndian.Uint32(data[80:]))*50 == uint64(len(data)-84) {
		faces := (len(data) - 84) / 50
		if faces > 2_000_000/3 {
			return nil, errors.New("scene3d: STL vertex budget exceeded")
		}
		g.vertices = make([]float32, 0, faces*3*stride)
		g.indices = make([]uint32, 0, faces*3)
		vec := func(b []byte) (p Vec3) {
			for i := range p {
				p[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[4*i:]))
			}
			return p
		}
		for b := data[84:]; len(b) > 0; b = b[50:] {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if err := add(vec(b), [3]Vec3{vec(b[12:]), vec(b[24:]), vec(b[36:])}); err != nil {
				return nil, err
			}
		}
	} else {
		var normal Vec3
		var v [3]Vec3
		stage := 0
		err := modelLines(ctx, data, func(row []string) error {
			switch {
			case stage == 0 && row[0] == "solid":
				if len(row) > 1 && len(g.indices) == 0 {
					name = strings.Join(row[1:], " ")
				}
			case stage == 1 && row[0] == "endsolid":
				stage = 0
				return nil
			case stage == 1 && row[0] == "facet" && len(row) == 5 && row[1] == "normal":
				if err := readNumbers(normal[:], row[2:]); err != nil {
					return err
				}
			case stage == 2 && len(row) == 2 && row[0] == "outer" && row[1] == "loop":
			case stage >= 3 && stage <= 5 && row[0] == "vertex" && len(row) == 4:
				if err := readNumbers(v[stage-3][:], row[1:]); err != nil {
					return err
				}
			case stage == 6 && row[0] == "endloop":
			case stage == 7 && row[0] == "endfacet":
				stage = 1
				return add(normal, v)
			default:
				return errors.New("unexpected STL record")
			}
			stage++
			return nil
		})
		if err != nil {
			return nil, err
		}
		if stage != 0 {
			return nil, errors.New("scene3d: incomplete STL")
		}
	}
	if len(g.indices) == 0 {
		return nil, errors.New("scene3d: STL contains no facets")
	}
	o := Mesh(g, Paint(0xced4dc))
	o.Name = name
	return o, nil
}

// Both OBJ and text STL are line-oriented. Bound each record and include
// its line number in parse diagnostics.
func modelLines(ctx context.Context, data []byte, visit func([]string) error) error {
	scan := bufio.NewScanner(bytes.NewReader(bytes.TrimPrefix(data, []byte("\ufeff"))))
	scan.Buffer(nil, 1<<20)
	for line := 1; scan.Scan(); line++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		text, _, _ := strings.Cut(scan.Text(), "#")
		if fields := strings.Fields(text); len(fields) > 0 {
			if err := visit(fields); err != nil {
				return fmt.Errorf("scene3d: line %d: %w", line, err)
			}
		}
	}
	return scan.Err()
}

func readNumbers(out []float32, fields []string) error {
	if len(fields) < len(out) {
		return errors.New("missing component")
	}
	for i := range out {
		x, err := strconv.ParseFloat(fields[i], 32)
		if err != nil || !finite(float32(x)) {
			return errors.New("invalid numeric component")
		}
		out[i] = float32(x)
	}
	return nil
}
