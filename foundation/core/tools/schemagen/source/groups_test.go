package source

import (
	"strings"
	"testing"
	"testing/fstest"
)

func TestInvalidGroups(t *testing.T) {
	for _, tc := range []struct{ typ, tag, want string }{
		{"[2]Step", "id=1,group=step,stride=1", "exceeds stride"},
		{"[2]Step", "id=4294967294,group=step,stride=10", "overflow"},
		{"Sequence", "id=1,group=step", "recursive"},
		{"[5000000]Step", "id=1,group=step,stride=10", "too many fields"},
		{"[]Step", "id=1,group=step,stride=10", "record count"},
		{"Step", "id=1,group=step,stride=10", "only a fixed array"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			data := "package demo\ntype Step struct{ Size int32 `god3:\"id=2,name=size,class=authored\"` }\n" +
				"//god3:component name=game.sequence id=1000001 version=1\ntype Sequence struct{ Items " + tc.typ + " `god3:\"" + tc.tag + "\"` }\n"
			_, err := Parse(fstest.MapFS{"test.go": {Data: []byte(data)}}, "")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}

func TestUnknownDefault(t *testing.T) {
	const src = "package demo\nimport w \"github.com/trogonengine/trogon/foundation/core/contracts/world\"\n" +
		"//god3:component name=game.hero id=1000001 version=1\ntype Hero struct{ Health int32 `god3:\"id=2,name=health,class=authored\"` }\n" +
		"var def = w.Define[Hero](newHero())"
	pkg, err := Parse(fstest.MapFS{"hero.go": {Data: []byte(src)}}, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pkg.Declarations(); err == nil || !strings.Contains(err.Error(), "keyed struct literal") {
		t.Fatal(err)
	}
}
