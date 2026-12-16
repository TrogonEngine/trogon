package person_test

import (
	"testing"

	"github.com/trogonengine/trogon/cmd/internal/crowd/person"
)

func BenchmarkMake(b *testing.B) {
	for b.Loop() {
		p, err := person.Make()
		if err != nil {
			b.Fatal(err)
		}
		n := 0
		for _, a := range p.Assets {
			n += len(a)
		}
		b.ReportMetric(float64(n>>20), "MiB")
	}
}
