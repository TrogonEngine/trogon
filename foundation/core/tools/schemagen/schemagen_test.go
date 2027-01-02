package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/tools/schemagen/source"
)

func run(dir, lockPath, out string) error { return source.Run(dir, lockPath, out, 0) }

// writeModule makes a temporary module with one package holding src, and
// returns the package directory.
func writeModule(t *testing.T, src string) string {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/m\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "comps")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	setSource(t, dir, src)
	return dir
}

func setSource(t *testing.T, dir, src string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "c.go"), []byte("package comps\n\n"+src), 0o644); err != nil {
		t.Fatal(err)
	}
}

const v1 = `
//god3:component name=t.door id=1 version=1
type Door struct {
	Open  float32 ` + "`god3:\"id=1,name=open,class=runtime\"`" + `
	Angle float32 ` + "`god3:\"id=2,name=angle,class=authored\"`" + `
	Swing float32 ` + "`god3:\"id=3,name=swing,class=derived\"`" + `
}
`

// TestSchemaLockRules runs the generator through a sequence of source
// edits and checks which ones schema.lock accepts.
func TestSchemaLockRules(t *testing.T) {
	dir := writeModule(t, v1)
	lock := filepath.Join(filepath.Dir(dir), "schema.lock")
	step := func(name, src, wantErr string) {
		t.Helper()
		setSource(t, dir, src)
		before, _ := os.ReadFile(lock)
		err := run(dir, "", "schema_gen.go")
		after, _ := os.ReadFile(lock)
		switch {
		case wantErr == "" && err != nil:
			t.Fatalf("%s: %v", name, err)
		case wantErr != "" && (err == nil || !strings.Contains(err.Error(), wantErr)):
			t.Fatalf("%s: error %v, want one containing %q", name, err, wantErr)
		case wantErr != "" && !bytes.Equal(before, after):
			t.Fatalf("%s: a refused change rewrote the lock", name)
		}
	}
	step("first run creates the lock", v1, "")
	if _, err := os.Stat(filepath.Join(dir, "schema_gen.go")); err != nil {
		t.Fatal(err)
	}
	step("same source again", v1, "")

	step("a derived field changes: no bump needed",
		strings.Replace(v1, "Swing float32", "Swing float64", 1), "")
	step("a persisted field's kind changes without a bump",
		strings.Replace(v1, "Open  float32", "Open  float64", 1), "persisted fields changed but its version did not")
}

func TestSchemaLockRulesDetail(t *testing.T) {
	cases := []struct {
		name, src, wantErr string
	}{
		{"rename a field's stable name", strings.Replace(v1, "name=angle", "name=yaw", 1), "was issued to \"angle\""},
		{"drop a persisted field without a bump", strings.Replace(v1, "Open  float32 `god3:\"id=1,name=open,class=runtime\"`", "", 1), "version did not"},
		{"move a name to a new ID", strings.Replace(v1, "id=2,name=angle", "id=4,name=angle", 1), "the name was issued ID 2"},
		{"reuse the component name with a new ID", strings.Replace(v1, "id=1 version=1", "id=5 version=1", 1), "the name was issued ID 1"},
		{"rename the Go type: allowed", strings.Replace(v1, "type Door", "type Hatch", 1), ""},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			dir := writeModule(t, v1)
			if err := run(dir, "", "schema_gen.go"); err != nil {
				t.Fatal(err)
			}
			setSource(t, dir, tt.src)
			err := run(dir, "", "schema_gen.go")
			if tt.wantErr == "" && err != nil || tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Errorf("error %v, want %q", err, tt.wantErr)
			}
		})
	}
}

