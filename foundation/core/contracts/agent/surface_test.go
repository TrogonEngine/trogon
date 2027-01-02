package agent_test

// The agent API's locked surface (blueprint §10, §15.9 "API evolution";
// docs/checklists/edge-cases.md): within one major version the API changes
// only by addition. testdata/api-surface.json records every method (with
// its access and whether it mutates), every exported constant, and the JSON
// fields of every exported struct type of this package, with their Go
// types and tag options. TestAPISurface compares the package against it:
//
//   - something removed or changed (a method, a field renamed or retyped,
//     omitempty added, a constant's value) fails, unless APIVersion's major
//     number differs from the lock's: a breaking change bumps the major
//     version;
//   - something added fails too, so the lock is reviewed with it: rewrite
//     it with
//
//	go test ./contracts/agent -run TestAPISurface -update
//
// -update refuses to write a lock that drops or changes something unless
// the major version was bumped.

import (
	"encoding/json"
	"flag"
	"fmt"
	"go/ast"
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

	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

var update = flag.Bool("update", false, "rewrite testdata/api-surface.json (additive changes, or any change after a major version bump)")

const surfaceFile = "testdata/api-surface.json"

// surfaceTypes are the package's exported struct types, by name. A new
// struct type must be added here; TestAPISurface finds the ones missing.
var surfaceTypes = map[string]reflect.Type{
	"BatchCommand":             reflect.TypeFor[agent.BatchCommand](),
	"FieldOverride":            reflect.TypeFor[agent.FieldOverride](),
	"BatchParams":              reflect.TypeFor[agent.BatchParams](),
	"BatchResult":              reflect.TypeFor[agent.BatchResult](),
	"Camera":                   reflect.TypeFor[agent.Camera](),
	"CaptureResult":            reflect.TypeFor[agent.CaptureResult](),
	"Change":                   reflect.TypeFor[agent.Change](),
	"CreateWorldParams":        reflect.TypeFor[agent.CreateWorldParams](),
	"DescribeResult":           reflect.TypeFor[agent.DescribeResult](),
	"Diagnostic":               reflect.TypeFor[agent.Diagnostic](),
	"DiagnosticsParams":        reflect.TypeFor[agent.DiagnosticsParams](),
	"DiagnosticsResult":        reflect.TypeFor[agent.DiagnosticsResult](),
	"DiffParams":               reflect.TypeFor[agent.DiffParams](),
	"DiffResult":               reflect.TypeFor[agent.DiffResult](),
	"AssetDeleteParams":        reflect.TypeFor[agent.AssetDeleteParams](),
	"AssetDeleteResult":        reflect.TypeFor[agent.AssetDeleteResult](),
	"AssetEntry":               reflect.TypeFor[agent.AssetEntry](),
	"AssetListParams":          reflect.TypeFor[agent.AssetListParams](),
	"AssetListResult":          reflect.TypeFor[agent.AssetListResult](),
	"AssetMoveParams":          reflect.TypeFor[agent.AssetMoveParams](),
	"DuplicateParams":          reflect.TypeFor[agent.DuplicateParams](),
	"DuplicateResult":          reflect.TypeFor[agent.DuplicateResult](),
	"Entity":                   reflect.TypeFor[agent.Entity](),
	"Error":                    reflect.TypeFor[agent.Error](),
	"ErrorData":                reflect.TypeFor[agent.ErrorData](),
	"GuideParams":              reflect.TypeFor[agent.GuideParams](),
	"GuideResult":              reflect.TypeFor[agent.GuideResult](),
	"InjectParams":             reflect.TypeFor[agent.InjectParams](),
	"InputEvent":               reflect.TypeFor[agent.InputEvent](),
	"Limits":                   reflect.TypeFor[agent.Limits](),
	"LogRecord":                reflect.TypeFor[agent.LogRecord](),
	"LogsParams":               reflect.TypeFor[agent.LogsParams](),
	"LogsResult":               reflect.TypeFor[agent.LogsResult](),
	"Meta":                     reflect.TypeFor[agent.Meta](),
	"MethodInfo":               reflect.TypeFor[agent.MethodInfo](),
	"MethodLine":               reflect.TypeFor[agent.MethodLine](),
	"OpenParams":               reflect.TypeFor[agent.OpenParams](),
	"OpenResult":               reflect.TypeFor[agent.OpenResult](),
	"Precondition":             reflect.TypeFor[agent.Precondition](),
	"Predicate":                reflect.TypeFor[agent.Predicate](),
	"QueryParams":              reflect.TypeFor[agent.QueryParams](),
	"QueryResult":              reflect.TypeFor[agent.QueryResult](),
	"Rate":                     reflect.TypeFor[agent.Rate](),
	"Rect":                     reflect.TypeFor[agent.Rect](),
	"Request":                  reflect.TypeFor[agent.Request](),
	"ResetParams":              reflect.TypeFor[agent.ResetParams](),
	"Response":                 reflect.TypeFor[agent.Response](),
	"RestoreParams":            reflect.TypeFor[agent.RestoreParams](),
	"RunUntilParams":           reflect.TypeFor[agent.RunUntilParams](),
	"SchemaResult":             reflect.TypeFor[agent.SchemaResult](),
	"ScreenBox":                reflect.TypeFor[agent.ScreenBox](),
	"SessionInfo":              reflect.TypeFor[agent.SessionInfo](),
	"SessionListResult":        reflect.TypeFor[agent.SessionListResult](),
	"ResumeParams":             reflect.TypeFor[agent.ResumeParams](),
	"DocSaveParams":            reflect.TypeFor[agent.DocSaveParams](),
	"DocSaveResult":            reflect.TypeFor[agent.DocSaveResult](),
	"ForkParams":               reflect.TypeFor[agent.ForkParams](),
	"HistoryResult":            reflect.TypeFor[agent.HistoryResult](),
	"HistoryUndoParams":        reflect.TypeFor[agent.HistoryUndoParams](),
	"MergeConflict":            reflect.TypeFor[agent.MergeConflict](),
	"MergeParams":              reflect.TypeFor[agent.MergeParams](),
	"MergeResult":              reflect.TypeFor[agent.MergeResult](),
	"RevertSessionParams":      reflect.TypeFor[agent.RevertSessionParams](),
	"WorkspaceChange":          reflect.TypeFor[agent.WorkspaceChange](),
	"WorkspaceDiffResult":      reflect.TypeFor[agent.WorkspaceDiffResult](),
	"WorkspaceParams":          reflect.TypeFor[agent.WorkspaceParams](),
	"AgentSelection":           reflect.TypeFor[agent.AgentSelection](),
	"SelectedEntity":           reflect.TypeFor[agent.SelectedEntity](),
	"SelectionGetParams":       reflect.TypeFor[agent.SelectionGetParams](),
	"SelectionSetParams":       reflect.TypeFor[agent.SelectionSetParams](),
	"SelectionResult":          reflect.TypeFor[agent.SelectionResult](),
	"SelectionTransformParams": reflect.TypeFor[agent.SelectionTransformParams](),
	"SelectionTransformResult": reflect.TypeFor[agent.SelectionTransformResult](),
	"SimResult":                reflect.TypeFor[agent.SimResult](),
	"SnapshotParams":           reflect.TypeFor[agent.SnapshotParams](),
	"StepParams":               reflect.TypeFor[agent.StepParams](),
	"Text":                     reflect.TypeFor[agent.Text](),
	"TreeParams":               reflect.TypeFor[agent.TreeParams](),
	"TreeResult":               reflect.TypeFor[agent.TreeResult](),
	"ViewportParams":           reflect.TypeFor[agent.ViewportParams](),
	"Warning":                  reflect.TypeFor[agent.Warning](),
	"WorldInfo":                reflect.TypeFor[agent.WorldInfo](),
	"WorldListResult":          reflect.TypeFor[agent.WorldListResult](),
	"WorldParams":              reflect.TypeFor[agent.WorldParams](),
	"WorldResult":              reflect.TypeFor[agent.WorldResult](),

	// Queries, performance, jobs and reloads.
	"EntityGetParams":    reflect.TypeFor[agent.EntityGetParams](),
	"EntityGetResult":    reflect.TypeFor[agent.EntityGetResult](),
	"Bounds":             reflect.TypeFor[agent.Bounds](),
	"NavigationParams":   reflect.TypeFor[agent.NavigationParams](),
	"NavigationResult":   reflect.TypeFor[agent.NavigationResult](),
	"EntityFindParams":   reflect.TypeFor[agent.EntityFindParams](),
	"EntityFindResult":   reflect.TypeFor[agent.EntityFindResult](),
	"PerfStatsParams":    reflect.TypeFor[agent.PerfStatsParams](),
	"PerfStatsResult":    reflect.TypeFor[agent.PerfStatsResult](),
	"EngineStats":        reflect.TypeFor[agent.EngineStats](),
	"PerfHitchParams":    reflect.TypeFor[agent.PerfHitchParams](),
	"PerfHitchResult":    reflect.TypeFor[agent.PerfHitchResult](),
	"JobParams":          reflect.TypeFor[agent.JobParams](),
	"JobInfo":            reflect.TypeFor[agent.JobInfo](),
	"JobError":           reflect.TypeFor[agent.JobError](),
	"JobResult":          reflect.TypeFor[agent.JobResult](),
	"SceneReloadParams":  reflect.TypeFor[agent.SceneReloadParams](),
	"SceneReloadResult":  reflect.TypeFor[agent.SceneReloadResult](),
	"AssetsReloadParams": reflect.TypeFor[agent.AssetsReloadParams](),
	"AssetsReloadResult": reflect.TypeFor[agent.AssetsReloadResult](),
	"FilesChangesParams": reflect.TypeFor[agent.FilesChangesParams](),
	"FileChange":         reflect.TypeFor[agent.FileChange](),
	"FilesChangesResult": reflect.TypeFor[agent.FilesChangesResult](),
	"FilesHistoryParams": reflect.TypeFor[agent.FilesHistoryParams](),
	"FilesHistoryResult": reflect.TypeFor[agent.FilesHistoryResult](),
	"FilesReadParams":    reflect.TypeFor[agent.FilesReadParams](),
	"FilesReadResult":    reflect.TypeFor[agent.FilesReadResult](),
	"FilesRestoreParams": reflect.TypeFor[agent.FilesRestoreParams](),
	"FilesRestoreResult": reflect.TypeFor[agent.FilesRestoreResult](),
	"Playable":           reflect.TypeFor[agent.Playable](),
	"PlayActivity":       reflect.TypeFor[agent.PlayActivity](),
	"PlayCost":           reflect.TypeFor[agent.PlayCost](),
	"PlayAction":         reflect.TypeFor[agent.PlayAction](),
	"PlayBackParams":     reflect.TypeFor[agent.PlayBackParams](),
	"PlayDoParams":       reflect.TypeFor[agent.PlayDoParams](),
	"PlayEditParams":     reflect.TypeFor[agent.PlayEditParams](),
	"PlayProfileParams":  reflect.TypeFor[agent.PlayProfileParams](),
	"PlayEvent":          reflect.TypeFor[agent.PlayEvent](),
	"PlayLog":            reflect.TypeFor[agent.PlayLog](),
	"PlayLookParams":     reflect.TypeFor[agent.PlayLookParams](),
	"PlayKnob":           reflect.TypeFor[agent.PlayKnob](),
	"PlayKnobValue":      reflect.TypeFor[agent.PlayKnobValue](),
	"PlayPlan":           reflect.TypeFor[agent.PlayPlan](),
	"PlaySaveParams":     reflect.TypeFor[agent.PlaySaveParams](),
	"PlaySaveResult":     reflect.TypeFor[agent.PlaySaveResult](),
	"PlayTried":          reflect.TypeFor[agent.PlayTried](),
	"PlayTryParams":      reflect.TypeFor[agent.PlayTryParams](),
	"PlayTryResult":      reflect.TypeFor[agent.PlayTryResult](),
	"PlayResult":         reflect.TypeFor[agent.PlayResult](),
	"PlayStep":           reflect.TypeFor[agent.PlayStep](),
	"PlayTest":           reflect.TypeFor[agent.PlayTest](),
}

// surface is the locked API surface. Every map is keyed by name; the
// values are compared as strings.
type surface struct {
	APIVersion string                       `json:"api_version"`
	Methods    map[string]string            `json:"methods"`   // name -> "access=<n> mutates=<bool>"
	Constants  map[string]string            `json:"constants"` // name -> value
	Types      map[string]map[string]string `json:"types"`     // type -> JSON field -> "<go type>[,options]"
}

// currentSurface reflects over the package.
func currentSurface(t *testing.T) surface {
	t.Helper()
	s := surface{APIVersion: agent.APIVersion, Methods: map[string]string{}, Constants: map[string]string{}, Types: map[string]map[string]string{}}
	for _, m := range agent.Methods() {
		s.Methods[m.Name] = fmt.Sprintf("access=%d mutates=%t", m.Access, m.Mutates)
	}
	structs, consts := parsePackage(t)
	for _, name := range structs {
		if _, ok := surfaceTypes[name]; !ok {
			t.Errorf("exported struct type %s is not in surfaceTypes: add it", name)
		}
	}
	for name, typ := range surfaceTypes {
		if !slices.Contains(structs, name) {
			t.Errorf("surfaceTypes lists %s, which is no exported struct type of the package", name)
		}
		s.Types[name] = jsonFields(typ)
	}
	s.Constants = consts
	delete(s.Constants, "APIVersion") // recorded as api_version
	return s
}

// jsonFields returns a struct type's JSON fields: name -> Go type and tag
// options. An embedded struct without a tag is recorded as "embedded".
func jsonFields(t reflect.Type) map[string]string {
	out := map[string]string{}
	for f := range t.Fields() {
		if !f.IsExported() {
			continue
		}
		tag := f.Tag.Get("json")
		if f.Anonymous && tag == "" {
			out["("+f.Type.Name()+")"] = "embedded"
			continue
		}
		name, opts, _ := strings.Cut(tag, ",")
		if name == "-" {
			continue
		}
		if name == "" {
			name = f.Name
		}
		v := f.Type.String()
		if opts != "" {
			v += "," + opts
		}
		out[name] = v
	}
	return out
}

// parsePackage returns the package's exported struct type names and its
// exported constants with literal values (an iota constant is recorded by
// its position in its block).
func parsePackage(t *testing.T) (structs []string, consts map[string]string) {
	t.Helper()
	fset := token.NewFileSet()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	consts = map[string]string{}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			g, ok := d.(*ast.GenDecl)
			if !ok {
				continue
			}
			for i, spec := range g.Specs {
				switch sp := spec.(type) {
				case *ast.TypeSpec:
					if _, isStruct := sp.Type.(*ast.StructType); isStruct && sp.Name.IsExported() {
						structs = append(structs, sp.Name.Name)
					}
				case *ast.ValueSpec:
					if g.Tok != token.CONST {
						continue
					}
					for j, n := range sp.Names {
						if !n.IsExported() {
							continue
						}
						v := fmt.Sprintf("iota+%d", i)
						if j < len(sp.Values) {
							if lit, ok := sp.Values[j].(*ast.BasicLit); ok {
								v = lit.Value
							} else if u, ok := sp.Values[j].(*ast.UnaryExpr); ok {
								if lit, ok := u.X.(*ast.BasicLit); ok {
									v = u.Op.String() + lit.Value
								}
							}
						}
						consts[n.Name] = v
					}
				}
			}
		}
	}
	slices.Sort(structs)
	return structs, consts
}

