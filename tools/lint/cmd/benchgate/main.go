// Command benchgate runs the engine's allocation and benchmark gates and
// fails on a regression (docs/blueprint/04-go-native-strategy.md, section
// 4.5; 03-core-engineering.md, "Allocation gates").
//
// It reads a gates file, runs go test once over the packages the file
// names, with the gated tests and every benchmark of those packages, and
// checks the results:
//
//   - each test gate (an allocation test built on testing.AllocsPerRun)
//     must run and pass; a test that is missing or skipped fails the gate;
//   - each benchmark gate must match at least one benchmark, and every
//     benchmark it matches must stay at or below its allocs/op ceiling.
//
// Time per operation is not gated: shared CI runners are too noisy for a
// fixed threshold. The bench-gate CI job compares ns/op with the parent
// commit through benchstat and reports it without failing.
//
// Usage, from the engine module's root:
//
//	benchgate -gates tools/lint/benchgates.txt [-summary file]
//	benchgate -gates tools/lint/benchgates.txt -pkgs   # list the packages
//
// The gates file has one gate per line; # starts a comment:
//
//	test  <package>  <TestName>
//	bench <package>  <regexp>  <max allocs/op>
//
// The regexp is matched against the whole benchmark name, sub-benchmarks
// included, without the -GOMAXPROCS suffix.
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// A gate is one line of the gates file.
type gate struct {
	line      int
	kind      string // "test" or "bench"
	pkg       string
	name      string         // test name, or the benchmark pattern as written
	re        *regexp.Regexp // bench only
	maxAllocs float64        // bench only
}

// A result is one benchmark result line.
type result struct {
	pkg, name string // name without the -GOMAXPROCS suffix
	line      string // as printed
	allocs    float64
	hasAllocs bool
}

func main() {
	gatesPath := flag.String("gates", "tools/lint/benchgates.txt", "gates file")
	listPkgs := flag.Bool("pkgs", false, "print the packages the gates file names, one per line, and exit")
	summary := flag.String("summary", os.Getenv("GITHUB_STEP_SUMMARY"), "append a Markdown report to this file")
	benchtime := flag.String("benchtime", "200ms", "go test -benchtime")
	flag.Parse()

	gates, err := readGates(*gatesPath)
	if err != nil {
		fatal(err)
	}
	var pkgs, tests []string
	for _, g := range gates {
		if !slices.Contains(pkgs, g.pkg) {
			pkgs = append(pkgs, g.pkg)
		}
		if q := regexp.QuoteMeta(g.name); g.kind == "test" && !slices.Contains(tests, q) {
			tests = append(tests, q)
		}
	}
	if *listPkgs {
		fmt.Println(strings.Join(pkgs, "\n"))
		return
	}
	run := "^$"
	if len(tests) > 0 {
		run = "^(" + strings.Join(tests, "|") + ")$"
	}
	args := append([]string{"test", "-json", "-count=1", "-run", run,
		"-bench", ".", "-benchmem", "-benchtime", *benchtime}, pkgs...)
	fmt.Fprintf(os.Stderr, "benchgate: go %s\n", strings.Join(args, " "))
	cmd := exec.Command("go", args...)
	cmd.Stderr = os.Stderr
	stdout, err := cmd.Output()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		fatal(err)
	}

	ev, err := parseEvents(bytes.NewReader(stdout))
	if err != nil {
		fatal(err)
	}
	report, failed := evaluate(gates, ev)
	fmt.Print(report.text.String())
	if *summary != "" {
		f, err := os.OpenFile(*summary, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			fatal(err)
		}
		_, err = f.WriteString(report.md.String())
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			fatal(err)
		}
	}
	if err != nil && !failed {
		// go test failed for a reason no gate names (a build error, a
		// failing benchmark): that is a failure too.
		fmt.Println("FAIL: go test failed; see its output above")
		failed = true
	}
	if failed {
		os.Exit(1)
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "benchgate:", err)
	os.Exit(2)
}

// readGates parses the gates file.
func readGates(path string) ([]gate, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return parseGates(string(data))
}

func parseGates(text string) ([]gate, error) {
	var gates []gate
	for i, line := range strings.Split(text, "\n") {
		if j := strings.IndexByte(line, '#'); j >= 0 {
			line = line[:j]
		}
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		g := gate{line: i + 1, kind: f[0]}
		switch {
		case f[0] == "test" && len(f) == 3:
			g.pkg, g.name = f[1], f[2]
		case f[0] == "bench" && len(f) == 4:
			g.pkg, g.name = f[1], f[2]
			re, err := regexp.Compile("^(?:" + f[2] + ")$")
			if err != nil {
				return nil, fmt.Errorf("line %d: %v", g.line, err)
			}
			g.re = re
			n, err := strconv.ParseFloat(f[3], 64)
			if err != nil || n < 0 {
				return nil, fmt.Errorf("line %d: bad allocs/op ceiling %q", g.line, f[3])
			}
			g.maxAllocs = n
		default:
			return nil, fmt.Errorf("line %d: want \"test <pkg> <name>\" or \"bench <pkg> <regexp> <max allocs/op>\"", g.line)
		}
		gates = append(gates, g)
	}
	if len(gates) == 0 {
		return nil, errors.New("no gates")
	}
	return gates, nil
}