// TestSchemaLockRetiresAndBumps checks the accepted path for a layout
// change: a version bump records the new layout, the removed field stays
// in the lock as retired, and its ID cannot come back.
func TestSchemaLockRetiresAndBumps(t *testing.T) {
	dir := writeModule(t, v1)
	if err := run(dir, "", "schema_gen.go"); err != nil {
		t.Fatal(err)
	}
	v2 := strings.Replace(strings.Replace(v1, "version=1", "version=2", 1),
		"Open  float32 `god3:\"id=1,name=open,class=runtime\"`", "", 1)
	setSource(t, dir, v2)
	if err := run(dir, "", "schema_gen.go"); err != nil {
		t.Fatalf("bumped change refused: %v", err)
	}
	setSource(t, dir, strings.Replace(v2, "version=2", "version=1", 1))
	if err := run(dir, "", "schema_gen.go"); err == nil || !strings.Contains(err.Error(), "below the locked version") {
		t.Errorf("version going down: %v", err)
	}
	setSource(t, dir, v2)
	lock, _ := os.ReadFile(filepath.Join(filepath.Dir(dir), "schema.lock"))
	if !bytes.Contains(lock, []byte(`"version": 2`)) || !bytes.Contains(lock, []byte(`"retired": true`)) {
		t.Errorf("lock after bump:\n%s", lock)
	}
	v3 := strings.Replace(v2, "version=2", "version=3", 1) + "\n"
	v3 = strings.Replace(v3, "Angle float32", "Spin float32 `god3:\"id=1,name=spin,class=runtime\"`\n\tAngle float32", 1)
	setSource(t, dir, v3)
	if err := run(dir, "", "schema_gen.go"); err == nil || !strings.Contains(err.Error(), "was issued to \"open\"") {
		t.Errorf("reusing a retired field ID: %v", err)
	}
	v3b := strings.Replace(v3, "id=1,name=spin", "id=1,name=open", 1)
	setSource(t, dir, v3b)
	if err := run(dir, "", "schema_gen.go"); err == nil || !strings.Contains(err.Error(), "retired") {
		t.Errorf("bringing back a retired field: %v", err)
	}
	setSource(t, dir, "type Empty struct{}\n\n"+strings.Replace(v2, "name=t.door id=1", "name=t.door2 id=2", 1))
	if err := run(dir, "", "schema_gen.go"); err != nil {
		t.Fatal(err)
	}
	setSource(t, dir, v2)
	if err := run(dir, "", "schema_gen.go"); err == nil || !strings.Contains(err.Error(), "retired") {
		t.Errorf("reusing a retired component ID: %v", err)
	}
}

// TestSchemaLockMove: a component may move to another package, whichever of the
// two is generated first, and the rules for its fields go with it.
func TestSchemaLockMove(t *testing.T) {
	const other = `
//god3:component name=t.other id=2 version=1
type Other struct {
	X float32 ` + "`god3:\"id=1,name=x,class=authored\"`" + `
}
`
	open := "Open  float32 `god3:\"id=1,name=open,class=runtime\"`"
	v2 := strings.Replace(strings.Replace(v1, "version=1", "version=2", 1), open, "", 1)
	for _, order := range [][]string{{"actors", "comps"}, {"comps", "actors"}} {
		t.Run(strings.Join(order, " first, then "), func(t *testing.T) {
			comps := writeModule(t, other)
			root := filepath.Dir(comps)
			actors := filepath.Join(root, "actors")
			if err := os.Mkdir(actors, 0o755); err != nil {
				t.Fatal(err)
			}
			generate := func(dir string) error { return run(filepath.Join(root, dir), "", "schema_gen.go") }
			keep := strings.NewReplacer("t.other", "t.kept", "id=2 version", "id=3 version").Replace(other)
			for _, src := range []string{v1 + keep, v2 + keep} { // open is retired
				setSource(t, actors, src)
				if err := generate("actors"); err != nil {
					t.Fatal(err)
				}
			}
			setSource(t, actors, keep)
			setSource(t, comps, v2+other)
			for range 2 {
				for _, dir := range order {
					if err := generate(dir); err != nil {
						t.Fatalf("%s: %v", dir, err)
					}
				}
			}
			lock, _ := os.ReadFile(filepath.Join(root, "schema.lock"))
			if n := bytes.Count(lock, []byte(`"retired": true`)); n != 1 {
				t.Errorf("%d retired entries, want the field alone:\n%s", n, lock)
			}
			setSource(t, comps, strings.Replace(v1, "version=1", "version=3", 1)+other)
			if err := generate("comps"); err == nil || !strings.Contains(err.Error(), "retired") {
				t.Errorf("a field retired before the move came back: %v", err)
			}
		})
	}
}

