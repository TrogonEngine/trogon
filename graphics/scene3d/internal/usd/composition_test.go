package usd

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sync"
	"testing"
)

func textLayer(t *testing.T, src string) *Layer {
	t.Helper()
	l, err := Parse(t.Context(), []byte("#usda 1.0\n"+src))
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestComposeRelations(t *testing.T) {
	asset := textLayer(t, `
		(defaultPrim="Shelf")
		def "Shelf" {
			rel pieces=[</Shelf/A>,</Shelf/B>,</Shelf/C>,</Shelf/D>,</Shelf/E>,</Shelf_Extra>]
			rel local=<A>
			rel empty=</Shelf/A>
			rel blocked=</Shelf/D>
			rel input=<.outputs:x>
			def "A" {}
			def "B" {}
			def "C" {}
			def "D" {}
			def "E" {}
		}
	`)
	main := textLayer(t, `
		def "Left" (references=@piece.usda@) {
			delete rel pieces=</Left/A>
			append rel pieces=</Left/B>
			prepend rel pieces=<E>
			add rel pieces=[<E>,<F>]
			rel empty=[]
			rel blocked=None
		}
		def "Right" (references=@piece.usda@) {
			reorder rel pieces=[</Right/D>,</Right/B>]
		}
	`)
	c := Composition{Load: func(base, assetName string) (string, *Layer, error) { return assetName, asset, nil }}
	got, err := c.Compose(t.Context(), "main.usda", main)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string][]string{
		"Left":  {"/Left/E", "/Left/C", "/Left/D", "/Left/F", "/Left/B"},
		"Right": {"/Right/A", "/Right/D", "/Right/E", "/Right/B", "/Right/C"},
	} {
		p := got.Paths["/"+name]
		if !slices.Equal(p.Fields["pieces"].Strings, want) {
			t.Fatalf("%s targets %v", name, p.Fields["pieces"].Strings)
		}
		if p.Text("local") != "/"+name+"/A" || p.Text("input") != "/"+name+".outputs:x" {
			t.Fatal("bad relative targets")
		}
	}
	if l := got.Paths["/Left"]; l.Text("empty") != "" || l.Text("blocked") != "" {
		t.Fatal("explicit clear lost")
	}
	if r := got.Paths["/Right"]; r.Text("empty") != "/Right/A" || r.Text("blocked") != "/Right/D" {
		t.Fatal("cross-instance edit")
	}
}

func TestComposeRetiming(t *testing.T) {
	asset := textLayer(t, `(timeCodesPerSecond=12)
		def "Source" {
			float[] primvars:s=[1,2] (interpolation="vertex" elementSize=2)
			double size.timeSamples={1:3,2:5}
		}
	`)
	sub := textLayer(t, `(timeCodesPerSecond=48 subLayers=[@clip.usda@ (scale=2;offset=3)])
		over "Source" { float[] primvars:s=[3,4] }`)
	main := textLayer(t, `(framesPerSecond=24 subLayers=[@sub.usda@ (scale=3;offset=-1)])
		over "Source" {float[] primvars:s (interpolation="uniform")}
		def "Static" (references=</Source>) {double size=23}
		def "Clock" (references=</Source> (scale=2;offset=4)) {}
	`)
	c := Composition{Load: func(_, name string) (string, *Layer, error) {
		if name == "sub.usda" {
			return name, sub, nil
		}
		return name, asset, nil
	}}
	got, err := c.Compose(t.Context(), "main.usda", main)
	if err != nil {
		t.Fatal(err)
	}
	if v := got.Paths["/Source"].Fields["primvars:s"]; v.ElementSize != 2 || v.Interpolation != "uniform" || !slices.Equal(v.Numbers, []float64{3, 4}) {
		t.Fatal(v)
	}
	check := func(l *Layer, path string, want ...float64) {
		t.Helper()
		var times []float64
		for _, key := range l.Paths[path].Fields["size"].Samples {
			times = append(times, key.Time)
		}
		if !slices.Equal(times, want) {
			t.Fatalf("%s got %v, want %v", path, times, want)
		}
	}
	check(got, "/Source", 15.5, 27.5)
	check(got, "/Static")
	check(got, "/Clock", 35, 59)
	check(asset, "/Source", 1, 2)
	if got.Paths["/Static"].Float("size", 0) != 23 {
		t.Fatal("lost default")
	}
}

func TestComposeConcurrent(t *testing.T) {
	// Reuse a single immutable pair of parsed layers for every composition.
	// Each caller chooses a different variant, namespace and time mapping.
	main := textLayer(t, `
		def "Left" (references=@asset.usda@ (scale=2)) {}
		def "Right" (references=@asset.usda@ (offset=4)) {}
	`)
	asset := textLayer(t, `
		(defaultPrim="Base")
		def "Base" (variantSets="shape" variants={string shape="Square"}) {
			rel item=</Base/Model>
			variantSet "shape"={
				"Round" {def Sphere "Model" {}}
				"Square" {def Cube "Model" {}}
			}
			float x.timeSamples={1:0,2:1}
		}
	`)
	ctx := t.Context()
	var wg sync.WaitGroup
	for i := range 32 {
		wg.Go(func() {
			side := []string{"/Left", "/Right"}[i%2]
			other := []string{"/Right", "/Left"}[i%2]
			c := Composition{
				Selections: map[string]map[string]string{side: {"shape": "Round"}},
				Load: func(_, assetName string) (string, *Layer, error) {
					if assetName != "asset.usda" {
						return "", nil, fmt.Errorf("unexpected resource %s", assetName)
					}
					return assetName, asset, nil
				},
			}
			got, err := c.Compose(ctx, "main.usda", main)
			if err != nil {
				t.Error(err)
				return
			}
			if got.Paths[side+"/Model"].Kind != "Sphere" || got.Paths[other+"/Model"].Kind != "Cube" {
				t.Error("selection leak")
			}
			for path, at := range map[string]float64{"/Left": 2, "/Right": 5} {
				p := got.Paths[path]
				if p.Text("item") != path+"/Model" || p.Fields["x"].Samples[0].Time != at {
					t.Error("namespace or clock leak")
				}
			}
		})
	}
	wg.Wait()
	if asset.Paths["/Base"].Fields["x"].Samples[0].Time != 1 {
		t.Fatal("mutated shared samples")
	}
}

func TestComposeNestedVariants(t *testing.T) {
	main := textLayer(t, `
		def Xform "A" (variantSets="season" variants={string season="Winter"}) {
			variantSet "season"={
				"Summer" (payload=@summer.usda@) {}
				"Winter" (prepend variantSets="snow" variants={string snow="Yes"}) {
					variantSet "snow"={
						"Yes" { def Sphere "Flake" {} }
						"No"  { def Cube "Stone" {} }
					}
				}
			}
		}`)
	selection := map[string]map[string]string{"/A": {"snow": "No"}}
	expected := map[string]map[string]string{"/A": {"snow": "No"}}
	c := Composition{Selections: selection, Load: func(base, name string) (string, *Layer, error) { return "", nil, errors.New("read inactive variant") }}
	first, err := c.Compose(t.Context(), "", main)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(selection, expected) {
		t.Fatal("modified caller choices")
	}
	c.Selections = nil
	second, err := c.Compose(t.Context(), "", main)
	if err != nil {
		t.Fatal(err)
	}
	if first.Paths["/A/Stone"] == nil || first.Paths["/A/Flake"] != nil || second.Paths["/A/Flake"] == nil || second.Paths["/A/Stone"] != nil {
		t.Fatal("wrong variant")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := c.Compose(ctx, "", main); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