// qualify prefixes a type's field names with the type's name.
func qualify(typ string, fields map[string]string) map[string]string {
	out := make(map[string]string, len(fields))
	for k, v := range fields {
		out[typ+"."+k] = v
	}
	return out
}

// major returns the major number of a MAJOR.MINOR.PATCH version.
func major(v string) string {
	m, _, _ := strings.Cut(v, ".")
	return m
}

// compare lists what is in old and not the same in cur (removed or
// changed) and what is in cur only (added).
func compare(old, cur surface) (broken, added []string) {
	diff := func(what string, o, c map[string]string) {
		for _, k := range slices.Sorted(maps.Keys(o)) {
			switch v, ok := c[k]; {
			case !ok:
				broken = append(broken, fmt.Sprintf("%s %s was removed (was %s)", what, k, o[k]))
			case v != o[k] && what == "constant" && schemaGrew(o[k], v):
				added = append(added, fmt.Sprintf("%s %s gained optional schema properties", what, k))
			case v != o[k]:
				broken = append(broken, fmt.Sprintf("%s %s changed from %s to %s", what, k, o[k], v))
			}
		}
		for _, k := range slices.Sorted(maps.Keys(c)) {
			if _, ok := o[k]; !ok {
				added = append(added, fmt.Sprintf("%s %s (%s)", what, k, c[k]))
			}
		}
	}
	diff("method", old.Methods, cur.Methods)
	diff("constant", old.Constants, cur.Constants)
	for _, name := range slices.Sorted(maps.Keys(old.Types)) {
		if _, ok := cur.Types[name]; !ok {
			broken = append(broken, "type "+name+" was removed")
			continue
		}
		diff("field", qualify(name, old.Types[name]), qualify(name, cur.Types[name]))
	}
	for _, name := range slices.Sorted(maps.Keys(cur.Types)) {
		if _, ok := old.Types[name]; !ok {
			added = append(added, "type "+name)
		}
	}
	return broken, added
}

