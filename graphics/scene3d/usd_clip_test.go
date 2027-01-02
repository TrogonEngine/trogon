package scene3d

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"testing"
)

func TestUSDClipJumpAndVisibility(t *testing.T) {
	main := `#usda 1.0
	(metersPerUnit=1 startTimeCode=0 endTimeCode=20 timeCodesPerSecond=10)
	def Xform "Main" (
		clips = {
			dictionary move = {
				asset[] assetPaths=[@a.usda@,@b.usda@]
				string primPath="/Motion"
				double2[] active=[(0,0),(10,1)]
				double2[] times=[(0,0),(10,10),(10,0),(20,10)]
			}
		}
	) {
		double3 xformOp:translate
		uniform token[] xformOpOrder=["xformOp:translate"]
		def Cube "Moving" {}
		def Cube "Fixed" {
			double3 xformOp:translate=(9,0,0)
			uniform token[] xformOpOrder=["!resetXformStack!","xformOp:translate"]
		}
	}`
	resolve := func(_ context.Context, name string) ([]byte, error) {
		switch name {
		case "a.usda":
			return []byte(`#usda 1.0
				over "Motion" {
					double3 xformOp:translate.timeSamples={0:(0,0,0),10:(10,0,0)}
					token visibility.timeSamples={0:"inherited",5:"invisible",8:"inherited"}
				}`), nil
		case "b.usda":
			return []byte(`#usda 1.0
				over "Motion" {
					double3 xformOp:translate.timeSamples={0:(100,0,0),10:(110,0,0)}
					token visibility.timeSamples={0:"inherited",6:"invisible",9:"inherited"}
				}`), nil
		}
		return nil, fmt.Errorf("unexpected asset %s", name)
	}
	o, err := DecodeUSD(t.Context(), []byte(main), resolve)
	if err != nil {
		t.Fatal(err)
	}
	check := func(o *Object) {
		t.Helper()
		if o.Mixer == nil || !o.Mixer.Play(0) {
			t.Fatal("missing animation")
		}
		for _, tc := range []struct {
			t, x   float32
			hidden bool
		}{
			{0, 0, false}, {.45, 4.5, false}, {.5, 0, true}, {.8, 8, false}, {.9999, 9.999, false}, {math.Nextafter32(1, 0), 10, false},
			{1, 100, false}, {1.25, 102.5, false}, {1.64, 0, true}, {1.975, 109.75, false},
		} {
			o.Mixer.Seek(tc.t)
			var x []float32
			o.walk(o.parentMatrix(), true, func(d drawItem) { x = append(x, d.transform[12]) })
			if tc.hidden {
				if len(x) != 0 {
					t.Fatalf("still visible at %v", tc.t)
				}
			} else if len(x) != 2 || math.Abs(float64(x[0]-tc.x)) > .0001 || x[1] != 9 {
				t.Fatalf("%v at %v want %v and 9", x, tc.t, tc.x)
			}
		}
	}
	check(o)
	o.Mixer.Seek(.6)
	var glb bytes.Buffer
	if err = o.WriteSceneGLB(&glb); err != nil {
		t.Fatal(err)
	}
	copy, err := decodeGLB(t.Context(), glb.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	check(copy)
}

func TestUSDClipGap(t *testing.T) {
	for _, tc := range []struct {
		option string
		mid    float32
	}{
		{"", 0}, {"bool interpolateMissingClipValues=true", 8}, {"asset manifestAssetPath=@manifest@", 20},
	} {
		main := `#usda 1.0
		(metersPerUnit=1 startTimeCode=0 endTimeCode=12 timeCodesPerSecond=10)
		def Cube "Root" (clips={
			dictionary default={
				asset[] assetPaths=[@anim@,@gap@]
				string primPath="/Clip"
				double2[] active=[(0,0),(6,1),(10,0)]
				` + tc.option + `
			}
		}){
			double3 xformOp:translate
			token[] xformOpOrder=["xformOp:translate"]
		}`
		o, err := DecodeUSD(t.Context(), []byte(main), func(_ context.Context, name string) ([]byte, error) {
			values := map[string]string{
				"anim":     "double3 xformOp:translate.timeSamples={0:(0,0,0),5:(5,0,0),10:(10,0,0),12:(12,0,0)}",
				"gap":      "double3 xformOp:translate=(678,0,0)",
				"manifest": "double3 xformOp:translate=(30,0,0)",
			}
			return []byte("#usda 1.0\nover \"Clip\" {" + values[name] + "}"), nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if o.Mixer == nil || !o.Mixer.Play(0) {
			t.Fatal("missing gap animation")
		}
		o.Mixer.Seek(.8)
		// The manifest default at stage 6 interpolates back to 10 at stage 10.
		if x := o.children[0].Position[0]; math.Abs(float64(x-tc.mid)) > 1e-4 {
			t.Fatalf("gap %q got %.9g want %.9g", tc.option, x, tc.mid)
		}
	}
}

func TestUSDClipPathLimits(t *testing.T) {
	never := func(context.Context, string) ([]byte, error) { t.Fatal("unsafe lookup"); return nil, nil }
	for _, opt := range []string{
		"asset[] assetPaths=[@../outside@] double2[] active=[(0,0)]",
		"asset[] assetPaths=[@https://example.org/clip@] double2[] active=[(0,0)]",
		"string templateAssetPath=\"../skip.##.usda\" double templateStartTime=1 double templateEndTime=2",
	} {
		s := "#usda 1.0\ndef Cube \"C\" (clips={dictionary default={string primPath=\"/Src\" " + opt + "}}) {}"
		if _, err := DecodeUSD(t.Context(), []byte(s), never); err == nil {
			t.Fatal("unsafe clip accepted")
		}
	}
}
