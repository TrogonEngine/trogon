package scene3d

import (
	"strings"
	"testing"
)

func TestUSDCollectionFaces(t *testing.T) {
	const blue = `
def Material "Blue" {
    def Shader "surface" {
        uniform token info:id="UsdPreviewSurface"
        color3f inputs:diffuseColor=(0,0,1)
    }
}`
	sheet := strings.Replace(subdivisionSheet, "rel material:binding=</Red>", `uniform token familyName="materialBind"`, 1) + blue
	sheet = strings.Replace(sheet, `def Mesh "Patch" {`, `def Mesh "Patch" {
        rel material:binding=</Blue>
        rel collection:paint:includes=[</Patch/Red>,</Patch/Selection>]
        rel material:binding:collection:color=[</Patch.collection:paint>,</Red>]
        def GeomSubset "Selection" {
            uniform token familyName="selection"
            int[] indices=[0,1]
        }`, 1)
	for _, level := range []int{0, 2} {
		o, err := DecodeUSDWithOptions(t.Context(), []byte(sheet), nil, USDOptions{SubdivisionLevel: level})
		if err != nil {
			t.Fatal(err)
		}
		seen := map[Vec3]int{}
		o.Visit(func(n *Object) {
			if n.Geometry == nil {
				return
			}
			c := n.Material.Base.Vec3()
			for _, color := range n.Geometry.colors {
				if (c[0] == 1) != (color[0] == 1) {
					t.Fatalf("level %d incorrect face color %v for %v", level, c, color)
				}
			}
			seen[c] += n.Geometry.Triangles()
		})
		want := 2 << (2 * level)
		if len(seen) != 2 || seen[Vec3{1, 0, 0}] != want || seen[Vec3{0, 0, 1}] != want {
			t.Fatalf("level %d triangle counts %v", level, seen)
		}
	}
}

func TestUSDCollectionChildExclusion(t *testing.T) {
	const scene = `#usda 1.0
def Xform "Set" {
    rel material:binding=</Base>
    rel collection:paint:includes=</Set/A>
    rel collection:paint:excludes=</Set/A/B>
    rel material:binding:collection:c=[</Set.collection:paint>,</Paint>] (bindMaterialAs="strongerThanDescendants")
    def Cube "A" {
        rel material:binding=</Base>
        def Cube "B" {}
    }
}
def Material "Paint" { def Shader "surface" { uniform token info:id="UsdPreviewSurface" color3f inputs:diffuseColor=(1,0,0) } }
def Material "Base" { def Shader "surface" { uniform token info:id="UsdPreviewSurface" color3f inputs:diffuseColor=(0,0,1) } }
`
	model, err := DecodeUSDWithOptions(t.Context(), []byte(scene), nil, USDOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var colors []Vec3
	model.Visit(func(n *Object) {
		if n.Geometry != nil {
			colors = append(colors, n.Material.Base.Vec3())
		}
	})
	if len(colors) != 2 || colors[0] != (Vec3{1, 0, 0}) || colors[1] != (Vec3{0, 0, 1}) {
		t.Fatal(colors)
	}
}
