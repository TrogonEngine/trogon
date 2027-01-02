package gfx

import (
	"reflect"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
)

// Every field of a scene lens reaches the view.
func TestSceneLens(t *testing.T) {
	var s SceneLens
	v := reflect.ValueOf(&s).Elem()
	for i := range v.NumField() {
		if f := v.Field(i); f.Kind() == reflect.Bool {
			f.SetBool(true)
		} else if f.Kind() == reflect.Uint32 {
			f.SetUint(3)
		} else {
			f.SetFloat(float64(i + 1))
		}
	}
	l := reflect.ValueOf(s.Lens())
	// Origin rebasing and camera cuts are per-frame inputs.
	if l.NumField() != v.NumField()+2 {
		t.Fatalf("a lens has %d fields, its component %d", l.NumField(), v.NumField())
	}
	for f, value := range l.Fields() {
		if f.Name == "Cut" || f.Name == "Origin" {
			if !value.IsZero() {
				t.Errorf("%s must start unset", f.Name)
			}
			continue
		}
		if want := v.FieldByName(f.Name); !want.IsValid() || !want.Equal(value) {
			t.Errorf("%s is %v, want %v", f.Name, value, want)
		}
	}
}

func TestPacketResetKeepsCapacity(t *testing.T) {
	p := FramePacket{
		Elapsed: 1, Fog: weather.Fog{Density: 1}, Decals: make([]Decal, 3, 8),
		GaussianSH: make([]mgl32.Vec3, 4, 16),
	}
	p.Reset()
	if p.Elapsed != 0 || p.Fog != (weather.Fog{}) || len(p.Decals) != 0 || cap(p.Decals) != 8 ||
		len(p.GaussianSH) != 0 || cap(p.GaussianSH) != 16 {
		t.Errorf("after reset: %+v", p)
	}
}
