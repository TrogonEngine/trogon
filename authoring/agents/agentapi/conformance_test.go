//go:build agentapi

package agentapi_test

// API conformance (blueprint §10, "The table is the API's contract";
// M5.10). testdata/api-blueprint.json is a copy of §10's method table.
// TestAPISurfaceMatchesBlueprint checks that every row's built methods
// are registered in contracts/agent with the scope the row gives and a
// handler that accepts the row's example, that every unbuilt method names
// its milestone and package and is not registered, and that nothing is
// registered outside the table. When the blueprint is checked out beside
// this repository (GOD3_BLUEPRINT, or ../../../god3/docs/blueprint), the
// copy is also compared with the table itself.
//
// docs/agent-api.md, the full reference, is generated from the method
// list and the copy; TestAPIReferenceCurrent fails on drift. Regenerate
// it with
//
//	go test -tags agentapi ./agentapi -run TestAPIReferenceCurrent -update-reference

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

var updateReference = flag.Bool("update-reference", false, "rewrite docs/agent-api.md")

type blueprintMethod struct {
	Name    string          `json:"name"`
	Scope   string          `json:"scope,omitempty"`
	Unbuilt string          `json:"unbuilt,omitempty"` // the package that will build it
	Example json.RawMessage `json:"example,omitempty"`
	Why     string          `json:"why,omitempty"`
}

type blueprintRow struct {
	Category string            `json:"category"`
	BuiltIn  string            `json:"built_in"`
	Methods  []blueprintMethod `json:"methods"`
}

type blueprintCopy struct {
	Source       string            `json:"source"`
	Rows         []blueprintRow    `json:"rows"`
	OutsideTable []blueprintMethod `json:"outside_table"`
}

func loadBlueprint(t *testing.T) blueprintCopy {
	t.Helper()
	b, err := os.ReadFile("testdata/api-blueprint.json")
	if err != nil {
		t.Fatal(err)
	}
	var bp blueprintCopy
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&bp); err != nil {
		t.Fatal(err)
	}
	return bp
}

// scopeOf is the scope column for an access kind.
func scopeOf(m agent.MethodInfo) string {
	if m.Name == agent.MethodPlayEdit && m.Access == agent.AccessSim {
		return "sim and edit:play"
	}
	a := m.Access
	switch a {
	case agent.AccessOpen:
		return "open"
	case agent.AccessSession:
		return "session"
	case agent.AccessRead:
		return "read"
	case agent.AccessWrite:
		return "edit:<doc> or sim"
	case agent.AccessSim:
		return "sim"
	case agent.AccessCapture:
		return "capture"
	case agent.AccessFiles:
		return "files"
	}
	return fmt.Sprintf("access %d", a)
}

var milestone = regexp.MustCompile(`^M\d+[a-z]?(\.\d+)?$`)

func TestAPISurfaceMatchesBlueprint(t *testing.T) {
	bp := loadBlueprint(t)
	registered := map[string]agent.MethodInfo{}
	for _, m := range agent.Methods() {
		registered[m.Name] = m
	}
	listed := map[string]bool{}
	var built []blueprintMethod
	check := func(row string, m blueprintMethod) {
		if listed[m.Name] {
			t.Errorf("%s: %s is listed twice", row, m.Name)
		}
		listed[m.Name] = true
		info, ok := registered[m.Name]
		if m.Unbuilt != "" {
			if ok {
				t.Errorf("%s: %s is registered but the copy says %s builds it: mark it built", row, m.Name, m.Unbuilt)
			}
			if m.Scope != "" || m.Example != nil {
				t.Errorf("%s: unbuilt %s has a scope or example", row, m.Name)
			}
			return
		}
		if !ok {
			t.Errorf("%s: %s is in the table but not registered in contracts/agent; build it or name the package that will", row, m.Name)
			return
		}
		if got := scopeOf(info); got != m.Scope {
			t.Errorf("%s: %s needs %q; the copy says %q", row, m.Name, got, m.Scope)
		}
		if info.Doc == "" {
			t.Errorf("%s has no doc line", m.Name)
		}
		built = append(built, m)
	}
	for _, r := range bp.Rows {
		if !milestone.MatchString(r.BuiltIn) {
			t.Errorf("row %s: built_in %q is not a milestone", r.Category, r.BuiltIn)
		}
		for _, m := range r.Methods {
			check(r.Category+" ("+r.BuiltIn+")", m)
		}
	}
	for _, m := range bp.OutsideTable {
		if m.Why == "" {
			t.Errorf("%s is outside the table with no reason", m.Name)
		}
		check("outside the table", m)
	}
	for name := range registered {
		if !listed[name] {
			t.Errorf("%s is registered but not in the §10 table copy: add its row to testdata/api-blueprint.json and to the blueprint", name)
		}
	}

	// Every built method has a handler that accepts its example: the
	// call may fail on the empty server (not_found, quota, conflict) but
	// never as a malformed request or an unknown method.
	tokens := []agentapi.Token{{AgentID: "a", Token: tokenA, Scopes: append(allScopes(), agent.ScopeFiles)}}
	h := newHarness(t, agentapi.Config{Tokens: tokens, AssetRoot: t.TempDir()})
	for _, m := range built {
		if len(m.Example) == 0 || string(m.Example) == "null" {
			t.Errorf("%s has no example", m.Name)
			continue
		}
		example := bytes.ReplaceAll(m.Example, []byte(`"<token>"`), []byte(`"`+tokenA+`"`))
		example = bytes.ReplaceAll(example, []byte(`"<version>"`), []byte(`"`+agent.APIVersion+`"`))
		c := h.connect()
		if registered[m.Name].Access != agent.AccessOpen {
			c.ok(agent.MethodSessionOpen, agent.OpenParams{AgentID: "a", Token: tokenA}, nil)
		}
		resp := c.call(m.Name, json.RawMessage(example))
		c.close()
		if e := resp.Error; e != nil && (e.Code == agent.CodeMethodNotFound || strings.HasPrefix(e.Message, "bad parameters")) {
			t.Errorf("%s rejects its example %s: %s", m.Name, example, e.Message)
		}
	}

	// The copy against the table itself, when the blueprint is here.
	path := os.Getenv("GOD3_BLUEPRINT")
	if path == "" {
		path = filepath.Join("..", "..", "..", "god3", "docs", "blueprint", "10-agent-api.md")
	}
	md, err := os.ReadFile(path)
	if err != nil {
		t.Logf("no blueprint at %s; the copy is not compared with the table (%v)", path, err)
		return
	}
	table := blueprintTable(md)
	var inCopy []string
	for _, r := range bp.Rows {
		for _, m := range r.Methods {
			inCopy = append(inCopy, m.Name)
		}
	}
	sort.Strings(inCopy)
	if !slices.Equal(table, inCopy) {
		t.Errorf("testdata/api-blueprint.json has drifted from %s:\ntable %v\ncopy  %v", path, table, inCopy)
	}
}

