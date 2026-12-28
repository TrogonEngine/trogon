package script

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestEntity(t *testing.T) {
	file := filepath.Join(t.TempDir(), "lift.lua")
	write := func(src string) {
		if err := os.WriteFile(file, []byte(src), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("function init(x,y,z) return x,y+1,z end function update(x,y,z,dt) return x,y+dt,z end function destroy(x,y,z) return x,0,z end")
	var pos [3]float32
	e, err := Attach(t.Context(), file, &pos)
	if err != nil || pos[1] != 1 {
		t.Fatal(pos, err)
	}
	write("bad syntax")
	if err = e.Reload(t.Context(), &pos); err == nil {
		t.Fatal("bad reload accepted")
	}
	if err = e.Update(t.Context(), &pos, time.Second/2); err != nil || pos[1] != 1.5 {
		t.Fatal(pos, err)
	}
	if err = e.Detach(t.Context(), &pos); err != nil || pos[1] != 0 {
		t.Fatal(pos, err)
	}
}
