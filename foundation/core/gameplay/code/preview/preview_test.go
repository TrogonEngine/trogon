package preview_test

import (
	"bytes"
	"reflect"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/gameplay"
	"github.com/trogonengine/trogon/foundation/core/gameplay/code"
	"github.com/trogonengine/trogon/foundation/core/gameplay/code/preview"
)

func TestRoundTrip(t *testing.T) {
	s := code.New("Hall")
	e := s.Entity("Lamp").PointLight(1, 5).Do(code.If(code.Signal(3), code.Light(0)))
	s.Entity("Floor")
	check := s.Test("Off")
	check.At(1).Signal(e, 3).Flag(e, false).Intensity(e, 0).Sent(e).Received(e, 3).Pending(e)
	check.At(2).Received(e).Position(e, code.X, 0).Position(e, code.Y, 0).Position(e, code.Z, 0)
	s.Test("Mismatch").At(1).Flag(e, true)
	var buf bytes.Buffer
	if err := preview.Write(&buf, s); err != nil {
		t.Fatal(err)
	}
	if _, err := preview.Read(bytes.NewReader(buf.Bytes()[:buf.Len()-1])); err == nil {
		t.Fatal("accepted truncated stream")
	}
	p, err := preview.Read(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(s.Tests(), p.Tests) || p.Name != s.Name() || p.Store.Len() != 2 || len(p.Locations[e.ID()]) != 2 {
		t.Fatalf("lost preview data: %+v", p)
	}
	obj, _ := p.Store.Lookup(e.ID())
	if name := p.Store.ID(obj); name != e.ID() {
		t.Fatal(name)
	}
	if _, err := gameplay.Mermaid(p.Store); err != nil {
		t.Fatal(err)
	}
	run, err := p.Tests[0].Start(p.Store)
	if err != nil {
		t.Fatal(err)
	}
	for !run.Done() {
		if err := run.Step(p.Store); err != nil {
			t.Fatal(err)
		}
	}
	if run.Report.Passed != 9 || run.Report.Failed != 0 {
		t.Fatal(run.Report)
	}
}

func TestInvalidScene(t *testing.T) {
	s := code.New("Bad")
	s.Entity("Switch").Do(code.Send(99))
	for _, scene := range []*code.Scene{nil, s} {
		var buf bytes.Buffer
		if err := preview.Write(&buf, scene); err == nil || buf.Len() != 0 {
			t.Fatal("published incomplete code")
		}
	}
}
