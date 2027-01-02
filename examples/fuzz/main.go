// Command fuzz grows peach fuzz on a baked face mesh and writes it as a mesh
// of its own:
//
//	go run ./examples/fuzz -region 0,-.06,.08,.03,0,1 face.mesh fuzz.mesh
//
// The file has no joints or expressions: a game that moves the face calls
// appearance.Fuzz itself and uploads the mesh it returns.
package main

import (
	"encoding/binary"
	"flag"
	"fmt"
	"log"
	"math"
	"os"
	"strconv"
	"strings"

	"github.com/trogonengine/trogon/actors/characters/appearance"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func main() {
	log.SetFlags(0)
	var style appearance.FuzzStyle
	density := flag.Float64("density", 90, "hairs per cm²")
	length := flag.Float64("length", .0015, "metres")
	flag.Func("region", "x,y,z,radius,density,length: a place with other factors, may be repeated", func(s string) error {
		var v [6]float32
		parts := strings.Split(s, ",")
		if len(parts) != len(v) {
			return fmt.Errorf("want six numbers")
		}
		for i, p := range parts {
			f, err := strconv.ParseFloat(p, 32)
			if err != nil {
				return err
			}
			v[i] = float32(f)
		}
		style.Regions = append(style.Regions, appearance.FuzzRegion{Center: [3]float32(v[:3]), Radius: v[3], Density: v[4], Length: v[5]})
		return nil
	})
	flag.Parse()
	if flag.NArg() != 2 {
		log.Fatal("give a face and a file to write")
	}
	style.Density, style.Length = float32(*density), float32(*length)
	b, err := os.ReadFile(flag.Arg(0))
	if err != nil {
		log.Fatal(err)
	}
	_, face, err := assets.DecodeMesh(b, assets.DefaultLimits())
	if err != nil {
		log.Fatal(err)
	}
	data, err := face.MeshData()
	if err != nil {
		log.Fatal(err)
	}
	fuzz, _, err := appearance.Fuzz(&data, style)
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(flag.Arg(1), assets.EncodeMesh(assets.NewGUID(), baked(fuzz)), 0o644); err != nil {
		log.Fatal(err)
	}
	fmt.Println(len(fuzz.Vertices)/12, "points,", len(fuzz.Indices)/3, "triangles")
}

func baked(d *gfx.MeshData) *assets.Mesh {
	m := &assets.Mesh{Name: d.Label, Layout: assets.StandardLayout, VertexCount: uint32(len(d.Vertices) / 12), IndexFormat: assets.Index32}
	low, high := float32(math.Inf(-1)), float32(math.Inf(1))
	m.Bounds = assets.AABB{Min: [3]float32{high, high, high}, Max: [3]float32{low, low, low}}
	for i, v := range d.Vertices {
		m.Vertices = binary.LittleEndian.AppendUint32(m.Vertices, math.Float32bits(v))
		if k := i % 12; k < 3 {
			m.Bounds.Min[k], m.Bounds.Max[k] = min(m.Bounds.Min[k], v), max(m.Bounds.Max[k], v)
		}
	}
	words := func(list []uint32) (b []byte) {
		for _, i := range list {
			b = binary.LittleEndian.AppendUint32(b, i)
		}
		return b
	}
	m.Indices = words(d.Indices)
	for _, l := range d.LODs {
		m.LODs = append(m.LODs, assets.MeshLOD{Indices: words(l.Indices), Error: l.Error})
	}
	m.Materials = []assets.GUID{{}}
	m.Submeshes = []assets.Submesh{{IndexCount: uint32(len(d.Indices)), Bounds: m.Bounds}}
	return m
}
