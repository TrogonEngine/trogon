package scripting_test

import (
	"testing"

	"github.com/trogonengine/trogon/content/mods/scripting"
)

func TestTransformArithmetic(t *testing.T) {
	api := scripting.API{"move": {"x": {Min: -10, Max: 10}, "step": {ReadOnly: true}}}
	p, err := scripting.Compile([]byte(`
 var offset = 0
 func shift(v number) number {
   v -= 1
   v *= 2
   v /= 4
   return v
 }
 func move(){
   offset += 1
   x += shift(5)
   x = snap(x,step) + lerp(1,3,0.5) + floor(-0.1) + ceil(0.1) + round(-0.5)
 }`), api)
	if err != nil {
		t.Fatal(err)
	}
	s := p.Initial()
	v := scripting.Values{"x": -3.25, "step": .5}
	if _, err := p.Run("move", v, s); err != nil || v["x"] != -.5 || s["offset"] != 1 {
		t.Fatal(v, s, err)
	}
	for _, step := range []float64{0, -1, 1e-320} {
		v["step"] = step
		if _, err := p.Run("move", v, s); err == nil || v["x"] != -.5 || s["offset"] != 1 {
			t.Fatal("fault was committed", v, s)
		}
	}
	for _, bad := range []string{"step+=1", "x%=2", "n+=1", "x=round(1,2)", "x=snap(2)", "x=lerp(1,2)"} {
		if _, err := scripting.Compile([]byte("func move(){"+bad+"}"), api); err == nil {
			t.Fatal(bad)
		}
	}
	for _, fault := range []string{"x/=0", "x=lerp(-1e308,1e308,0.5)"} {
		p, err := scripting.Compile([]byte("func move(){x+=1;"+fault+"}"), api)
		if err != nil || p.Emit("move", v) == nil || v["x"] != -.5 {
			t.Fatal(fault, v, err)
		}
	}
	p, err = scripting.Compile([]byte("func move(){x += 100; x -= 1}"), api)
	if err != nil || p.Emit("move", v) != nil || v["x"] != 9 {
		t.Fatal("compound writes bypassed clamping", v, err)
	}
}
