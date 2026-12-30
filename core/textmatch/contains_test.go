package textmatch

import (
	"strings"
	"testing"
)

// Exercise every ASCII byte in each position of a full word and its tail.
func TestASCII(t *testing.T) {
	for i := range 15 {
		for c := range 128 {
			label := []byte("@Az[0-!~aB9_Z.%")
			label[i] = byte(c)
			s := string(label)
			if !Contains(s, strings.ToLower(s), strings.ToLower) {
				t.Fatalf("position %d, byte %#x", i, c)
			}
		}
	}
}

func TestContainsNormalized(t *testing.T) {
	accents := strings.NewReplacer("ç", "c", "ã", "a")
	normalize := func(s string) string { return accents.Replace(strings.ToLower(s)) }
	for _, prefix := range []string{"", "123456", "1234567", "12345678", strings.Repeat("x", 120)} {
		label := prefix + "AÇÃO"
		if !Contains(label, "acao", normalize) || Contains(label, "ação", normalize) {
			t.Fatalf("failed to normalize %q", label)
		}
	}
}

func TestContainsLongQuery(t *testing.T) {
	label, query := strings.Repeat("Room", 32), strings.Repeat("room", 30)
	n := testing.AllocsPerRun(100, func() {
		if !Contains(label, query, strings.ToLower) {
			t.Fatal("long query missed")
		}
	})
	if n != 0 {
		t.Fatalf("%v allocations per search", n)
	}
}

func FuzzContains(f *testing.F) {
	for _, s := range []string{"", "Lamp_12", "cÂMERa", "Ⱥ", "ABCDEFGHİ", "AKB", "a\xffb", strings.Repeat("A", 128), strings.Repeat("B", 129)} {
		f.Add(s, "a")
		f.Add(s, s)
	}
	f.Fuzz(func(t *testing.T, label, query string) {
		q := strings.ToLower(query)
		if Contains(label, q, strings.ToLower) != strings.Contains(strings.ToLower(label), q) {
			t.Fatalf("label %q, query %q", label, query)
		}
	})
}

func BenchmarkContains(b *testing.B) {
	for _, tc := range []struct {
		name, label, query string
		want               bool
	}{
		{"sameLength", "Crate 3123", "crate 9999", false},
		{"substring", "Interior Lamp East", "lamp", true},
		{"miss", "Exterior Lamp East", "lamp west", false},
		{"long", strings.Repeat("Room ", 17), strings.Repeat("room ", 8), true},
		{"unicode", "Plataforma AÇÃO", "ação", true},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if Contains(tc.label, tc.query, strings.ToLower) != tc.want {
					b.Fatal(tc.label, tc.query)
				}
			}
		})
	}
}
