// Package exacttest finds arithmetic whose results depend on the processor,
// in code that has to give the same bits on all of them.
package exacttest

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// mgl is the vector package, whose functions fuse and which simulation code
// is tempted to call.
const mgl = "github.com/go-gl/mathgl/mgl32"

var (
	function = regexp.MustCompile(`^(\S+) STEXT`)
	// fused matches the fused instructions of arm64.
	fused = regexp.MustCompile(`\(([^()]*\.go:\d+)\)\tFN?M(?:ADD|SUB)[SD]\t`)
	call  = regexp.MustCompile(`\(([^()]*\.go:\d+)\)\t(?:CALL|JMP)\t([^\s()]+(?:\([^()]*\)[^\s()]*)?)\(SB\)`)
	// same names the functions of package math that are exact or only move
	// bits. All others are sums of products or have assembly of their own.
	same = regexp.MustCompile(`(?i)^math\.(Abs|Ceil|Copysign|Dim|Floor|Frexp|Ldexp|Max|Min|Mod|Modf|Nextafter|Remainder|Round|RoundToEven|Signbit|Sqrt|Trunc|FMA|arch(Max|Min|Floor|Ceil|Trunc|Modf))(32)?$`)
)

// Check compiles the packages for arm64 and fails the test for each function
// that has a fused multiply-add, calls a function of mgl32 that has one, or
// calls a function of package math that is not exact; use package exact
// instead. The patterns are those of go build, such as "./...".
//
// Functions that only draw or report may be left out: except are the starts
// of their names, as the failures print them.
//
// It needs the go command, and is skipped in short tests: the first run
// compiles the standard library for arm64.
func Check(t *testing.T, patterns []string, except ...string) {
	t.Helper()
	if testing.Short() {
		t.Skip("compiles for another processor")
	}
	found, err := scan(patterns)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range found {
		if !slices.ContainsFunc(except, func(e string) bool { return strings.HasPrefix(f, e) }) {
			t.Error(f)
		}
	}
}

func scan(patterns []string) ([]string, error) {
	args := append([]string{"build", "-o", os.DevNull, "-gcflags=-S", "-gcflags=" + mgl + "=-S"}, patterns...)
	if len(patterns) != 1 || strings.Contains(patterns[0], "...") {
		args = slices.Delete(args, 1, 3) // several packages are compiled and dropped
	}
	cmd := exec.Command("go", args...)
	cmd.Env = append(os.Environ(), "GOOS=linux", "GOARCH=arm64", "CGO_ENABLED=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("go build for arm64: %w\n%s", err, out[:min(len(out), 2000)])
	}
	return read(out)
}

// read finds the faults in the compiler's listing.
func read(listing []byte) ([]string, error) {
	type use struct{ in, at, of string }
	var uses []use
	var in string
	fuses := map[string]bool{}
	calls := map[string][]string{} // within mgl32
	var found []string
	lines := bufio.NewScanner(bytes.NewReader(listing))
	lines.Buffer(nil, 16<<20)
	for lines.Scan() {
		line := lines.Text()
		if m := function.FindStringSubmatch(line); m != nil {
			in = m[1]
			continue
		}
		if m := fused.FindStringSubmatch(line); m != nil {
			fuses[in] = true
			if !strings.HasPrefix(in, mgl) {
				found = append(found, in+" fuses a product into a sum at "+m[1])
			}
			continue
		}
		m := call.FindStringSubmatch(line)
		switch {
		case m == nil:
		case strings.HasPrefix(in, mgl):
			calls[in] = append(calls[in], m[2])
		case strings.HasPrefix(m[2], mgl) || strings.HasPrefix(m[2], "math."):
			uses = append(uses, use{in, m[1], m[2]})
		}
	}
	if err := lines.Err(); err != nil {
		return nil, err
	}
	if in == "" {
		return nil, fmt.Errorf("the compiler printed no listing")
	}
	inexact := func(f string) bool {
		return fuses[f] || strings.HasPrefix(f, "math.") && !same.MatchString(f)
	}
	for grew := true; grew; {
		grew = false
		for f, of := range calls {
			if !fuses[f] && slices.ContainsFunc(of, inexact) {
				fuses[f], grew = true, true
			}
		}
	}
	for _, u := range uses {
		if inexact(u.of) {
			found = append(found, u.in+" calls "+u.of+" at "+u.at)
		}
	}
	slices.Sort(found)
	return slices.Compact(found), nil
}
