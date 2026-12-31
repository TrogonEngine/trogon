package usd

import (
	"io/fs"
	"math"
	"slices"
	"strings"
	"testing"
)

func TestClipSamples(t *testing.T) {
	a := textLayer(t, `def "Src" {
		double v.timeSamples={-1:-1,0:0,5:5,10:10,12:12}
		double x.timeSamples={0:0,5:5}
		double hidden.timeSamples={0:6}
	}`)
	b := textLayer(t, `def "Src" {
		double v.timeSamples={0:100,4:104,8:108}
		double x.timeSamples={12:112,16:116}
	}`)
	gap := textLayer(t, `over "Src" {double x=88}`)
	manifest := textLayer(t, `over "Src" {double x=16}`)
	load := func(_, asset string) (string, *Layer, error) {
		switch asset {
		case "a":
			return asset, a, nil
		case "b":
			return asset, b, nil
		case "gap":
			return asset, gap, nil
		case "manifest":
			return asset, manifest, nil
		}
		t.Fatalf("unexpected clip load %s", asset)
		return "", nil, nil
	}
	// Samples from UsdAttribute.GetTimeSamples/Get with OpenUSD 26.11.
	for _, tc := range []struct {
		name, active, options, key string
		want                       []float64
	}{
		{"switch", "[(0,0),(10,1)]", "", "v", []float64{-1, -1, 0, 0, 5, 5, 10, 108}},
		{"reverse", "[(0,0)]", "double2[] times=[(0,0),(20,0),(10,10)]", "v", []float64{0, 0, 5, 5, 10, 10, 15, 5, 20, 0}},
		{"hold", "[(0,0)]", "double2[] times=[(0,3),(6,3),(10,7),(15,7)]", "v", []float64{0, 3, 6, 3, 8, 5, 10, 7, 15, 7}},
		{"single", "[(0,0)]", "double2[] times=[(0,5)]", "v", []float64{0, 5}},
		{"gap", "[(0,0),(6,2),(10,1)]", "bool interpolateMissingClipValues=true", "x", []float64{0, 0, 5, 5, 10, 112, 12, 112, 16, 116}},
		{"fallback", "[(0,0),(6,2),(10,1)]", "asset manifestAssetPath=@manifest@", "x", []float64{0, 0, 5, 5, 6, 16, 10, 112, 12, 112, 16, 116}},
		{"jump", "[(0,0),(10,1)]", "double2[] times=[(0,0),(10,10),(10,0),(20,10)]", "v", []float64{0, 0, 5, 5, 9.999999, 10, 10, 100, 14, 104, 18, 108, 20, 108}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := textLayer(t, `def "Obj" (clips={dictionary default={
				string primPath="/Src"
				asset[] assetPaths=[@a@,@b@,@gap@,@unused@]
				double2[] active=`+tc.active+" "+tc.options+`
			}}){double v double x}`)
			l, err := (Composition{Load: load}).Compose(t.Context(), "", src)
			if err != nil {
				t.Fatal(err)
			}
			fields := l.Paths["/Obj"].Fields
			if _, ok := fields["hidden"]; ok {
				t.Fatal("clip introduced an undeclared attribute")
			}
			if tc.name == "fallback" && len(fields["v"].Samples) != 0 {
				t.Fatal("manifest did not mask v")
			}
			s := fields[tc.key].Samples
			if len(s)*2 != len(tc.want) {
				t.Fatalf("%+v", s)
			}
			for i, v := range s {
				if math.Abs(v.Time-tc.want[2*i]) > 2e-6 || len(v.Numbers) != 1 || math.Abs(v.Numbers[0]-tc.want[2*i+1]) > 1e-6 {
					t.Fatalf("key %d got %+v want %v", i, v, tc.want[2*i:2*i+2])
				}
			}
			if tc.name == "jump" && float32(s[2].Time/24) >= float32(s[3].Time/24) {
				t.Fatal("jump collapsed")
			}
		})
	}
}

