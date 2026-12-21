package gfx

import (
	"hash/fnv"
	"reflect"
	"testing"
)

func TestParticleShaderOf(t *testing.T) {
	h := fnv.New64a()
	h.Write([]byte("trogon.smoke"))
	if got := ParticleShaderOf("trogon.smoke"); uint64(got) != h.Sum64() {
		t.Errorf("%x, want %x", got, h.Sum64())
	}
	if ParticleShaderOf("") != 0 {
		t.Error("an empty name is not the built-in disc")
	}
}

// A packet's arrays hold no pointers, so the garbage collector skips them.
func TestPacketPartsPointerFree(t *testing.T) {
	for _, typ := range []reflect.Type{reflect.TypeFor[Billboard](), reflect.TypeFor[ParticleLook](), reflect.TypeFor[Decal](), reflect.TypeFor[Fog](), reflect.TypeFor[Lens](), reflect.TypeFor[MorphWeight](), reflect.TypeFor[MorphRange]()} {
		for f := range typ.Fields() {
			k := f.Type
			for k.Kind() == reflect.Array {
				k = k.Elem()
			}
			if k.Kind() > reflect.Complex128 {
				t.Errorf("%s.%s is a %s", typ, f.Name, k.Kind())
			}
		}
	}
}
