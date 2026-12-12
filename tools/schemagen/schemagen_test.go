package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
	info, err := parseDir("example", "schema_gen.go")
	if err != nil {
		t.Fatal(err)
	}
	got, err := generate(info, describeSource(info))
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
