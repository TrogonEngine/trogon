// Package review lets several authors propose edits to one scene at the
// same time. Each proposal names the scene digest it was written against.
// Applying one changes the scene, so every other proposal on that digest
// becomes stale and cannot be applied until the reviewer compares it with
// the current scene again. Undo is per author and reverts only that
// author's change. Every step goes to an append-only audit trail.
//
// Comparisons use the editor's structural three-way merge, so conflicts
// list the base value and both candidate values.
package review

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/trogonengine/trogon/authoring/agents/proposal"
	"github.com/trogonengine/trogon/authoring/editor/workspace/merge"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

var (
	// ErrStale means the scene changed after the proposal was written or
	// last compared. Compare it again before approving it.
	ErrStale = errors.New("stale proposal")
	// ErrOverlap means a later change touched a field the undo would
	// revert.
	ErrOverlap = errors.New("undo overlaps a later change")
)

// Status is where a proposal is in review.
type Status string

const (
	Open      Status = "open"
	Approved  Status = "approved"
	Applied   Status = "applied"
	Cancelled Status = "cancelled"
	Undone    Status = "undone"
)

// Step names an audit event.
type Step string

const (
	StepPropose Step = "propose"
	StepStale   Step = "stale"
	StepCompare Step = "compare"
	StepApprove Step = "approve"
	StepApply   Step = "apply"
	StepCancel  Step = "cancel"
	StepUndo    Step = "undo"
	StepRefuse  Step = "refuse"
)

// Event is one entry in the audit trail. Base is the scene digest the step
// started from, Result the scene digest it produced or proposes, and Scene
// the digest of the desk's scene after the step. A step that leaves the
// scene alone records the same Scene as the event before it.
type Event struct {
	Seq      int
	Time     time.Time
	Step     Step
	Proposal string
	// Author wrote the proposal. Actor took this step.
	Author string
	Actor  string
	Base   string
	Result string
	Scene  string
	// Digest is the proposal digest the step concerned.
	Digest string
	Detail string
}

// Change is one field-level difference. A nil Before is an addition and a
// nil After a removal. Paths use JSON Pointer escaping, like merge paths.
type Change struct {
	Path          string
	Before, After jsontext.Value
}

// Conflict is a field both the current scene and the proposal changed
// since the proposal's base, to different values.
type Conflict struct {
	Path, Reason            string
	Base, Current, Proposed jsontext.Value
}

// Proposal is a read-only view of one proposal.
type Proposal struct {
	ID     string
	Author string
	Title  string
	Status Status
	// Base is the scene digest the comparison is against. Result is the
	// digest of the scene the proposal would produce.
	Base, Result string
	// Stale is set when the scene no longer has the Base digest.
	Stale bool
	// Digest identifies Base and Result together. Approve it.
	Digest    string
	Changes   []Change
	Conflicts []Conflict
}

type entry struct {
	id, author, title string
	// edit is the author's own base and result. Every comparison merges
	// it into the current scene again.
	edit         [2]string
	base, result string
	digest       string
	changes      []Change
	conflicts    []Conflict
	status       Status
	stale        bool
	// applied is the index in history of this proposal's apply.
	applied int
}

// sceneChange is an apply or an undo.
type sceneChange struct {
	proposal, author string
	step             Step
	before, after    string
	changes          []Change
}

// Desk holds one scene and the proposals against it. It is safe for
// concurrent use. It never writes files. The caller saves Scene().
type Desk struct {
	mu        sync.Mutex
	codec     world.SceneCodec
	now       func() time.Time
	scenes    map[string][]byte
	digest    string
	proposals map[string]*entry
	order     []*entry
	history   []sceneChange
	audit     []Event
}

// New opens a desk on scene. now stamps audit events; nil uses time.Now.
func New(types *world.Types, scene []byte, now func() time.Time) (*Desk, error) {
	if types == nil {
		return nil, errors.New("review needs the scene's component types")
	}
	if now == nil {
		now = time.Now
	}
	d := &Desk{codec: world.CurrentSceneCodec(types), now: now, scenes: map[string][]byte{}, proposals: map[string]*entry{}}
	digest, err := d.store(scene)
	if err != nil {
		return nil, err
	}
	d.digest = digest
	return d, nil
}

