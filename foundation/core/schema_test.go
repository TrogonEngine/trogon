package core_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
)

var update = flag.Bool("update", false, "rewrite golden files")

func TestValueRoundTrip(t *testing.T) {
	id := uuid.MustParse("0192f3a4-5b6c-7d8e-9fa0-b1c2d3e4f506")
	vals := []core.Value{
		core.BoolValue(true), core.BoolValue(false), core.IntValue(-5), core.UintValue(math.MaxUint64),
		core.Float32Value(1.5), core.Float64Value(-2.25), core.Vec2Value([2]float32{1, 2}),
		core.Vec3Value([3]float32{1, 2, 3}), core.Vec4Value([4]float32{1, 2, 3, 4}),
		core.QuatValue([4]float32{0, 0, 0, 1}), core.UUIDValue(id),
		core.TextValue(core.MustText("")), core.TextValue(core.MustText("Porta da cozinha \u00e9 \U0001F6AA")),
		core.TextValue(core.MustText(strings.Repeat("x", core.MaxTextLen))),
	}
	var buf []byte
	for i, v := range vals {
		buf = core.AppendField(buf, core.FieldID(i+1), v)
	}
	d := core.NewFieldDecoder(buf)
	i := 0
	for d.Next() {
		if d.Field() != core.FieldID(i+1) || d.Value() != vals[i] {
			t.Errorf("field %d: got %d %v, want %v", i, d.Field(), d.Value(), vals[i])
		}
		i++
	}
	if d.Err() != nil || i != len(vals) {
		t.Fatalf("decoded %d fields, err %v", i, d.Err())
	}
	if core.UUIDValue(id).UUID() != id || core.QuatValue([4]float32{1, 2, 3, 4}).Quat() != [4]float32{1, 2, 3, 4} {
		t.Error("accessor round trip")
	}
}

// TestCanonicalFloats checks that -0 and every NaN encode and hash like +0
// and the one canonical NaN.
func TestCanonicalFloats(t *testing.T) {
	negZero := float32(math.Copysign(0, -1))
	otherNaN := math.Float32frombits(0x7fc00123)
	pairs := [][2]core.Value{
		{core.Float32Value(negZero), core.Float32Value(0)},
		{core.Float32Value(otherNaN), core.Float32Value(float32(math.NaN()))},
		{core.Vec3Value([3]float32{1, negZero, 2}), core.Vec3Value([3]float32{1, 0, 2})},
		{core.Float64Value(math.Copysign(0, -1)), core.Float64Value(0)},
	}
	for _, p := range pairs {
		a, b := core.AppendField(nil, 1, p[0]), core.AppendField(nil, 1, p[1])
		if !bytes.Equal(a, b) {
			t.Errorf("%v and %v encode differently", p[0], p[1])
		}
		ha, hb := core.NewStateHasher(0), core.NewStateHasher(0)
		ha.Value(p[0])
		hb.Value(p[1])
		if ha.Sum64() != hb.Sum64() {
			t.Errorf("%v and %v hash differently", p[0], p[1])
		}
	}
	h1, h2 := core.NewStateHasher(0), core.NewStateHasher(0)
	h1.Value(core.Float32Value(1))
	h2.Value(core.Float32Value(math.Nextafter32(1, 2)))
	if h1.Sum64() == h2.Sum64() {
		t.Error("one ulp did not change the hash")
	}
}

func TestFieldDecoderRejectsMalformed(t *testing.T) {
	good := core.AppendField(core.AppendField(nil, 1, core.Float32Value(1)), 2, core.BoolValue(true))
	cases := map[string][]byte{
		"truncated payload": good[:len(good)-1],
		"zero field ID":     {0, byte(core.KindBool), 1},
		"descending IDs":    append(core.AppendField(nil, 2, core.BoolValue(true)), core.AppendField(nil, 1, core.BoolValue(true))...),
		"unknown kind":      {1, 200, 0},
		"bool byte 2":       {1, byte(core.KindBool), 2},
		"truncated kind":    {1},
		"truncated text":    core.AppendField(nil, 1, core.TextValue(core.MustText("abc")))[:4],
		"text length only":  {1, byte(core.KindText)},
		"text too long":     append([]byte{1, byte(core.KindText), 0x81, 0x02}, make([]byte, core.MaxTextLen+1)...),
		"text not UTF-8":    {1, byte(core.KindText), 2, 0xff, 0xfe},
	}
	for name, src := range cases {
		d := core.NewFieldDecoder(src)
		for d.Next() {
		}
		if !errors.Is(d.Err(), core.ErrEncoding) {
			t.Errorf("%s: err %v", name, d.Err())
		}
	}
}

