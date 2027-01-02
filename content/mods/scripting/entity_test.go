package scripting_test

import (
	"math"
	"testing"
	"time"

	"github.com/trogonengine/trogon/content/mods/scripting"
)

func TestEntityLifecycle(t *testing.T) {
	compile := func(source string) *scripting.EntityScript {
		t.Helper()
		script, err := scripting.CompileEntity([]byte(source))
		if err != nil {
			t.Fatal(err)
		}
		return script
	}
	script := compile(`
 var speed = 1
 func init() { y += 2 }
 func update() { x += speed*dt; speed += 1 }
 func destroy() { y = 0 }
 `)
	var a, b [3]float32
	first, err := script.Attach(&a)
	if err != nil || a[1] != 2 {
		t.Fatal(a, err)
	}
	second, err := script.Attach(&b)
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Update(&a, time.Second/2); err != nil || a[0] != .5 {
		t.Fatal(a, err)
	}
	broken := compile(`var speed = 100
 func reload(){speed=25;y=99;x=1/0}
 func update(){x=0}`)
	if err := first.Reload(broken, &a); err == nil || a != ([3]float32{.5, 2, 0}) {
		t.Fatal(a, err)
	}
	if err := first.Update(&a, time.Second); err != nil || a[0] != 2.5 {
		t.Fatal("lost old program or state", a, err)
	}
	next := compile(`var speed = 99
 var factor = 4
 func init(){x=500}
 func reload(){z+=1}
 func update(){x+=speed*factor*dt}
 func destroy(){y-=1}`)
	if err := first.Reload(next, &a); err != nil || a != ([3]float32{2.5, 2, 1}) {
		t.Fatal(a, err)
	}
	if err := first.Update(&a, time.Second); err != nil || a[0] != 14.5 {
		t.Fatal(a, err)
	}
	if err := second.Update(&b, time.Second); err != nil || b != ([3]float32{1, 2, 0}) {
		t.Fatal("instances shared state", b, err)
	}
	if first.Detach(&a) != nil || first.Detach(&a) != nil || a[1] != 1 || first.Update(&a, time.Second) == nil {
		t.Fatal(a)
	}
	if second.Detach(&b) != nil || b[1] != 0 {
		t.Fatal(b)
	}
}

func TestEntityFaults(t *testing.T) {
	for _, bad := range []string{"func init(){}", "func update(){dt=1}", "func update(){for{}}", "func move(){}"} {
		if _, err := scripting.CompileEntity([]byte(bad)); err == nil {
			t.Fatal(bad)
		}
	}
	var p [3]float32
	s, err := scripting.CompileEntity([]byte("func init(){x=4;y=1/0};func update(){}"))
	if err != nil {
		t.Fatal(err)
	}
	if e, err := s.Attach(&p); err == nil || e != nil || p[0] != 0 {
		t.Fatal("invalid init committed", p)
	}
	s, err = scripting.CompileEntity([]byte("var n=0;func update(){n+=1; x=n; y=1/dt};func destroy(){z=3;x=1/0}"))
	if err != nil {
		t.Fatal(err)
	}
	bad := [3]float32{float32(math.NaN())}
	if _, err := s.Attach(&bad); err == nil {
		t.Fatal("invalid position")
	}
	e, err := s.Attach(&p)
	if err != nil {
		t.Fatal(err)
	}
	if e.Update(&p, -1) == nil || e.Update(&p, 0) == nil || e.Update(nil, 0) == nil || p != ([3]float32{}) {
		t.Fatal("partial update", p)
	}
	if err := e.Update(&p, time.Second); err != nil || p != ([3]float32{1, 1, 0}) {
		t.Fatal(p, err)
	}
	if e.Detach(&p) == nil || p[2] != 0 || e.Update(&p, time.Second) == nil {
		t.Fatal("failed destroy retained instance")
	}
}
