package review

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/trogonengine/trogon/authoring/agents/proposal"
	"github.com/trogonengine/trogon/authoring/editor/workspace/merge"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Entity IDs in testdata. Every fixture is base.scene with one edit.
const (
	door = "605d5733-5305-8f06-ac0d-941349190ef3"
	lamp = "1faee284-1ae1-86cb-b362-d299c4288579"
)

const doorPosition = "/entities/" + door + "/components/world.transform/position"

type noNetwork struct{}

func (noNetwork) RoundTrip(*http.Request) (*http.Response, error) {
	panic("review tests must not make network requests")
}

// No test reaches a provider: hide any installed CLI and fail on HTTP.
func TestMain(m *testing.M) {
	os.Setenv("PATH", "")
	http.DefaultTransport = noNetwork{}
	os.Exit(m.Run())
}

func TestNoNetworkImports(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range f.Imports {
			path, _ := strconv.Unquote(imp.Path.Value)
			if path == "net" || strings.HasPrefix(path, "net/") || path == "crypto/tls" || path == "os/exec" {
				t.Errorf("%s imports %s", name, path)
			}
		}
	}
}

var epoch = time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)

// clock advances one second per reading.
type clock struct {
	mu sync.Mutex
	n  int
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.n++
	return epoch.Add(time.Duration(c.n) * time.Second)
}

func fixture(t testing.TB, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name+".scene"))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// open returns a desk on base.scene and its digest.
func open(t testing.TB) (*Desk, string) {
	t.Helper()
	types := world.NewTypes()
	for _, ct := range world.EngineTypes() {
		if err := types.Add(ct); err != nil {
			t.Fatal(err)
		}
	}
	c := &clock{}
	d, err := New(types, fixture(t, "base"), c.now)
	if err != nil {
		t.Fatal(err)
	}
	_, digest := d.Scene()
	return d, digest
}