func FuzzFieldDecoder(f *testing.F) {
	f.Add(core.AppendField(core.AppendField(nil, 1, core.Vec3Value([3]float32{1, 2, 3})), 7, core.UintValue(9)))
	f.Add(core.AppendField(nil, 3, core.TextValue(core.MustText("door"))))
	f.Add([]byte{1, 1, 1})
	f.Fuzz(func(t *testing.T, src []byte) {
		d := core.NewFieldDecoder(src)
		var out []byte
		for d.Next() {
			out = core.AppendField(out, d.Field(), d.Value())
		}
		if d.Err() == nil && !bytes.Equal(out, canonicalize(src)) {
			t.Errorf("re-encoding differs:\n in %x\nout %x", src, out)
		}
	})
}

// canonicalize re-encodes src through a decoder; for valid input it is the
// canonical form of src.
func canonicalize(src []byte) []byte {
	d := core.NewFieldDecoder(src)
	var out []byte
	for d.Next() {
		out = core.AppendField(out, d.Field(), d.Value())
	}
	return out
}

func TestSchemaRegistryValidates(t *testing.T) {
	var r core.SchemaRegistry
	if err := r.Register(bodySchema()); err != nil {
		t.Fatal(err)
	}
	bad := core.ComponentSchema{ID: 0, Name: "Bad Name", Version: 0, Fields: []core.FieldSchema{
		{ID: 2, Name: "a", Kind: core.KindFloat32, Class: core.Runtime},
		{ID: 1, Name: "a", Kind: 0, Class: 0},
		{ID: 3, Name: "flag", Kind: core.KindBool, Class: core.Authored, HasMin: true},
	}}
	err := r.Register(bad)
	for _, want := range []string{"ID 0", "name must be", "version", "ascending", "used twice", "invalid kind", "invalid persistence class", "cannot have a range"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("error does not mention %q: %v", want, err)
		}
	}
	dup := bodySchema()
	if err := r.Register(dup); !errors.Is(err, core.ErrSchema) {
		t.Errorf("duplicate: %v", err)
	}
	if f, ok := r.Field(bodyID, fHealth); !ok || f.Name != "health" {
		t.Errorf("Field lookup %v %v", f, ok)
	}
	if c, ok := r.ComponentByName("test.body"); !ok || c.ID != bodyID {
		t.Error("ComponentByName")
	}
}

// TestFloat32Limits: a float32 number may be as small or as large as its
// field says, also where the limit has no exact float32, and no further.
func TestFloat32Limits(t *testing.T) {
	for _, lim := range []float64{0.01, 0.05, 0.1, 1.57, 3.1, 1e-6, -0.01} {
		at := float32(lim)
		below, above := math.Nextafter32(at, -10), math.Nextafter32(at, 10)
		for _, k := range []core.ValueKind{core.KindFloat32, core.KindVec3} {
			value := func(x float32) core.Value {
				if k == core.KindFloat32 {
					return core.Float32Value(x)
				}
				return core.Vec3Value([3]float32{x, x, x})
			}
			least := core.FieldSchema{Name: "f", Kind: k, Min: lim, HasMin: true}
			most := core.FieldSchema{Name: "f", Kind: k, Max: lim, HasMax: true}
			if err := errors.Join(least.ValidateValue(value(at)), most.ValidateValue(value(at))); err != nil {
				t.Errorf("limit %g: %v", lim, err)
			}
			if least.ValidateValue(value(below)) == nil || most.ValidateValue(value(above)) == nil {
				t.Errorf("limit %g: a %s past it was accepted", lim, k)
			}
		}
	}
	exact := core.FieldSchema{Name: "f", Kind: core.KindFloat64, Min: 0.01, HasMin: true}
	if exact.ValidateValue(core.Float64Value(float64(float32(0.01)))) == nil {
		t.Error("a float64 below its limit was accepted")
	}
}