// events is what benchgate reads from go test -json.
type events struct {
	tests   map[string]string // "pkg TestName" -> last action: pass, fail or skip
	results []result
	failed  []string // packages that failed
}

type testEvent struct {
	Action  string
	Package string
	Test    string
	Output  string
}

var benchLine = regexp.MustCompile(`^(Benchmark\S*?)(?:-\d+)?\s+\d+\s+.*\bns/op\b`)

func parseEvents(r io.Reader) (*events, error) {
	ev := &events{tests: map[string]string{}}
	outputs := map[string]*strings.Builder{}
	var order []string
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 1<<24)
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 || line[0] != '{' {
			continue
		}
		var e testEvent
		if err := json.Unmarshal(line, &e); err != nil {
			return nil, err
		}
		switch e.Action {
		case "output":
			b := outputs[e.Package]
			if b == nil {
				b = &strings.Builder{}
				outputs[e.Package] = b
				order = append(order, e.Package)
			}
			b.WriteString(e.Output)
		case "pass", "fail", "skip":
			if e.Test != "" && !strings.Contains(e.Test, "/") {
				ev.tests[e.Package+" "+e.Test] = e.Action
			}
			if e.Test == "" && e.Action == "fail" {
				ev.failed = append(ev.failed, e.Package)
			}
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	for _, pkg := range order {
		for line := range strings.Lines(outputs[pkg].String()) {
			line = strings.TrimRight(line, "\n")
			if r, ok := parseBench(pkg, line); ok {
				ev.results = append(ev.results, r)
			}
		}
	}
	return ev, nil
}

// parseBench parses one benchmark result line.
func parseBench(pkg, line string) (result, bool) {
	m := benchLine.FindStringSubmatch(line)
	if m == nil {
		return result{}, false
	}
	r := result{pkg: pkg, name: m[1], line: line}
	f := strings.Fields(line)
	for i := 2; i+1 < len(f); i += 2 {
		if f[i+1] == "allocs/op" {
			v, err := strconv.ParseFloat(f[i], 64)
			if err == nil {
				r.allocs, r.hasAllocs = v, true
			}
		}
	}
	return r, true
}

type report struct {
	text, md strings.Builder
}

// evaluate checks every gate against the results.
func evaluate(gates []gate, ev *events) (*report, bool) {
	rep := &report{}
	failed := false
	fmt.Fprintf(&rep.md, "## Allocation and benchmark gates\n\n| Gate | Result |\n|---|---|\n")
	row := func(ok bool, what, detail string) {
		status := "ok  "
		mark := "pass"
		if !ok {
			status, mark, failed = "FAIL", "**FAIL**", true
		}
		fmt.Fprintf(&rep.text, "%s %s: %s\n", status, what, detail)
		fmt.Fprintf(&rep.md, "| `%s` | %s: %s |\n", what, mark, detail)
	}
	matched := map[int]bool{}
	for _, g := range gates {
		switch g.kind {
		case "test":
			act := ev.tests[g.pkg+" "+g.name]
			switch act {
			case "pass":
				row(true, g.pkg+" "+g.name, "passed")
			case "":
				row(false, g.pkg+" "+g.name, "did not run (renamed or removed? update the gates file)")
			default:
				row(false, g.pkg+" "+g.name, act)
			}
		case "bench":
			n := 0
			for i, r := range ev.results {
				if r.pkg != g.pkg || !g.re.MatchString(r.name) {
					continue
				}
				n++
				matched[i] = true
				switch {
				case !r.hasAllocs:
					row(false, r.pkg+" "+r.name, "no allocs/op reported (run with -benchmem)")
				case r.allocs > g.maxAllocs:
					row(false, r.pkg+" "+r.name, fmt.Sprintf("%g allocs/op, ceiling %g", r.allocs, g.maxAllocs))
				default:
					row(true, r.pkg+" "+r.name, fmt.Sprintf("%g allocs/op, ceiling %g", r.allocs, g.maxAllocs))
				}
			}
			if n == 0 {
				row(false, g.pkg+" "+g.name, "matched no benchmark (renamed or removed? update the gates file)")
			}
		}
	}
	for _, pkg := range ev.failed {
		row(false, pkg, "go test failed")
	}
	var ungated []string
	for i, r := range ev.results {
		if !matched[i] {
			ungated = append(ungated, r.pkg+" "+r.name)
		}
	}
	if len(ungated) > 0 {
		fmt.Fprintf(&rep.text, "not gated (reported only): %s\n", strings.Join(ungated, ", "))
		fmt.Fprintf(&rep.md, "\nNot gated (reported only): %s\n", strings.Join(ungated, ", "))
	}
	fmt.Fprintln(&rep.md)
	return rep, failed
}