func TestClipComposition(t *testing.T) {
	data := textLayer(t, `over "Rig" {
		over "Piece" {
			float motion.timeSamples={0:0,4:4,10:10}
			float local.timeSamples={0:3}
			float prior.timeSamples={0:8}
			float fromChild.timeSamples={0:12}
			float order.timeSamples={0:111}
		}
		def Cube "Ghost" {}
	}`)
	other := textLayer(t, `over "Rig" {over "Piece" {float order.timeSamples={0:222}}}`)
	child := textLayer(t, `over "Rig" {float fromChild.timeSamples={0:100}}`)
	base := textLayer(t, `def "Out" {
		def "Piece" {
			float motion=120
			float prior=19
			float local
			float fromChild
			float order
		}
	}`)
	assembly := textLayer(t, `(subLayers=[@base@])
		over "Out" (
			clips={
				dictionary alpha={asset[] assetPaths=[@first@] double2[] active=[(0,0)] string primPath="/Rig"}
				dictionary beta={asset[] assetPaths=[@other@] double2[] active=[(0,0)] string primPath="/Rig"}
				dictionary skip={asset[] assetPaths=[@unused@] double2[] active=[(0,0)] string primPath="/Rig"}
			}
		) {
			over "Piece" (
				clips={dictionary sub={asset[] assetPaths=[@child@] double2[] active=[(0,0)] string primPath="/Rig"}}
			){float local=5}
		}`)
	main := textLayer(t, `(subLayers=[@scene/anchor@ (offset=2;scale=2)])
		over "Out" (
			clips={dictionary alpha={double2[] times=[(2,0),(12,10)]}}
			clipSets=["beta","alpha"]
		) {
			over "Piece" {float prior=11}
		}`)
	c := Composition{Load: func(baseName, name string) (string, *Layer, error) {
		if name != "scene/anchor" && baseName != "scene/anchor" {
			t.Fatalf("wrong authoring layer %q for %q", baseName, name)
		}
		switch name {
		case "scene/anchor":
			return name, assembly, nil
		case "base":
			return name, base, nil
		case "first":
			return name, data, nil
		case "child":
			return name, child, nil
		case "other":
			return name, other, nil
		}
		t.Fatalf("unexpected load %q", name)
		return "", nil, nil
	}}
	l, err := c.Compose(t.Context(), "root", main)
	if err != nil {
		t.Fatal(err)
	}
	if l.Paths["/Out/Ghost"] != nil {
		t.Fatal("clip introduced prim")
	}
	p := l.Paths["/Out/Piece"]
	for key, want := range map[string]float64{"local": 5, "prior": 11, "fromChild": 100, "order": 222} {
		if got := p.Float(key, -1); got != want {
			t.Fatalf("%s got %v want %v", key, got, want)
		}
	}
	s := p.Fields["motion"].Samples
	if len(s) != 3 || s[0].Time != 2 || s[1].Time != 6 || s[2].Time != 12 || s[2].Numbers[0] != 10 {
		t.Fatalf("bad clock %+v", s)
	}
}

func TestClipTemplate(t *testing.T) {
	l := textLayer(t, `def "Model" (clips={dictionary animation={
		string primPath="/Source"
		string templateAssetPath="frames/take.###.##.usd"
		double templateStartTime=1
		double templateEndTime=2
		double templateStride=.5
		double templateActiveOffset=.25
	}}) {float value}`)
	var reads []string
	c := Composition{Load: func(_, name string) (string, *Layer, error) {
		reads = append(reads, name)
		if name == "frames/take.001.50.usd" {
			return "", nil, fs.ErrNotExist
		}
		return name, textLayer(t, `over "Source" {float value.timeSamples={0:1,3:4}}`), nil
	}}
	out, err := c.Compose(t.Context(), "root", l)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(reads, []string{"frames/take.001.00.usd", "frames/take.001.50.usd", "frames/take.002.00.usd"}) {
		t.Fatal(reads)
	}
	s := out.Paths["/Model"].Fields["value"].Samples
	if len(s) != 5 || s[0].Time != .75 || s[4].Time != 2.25 {
		t.Fatalf("template keys %+v", s)
	}
}

func TestClipInterpolation(t *testing.T) {
	c := composer{clipNumbers: 1000}
	samples := []Sample{{Time: 1, Numbers: []float64{1, 0, 0, 0}}, {Time: 2, Numbers: []float64{0, 1, 0, 0}}}
	for _, kind := range []string{"quatf[]", "int[]", "double[]"} {
		v, err := c.clipValue(Value{Type: kind, Samples: samples}, 1.5)
		if err != nil {
			t.Fatal(err)
		}
		switch kind {
		case "quatf[]":
			if math.Abs(v.Numbers[0]-math.Sqrt(.5)) > 1e-8 || v.Numbers[1] != v.Numbers[0] {
				t.Fatal(v)
			}
		case "int[]":
			if v.Numbers[0] != 1 || v.Numbers[1] != 0 {
				t.Fatal(v)
			}
		case "double[]":
			if v.Numbers[0] != .5 || v.Numbers[1] != .5 {
				t.Fatal(v)
			}
		}
	}
}

func TestClipErrors(t *testing.T) {
	src := textLayer(t, `over "Source" {float v.timeSamples={0:0}}`)
	c := Composition{Load: func(_, n string) (string, *Layer, error) { return n, src, nil }}
	for _, metadata := range []string{
		"asset[] assetPaths=[@a@] double2[] active=[(1,0),(1,0)]",
		"asset[] assetPaths=[@a@] double2[] active=[(0,1)]",
		"asset[] assetPaths=[@a@] double2[] active=[(0,.5)]",
		"asset[] assetPaths=[@a@] double2[] active=[(0,0)] double2[] times=[(0,0),(0,1),(0,2)]",
		"asset[] assetPaths=[@a@] double2[] active=[(0,0)] double2[] times=[1]",
		"string templateAssetPath=\"a.##.usd\" double templateStartTime=0 double templateEndTime=400",
		"string templateAssetPath=\"a.##.usd\" double templateStartTime=0 double templateEndTime=4 double templateStride=0",
		"string templateAssetPath=\"a.#-#.usd\" double templateStartTime=0 double templateEndTime=4",
	} {
		l := textLayer(t, `def "Test" (clips={dictionary d={string primPath="/Source" `+metadata+`}}){float v}`)
		if _, err := c.Compose(t.Context(), "", l); err == nil || !strings.Contains(err.Error(), "clip") {
			t.Fatalf("%s: %v", metadata, err)
		}
	}
}
