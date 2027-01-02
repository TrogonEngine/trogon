package proposal

import (
	"bytes"
	"encoding/json/v2"
	"fmt"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/testing/playtest/example/lamps"
)

const lampsScene = `{"lamps":{"cellar":false,"hall":false,"porch":true}}`

// lampsRequest describes the registered lamps project and its scene.
func lampsRequest() TestRequest {
	return TestRequest{Goal: "Switching a lamp must change only that lamp.", Catalog: Catalog{
		Actions: map[string]ActionSpec{
			"toggle":  {Summary: "Switch one lamp on or off.", Target: true},
			"wait":    {Summary: "Let ticks pass.", Ticks: true},
			"flicker": {Summary: "Switch one lamp picked by the seed."},
		},
		Predicates: map[string]PredicateSpec{
			"lit":  {Summary: "The lamp is on.", Target: true},
			"dark": {Summary: "The lamp exists and is off.", Target: true},
		},
		Targets:  []string{"cellar", "hall", "porch"},
		MaxSteps: lamps.MaxSteps,
		MaxTicks: lamps.MaxTicks,
	}}
}

func TestLampsCatalogMatchesRegistry(t *testing.T) {
	p, c := lamps.Default(), lampsRequest().Catalog
	if !slices.Equal(slices.Sorted(maps.Keys(p.Actions)), slices.Sorted(maps.Keys(c.Actions))) ||
		!slices.Equal(slices.Sorted(maps.Keys(p.Predicates)), slices.Sorted(maps.Keys(c.Predicates))) {
		t.Fatal("catalog differs from the lamps registry")
	}
	scene, err := lamps.DecodeScene([]byte(lampsScene))
	if err != nil || !slices.Equal(slices.Sorted(maps.Keys(scene.Lamps)), c.Targets) {
		t.Fatalf("targets differ from the scene: %v", err)
	}
}

// Recorded replies from each CLI, replayed by the fake CLIs. An empty
// want means the reply becomes a preview.
var recorded = []struct{ provider, file, want string }{
	{"codex", "ok.txt", ""},
	{"codex", "embedded-instructions.txt", ""},
	{"codex", "unknown-action.txt", `unknown action "shell"`},
	{"codex", "infinite-wait.txt", "exceeds 100000 ticks"},
	{"codex", "over-limit.txt", "exceeds 100000 ticks"},
	{"codex", "wait-no-ticks.txt", "wait needs a tick count"},
	{"codex", "empty-asserts.txt", "checks nothing"},
	{"codex", "run-fields.txt", "known fields"},
	{"codex", "fenced.txt", "known fields"},
	{"claude", "ok.json", ""},
	{"claude", "unknown-predicate.json", `unknown predicate "always"`},
	{"claude", "negative-ticks.json", "whole tick counts"},
	{"claude", "no-steps.json", "1 to 256 steps"},
	{"claude", "approval-field.json", "known fields"},
	{"claude", "unknown-target.json", `unknown target "../../scene.json"`},
	{"claude", "check-no-target.json", "lit missing target"},
	{"claude", "null-seed.json", "null"},
	{"claude", "no-seed.json", "needs a seed"},
	{"claude", "trailing-instructions.json", "known fields"},
	{"claude", "error.json", "no valid final answer"},
}

func suggestFrom(t *testing.T, provider, file string) (*Suggestion, error) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "suggest", provider, file))
	if err != nil {
		t.Fatal(err)
	}
	bin := installFake(t, provider)
	if err := os.WriteFile(filepath.Join(bin, "reply"), data, 0600); err != nil {
		t.Fatal(err)
	}
	if provider == "claude" {
		t.Setenv("CLAUDE_CONFIG_DIR", "test-login")
		return ClaudeCode{}.Suggest(t.Context(), lampsRequest())
	}
	return Codex{}.Suggest(t.Context(), lampsRequest())
}

func TestRecordedSuggestions(t *testing.T) {
	for _, tc := range recorded {
		t.Run(tc.provider+"/"+tc.file, func(t *testing.T) {
			tmp := t.TempDir()
			t.Setenv("TMPDIR", tmp)
			s, err := suggestFrom(t, tc.provider, tc.file)
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				if _, err := s.Approve(Approval{}); err == nil {
					t.Error("approved without the user's decision")
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.want) || s != nil {
				t.Fatalf("got %v, want error containing %q", err, tc.want)
			}
			if files, err := os.ReadDir(tmp); err != nil || len(files) != 0 {
				t.Errorf("files written: %v %v", files, err)
			}
		})
	}
}