// store canonicalizes a scene and keeps it by digest.
func (d *Desk) store(scene []byte) (string, error) {
	sc, err := d.codec.Parse(scene)
	if err != nil {
		return "", err
	}
	data, err := d.codec.Marshal(sc)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	digest := hex.EncodeToString(sum[:])
	if _, ok := d.scenes[digest]; !ok {
		d.scenes[digest] = data
	}
	return digest, nil
}

// Scene returns the current canonical scene and its digest.
func (d *Desk) Scene() ([]byte, string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.scenes[d.digest]), d.digest
}

// Audit returns a copy of the trail. Events are only ever appended.
func (d *Desk) Audit() []Event {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.audit)
}

// Proposal returns a proposal by ID, for example to a client that
// reconnects after another proposal was applied.
func (d *Desk) Proposal(id string) (Proposal, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	e, ok := d.proposals[id]
	if !ok {
		return Proposal{}, fmt.Errorf("unknown proposal %q", id)
	}
	return d.view(e), nil
}

func (d *Desk) view(e *entry) Proposal {
	p := Proposal{ID: e.id, Author: e.author, Title: e.title, Status: e.status, Base: e.base, Result: e.result,
		Stale: e.base != d.digest && (e.status == Open || e.status == Approved), Digest: e.digest}
	for _, c := range e.changes {
		p.Changes = append(p.Changes, Change{c.Path, slices.Clone(c.Before), slices.Clone(c.After)})
	}
	for _, c := range e.conflicts {
		p.Conflicts = append(p.Conflicts, Conflict{c.Path, c.Reason, slices.Clone(c.Base), slices.Clone(c.Current), slices.Clone(c.Proposed)})
	}
	return p
}

func (d *Desk) record(step Step, e *entry, actor, base, result, detail string) {
	ev := Event{Seq: len(d.audit) + 1, Time: d.now(), Step: step, Actor: actor, Base: base, Result: result, Scene: d.digest, Detail: detail}
	if e != nil {
		ev.Proposal, ev.Author, ev.Digest = e.id, e.author, e.digest
	}
	d.audit = append(d.audit, ev)
}

// refuse records a refused step and returns its error.
func (d *Desk) refuse(e *entry, actor string, err error) error {
	d.record(StepRefuse, e, actor, e.base, e.result, err.Error())
	return err
}

func validName(s string) bool {
	if strings.TrimSpace(s) == "" || !utf8.ValidString(s) || utf8.RuneCountInString(s) > 64 {
		return false
	}
	for _, c := range s {
		if !unicode.IsPrint(c) {
			return false
		}
	}
	return true
}

func proposalDigest(base, result string) string {
	sum := sha256.Sum256([]byte(base + "\n" + result))
	return hex.EncodeToString(sum[:])
}

// Propose records an edit by author. base is the digest of the scene the
// author read and edited the scene the author wants. A proposal on an
// older digest is stale as soon as it arrives.
func (d *Desk) Propose(author, title, base string, edited []byte) (Proposal, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !validName(author) || !validName(title) {
		return Proposal{}, errors.New("give a printable one-line author and title of at most 64 characters")
	}
	before, ok := d.scenes[base]
	if !ok {
		return Proposal{}, fmt.Errorf("unknown base scene %q", base)
	}
	result, err := d.store(edited)
	if err != nil {
		return Proposal{}, fmt.Errorf("edited scene: %w", err)
	}
	if result == base {
		return Proposal{}, errors.New("proposal has no changes")
	}
	changes, err := diff(before, d.scenes[result])
	if err != nil {
		return Proposal{}, err
	}
	e := &entry{id: fmt.Sprintf("p%d", len(d.order)+1), author: author, title: title, edit: [2]string{base, result},
		base: base, result: result, digest: proposalDigest(base, result), changes: changes, status: Open}
	d.proposals[e.id] = e
	d.order = append(d.order, e)
	d.record(StepPropose, e, author, base, result, title)
	d.markStale(nil)
	return d.view(e), nil
}

