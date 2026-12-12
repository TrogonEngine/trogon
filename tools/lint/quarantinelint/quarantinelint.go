// Package quarantinelint defines an analyzer that keeps test quarantine
// honest (docs/blueprint/15-edge-cases.md, section 15.10: "quarantine needs
// an issue and an expiry"). An agent must not make a failing test pass by
// skipping it for good.
//
// # Quarantine skips
//
// A quarantine skip is a call to Skip, Skipf or SkipNow on a testing.T, B,
// F or TB, in a _test.go file of the engine or game module, that either has a
// string argument mentioning "flaky" or "quarantine", or has a quarantine
// marker on its line or the line above. It must carry a marker:
//
//	// quarantine: #123 until 2027-01-31
//	t.Skip("flaky: the device-loss test races the driver")
//
// The issue is #N or an http(s) URL. The date is the last day the skip is
// accepted; from the day after, the analyzer reports it, and the test is
// fixed or the quarantine renewed with a new date in a reviewed change.
//
// Environment skips (no GPU adapter, -short, -race, another OS) mention
// neither word and need no marker.
//
// # Markers
//
// Every comment in a test file that starts with "quarantine:" must be a
// well-formed marker with a date not yet past, so stale markers do not
// linger.
package quarantinelint

import (
	"go/ast"
	"go/token"
	"go/types"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/trogonengine/trogon/tools/lint/internal/check"
	"golang.org/x/tools/go/analysis"
)

// Analyzer is the quarantine lint analyzer.
var Analyzer = &analysis.Analyzer{
	Name: "quarantinelint",
	Doc:  "report quarantined test skips without an issue and an unexpired date",
	URL:  "https://github.com/trogonengine/trogon/blob/main/docs/blueprint/15-edge-cases.md",
	Run:  run,
}

// Today returns the current date; tests may replace it.
var Today = func() time.Time { return time.Now() }

var markerRE = regexp.MustCompile(`^quarantine:\s*(#[0-9]+|https?://\S+)\s+until\s+([0-9]{4}-[0-9]{2}-[0-9]{2})\b`)

// marker is one quarantine comment.
type marker struct {
	pos  token.Pos
	ok   bool // well formed and not expired
	line int
}

func run(pass *analysis.Pass) (any, error) {
	if !check.InProject(pass.Pkg.Path(), "") {
		return nil, nil
	}
	today := Today().Format(time.DateOnly)
	for _, f := range pass.Files {
		if !check.IsTestFile(pass, f) {
			continue
		}
		markers := map[int]marker{} // by line
		for _, cg := range f.Comments {
			for _, c := range cg.List {
				text, ok := strings.CutPrefix(c.Text, "//")
				if !ok {
					continue
				}
				text = strings.TrimSpace(text)
				if !strings.HasPrefix(strings.ToLower(text), "quarantine:") {
					continue
				}
				line := pass.Fset.Position(c.Pos()).Line
				m := marker{pos: c.Pos(), line: line}
				switch sub := markerRE.FindStringSubmatch(text); {
				case sub == nil:
					pass.Reportf(c.Pos(), "quarantinelint: malformed marker; write // quarantine: <#N or URL> until YYYY-MM-DD")
				case !validDate(sub[2]):
					pass.Reportf(c.Pos(), "quarantinelint: marker date %s is not a date", sub[2])
				case sub[2] < today:
					pass.Reportf(c.Pos(), "quarantinelint: quarantine expired on %s (issue %s); fix the test or renew the quarantine", sub[2], sub[1])
				default:
					m.ok = true
				}
				markers[line] = m
			}
		}

		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || !isSkip(pass.TypesInfo, call) {
				return true
			}
			line := pass.Fset.Position(call.Pos()).Line
			_, here := markers[line]
			_, above := markers[line-1]
			if here || above {
				return true // the marker itself was checked above
			}
			if mentionsQuarantine(call) {
				pass.Reportf(call.Pos(), "quarantinelint: quarantined skip needs a marker on the line above: // quarantine: <#N or URL> until YYYY-MM-DD")
			}
			return true
		})
	}
	return nil, nil
}

func validDate(s string) bool {
	_, err := time.Parse(time.DateOnly, s)
	return err == nil
}

// isSkip reports whether call is Skip, Skipf or SkipNow on a testing.T, B,
// F or TB.
func isSkip(info *types.Info, call *ast.CallExpr) bool {
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok {
		return false
	}
	switch sel.Sel.Name {
	case "Skip", "Skipf", "SkipNow":
	default:
		return false
	}
	t := info.TypeOf(sel.X)
	for _, name := range []string{"T", "B", "F", "TB"} {
		if check.NamedIs(t, "testing", name) {
			return true
		}
	}
	return false
}

// mentionsQuarantine reports whether a string literal among call's
// arguments mentions "flaky" or "quarantine".
func mentionsQuarantine(call *ast.CallExpr) bool {
	found := false
	for _, arg := range call.Args {
		ast.Inspect(arg, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			s, err := strconv.Unquote(lit.Value)
			if err != nil {
				return true
			}
			s = strings.ToLower(s)
			if strings.Contains(s, "flaky") || strings.Contains(s, "quarantin") {
				found = true
			}
			return true
		})
	}
	return found
}