func TestPreviewThenRunApproved(t *testing.T) {
	scene, err := lamps.DecodeScene([]byte(lampsScene))
	if err != nil {
		t.Fatal(err)
	}
	lab := lamps.Lab{Project: lamps.Default(), Scene: scene}
	for _, tc := range []struct {
		provider, file string
		preview        string
	}{
		{"codex", "ok.txt", `Porch switches off
The porch starts lit, so one toggle must leave it dark.
seed 3, 7 ticks, 3 steps
1. wait for 5 ticks
2. toggle porch
3. flicker
check after step 1: lit porch
check after step 2: dark porch
`},
		{"claude", "ok.json", `Hall lights up
Switching the hall on must light it before the flicker.
seed 7, 32 ticks, 3 steps
1. toggle hall
2. wait for 30 ticks
3. flicker
check after step 1: lit hall
`},
	} {
		s, err := suggestFrom(t, tc.provider, tc.file)
		if err != nil {
			t.Fatal(err)
		}
		p := s.Preview()
		if got := p.String(); got != tc.preview+"digest "+p.Digest+"\n" {
			t.Errorf("%s preview:\n%s", tc.provider, got)
		}
		p.Steps[0], p.Checks[0] = "edited", "edited"
		if s.Preview().Steps[0] == "edited" || s.Preview().Checks[0] == "edited" {
			t.Error("preview shares state with the suggestion")
		}
		for _, bad := range []string{"", strings.Repeat("0", 64), strings.ToUpper(p.Digest)} {
			if _, err := s.Approve(Approval{Digest: bad}); err == nil {
				t.Errorf("approved digest %q", bad)
			}
		}

		data, err := s.Approve(Approval{Digest: p.Digest})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := lamps.Default().Parse(bytes.NewReader(data)); err != nil {
			t.Fatalf("project rejects approved scenario: %v", err)
		}
		before, _ := scene.Encode()
		c, err := lab.Run(t.Context(), "suggested", data)
		after, _ := scene.Encode()
		if err != nil || c.Seed != p.Seed || c.Tick != p.Ticks || !bytes.Equal(before, after) {
			t.Fatalf("run = %+v %v, scene changed %t", c, err, !bytes.Equal(before, after))
		}
		data[0] = 'x'
		if again, _ := s.Approve(Approval{Digest: p.Digest}); again[0] != '{' {
			t.Error("approved bytes alias the suggestion")
		}
	}
}

// A suggestion exposes only its preview and the approval gate. It has no
// exported fields to fill from a reply and nothing that runs or saves.
func TestSuggestionIsInert(t *testing.T) {
	typ := reflect.TypeFor[Suggestion]()
	for i := range typ.NumField() {
		if typ.Field(i).IsExported() {
			t.Errorf("exported field %s", typ.Field(i).Name)
		}
	}
	var methods []string
	for m := range reflect.TypeFor[*Suggestion]().Methods() {
		methods = append(methods, m.Name)
	}
	if !slices.Equal(methods, []string{"Approve", "Preview"}) {
		t.Errorf("methods = %v", methods)
	}
	s, err := ParseSuggestion([]byte(suggestionJSON(okSteps)), lampsRequest())
	if err != nil {
		t.Fatal(err)
	}
	if b, err := json.Marshal(s); err == nil {
		t.Errorf("serialized a suggestion: %s", b)
	}
	var zero *Suggestion
	if _, err := zero.Approve(Approval{Digest: "x"}); err == nil {
		t.Error("approved nil suggestion")
	}
	if _, err := new(Suggestion).Approve(Approval{}); err == nil {
		t.Error("approved empty suggestion")
	}
}

// The package reaches providers only through local CLIs, which tests
// replace. It never opens a network connection itself.
func TestNoNetworkImports(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range f.Imports {
			path, _ := strconv.Unquote(imp.Path.Value)
			if path == "net" || strings.HasPrefix(path, "net/") || path == "crypto/tls" {
				t.Errorf("%s imports %s", name, path)
			}
		}
	}
}

const okSteps = `[{"action":"toggle","target":"hall","expect":{"predicate":"lit","target":"hall"}}]`

func suggestionJSON(steps string) string {
	return `{"title":"Hall","rationale":"Light the hall.","scenario":{"seed":1,"steps":` + steps + `}}`
}

