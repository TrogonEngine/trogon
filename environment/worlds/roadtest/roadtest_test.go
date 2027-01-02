package roadtest

import (
	"fmt"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/worlds"
	"github.com/trogonengine/trogon/testing/playtest"
)

func project(t *testing.T, edit func(*worlds.RoadConfig), workers int) Project {
	t.Helper()
	tr, err := worlds.New(worlds.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	c := worlds.DefaultRoadConfig()
	c.Authored = map[string]procedural.Cell{"tower": {X: 0, Z: 40}}
	if edit != nil {
		edit(&c)
	}
	g, err := tr.Roads(c)
	if err != nil {
		t.Fatal(err)
	}
	return Project{Roads: g, Workers: workers}
}

func run(t *testing.T, p Project, data string) playtest.Case {
	t.Helper()
	c, _, err := p.Suite().RunData(t.Context(), "x", []byte(data))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// The checked-in scenarios walk to every landmark and agree on ticks and
// hashes whatever the worker count.
func TestScenariosReachLandmarks(t *testing.T) {
	names, err := playtest.Files("testdata/scenarios")
	if err != nil {
		t.Fatal(err)
	}
	var want []playtest.Case
	for _, workers := range []int{1, 8} {
		var got []playtest.Case
		err := project(t, nil, workers).Suite().Run(t.Context(), "testdata/scenarios", names, func(c playtest.Case, _ *playtest.Fault) {
			got = append(got, c)
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range got {
			if c.Failure != "" || c.Tick == 0 || c.Hash == "" || c.Step == 0 {
				t.Fatalf("%d workers: %+v", workers, c)
			}
		}
		if want != nil && fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatalf("%d workers changed the cases:\n%v\n%v", workers, got, want)
		}
		want = got
	}
}

// A seed whose authored landmark is out of reach fails the scenario with
// the generator's diagnostic: seed, blocked cell and rule.
func TestUnreachableSeedFailsScenario(t *testing.T) {
	p := project(t, func(c *worlds.RoadConfig) {
		c.Authored = map[string]procedural.Cell{"lake": {X: -4, Z: -57}}
	}, 0)
	c := run(t, p, `{"seed":3,"steps":[{"action":"walk","target":"lake"}]}`)
	for _, want := range []string{"seed 3:", "cell -4,-62", "rule water"} {
		if !strings.Contains(c.Failure, want) {
			t.Fatalf("failure %q does not name %q", c.Failure, want)
		}
	}
	if c.Seed != 3 || c.Step != 0 {
		t.Fatalf("%+v", c)
	}
}

func TestPredicateFailureNamesStep(t *testing.T) {
	c := run(t, project(t, nil, 0), `{"seed":4,"steps":[
		{"action":"walk","target":"landmark/0","expect":{"predicate":"at","target":"landmark/0"}},
		{"action":"walk","target":"landmark/1","expect":{"predicate":"at","target":"hub"}}]}`)
	if c.Failure == "" || c.Step != 2 || c.Predicate != "at" || c.Previous != "walk" || c.Tick == 0 {
		t.Fatalf("%+v", c)
	}
}

func TestParseRejects(t *testing.T) {
	p := project(t, nil, 0)
	for _, data := range []string{
		`{"seed":1,"steps":[]}`,
		`{"seed":1,"steps":[{"action":"fly","target":"hub"}]}`,
		`{"seed":1,"steps":[{"action":"walk","target":"castle"}]}`,
		`{"seed":1,"steps":[{"action":"walk","target":"hub","expect":{"predicate":"near","target":"hub"}}]}`,
		`{"seed":1,"steps":[{"action":"walk","target":"hub"}],"extra":1}`,
		`{"seed":1,"steps":[{"action":"walk","target":"hub"}]} {}`,
	} {
		if _, err := p.Parse(strings.NewReader(data)); err == nil {
			t.Errorf("accepted %s", data)
		}
	}
}
