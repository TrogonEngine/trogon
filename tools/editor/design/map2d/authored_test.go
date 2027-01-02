package map2d

import (
	"slices"
	"testing"
)

func TestAuthoredRoute(t *testing.T) {
	r, err := parseRoute([]byte(`{"holds":[{"input":"left+jump","ticks":17},{"input":"wait","ticks":20}]}`))
	if err != nil || !slices.Equal(r, Route{{17, Left | Jump}, {20, 0}}) {
		t.Fatal(r, err)
	}
	for _, bad := range []string{
		`{}`, `{"holds":[]}`, `null`, `{"holds":[null]}`, `{"holds":[{"input":"wait","ticks":1}]}{}`,
		`{"holds":[{"input":"jump","ticks":0}]}`, `{"holds":[{"input":"jump","ticks":-1}]}`,
		`{"holds":[{"input":"up","ticks":1}]}`, `{"holds":[{"ticks":1}]}`, `{"holds":[{"input":"jump","tick":1}]}`,
		`{"holds":[{"input":"wait","ticks":36000},{"input":"left","ticks":1}]}`,
	} {
		if _, err := parseRoute([]byte(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	for _, r := range []Route{{{1, Left | Right}}, {{1, 255}}, make(Route, MaxHolds+1)} {
		if r.validate() == nil {
			t.Errorf("accepted invalid route %v", r)
		}
	}
}