// markStale flags each open proposal whose base is no longer the scene.
// Staleness voids an approval: the reviewer saw a comparison that no
// longer describes what applying would do.
func (d *Desk) markStale(cause *sceneChange) {
	for _, e := range d.order {
		if e.status != Open && e.status != Approved {
			continue
		}
		if e.base == d.digest {
			e.stale = false
			continue
		}
		if e.stale {
			continue
		}
		e.stale = true
		e.status = Open
		detail := fmt.Sprintf("written against %s, scene is %s", short(e.base), short(d.digest))
		if cause != nil {
			detail = fmt.Sprintf("scene changed by %s of %s (%s)", cause.step, cause.proposal, cause.author)
		}
		d.record(StepStale, e, "", e.base, e.result, detail)
	}
}

func short(digest string) string { return digest[:min(12, len(digest))] }

func (d *Desk) lookup(id string, want ...Status) (*entry, error) {
	e, ok := d.proposals[id]
	if !ok {
		return nil, fmt.Errorf("unknown proposal %q", id)
	}
	if !slices.Contains(want, e.status) {
		return e, fmt.Errorf("proposal %s is %s", id, e.status)
	}
	return e, nil
}

// Compare merges the author's edit into the current scene and makes the
// result the proposal's new revision, with a new digest. Fields both
// sides changed are listed as conflicts with both candidate values.
// choices resolves conflicts by path: merge.Ours keeps the current value
// and merge.Theirs takes the proposal's. A proposal with conflicts left
// cannot be approved.
func (d *Desk) Compare(actor, id string, choices map[string]merge.Side) (Proposal, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	e, err := d.lookup(id, Open, Approved)
	if err != nil {
		if e != nil {
			return Proposal{}, d.refuse(e, actor, err)
		}
		return Proposal{}, err
	}
	current := d.scenes[d.digest]
	r, err := merge.SceneWithCodec(d.codec, d.scenes[e.edit[0]], current, d.scenes[e.edit[1]], choices)
	if err != nil {
		return Proposal{}, d.refuse(e, actor, fmt.Errorf("compare %s: %w", id, err))
	}
	result, err := d.store(r.Data)
	if err != nil {
		return Proposal{}, d.refuse(e, actor, fmt.Errorf("compare %s: %w", id, err))
	}
	changes, err := diff(current, d.scenes[result])
	if err != nil {
		return Proposal{}, d.refuse(e, actor, err)
	}
	var conflicts []Conflict
	for _, c := range r.Conflicts {
		conflicts = append(conflicts, Conflict{c.Path, c.Reason, compact(c.Base), compact(c.Ours), compact(c.Theirs)})
	}
	digest := proposalDigest(d.digest, result)
	if e.status == Approved && (digest != e.digest || len(conflicts) > 0) {
		e.status = Open
	}
	e.base, e.result, e.digest, e.changes, e.conflicts, e.stale = d.digest, result, digest, changes, conflicts, false
	d.record(StepCompare, e, actor, e.base, e.result, fmt.Sprintf("%d changes, %d conflicts", len(changes), len(conflicts)))
	return d.view(e), nil
}

// Approve accepts the comparison the reviewer saw, by its digest. It
// refuses a stale proposal, one with conflicts left and one with nothing
// left to change.
func (d *Desk) Approve(actor, id string, a proposal.Approval) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	e, err := d.lookup(id, Open, Approved)
	switch {
	case e == nil:
		return err
	case err != nil:
	case e.base != d.digest:
		err = fmt.Errorf("%w: %s was written against %s but the scene is %s; compare it again", ErrStale, id, short(e.base), short(d.digest))
	case a.Digest == "" || a.Digest != e.digest:
		err = errors.New("approval does not match the current comparison")
	case len(e.conflicts) > 0:
		err = fmt.Errorf("resolve %d conflicts before approving %s", len(e.conflicts), id)
	case e.result == d.digest:
		err = fmt.Errorf("%s has no changes left; cancel it", id)
	}
	if err != nil {
		return d.refuse(e, actor, err)
	}
	e.status = Approved
	d.record(StepApprove, e, actor, e.base, e.result, "")
	return nil
}