func TestRejectInvalidSuggestion(t *testing.T) {
	r := lampsRequest()
	step := `{"action":"wait","ticks":%d}`
	many := strings.Repeat(`{"action":"flicker"},`, lamps.MaxSteps) + `{"action":"toggle","target":"hall","expect":{"predicate":"lit","target":"hall"}}`
	for _, bad := range []string{
		suggestionJSON("[" + many + "]"),
		suggestionJSON("[" + fmt.Sprintf(step, lamps.MaxTicks) + "," + okSteps[1:]),
		suggestionJSON(`[{"action":"toggle","expect":{"predicate":"lit","target":"hall"}}]`),
		suggestionJSON(`[{"action":"flicker","target":"hall","expect":{"predicate":"lit","target":"hall"}}]`),
		suggestionJSON(`[{"action":"toggle","target":"hall","ticks":5,"expect":{"predicate":"lit","target":"hall"}}]`),
		suggestionJSON(`[{"action":"wait","ticks":1.5,"expect":{"predicate":"lit","target":"hall"}}]`),
		suggestionJSON(`[{"action":"wait","ticks":"30","expect":{"predicate":"lit","target":"hall"}}]`),
		suggestionJSON(`[{"action":"Toggle","target":"hall","expect":{"predicate":"lit","target":"hall"}}]`),
		suggestionJSON(`[{"action":"toggle","target":"hall","expect":{"predicate":"lit","target":"hall","negate":true}}]`),
		suggestionJSON(`[{"action":"toggle","target":"hall","expect":null}]`),
		strings.Replace(suggestionJSON(okSteps), `"Hall"`, `""`, 1),
		strings.Replace(suggestionJSON(okSteps), `"Light the hall."`, `"Line\nbreak"`, 1),
		strings.Replace(suggestionJSON(okSteps), `"Hall"`, `"Hall‮"`, 1),
		strings.Replace(suggestionJSON(okSteps), `"title":"Hall"`, `"title":"Hall","title":"Porch"`, 1),
		suggestionJSON(okSteps) + suggestionJSON(okSteps),
		strings.Repeat(" ", MaxPlanBytes) + suggestionJSON(okSteps),
		`{"title":"Hall","rationale":"Light the hall."}`,
		"null", "{}", "",
	} {
		if _, err := ParseSuggestion([]byte(bad), r); err == nil {
			t.Errorf("accepted %.120s", bad)
		}
	}
	// Exactly at the limits is fine.
	edge := suggestionJSON("[" + fmt.Sprintf(step, lamps.MaxTicks-1) + "," + okSteps[1:])
	if s, err := ParseSuggestion([]byte(edge), r); err != nil || s.Preview().Ticks != lamps.MaxTicks {
		t.Errorf("limit = %v", err)
	}
}

func TestSuggestRequest(t *testing.T) {
	r := lampsRequest()
	brief, err := SuggestBrief(r)
	if err != nil {
		t.Fatal(err)
	}
	for range 5 {
		if again, _ := SuggestBrief(r); again != brief {
			t.Fatal("brief is not deterministic")
		}
	}
	if !strings.Contains(brief, `"targets":["cellar","hall","porch"]`) || !strings.Contains(brief, `"max_ticks":100000`) {
		t.Errorf("brief = %s", brief)
	}
	for _, edit := range []func(*TestRequest){
		func(r *TestRequest) { r.Goal = "" },
		func(r *TestRequest) { r.Goal = strings.Repeat("a", MaxPrompt+1) },
		func(r *TestRequest) { r.Catalog.Actions = nil },
		func(r *TestRequest) { r.Catalog.Predicates = nil },
		func(r *TestRequest) { r.Catalog.MaxSteps = 0 },
		func(r *TestRequest) { r.Catalog.MaxTicks = 0 },
		func(r *TestRequest) { r.Catalog.Targets = append(r.Catalog.Targets, "hall") },
		func(r *TestRequest) { r.Catalog.Targets = append(r.Catalog.Targets, "bad\nname") },
		func(r *TestRequest) { r.Catalog.Actions[strings.Repeat("a", 65)] = ActionSpec{Summary: "Long."} },
		func(r *TestRequest) { r.Catalog.Actions["blank"] = ActionSpec{} },
		func(r *TestRequest) { r.Catalog.Predicates["blank"] = PredicateSpec{} },
	} {
		r := lampsRequest()
		edit(&r)
		if _, err := SuggestBrief(r); err == nil {
			t.Errorf("accepted request %+v", r)
		}
		if _, err := ParseSuggestion([]byte(suggestionJSON(okSteps)), r); err == nil {
			t.Error("parsed against an invalid request")
		}
	}
}

func TestSuggestUnavailable(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if _, err := (Codex{}).Suggest(t.Context(), lampsRequest()); err != ErrUnavailable {
		t.Errorf("codex = %v", err)
	}
	if _, err := (ClaudeCode{}).Suggest(t.Context(), lampsRequest()); err != ErrClaudeUnavailable {
		t.Errorf("claude = %v", err)
	}
	r := lampsRequest()
	r.Goal = ""
	if _, err := (Codex{}).Suggest(t.Context(), r); err == nil {
		t.Error("sent an invalid request")
	}
}