// schemaGrew reports whether a constant holding a JSON schema changed
// only by gaining entries in "properties" objects: new optional
// parameters, which a client that never sends them does not notice. Any
// other difference (a value, a required list, a new keyword) is a change.
func schemaGrew(oldLit, curLit string) bool {
	o, err1 := strconv.Unquote(oldLit)
	c, err2 := strconv.Unquote(curLit)
	var ov, cv any
	if err1 != nil || err2 != nil || json.Unmarshal([]byte(o), &ov) != nil || json.Unmarshal([]byte(c), &cv) != nil {
		return false
	}
	var grew func(o, c any, inProperties bool) bool
	grew = func(o, c any, inProperties bool) bool {
		om, ok1 := o.(map[string]any)
		cm, ok2 := c.(map[string]any)
		if !ok1 || !ok2 {
			return reflect.DeepEqual(o, c)
		}
		for k, ov := range om {
			cv, ok := cm[k]
			if !ok || !grew(ov, cv, k == "properties" && !inProperties) {
				return false
			}
		}
		if !inProperties {
			for k := range cm {
				if _, ok := om[k]; !ok {
					return false
				}
			}
		}
		return true
	}
	return grew(ov, cv, false)
}

func TestAPISurface(t *testing.T) {
	cur := currentSurface(t)
	if t.Failed() {
		return
	}
	b, err := os.ReadFile(surfaceFile)
	var old surface
	if err == nil {
		err = json.Unmarshal(b, &old)
	}
	if err != nil && !*update {
		t.Fatalf("reading %s: %v; create it with: go test ./contracts/agent -run TestAPISurface -update", surfaceFile, err)
	}
	broken, added := compare(old, cur)
	breaking := len(broken) > 0 && major(old.APIVersion) == major(cur.APIVersion)
	if *update {
		if breaking {
			t.Fatalf("not writing %s: within major version %s the API changes only by addition (§15.9), and this drops or changes:\n  %s\n"+
				"Restore them, or bump the major version of APIVersion for a breaking change.", surfaceFile, major(cur.APIVersion), strings.Join(broken, "\n  "))
		}
		out, err := json.MarshalIndent(cur, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(surfaceFile, append(out, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	if breaking {
		t.Errorf("the agent API drops or changes, within major version %s (only additions are allowed, §15.9):\n  %s\n"+
			"Restore them, or bump the major version of APIVersion and regenerate the lock.", major(cur.APIVersion), strings.Join(broken, "\n  "))
	}
	if len(broken) > 0 && !breaking {
		t.Errorf("APIVersion moved to major %s; regenerate the lock: go test ./contracts/agent -run TestAPISurface -update", major(cur.APIVersion))
	}
	if len(added) > 0 {
		t.Errorf("the agent API gained (an additive change, allowed):\n  %s\nRecord it in the lock: go test ./contracts/agent -run TestAPISurface -update",
			strings.Join(added, "\n  "))
	}
	if old.APIVersion != cur.APIVersion && len(broken) == 0 && len(added) == 0 {
		t.Errorf("APIVersion is %s, the lock records %s: regenerate it with -update", cur.APIVersion, old.APIVersion)
	}
}

// TestAPISurfaceRules proves the comparison catches each kind of change.
func TestAPISurfaceRules(t *testing.T) {
	base := surface{APIVersion: "0.1.0",
		Methods:   map[string]string{"a.b": "access=1 mutates=false"},
		Constants: map[string]string{"OpX": `"x"`, "S": "`{\"properties\":{\"a\":{}}}`"},
		Types:     map[string]map[string]string{"T": {"f": "int", "g": "string,omitempty"}}}
	clone := func(edit func(*surface)) surface {
		b, _ := json.Marshal(base)
		var s surface
		_ = json.Unmarshal(b, &s)
		edit(&s)
		return s
	}
	tests := []struct {
		name           string
		cur            surface
		broken, added  int
		breakingWithin bool
	}{
		{"same", clone(func(*surface) {}), 0, 0, false},
		{"method removed", clone(func(s *surface) { delete(s.Methods, "a.b") }), 1, 0, true},
		{"method access changed", clone(func(s *surface) { s.Methods["a.b"] = "access=2 mutates=false" }), 1, 0, true},
		{"field renamed", clone(func(s *surface) { delete(s.Types["T"], "f"); s.Types["T"]["F"] = "int" }), 1, 1, true},
		{"field retyped", clone(func(s *surface) { s.Types["T"]["f"] = "int64" }), 1, 0, true},
		{"omitempty added", clone(func(s *surface) { s.Types["T"]["f"] = "int,omitempty" }), 1, 0, true},
		{"constant changed", clone(func(s *surface) { s.Constants["OpX"] = `"y"` }), 1, 0, true},
		{"schema property added", clone(func(s *surface) { s.Constants["S"] = "`{\"properties\":{\"a\":{},\"b\":{}}}`" }), 0, 1, false},
		{"schema keyword added", clone(func(s *surface) { s.Constants["S"] = "`{\"properties\":{\"a\":{}},\"required\":[\"a\"]}`" }), 1, 0, true},
		{"schema property changed", clone(func(s *surface) { s.Constants["S"] = "`{\"properties\":{\"a\":{\"type\":\"x\"}}}`" }), 1, 0, true},
		{"type removed", clone(func(s *surface) { delete(s.Types, "T") }), 1, 0, true},
		{"field added", clone(func(s *surface) { s.Types["T"]["h"] = "bool" }), 0, 1, false},
		{"type and method added", clone(func(s *surface) { s.Types["U"] = map[string]string{}; s.Methods["a.c"] = "x" }), 0, 2, false},
		{"removed after a major bump", clone(func(s *surface) { s.APIVersion = "1.0.0"; delete(s.Methods, "a.b") }), 1, 0, false},
	}
	for _, tc := range tests {
		broken, added := compare(base, tc.cur)
		breaking := len(broken) > 0 && major(base.APIVersion) == major(tc.cur.APIVersion)
		if len(broken) != tc.broken || len(added) != tc.added || breaking != tc.breakingWithin {
			t.Errorf("%s: broken %q, added %q, breaking %v", tc.name, broken, added, breaking)
		}
	}
}