// Apply replaces the scene with an approved proposal's result. It refuses
// with ErrStale when the scene is no longer the proposal's base, so a
// stale proposal never overwrites a change applied after it was written.
func (d *Desk) Apply(actor, id string) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	e, err := d.lookup(id, Open, Approved)
	switch {
	case e == nil:
		return "", err
	case err != nil:
	case e.base != d.digest:
		err = fmt.Errorf("%w: %s was written against %s but the scene is %s; compare it again", ErrStale, id, short(e.base), short(d.digest))
	case len(e.conflicts) > 0:
		err = fmt.Errorf("resolve %d conflicts before applying %s", len(e.conflicts), id)
	case e.status != Approved:
		err = fmt.Errorf("approve %s before applying it", id)
	}
	if err != nil {
		return "", d.refuse(e, actor, err)
	}
	before := d.digest
	d.digest = e.result
	e.status = Applied
	e.applied = len(d.history)
	ch := sceneChange{proposal: e.id, author: e.author, step: StepApply, before: before, after: e.result, changes: e.changes}
	d.history = append(d.history, ch)
	d.record(StepApply, e, actor, before, e.result, "")
	d.markStale(&ch)
	return d.digest, nil
}

// Cancel withdraws an open or approved proposal. The scene is untouched.
func (d *Desk) Cancel(actor, id string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	e, err := d.lookup(id, Open, Approved)
	if e == nil {
		return err
	}
	if err != nil {
		return d.refuse(e, actor, fmt.Errorf("%w; undo applied proposals instead", err))
	}
	e.status = Cancelled
	d.record(StepCancel, e, actor, e.base, e.result, "scene untouched")
	return nil
}

// Undo reverts the latest applied proposal by author and nothing else,
// even when other authors applied changes after it. It refuses with
// ErrOverlap, naming the fields and the later changes, when a later
// change touched a field the undo would revert.
func (d *Desk) Undo(actor, author string) (Proposal, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	var e *entry
	for _, ch := range slices.Backward(d.history) {
		if p := d.proposals[ch.proposal]; ch.step == StepApply && ch.author == author && p.status == Applied {
			e = p
			break
		}
	}
	if e == nil {
		return Proposal{}, fmt.Errorf("%s has no applied proposal to undo", author)
	}
	ch := d.history[e.applied]
	r, err := merge.SceneWithCodec(d.codec, d.scenes[ch.after], d.scenes[d.digest], d.scenes[ch.before], nil)
	if err == nil && len(r.Conflicts) > 0 {
		err = d.overlap(e, r.Conflicts)
	}
	var after string
	if err == nil {
		after, err = d.store(r.Data)
	}
	var changes []Change
	if err == nil {
		changes, err = diff(d.scenes[d.digest], d.scenes[after])
	}
	if err != nil {
		d.record(StepRefuse, e, actor, d.digest, d.digest, err.Error())
		return Proposal{}, err
	}
	before := d.digest
	d.digest = after
	e.status = Undone
	undo := sceneChange{proposal: e.id, author: e.author, step: StepUndo, before: before, after: after, changes: changes}
	d.history = append(d.history, undo)
	d.record(StepUndo, e, actor, before, after, fmt.Sprintf("reverted %d changes", len(changes)))
	d.markStale(&undo)
	return d.view(e), nil
}

// overlap explains an undo conflict: which fields, changed by whom.
func (d *Desk) overlap(e *entry, conflicts []merge.Conflict) error {
	var parts []string
	for _, c := range conflicts {
		var by []string
		for _, later := range d.history[e.applied+1:] {
			for _, ch := range later.changes {
				if related(c.Path, ch.Path) {
					by = append(by, fmt.Sprintf("%s of %s by %s", later.step, later.proposal, later.author))
					break
				}
			}
		}
		part := c.Path
		if len(by) > 0 {
			part += " (" + strings.Join(by, ", ") + ")"
		}
		parts = append(parts, part)
	}
	return fmt.Errorf("%w: cannot undo %s by %s, later changes touched %s", ErrOverlap, e.id, e.author, strings.Join(parts, "; "))
}

// related reports whether one path is the other or contains it.
func related(a, b string) bool {
	return a == b || strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/")
}

func compact(v jsontext.Value) jsontext.Value {
	if v == nil {
		return nil
	}
	v = bytes.Clone(v)
	if v.Compact() != nil {
		return nil
	}
	return v
}