func TestParseErrors(t *testing.T) {
	cases := map[string]string{
		"no tag":            "//god3:component name=t.a id=1 version=1\ntype A struct {\n\tX float32\n}\n",
		"no class":          "//god3:component name=t.a id=1 version=1\ntype A struct {\n\tX float32 `god3:\"id=1,name=x\"`\n}\n",
		"platform int":      "//god3:component name=t.a id=1 version=1\ntype A struct {\n\tX int `god3:\"id=1,name=x,class=runtime\"`\n}\n",
		"slice":             "//god3:component name=t.a id=1 version=1\ntype A struct {\n\tX []float32 `god3:\"id=1,name=x,class=runtime\"`\n}\n",
		"duplicate field":   "//god3:component name=t.a id=1 version=1\ntype A struct {\n\tX float32 `god3:\"id=1,name=x,class=runtime\"`\n\tY float32 `god3:\"id=1,name=y,class=runtime\"`\n}\n",
		"missing version":   "//god3:component name=t.a id=1\ntype A struct {\n\tX float32 `god3:\"id=1,name=x,class=runtime\"`\n}\n",
		"bad stable name":   "//god3:component name=T.A id=1 version=1\ntype A struct {\n\tX float32 `god3:\"id=1,name=x,class=runtime\"`\n}\n",
		"range on a bool":   "//god3:component name=t.a id=1 version=1\ntype A struct {\n\tX bool `god3:\"id=1,name=x,class=runtime,max=1\"`\n}\n",
		"unknown tag key":   "//god3:component name=t.a id=1 version=1\ntype A struct {\n\tX bool `god3:\"id=1,name=x,class=runtime,widget=slider\"`\n}\n",
		"quat on a vec3":    "//god3:component name=t.a id=1 version=1\ntype A struct {\n\tX [3]float32 `god3:\"id=1,name=x,class=runtime,kind=quat\"`\n}\n",
		"no components":     "type A struct{}\n",
		"duplicate comp id": "//god3:component name=t.a id=1 version=1\ntype A struct{}\n\n//god3:component name=t.b id=1 version=1\ntype B struct{}\n",
	}
	for name, src := range cases {
		dir := writeModule(t, src)
		if err := run(dir, "", "schema_gen.go"); err == nil {
			t.Errorf("%s: accepted", name)
		}
		if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "schema.lock")); err == nil {
			t.Errorf("%s: wrote a lock", name)
		}
	}
}

// TestExampleUpToDate regenerates the example package in memory and
// compares it with the checked-in file, so a stale generator output fails
// go test as well as CI's drift check.
func TestExampleUpToDate(t *testing.T) {
	info, err := source.Parse(os.DirFS("example"), "schema_gen.go")
	if err != nil {
		t.Fatal(err)
	}
	got, err := info.Generate()
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(filepath.Join("example", "schema_gen.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Error("example/schema_gen.go is stale; run go generate ./tools/schemagen/example")
	}
}

const kinds = `
import (
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
)

const sides = "front|back"

//god3:component name=t.gate id=7 version=1
type Gate struct {
	State uint8      ` + "`god3:\"id=1,name=state,class=authored,enum=shut|open\"`" + `
	Sides uint8      ` + "`god3:\"id=2,name=sides,class=authored,flags=@sides\"`" + `
	Lever uuid.UUID  ` + "`god3:\"id=3,name=lever,class=authored,ref=entity\"`" + `
	Mesh  uuid.UUID  ` + "`god3:\"id=4,name=mesh,class=authored,ref=asset:mesh\"`" + `
	Tint  [4]float32 ` + "`god3:\"id=5,name=tint,class=authored,colour\"`" + `
	Stops core.Array ` + "`god3:\"id=6,name=stops,class=authored,element=vec3,items=4\"`" + `
}
`

// TestSchemaLockKinds records every §7 kind in the lock and holds each
// field's meaning still at the same version.
func TestSchemaLockKinds(t *testing.T) {
	cases := []struct{ name, from, to, wantErr string }{
		{"append an enum value", "enum=shut|open", "enum=shut|open|jammed", ""},
		{"reorder enum values", "enum=shut|open", "enum=open|shut", "enum values"},
		{"drop an enum", "enum=shut|open\"", "\"", "enum values"},
		{"append a flag bit", `sides = "front|back"`, `sides = "front|back|top"`, ""},
		{"rename a flag bit", `sides = "front|back"`, `sides = "front|rear"`, "flag bits"},
		{"retarget a reference", "ref=asset:mesh", "ref=asset:texture", "reference"},
		{"drop a reference", ",ref=entity", "", "reference"},
		{"drop the colour tag", ",colour", "", "colour"},
		{"grow an array without a bump", "items=4", "items=8", "version did not"},
		{"change an element kind", "element=vec3", "element=vec4", "version did not"},
		{"retarget a reference with a bump", "ref=asset:mesh\"", "ref=asset:texture\"", ""},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			dir := writeModule(t, kinds)
			if err := run(dir, "", "schema_gen.go"); err != nil {
				t.Fatal(err)
			}
			lockPath := filepath.Join(filepath.Dir(dir), "schema.lock")
			first, _ := os.ReadFile(lockPath)
			for _, want := range []string{`"enum": "shut|open"`, `"flags": "front|back"`, `"reference": "entity"`,
				`"reference": "asset:mesh"`, `"colour": true`, `"element": "vec3"`, `"max_items": 4`} {
				if !bytes.Contains(first, []byte(want)) {
					t.Fatalf("lock lacks %s:\n%s", want, first)
				}
			}
			src := strings.Replace(kinds, tt.from, tt.to, 1)
			if strings.HasSuffix(tt.name, "with a bump") {
				src = strings.Replace(src, "version=1", "version=2", 1)
			}
			setSource(t, dir, src)
			err := run(dir, "", "schema_gen.go")
			after, _ := os.ReadFile(lockPath)
			switch {
			case tt.wantErr == "" && err != nil:
				t.Fatal(err)
			case tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)):
				t.Fatalf("error %v, want %q", err, tt.wantErr)
			case tt.wantErr != "" && !bytes.Equal(first, after):
				t.Fatal("a refused change rewrote the lock")
			}
		})
	}
}

