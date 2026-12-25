package ui

import (
	"reflect"
	"strings"
	"testing"
)

func TestPacketPointerFree(t *testing.T) {
	var walk func(reflect.Type)
	walk = func(typ reflect.Type) {
		switch typ.Kind() {
		case reflect.Struct:
			for i := range typ.NumField() {
				walk(typ.Field(i).Type)
			}
		case reflect.Array:
			walk(typ.Elem())
		case reflect.Int, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Float32, reflect.Bool:
		default:
			t.Fatalf("unexpected field type %v", typ)
		}
	}
	walk(reflect.TypeFor[Packet]())
	var p Packet
	menu := Panel{Title: "Água", Subtitle: "válvula 🛠", Focus: 0}
	menu.Add(Item{Key: "menu.resume", Text: "Continuar", Kind: Button, Hovered: true})
	if n := testing.AllocsPerRun(100, func() {
		if !p.Pack(menu) {
			panic("overflow")
		}
	}); n != 0 {
		t.Fatal(n)
	}
	original := p
	menu.Title = strings.Repeat("ç", 2048)
	if p.Pack(menu) || p != (Packet{}) {
		t.Fatal("overflow published a partial packet")
	}
	menu.Title = "Água"
	if original.Panel() != menu {
		t.Fatal("copy lost text", original.Panel())
	}
}

func TestPacketHUDLayers(t *testing.T) {
	for _, fade := range []uint8{0, 128, 255} {
		empty := Packet{Fade: fade}
		if empty.HasHUD() {
			t.Fatal("fade without content", fade)
		}
		for i, p := range []Packet{{Objective: 1}, {Prompt: 2}, {Carried: 3}, {Subtitle: 4}, {Caption: 5}} {
			p.Fade = fade
			if !p.HasHUD() {
				t.Fatalf("missing layer %d at fade %d", i, fade)
			}
		}
	}
}

func TestPacketLimits(t *testing.T) {
	var p Packet
	menu := Panel{Title: strings.Repeat("ç", 2047)}
	for range len(menu.Items) {
		menu.Add(Item{})
	}
	menu.Items[11] = Item{Key: "a", Text: "b", Kind: Button}
	if !p.Pack(menu) || p.Panel() != menu {
		t.Fatal("full arena and 12 rows must fit")
	}
	menu.Items[11].Text = "ç"
	for _, invalid := range []Panel{menu, {Count: -1}, {Count: 13}} {
		p = Packet{Objective: 1, Prompt: 2, Carried: 3, Subtitle: 4, Caption: 5, Fade: 255}
		if p.Pack(invalid) || p != (Packet{}) {
			t.Fatal("invalid panel published a partial frame")
		}
	}
}
