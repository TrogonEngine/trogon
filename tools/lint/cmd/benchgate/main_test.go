package main

import (
	"strings"
	"testing"
)

const sample = `{"Action":"start","Package":"example.com/p"}
{"Action":"run","Package":"example.com/p","Test":"TestAllocs"}
{"Action":"output","Package":"example.com/p","Test":"TestAllocs","Output":"=== RUN   TestAllocs\n"}
{"Action":"pass","Package":"example.com/p","Test":"TestAllocs"}
{"Action":"output","Package":"example.com/p","Output":"goos: linux\n"}
{"Action":"output","Package":"example.com/p","Test":"BenchmarkSwap","Output":"BenchmarkSwap-4   \t"}
{"Action":"output","Package":"example.com/p","Test":"BenchmarkSwap","Output":"  839330\t     144.6 ns/op\t       0 B/op\t       0 allocs/op\n"}
{"Action":"output","Package":"example.com/p","Output":"BenchmarkPool/workers=8-4 \t 1358\t 109274 ns/op\t 3 B/op\t 0 allocs/op\n"}
{"Action":"output","Package":"example.com/p","Output":"BenchmarkLeak-4 \t 100\t 10 ns/op\t 64 B/op\t 2 allocs/op\n"}
{"Action":"output","Package":"example.com/p","Output":"BenchmarkMix-4 \t 100\t 558.6 ns/op\t 7332.73 MB/s\t 0.5455 ns/sample\t 0 B/op\t 0 allocs/op\n"}
{"Action":"pass","Package":"example.com/p"}
`

func TestParseEvents(t *testing.T) {
	ev, err := parseEvents(strings.NewReader(sample))
	if err != nil {
		t.Fatal(err)
	}
	if got := ev.tests["example.com/p TestAllocs"]; got != "pass" {
		t.Errorf("TestAllocs = %q, want pass", got)
	}
	want := map[string]float64{"BenchmarkSwap": 0, "BenchmarkPool/workers=8": 0, "BenchmarkLeak": 2, "BenchmarkMix": 0}
	if len(ev.results) != len(want) {
		t.Fatalf("got %d results, want %d: %+v", len(ev.results), len(want), ev.results)
	}
	for _, r := range ev.results {
		if a, ok := want[r.name]; !ok || !r.hasAllocs || r.allocs != a {
			t.Errorf("result %q: allocs %v (has %v), want %v", r.name, r.allocs, r.hasAllocs, a)
		}
	}
}

func TestEvaluate(t *testing.T) {
	ev, err := parseEvents(strings.NewReader(sample))
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name  string
		gates string
		fail  bool
	}{
		{"all pass", "test example.com/p TestAllocs\nbench example.com/p BenchmarkSwap 0\nbench example.com/p BenchmarkPool/.* 0\n", false},
		{"alloc regression", "bench example.com/p BenchmarkLeak 0", true},
		{"within a ceiling", "bench example.com/p BenchmarkLeak 2", false},
		{"missing test", "test example.com/p TestGone", true},
		{"renamed benchmark", "bench example.com/p BenchmarkGone 0", true},
		{"pattern is anchored", "bench example.com/p Swap 0", true},
		{"other package", "bench example.com/q BenchmarkSwap 0", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gates, err := parseGates(tt.gates)
			if err != nil {
				t.Fatal(err)
			}
			rep, failed := evaluate(gates, ev)
			if failed != tt.fail {
				t.Errorf("failed = %v, want %v\n%s", failed, tt.fail, rep.text.String())
			}
		})
	}
}

func TestEvaluateSkippedTestFails(t *testing.T) {
	ev := &events{tests: map[string]string{"p TestX": "skip"}}
	gates, _ := parseGates("test p TestX")
	if _, failed := evaluate(gates, ev); !failed {
		t.Error("a skipped allocation test passed the gate")
	}
}

func TestParseGatesErrors(t *testing.T) {
	for _, text := range []string{"", "# only a comment", "bench p X", "bench p ( 0", "bench p X -1", "frob p X"} {
		if _, err := parseGates(text); err == nil {
			t.Errorf("parseGates(%q) succeeded", text)
		}
	}
}

func TestCheckedInGates(t *testing.T) {
	if _, err := readGates("../../benchgates.txt"); err != nil {
		t.Fatal(err)
	}
}
