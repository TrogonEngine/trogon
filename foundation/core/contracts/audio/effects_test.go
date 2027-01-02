package audio

import (
	"math"
	"reflect"
	"strings"
	"testing"
)

// Every float field must be checked, including ones added later.
func TestEffectParametersMustBeFinite(t *testing.T) {
	for _, proto := range []interface{ Validate() error }{Effect{}, Reverb{}} {
		v := reflect.New(reflect.TypeOf(proto)).Elem()
		for i := range v.NumField() {
			f := v.Field(i)
			if f.Kind() != reflect.Float32 {
				continue
			}
			for _, bad := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
				f.SetFloat(bad)
				err := v.Interface().(interface{ Validate() error }).Validate()
				if name := v.Type().Field(i).Name; err == nil || !strings.Contains(err.Error(), name+" ") {
					t.Fatalf("%T.%s = %v: %v", proto, name, bad, err)
				}
			}
			f.SetFloat(-math.MaxFloat32)
			if err := v.Interface().(interface{ Validate() error }).Validate(); err != nil {
				t.Fatal("finite values are clamped by the mixer, not refused:", err)
			}
		}
	}
}

func TestChainValidate(t *testing.T) {
	good := Chain{{Kind: LowPass, Frequency: 800}, {}, {Kind: Limiter, SideChain: UI}}
	if err := good.Validate(); err != nil {
		t.Fatal(err)
	}
	for want, e := range map[string]Effect{
		"kind":       {Kind: EffectKinds},
		"side-chain": {Kind: Compressor, SideChain: Buses},
		"Ratio":      {Kind: Compressor, Ratio: float32(math.NaN())},
	} {
		bad := good
		bad[MaxEffects-1] = e
		if err := bad.Validate(); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%s: %v", want, err)
		}
		if n := testing.AllocsPerRun(10, func() { _ = bad.Validate() }); n != 0 {
			t.Fatal("Validate allocates", n)
		}
	}
}

func TestReverbPresets(t *testing.T) {
	for i, r := range []Reverb{SmallRoom, Hall, Cave, Tunnel, Outdoors} {
		if r.Validate() != nil || r.Decay < .1 || r.Decay > 20 || r.Size < 1 || r.Size > 60 ||
			r.Damping < 0 || r.Damping > 1 || r.PreDelay < 0 || r.PreDelay > .25 || r.Wet <= 0 || r.Wet > 4 {
			t.Fatalf("preset %d is outside the documented ranges: %+v", i, r)
		}
	}
}