// TestFingerprint checks that the fingerprint follows the persisted layout
// only: derived fields, docs, units and ranges do not change it.
// TestIntegerWidth: a value that does not fit the Go field is refused by the
// schema, before anything writes it, and agents can read the limit.
func TestIntegerWidth(t *testing.T) {
	field := func(k core.ValueKind, bits uint8) core.FieldSchema {
		return core.FieldSchema{ID: 1, Name: "n", Kind: k, Class: core.Authored, Bits: bits}
	}
	for _, bits := range []uint8{8, 16, 32} {
		u, i := field(core.KindUint, bits), field(core.KindInt, bits)
		umax, imax := uint64(1)<<bits-1, int64(1)<<(bits-1)-1
		if err := errors.Join(u.ValidateValue(core.UintValue(umax)), i.ValidateValue(core.IntValue(imax)), i.ValidateValue(core.IntValue(-imax-1))); err != nil {
			t.Errorf("%d bits: %v", bits, err)
		}
		if u.ValidateValue(core.UintValue(umax+1)) == nil || i.ValidateValue(core.IntValue(imax+1)) == nil || i.ValidateValue(core.IntValue(-imax-2)) == nil {
			t.Errorf("%d bits: a value that does not fit was accepted", bits)
		}
		for f, want := range map[*core.FieldSchema]string{
			&u: fmt.Sprintf(`"minimum": 0, "maximum": %d`, umax),
			&i: fmt.Sprintf(`"minimum": %d, "maximum": %d`, -imax-1, imax),
		} {
			var reg core.SchemaRegistry
			if err := reg.Register(core.ComponentSchema{ID: 1, Name: "test.n", Version: 1, Fields: []core.FieldSchema{*f}}); err != nil {
				t.Fatal(err)
			}
			out, err := reg.ExportJSONSchema()
			if err != nil {
				t.Fatal(err)
			}
			if text := strings.Join(strings.Fields(string(out)), " "); !strings.Contains(text, want) {
				t.Errorf("%d bits: the export lacks %s:\n%s", bits, want, out)
			}
		}
	}
	wide := field(core.KindUint, 0)
	if err := wide.ValidateValue(core.UintValue(math.MaxUint64)); err != nil {
		t.Error(err)
	}
	for _, f := range []core.FieldSchema{field(core.KindUint, 7), field(core.KindFloat32, 32)} {
		var reg core.SchemaRegistry
		if reg.Register(core.ComponentSchema{ID: 1, Name: "test.n", Version: 1, Fields: []core.FieldSchema{f}}) == nil {
			t.Errorf("a %s field of %d bits was accepted", f.Kind, f.Bits)
		}
	}
}

func TestFingerprint(t *testing.T) {
	base := bodySchema()
	fp := base.Fingerprint()
	same := bodySchema()
	same.Fields[1].Max, same.Fields[0].Unit, same.Doc = 50, "cm", "changed"
	same.Fields[3].Kind = core.KindVec3 // derived
	if same.Fingerprint() != fp {
		t.Error("a non-persisted change moved the fingerprint")
	}
	for name, change := range map[string]func(*core.ComponentSchema){
		"kind":  func(s *core.ComponentSchema) { s.Fields[0].Kind = core.KindVec4 },
		"class": func(s *core.ComponentSchema) { s.Fields[1].Class = core.Authored },
		"name":  func(s *core.ComponentSchema) { s.Fields[2].Name = "label" },
		"drop":  func(s *core.ComponentSchema) { s.Fields = s.Fields[1:] },
	} {
		s := bodySchema()
		change(&s)
		if s.Fingerprint() == fp {
			t.Errorf("changing the %s did not move the fingerprint", name)
		}
	}
}

