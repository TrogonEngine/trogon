package placement

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/design/placement/tool"
)

func TestGoRunner(t *testing.T) {
	src := sources{"main.go": []byte(`package main
import "github.com/trogonengine/trogon/authoring/editor/design/placement/tool"
func main() {
 tool.Run(func(b *tool.Builder) {
  b.Place("box",step(b.Number("n",1,0,10)),0,0)
 })
}`), "step.go": []byte("package main\nfunc step(n float64) float64 { return n*2 }")}
	t.Setenv("GOWORK", "/missing/go.work")
	t.Setenv("GOFLAGS", "-invalid-flag")
	r, err := src.run(t.Context(), tool.Inputs{"n": 3.0})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Objects) != 1 || r.Objects[0].Position[0] != 6 {
		t.Fatal(r)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := src.run(ctx, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestGoFailures(t *testing.T) {
	for _, test := range []struct{ body, want string }{
		{"missing()", "undefined: missing"},
		{`panic("stop")`, "panic: stop"},
		{`print("oops")`, "invalid placement output"},
		{"for {}", "context deadline exceeded"},
	} {
		src := sources{"main.go": []byte("package main\nfunc main(){" + test.body + "}")}
		result, err := src.run(t.Context(), nil)
		if err == nil || !strings.Contains(err.Error(), test.want) || result != nil {
			t.Errorf("%q: got %v, %v", test.body, result, err)
		}
	}
}