// TestSchemaLockGameNamespace: a game lock records its first ID, refuses
// components below it and never moves it.
func TestSchemaLockGameNamespace(t *testing.T) {
	game := strings.Replace(v1, "id=1 version=1", "id=1000000 version=1", 1)
	dir := writeModule(t, game)
	lock := filepath.Join(filepath.Dir(dir), "schema.lock")
	if err := source.Run(dir, "", "schema_gen.go", 1000000); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(lock)
	gen, _ := os.ReadFile(filepath.Join(dir, "schema_gen.go"))
	if !bytes.Contains(b, []byte(`"first_id": 1000000`)) || !bytes.Contains(gen, []byte("r.RegisterGame(FirstComponentID,")) {
		t.Fatalf("game namespace not recorded:\n%s\n%s", b, gen)
	}
	if err := run(dir, "", "schema_gen.go"); err != nil {
		t.Fatal("the lock's namespace is enough on later runs:", err)
	}
	if err := source.Run(dir, "", "schema_gen.go", 2000000); err == nil || !strings.Contains(err.Error(), "cannot move it") {
		t.Fatal("moved the namespace:", err)
	}
	setSource(t, dir, game+strings.Replace(strings.Replace(v1, "id=1 version=1", "id=999999 version=1", 1), "t.door", "t.hatch", 1)[1:])
	if err := run(dir, "", "schema_gen.go"); err == nil || !strings.Contains(err.Error(), "below") {
		t.Fatal("accepted an engine-range ID in a game lock:", err)
	}
	engine := writeModule(t, v1)
	if err := run(engine, "", "schema_gen.go"); err != nil {
		t.Fatal(err)
	}
	if err := source.Run(engine, "", "schema_gen.go", 1000000); err == nil || !strings.Contains(err.Error(), "own lock") {
		t.Fatal("turned an engine lock into a game lock:", err)
	}
}

func TestParseKindErrors(t *testing.T) {
	head := "import (\n\t\"uuid\"\n\n\t\"github.com/trogonengine/trogon/foundation/core\"\n)\n\n//god3:component name=t.a id=1 version=1\ntype A struct {\n\t"
	cases := map[string]string{
		"array without element":  "X core.Array `god3:\"id=1,name=x,class=authored,items=4\"`",
		"array without items":    "X core.Array `god3:\"id=1,name=x,class=authored,element=vec3\"`",
		"array of arrays":        "X core.Array `god3:\"id=1,name=x,class=authored,element=array,items=4\"`",
		"array above the limit":  "X core.Array `god3:\"id=1,name=x,class=authored,element=uint,items=65537\"`",
		"items on a scalar":      "X float32 `god3:\"id=1,name=x,class=authored,items=4\"`",
		"enum on a float":        "X float32 `god3:\"id=1,name=x,class=authored,enum=a|b\"`",
		"enum and flags":         "X uint8 `god3:\"id=1,name=x,class=authored,enum=a|b,flags=c|d\"`",
		"duplicate enum names":   "X uint8 `god3:\"id=1,name=x,class=authored,enum=a|a\"`",
		"unknown constant":       "X uint8 `god3:\"id=1,name=x,class=authored,flags=@missing\"`",
		"reference on a float":   "X float32 `god3:\"id=1,name=x,class=authored,ref=entity\"`",
		"bad reference":          "X uuid.UUID `god3:\"id=1,name=x,class=authored,ref=scene\"`",
		"empty reference":        "X uuid.UUID `god3:\"id=1,name=x,class=authored,ref=\"`",
		"colour on a vec2":       "X [2]float32 `god3:\"id=1,name=x,class=authored,colour\"`",
		"colour with a value":    "X [3]float32 `god3:\"id=1,name=x,class=authored,colour=srgb\"`",
		"kind on an array":       "X core.Array `god3:\"id=1,name=x,class=authored,kind=quat,element=vec4,items=2\"`",
		"non-finite array bound": "X core.Array `god3:\"id=1,name=x,class=authored,element=float32,items=2,max=+Inf\"`",
	}
	for name, field := range cases {
		dir := writeModule(t, head+field+"\n}\n")
		if err := run(dir, "", "schema_gen.go"); err == nil {
			t.Errorf("%s: accepted", name)
		}
		if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "schema.lock")); err == nil {
			t.Errorf("%s: wrote a lock", name)
		}
	}
}