// TestExportJSONSchema is the M0 exit gate "schema export", at the core
// level: the registry exports as canonical JSON Schema with every
// component, field ID, kind, class, range and unit, matching a golden file.
// The end-to-end form, from schema tags through code generation, is
// TestSchemaExport in tools/schemagen/example.
func TestExportJSONSchema(t *testing.T) {
	var r core.SchemaRegistry
	if err := r.Register(bodySchema()); err != nil {
		t.Fatal(err)
	}
	if err := r.Register(core.ComponentSchema{ID: 9, Name: "test.marker", Version: 2, Fields: []core.FieldSchema{
		{ID: 1, Name: "target", Kind: core.KindUUID, Class: core.Authored},
		{ID: 2, Name: "rotation", Kind: core.KindQuat, Class: core.Authored, Min: -1, Max: 1, HasMin: true, HasMax: true},
		{ID: 3, Name: "count", Kind: core.KindInt, Class: core.Runtime, Min: -3, HasMin: true},
	}}); err != nil {
		t.Fatal(err)
	}
	out, err := r.ExportJSONSchema()
	if err != nil {
		t.Fatal(err)
	}
	again, _ := r.ExportJSONSchema()
	if !bytes.Equal(out, again) {
		t.Fatal("two exports differ")
	}
	var doc struct {
		Schema string `json:"$schema"`
		Defs   map[string]struct {
			ID         uint32 `json:"x-god3-id"`
			Properties map[string]struct {
				Type     string   `json:"type"`
				ID       uint32   `json:"x-god3-id"`
				Class    string   `json:"x-god3-class"`
				Maximum  *float64 `json:"maximum"`
				ReadOnly bool     `json:"readOnly"`
				MaxItems int      `json:"maxItems"`
			} `json:"properties"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatal(err)
	}
	body := doc.Defs["test.body"]
	if doc.Schema != core.JSONSchemaDialect || body.ID != 1 || len(body.Properties) != 5 {
		t.Fatalf("document %+v", doc)
	}
	if h := body.Properties["health"]; h.Type != "number" || h.Class != "runtime" || h.Maximum == nil || *h.Maximum != 100 {
		t.Errorf("health %+v", h)
	}
	if p := body.Properties["position"]; p.Type != "array" || p.MaxItems != 3 {
		t.Errorf("position %+v", p)
	}
	if !body.Properties["world_x"].ReadOnly {
		t.Error("derived field is not readOnly")
	}
	golden(t, filepath.Join("testdata", "schema_export.json"), out)
}

// golden compares got with a golden file, or rewrites it under -update.
func golden(t *testing.T, path string, got []byte) {
	t.Helper()
	if *update {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with -update to create it)", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s differs from the output (run with -update to accept):\n%s", path, got)
	}
}

func TestCodeOf(t *testing.T) {
	if core.CodeOf(nil) != "" || core.CodeOf(errors.New("x")) != core.CodeInternal {
		t.Error("nil or uncoded error")
	}
	wrapped := errors.Join(errors.New("a"), core.Codef(core.CodeBusy, "lease held"))
	if core.CodeOf(wrapped) != core.CodeBusy {
		t.Error("code through Join")
	}
}

// TestSupervise checks the service policy: Restart re-runs a failing or
// panicking service up to its limit, FailFast reports at once, and a
// cancelled service is not restarted.
func TestSupervise(t *testing.T) {
	var failures atomic.Int32
	g := core.NewTaskGroup(context.Background(), "svc", func(*core.TaskError) { failures.Add(1) })
	var runs, restarts atomic.Int32
	done := make(chan struct{})
	err := core.Supervise(g, core.ServiceConfig{Name: "flaky", Policy: core.Restart, MaxRestarts: 2,
		OnRestart: func(int, error) { restarts.Add(1) }},
		func(context.Context) error {
			if runs.Add(1) == 1 {
				panic("first run panics")
			}
			if runs.Load() == 2 {
				return errors.New("second run fails")
			}
			close(done)
			return nil
		})
	if err != nil {
		t.Fatal(err)
	}
	<-done
	var ffRuns atomic.Int32
	if err := core.Supervise(g, core.ServiceConfig{Name: "strict"}, func(context.Context) error {
		ffRuns.Add(1)
		return errors.New("fails")
	}); err != nil {
		t.Fatal(err)
	}
	var cancelRuns atomic.Int32
	if err := core.Supervise(g, core.ServiceConfig{Name: "long", Policy: core.Restart}, func(ctx context.Context) error {
		cancelRuns.Add(1)
		<-ctx.Done()
		return ctx.Err()
	}); err != nil {
		t.Fatal(err)
	}
	shutdownErr := g.Shutdown(5 * time.Second)
	if runs.Load() != 3 || restarts.Load() != 2 {
		t.Errorf("restart service: %d runs, %d restarts; want 3, 2", runs.Load(), restarts.Load())
	}
	if ffRuns.Load() != 1 || failures.Load() != 1 || shutdownErr == nil {
		t.Errorf("fail-fast service: %d runs, %d failures, shutdown %v", ffRuns.Load(), failures.Load(), shutdownErr)
	}
	if cancelRuns.Load() != 1 {
		t.Errorf("cancelled service ran %d times", cancelRuns.Load())
	}
}