// blueprintTable returns the method names of §10's table, sorted.
func blueprintTable(md []byte) []string {
	var out []string
	name := regexp.MustCompile("`([a-z_]+\\.[a-z_]+)")
	in := false
	for line := range strings.SplitSeq(string(md), "\n") {
		if strings.HasPrefix(line, "| Category | Tool |") {
			in = true
			continue
		}
		if in && !strings.HasPrefix(line, "|") {
			break
		}
		cells := strings.Split(strings.ReplaceAll(line, `\|`, "/"), "|")
		if !in || len(cells) < 3 || strings.HasPrefix(cells[1], "---") {
			continue
		}
		for _, m := range name.FindAllStringSubmatch(cells[2], -1) {
			out = append(out, m[1])
		}
	}
	sort.Strings(out)
	return slices.Compact(out)
}

// reference renders docs/agent-api.md.
func reference(bp blueprintCopy) []byte {
	registered := map[string]agent.MethodInfo{}
	for _, m := range agent.Methods() {
		registered[m.Name] = m
	}
	var b bytes.Buffer
	b.WriteString("# Agent API reference\n\n")
	b.WriteString("Generated from `contracts/agent` and `agentapi/testdata/api-blueprint.json` (a copy of the blueprint's §10 method table) by\n\n")
	b.WriteString("```sh\ngo test -tags agentapi ./agentapi -run TestAPIReferenceCurrent -update-reference\n```\n\n")
	b.WriteString("Do not edit it by hand: `TestAPIReferenceCurrent` fails when it differs from what the code generates.\n\n")
	fmt.Fprintf(&b, "API version %s. Every call is one JSON-RPC 2.0 request line; open a session first with `session.open`.\n", agent.APIVersion)
	row := func(m blueprintMethod) {
		info, ok := registered[m.Name]
		if !ok {
			fmt.Fprintf(&b, "| `%s` | not built yet: %s | | |\n", m.Name, m.Unbuilt)
			return
		}
		mut := ""
		if info.Mutates {
			mut = "yes"
		}
		ex := ""
		if len(m.Example) > 0 && string(m.Example) != "null" {
			var c bytes.Buffer
			if json.Compact(&c, m.Example) == nil {
				ex = "`" + strings.ReplaceAll(c.String(), "|", `\|`) + "`"
			}
		}
		fmt.Fprintf(&b, "| `%s` | %s | %s | %s<br>%s |\n", m.Name, scopeOf(info), mut, strings.ReplaceAll(info.Doc, "|", `\|`), ex)
	}
	for _, r := range bp.Rows {
		fmt.Fprintf(&b, "\n## %s (%s)\n\n| Method | Scope | Mutates | Description and example |\n|---|---|---|---|\n", r.Category, r.BuiltIn)
		for _, m := range r.Methods {
			row(m)
		}
	}
	if len(bp.OutsideTable) > 0 {
		b.WriteString("\n## Outside the table\n\n| Method | Scope | Mutates | Description and example |\n|---|---|---|---|\n")
		for _, m := range bp.OutsideTable {
			row(m)
		}
	}
	return b.Bytes()
}

func TestAPIReferenceCurrent(t *testing.T) {
	const path = "../docs/agent-api.md"
	want := reference(loadBlueprint(t))
	if *updateReference {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, want, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("%s is out of date (%v); regenerate it with -update-reference", path, err)
	}
}