func propose(t testing.TB, d *Desk, author, file, base string) Proposal {
	t.Helper()
	p, err := d.Propose(author, "Edit from "+file, base, fixture(t, file))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func approve(t testing.TB, d *Desk, p Proposal) {
	t.Helper()
	if err := d.Approve("reviewer", p.ID, proposal.Approval{Digest: p.Digest}); err != nil {
		t.Fatal(err)
	}
}

func apply(t testing.TB, d *Desk, p Proposal) {
	t.Helper()
	approve(t, d, p)
	if _, err := d.Apply("reviewer", p.ID); err != nil {
		t.Fatal(err)
	}
}

func get(t testing.TB, d *Desk, id string) Proposal {
	t.Helper()
	p, err := d.Proposal(id)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// field returns a compact component field from the desk's scene.
func field(t testing.TB, d *Desk, entity, component, name string) string {
	t.Helper()
	data, _ := d.Scene()
	var doc world.Document
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	for _, e := range doc.Entities {
		if e.ID == entity {
			var fields map[string]jsontext.Value
			if err := json.Unmarshal(e.Components[component], &fields); err != nil {
				t.Fatal(err)
			}
			v := fields[name].Clone()
			if err := v.Compact(); err != nil {
				t.Fatal(err)
			}
			return string(v)
		}
	}
	t.Fatalf("no entity %s", entity)
	return ""
}

// unchanged fails if the scene is no longer want.
func unchanged(t testing.TB, d *Desk, want []byte) {
	t.Helper()
	if got, _ := d.Scene(); !bytes.Equal(got, want) {
		t.Fatalf("scene changed:\n%s", got)
	}
}

// Two authors propose against the same digest. Once the first is applied,
// the second is stale: its approval is void and applying it is refused
// without touching the scene.
func TestStaleProposalCannotOverwrite(t *testing.T) {
	d, base := open(t)
	a := propose(t, d, "alice", "alice-door", base)
	b := propose(t, d, "bob", "bob-door", base)
	approve(t, d, a)
	approve(t, d, b)
	if _, err := d.Apply("reviewer", a.ID); err != nil {
		t.Fatal(err)
	}
	after, digest := d.Scene()
	if digest != a.Result || field(t, d, door, "world.transform", "position") != "[1,0,0]" {
		t.Fatal("first proposal not applied")
	}
	if p := get(t, d, b.ID); !p.Stale || p.Status != Open {
		t.Fatalf("second proposal should be stale and unapproved: %+v", p)
	}
	if _, err := d.Apply("reviewer", b.ID); !errors.Is(err, ErrStale) {
		t.Fatalf("stale apply: %v", err)
	}
	if err := d.Approve("reviewer", b.ID, proposal.Approval{Digest: b.Digest}); !errors.Is(err, ErrStale) {
		t.Fatalf("stale approve: %v", err)
	}
	if _, err := d.Apply("reviewer", b.ID); !errors.Is(err, ErrStale) {
		t.Fatalf("stale apply after approve: %v", err)
	}
	unchanged(t, d, after)

	// A client that reconnects with a proposal on the old digest is stale
	// from the start.
	late := propose(t, d, "bob", "bob-lamp", base)
	if !late.Stale {
		t.Fatal("proposal on an old digest is not stale")
	}
	if _, err := d.Apply("reviewer", late.ID); !errors.Is(err, ErrStale) {
		t.Fatalf("late apply: %v", err)
	}
	unchanged(t, d, after)
}

// Comparing a stale proposal merges it into the new scene: the diff shows
// only the proposal's own changes and the rebased version has a new digest
// that must be approved again.
func TestCompareRebasesOntoCurrentScene(t *testing.T) {
	d, base := open(t)
	a := propose(t, d, "alice", "alice-door", base)
	b := propose(t, d, "bob", "bob-lamp", base)
	apply(t, d, a)
	_, current := d.Scene()

	c, err := d.Compare("reviewer", b.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.Stale || c.Base != current || c.Digest == b.Digest || c.Result == b.Result || len(c.Conflicts) != 0 {
		t.Fatalf("comparison not rebased: %+v", c)
	}
	want := []Change{
		{"/entities/" + lamp + "/components/world.name/text", jsontext.Value(`"Lamp"`), jsontext.Value(`"Hall lamp"`)},
		{"/entities/" + lamp + "/components/world.transform/position", jsontext.Value(`[2,0,0]`), jsontext.Value(`[2,3,0]`)},
	}
	if !reflect.DeepEqual(c.Changes, want) || !reflect.DeepEqual(b.Changes, want) {
		t.Fatalf("changes %+v, proposed %+v", c.Changes, b.Changes)
	}
	if err := d.Approve("reviewer", b.ID, proposal.Approval{Digest: b.Digest}); err == nil {
		t.Fatal("approved the old digest")
	}
	apply(t, d, c)
	if field(t, d, door, "world.transform", "position") != "[1,0,0]" ||
		field(t, d, lamp, "world.transform", "position") != "[2,3,0]" ||
		field(t, d, lamp, "world.name", "text") != `"Hall lamp"` {
		t.Fatal("rebased apply lost a change")
	}
}

func TestUnresolvedComparisonRevokesApproval(t *testing.T) {
	d, base := open(t)
	a := propose(t, d, "alice", "alice-door", base)
	edit := bytes.Replace(fixture(t, "bob-door"), []byte("Lamp"), []byte("Red Lamp"), 1)
	b, err := d.Propose("bob", "door and lamp", base, edit)
	if err != nil {
		t.Fatal(err)
	}
	apply(t, d, a)
	resolved, err := d.Compare("reviewer", b.ID, map[string]merge.Side{doorPosition: merge.Ours})
	if err != nil {
		t.Fatal(err)
	}
	approve(t, d, resolved)
	unresolved, err := d.Compare("reviewer", b.ID, nil)
	if err != nil || len(unresolved.Conflicts) != 1 || unresolved.Digest != resolved.Digest || unresolved.Status != Open {
		t.Fatal(unresolved, err)
	}
	if _, err := d.Apply("reviewer", b.ID); err == nil {
		t.Fatal("applied an unresolved comparison")
	}
}

// When both proposals change the same field, the comparison lists the base
// and both candidate values. It cannot be approved until the reviewer
// picks one.
func TestCompareListsBothCandidates(t *testing.T) {
	for _, side := range []merge.Side{merge.Theirs, merge.Ours} {
		t.Run(string(side), func(t *testing.T) {
			d, base := open(t)
			a := propose(t, d, "alice", "alice-door", base)
			b := propose(t, d, "bob", "bob-door", base)
			apply(t, d, a)
			after, _ := d.Scene()

			c, err := d.Compare("reviewer", b.ID, nil)
			if err != nil {
				t.Fatal(err)
			}
			want := []Conflict{{doorPosition, "different values", jsontext.Value(`[0,0,0]`), jsontext.Value(`[1,0,0]`), jsontext.Value(`[4,0,0]`)}}
			if !reflect.DeepEqual(c.Conflicts, want) {
				t.Fatalf("conflicts %+v", c.Conflicts)
			}
			if err := d.Approve("reviewer", b.ID, proposal.Approval{Digest: c.Digest}); err == nil || !strings.Contains(err.Error(), "resolve 1 conflicts") {
				t.Fatalf("approved with conflicts: %v", err)
			}
			unchanged(t, d, after)

			r, err := d.Compare("reviewer", b.ID, map[string]merge.Side{doorPosition: side})
			if err != nil {
				t.Fatal(err)
			}
			if len(r.Conflicts) != 0 || (side == merge.Theirs) == (r.Digest == c.Digest) {
				t.Fatalf("resolution: %+v", r)
			}
			if side == merge.Ours {
				// Keeping the current value leaves nothing to apply.
				if len(r.Changes) != 0 {
					t.Fatalf("changes %+v", r.Changes)
				}
				if err := d.Approve("reviewer", b.ID, proposal.Approval{Digest: r.Digest}); err == nil || !strings.Contains(err.Error(), "no changes left") {
					t.Fatalf("approved an empty proposal: %v", err)
				}
				unchanged(t, d, after)
				return
			}
			if !reflect.DeepEqual(r.Changes, []Change{{doorPosition, jsontext.Value(`[1,0,0]`), jsontext.Value(`[4,0,0]`)}}) {
				t.Fatalf("changes %+v", r.Changes)
			}
			apply(t, d, r)
			if field(t, d, door, "world.transform", "position") != "[4,0,0]" {
				t.Fatal("chosen value not applied")
			}
		})
	}
}

// Cancelling a proposal, stale or not, leaves the scene byte for byte and
// is recorded. A cancelled proposal cannot come back.
func TestCancelLeavesSceneUntouched(t *testing.T) {
	d, base := open(t)
	a := propose(t, d, "alice", "alice-door", base)
	b := propose(t, d, "bob", "bob-door", base)
	approve(t, d, b)
	apply(t, d, a)
	before, digest := d.Scene()

	if err := d.Cancel("bob", b.ID); err != nil {
		t.Fatal(err)
	}
	unchanged(t, d, before)
	last := d.Audit()[len(d.Audit())-1]
	if last.Step != StepCancel || last.Proposal != b.ID || last.Author != "bob" || last.Actor != "bob" || last.Scene != digest || last.Base != base {
		t.Fatalf("cancel event %+v", last)
	}
	if p := get(t, d, b.ID); p.Status != Cancelled || p.Stale {
		t.Fatalf("cancelled proposal %+v", p)
	}
	for name, err := range map[string]error{
		"approve": d.Approve("reviewer", b.ID, proposal.Approval{Digest: b.Digest}),
		"apply":   func() error { _, err := d.Apply("reviewer", b.ID); return err }(),
		"compare": func() error { _, err := d.Compare("reviewer", b.ID, nil); return err }(),
		"cancel":  d.Cancel("bob", b.ID),
	} {
		if err == nil || !strings.Contains(err.Error(), "is cancelled") {
			t.Errorf("%s after cancel: %v", name, err)
		}
	}
	if err := d.Cancel("alice", a.ID); err == nil || !strings.Contains(err.Error(), "undo") {
		t.Fatalf("cancelled an applied proposal: %v", err)
	}
	unchanged(t, d, before)
}

// Undo reverts only the named author's change, even when another author's
// change was applied after it.
func TestUndoIsPerAuthor(t *testing.T) {
	d, base := open(t)
	b := propose(t, d, "bob", "bob-lamp", base)
	a := propose(t, d, "alice", "alice-door", base)
	apply(t, d, b)
	ra, err := d.Compare("reviewer", a.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	apply(t, d, ra)

	u, err := d.Undo("bob", "bob")
	if err != nil {
		t.Fatal(err)
	}
	if u.ID != b.ID || u.Status != Undone {
		t.Fatalf("undid %+v", u)
	}
	if field(t, d, door, "world.transform", "position") != "[1,0,0]" {
		t.Fatal("undoing bob reverted alice's door")
	}
	if field(t, d, lamp, "world.transform", "position") != "[2,0,0]" || field(t, d, lamp, "world.name", "text") != `"Lamp"` {
		t.Fatal("bob's lamp edit is still there")
	}
	if p := get(t, d, a.ID); p.Status != Applied {
		t.Fatalf("alice's proposal is %s", p.Status)
	}
	if _, err := d.Undo("bob", "bob"); err == nil || !strings.Contains(err.Error(), "no applied proposal") {
		t.Fatalf("second undo: %v", err)
	}
	if _, err := d.Undo("alice", "alice"); err != nil {
		t.Fatal(err)
	}
	if _, digest := d.Scene(); digest != base {
		t.Fatal("undoing both authors did not restore the base scene")
	}
}

// Undo refuses, naming the field and the later change, when another author
// changed the same field afterwards. Undoing in reverse order works.
func TestUndoRefusesOverlap(t *testing.T) {
	d, base := open(t)
	b := propose(t, d, "bob", "bob-door", base)
	a := propose(t, d, "alice", "alice-door", base)
	apply(t, d, b)
	ra, err := d.Compare("reviewer", a.ID, map[string]merge.Side{doorPosition: merge.Theirs})
	if err != nil {
		t.Fatal(err)
	}
	apply(t, d, ra)
	before, digest := d.Scene()

	_, err = d.Undo("bob", "bob")
	if !errors.Is(err, ErrOverlap) {
		t.Fatalf("overlapping undo: %v", err)
	}
	for _, want := range []string{"cannot undo " + b.ID + " by bob", doorPosition, "apply of " + a.ID + " by alice"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("reason %q lacks %q", err, want)
		}
	}
	unchanged(t, d, before)
	if p := get(t, d, b.ID); p.Status != Applied {
		t.Fatalf("bob's proposal is %s", p.Status)
	}
	last := d.Audit()[len(d.Audit())-1]
	if last.Step != StepRefuse || last.Proposal != b.ID || last.Scene != digest || last.Detail != err.Error() {
		t.Fatalf("refusal event %+v", last)
	}

	if _, err := d.Undo("alice", "alice"); err != nil {
		t.Fatal(err)
	}
	if field(t, d, door, "world.transform", "position") != "[4,0,0]" {
		t.Fatal("undoing alice did not restore bob's door")
	}
	if _, err := d.Undo("bob", "bob"); err != nil {
		t.Fatal(err)
	}
	if _, digest := d.Scene(); digest != base {
		t.Fatal("scene not restored")
	}
}

// Every step is appended with its author, actor, digests and the injected
// time. Earlier events never change.
func TestAuditTrail(t *testing.T) {
	d, base := open(t)
	a := propose(t, d, "alice", "alice-door", base)
	b := propose(t, d, "bob", "bob-lamp", base)
	c := propose(t, d, "bob", "bob-door", base)
	approve(t, d, a)
	if _, err := d.Apply("reviewer", a.ID); err != nil {
		t.Fatal(err)
	}
	_, afterA := d.Scene()
	early := d.Audit()
	if _, err := d.Apply("reviewer", b.ID); err == nil {
		t.Fatal("applied a stale proposal")
	}
	rb, err := d.Compare("reviewer", b.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	apply(t, d, rb)
	_, afterB := d.Scene()
	if err := d.Cancel("bob", c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Undo("alice", "alice"); err != nil {
		t.Fatal(err)
	}
	_, final := d.Scene()

	type row struct {
		step                Step
		proposal, author    string
		actor               string
		base, result, scene string
	}
	want := []row{
		{StepPropose, a.ID, "alice", "alice", base, a.Result, base},
		{StepPropose, b.ID, "bob", "bob", base, b.Result, base},
		{StepPropose, c.ID, "bob", "bob", base, c.Result, base},
		{StepApprove, a.ID, "alice", "reviewer", base, a.Result, base},
		{StepApply, a.ID, "alice", "reviewer", base, afterA, afterA},
		{StepStale, b.ID, "bob", "", base, b.Result, afterA},
		{StepStale, c.ID, "bob", "", base, c.Result, afterA},
		{StepRefuse, b.ID, "bob", "reviewer", base, b.Result, afterA},
		{StepCompare, b.ID, "bob", "reviewer", afterA, afterB, afterA},
		{StepApprove, b.ID, "bob", "reviewer", afterA, afterB, afterA},
		{StepApply, b.ID, "bob", "reviewer", afterA, afterB, afterB},
		{StepCancel, c.ID, "bob", "bob", base, c.Result, afterB},
		{StepUndo, a.ID, "alice", "alice", afterB, final, final},
	}
	got := d.Audit()
	if len(got) != len(want) {
		for _, e := range got {
			t.Log(e.Step, e.Proposal, e.Detail)
		}
		t.Fatalf("%d events, want %d", len(got), len(want))
	}
	for i, e := range got {
		w := want[i]
		if (row{e.Step, e.Proposal, e.Author, e.Actor, e.Base, e.Result, e.Scene}) != w {
			t.Errorf("event %d: got %v %s %s %s base %.8s result %.8s scene %.8s, want %+v", i+1, e.Step, e.Proposal, e.Author, e.Actor, e.Base, e.Result, e.Scene, w)
		}
		if e.Seq != i+1 || !e.Time.Equal(epoch.Add(time.Duration(i+1)*time.Second)) {
			t.Errorf("event %d: seq %d at %v", i+1, e.Seq, e.Time)
		}
		if e.Digest == "" {
			t.Errorf("event %d has no proposal digest", i+1)
		}
	}
	if got[8].Digest != rb.Digest || got[0].Digest != a.Digest {
		t.Error("events do not name the digest they concern")
	}
	if !slices.Equal(got[:len(early)], early) {
		t.Fatal("earlier events changed")
	}
	early[0].Step = "tampered"
	if d.Audit()[0].Step != StepPropose {
		t.Fatal("audit copy aliases the trail")
	}
}

// Many authors race to apply proposals on the same digest. Exactly one
// wins and every other is refused as stale.
func TestConcurrentApplyOnlyOneWins(t *testing.T) {
	d, base := open(t)
	const authors = 8
	scene := string(fixture(t, "base"))
	errs := make([]error, authors)
	results := make([]string, authors)
	var wg sync.WaitGroup
	for i := range authors {
		wg.Go(func() {
			edited := strings.Replace(scene, "\"position\": [0, 0, 0]", fmt.Sprintf("\"position\": [%d, 0, 0]", i+1), 1)
			p, err := d.Propose(fmt.Sprintf("agent-%d", i), "Move the door", base, []byte(edited))
			if err != nil {
				errs[i] = err
				return
			}
			results[i] = p.Result
			if err = d.Approve(p.Author, p.ID, proposal.Approval{Digest: p.Digest}); err == nil {
				_, err = d.Apply(p.Author, p.ID)
			}
			errs[i] = err
		})
	}
	wg.Wait()
	won := -1
	for i, err := range errs {
		switch {
		case err == nil && won < 0:
			won = i
		case err == nil:
			t.Fatal("two stale-free applies")
		case !errors.Is(err, ErrStale):
			t.Fatalf("agent-%d: %v", i, err)
		}
	}
	if _, digest := d.Scene(); won < 0 || digest != results[won] {
		t.Fatal("scene is not the winner's result")
	}
}

func TestProposeValidation(t *testing.T) {
	d, base := open(t)
	compact := fixture(t, "base")
	v := jsontext.Value(compact)
	if err := v.Compact(); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		author, title, base string
		scene               []byte
		want                string
	}{
		"unknown base": {"alice", "Move", strings.Repeat("0", 64), fixture(t, "alice-door"), "unknown base"},
		"no changes":   {"alice", "Move", base, v, "no changes"},
		"invalid":      {"alice", "Move", base, []byte(`{"schema_version":1,"entities":[{"id":"x"}]}`), "edited scene"},
		"no author":    {" ", "Move", base, fixture(t, "alice-door"), "author"},
		"long title":   {"alice", strings.Repeat("x", 65), base, fixture(t, "alice-door"), "title"},
		"control":      {"alice‮", "Move", base, fixture(t, "alice-door"), "author"},
	} {
		if _, err := d.Propose(tc.author, tc.title, tc.base, tc.scene); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(d.Audit()) != 0 {
		t.Fatal("rejected proposals were recorded")
	}
	if _, err := d.Proposal("p1"); err == nil {
		t.Fatal("rejected proposal is listed")
	}
}

func TestApplyNeedsApproval(t *testing.T) {
	d, base := open(t)
	a := propose(t, d, "alice", "alice-door", base)
	if _, err := d.Apply("alice", a.ID); err == nil || !strings.Contains(err.Error(), "approve") {
		t.Fatalf("applied without approval: %v", err)
	}
	for _, digest := range []string{"", strings.ToUpper(a.Digest), a.Result} {
		if err := d.Approve("reviewer", a.ID, proposal.Approval{Digest: digest}); err == nil {
			t.Errorf("approved digest %q", digest)
		}
	}
	if _, digest := d.Scene(); digest != base {
		t.Fatal("scene changed")
	}
}

// An added entity shows as one change and undo removes only that entity.
// Undo refuses while a later change edits the added entity.
func TestUndoAddedEntity(t *testing.T) {
	const crate = "5839bc62-ac0c-8353-98f6-9a0a032e49a7"
	d, base := open(t)
	c := propose(t, d, "carol", "carol-crate", base)
	if len(c.Changes) != 1 || c.Changes[0].Path != "/entities/"+crate || c.Changes[0].Before != nil ||
		!strings.Contains(string(c.Changes[0].After), `"Crate"`) {
		t.Fatalf("changes %+v", c.Changes)
	}
	a := propose(t, d, "alice", "alice-door", base)
	apply(t, d, c)
	ra, err := d.Compare("reviewer", a.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	apply(t, d, ra)
	scene, _ := d.Scene()
	moved := strings.Replace(string(scene), `"position": [0, 0, 3]`, `"position": [0, 1, 3]`, 1)
	_, now := d.Scene()
	m, err := d.Propose("alice", "Lift the crate", now, []byte(moved))
	if err != nil {
		t.Fatal(err)
	}
	apply(t, d, m)
	if _, err := d.Undo("carol", "carol"); !errors.Is(err, ErrOverlap) || !strings.Contains(err.Error(), "/entities/"+crate) {
		t.Fatalf("undo under a later edit: %v", err)
	}
	if _, err := d.Undo("alice", "alice"); err != nil {
		t.Fatal(err)
	}
	u, err := d.Undo("carol", "carol")
	if err != nil {
		t.Fatal(err)
	}
	if u.ID != c.ID {
		t.Fatalf("undid %s", u.ID)
	}
	data, _ := d.Scene()
	if bytes.Contains(data, []byte(crate)) || field(t, d, door, "world.transform", "position") != "[1,0,0]" {
		t.Fatalf("undo removed the wrong thing:\n%s", data)
	}
}

func TestUnknownProposal(t *testing.T) {
	d, _ := open(t)
	if _, err := New(nil, fixture(t, "base"), nil); err == nil {
		t.Error("opened without types")
	}
	for name, err := range map[string]error{
		"proposal": func() error { _, err := d.Proposal("p9"); return err }(),
		"compare":  func() error { _, err := d.Compare("reviewer", "p9", nil); return err }(),
		"approve":  d.Approve("reviewer", "p9", proposal.Approval{Digest: "x"}),
		"apply":    func() error { _, err := d.Apply("reviewer", "p9"); return err }(),
		"cancel":   d.Cancel("reviewer", "p9"),
	} {
		if err == nil || !strings.Contains(err.Error(), "unknown proposal") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(d.Audit()) != 0 {
		t.Fatal("recorded steps on an unknown proposal")
	}
}
