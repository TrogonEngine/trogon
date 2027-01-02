package studio

import (
	"bytes"
	"encoding/json"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/testing/playtest"
)

func TestAgentReplaySeek(t *testing.T) {
	m := &historyEntry{Number: 1, Method: agent.MethodPlayDo, From: 30, To: 90, Event: "fault", EventTick: 51, After: &playtest.Vec{2, 3, 0}}
	h := &agentHistory{Entries: []*historyEntry{m}, Samples: []replaySample{{Tick: 36}, {Tick: 60}}}
	r := newAgentReplay(nil, h)
	r.s = &sheet{scrub: image.Rect(0, 0, 101, 30)}
	m.To = 91
	m.After[1] = 10
	if r.end() != 90 || r.entries[0].After[1] != 3 {
		t.Fatal("replay followed later input")
	}
	now := time.Now()
	r.toggle(now)
	if !r.advance(now.Add(350*time.Millisecond)) || r.frames[r.at].Tick != 51 {
		t.Fatal("tick pacing", r.at)
	}
	r.stroke(image.Pt(50, 2), true)
	if !r.started.IsZero() || r.frames[r.at].Tick != 60 {
		t.Fatal("scrubbing")
	}
	r.key(platform.KeyLeft, false)
	if r.frames[r.at].Tick != 51 {
		t.Fatal("previous frame")
	}
	r.key(platform.KeyEnd, false)
	r.toggle(now)
	if r.at != 0 || !r.advance(now.Add(2*time.Second)) || !r.started.IsZero() || r.frames[r.at].Tick != 90 {
		t.Fatal("restart and stop")
	}
	r.nextIssue()
	if r.frames[r.at].Tick != 51 || r.replayLimit() == "" {
		t.Fatal("missing fault or accepted mid-game recording")
	}
	r.entries[0].From = 0
	r.entries[0].Ended = agent.PlayDone
	r.entries = append(r.entries, historyEntry{Method: agent.MethodPlayDo, From: 95, To: 100, Ended: agent.PlayDone})
	if r.replayLimit() == "" {
		t.Fatal("gap in agent control shouldn't simulate from spawn")
	}
}

func TestAgentReplayStorage(t *testing.T) {
	var data bytes.Buffer
	logicCheck(t, jpeg.Encode(&data, image.NewRGBA(image.Rect(0, 0, 24, 12)), nil))
	h := &agentHistory{Scene: "main.scene", Mode: "2d"}
	for i := range 700 {
		f := replaySample{Tick: uint64(i), picture: data.Bytes()}
		if i == 45 {
			f.Event = "fault"
		}
		h.Samples = append(h.Samples, f)
		h.bytes += len(f.picture)
		h.trimSamples()
	}
	if len(h.Samples) > replayFrameLimit || h.Samples[0].Tick != 0 || h.Samples[len(h.Samples)-1].Tick != 699 {
		t.Fatal("sample retention")
	}
	a := &historyArchive{path: filepath.Join(t.TempDir(), "history.json"), sessions: []*agentHistory{h}}
	load := func(keep bool) {
		h.keepPictures = keep
		logicCheck(t, a.save())
		b := historyArchive{path: a.path}
		logicCheck(t, b.load(h.Scene))
		got := b.sessions[0]
		if got.keepPictures != keep || (got.Samples[0].decode() != nil) != keep {
			t.Fatal("incorrect retention", keep)
		}
		raw, err := json.Marshal(got)
		logicCheck(t, err)
		if bytes.Contains(raw, []byte("pictures")) || !bytes.Contains(raw, []byte("fault")) {
			t.Fatal("unexpected clipboard content")
		}
	}
	load(false)
	load(true)
	load(false)
	if (replaySample{picture: []byte("bad data")}).decode() != nil {
		t.Fatal("invalid picture")
	}
}

func TestAgentReplayComparison(t *testing.T) {
	root := filepath.Join(t.TempDir(), "game")
	logicCheck(t, project.CreateFrom(root, "Test", "lift"))
	file := filepath.Join(root, "scripts/lift.tmod")
	logicCheck(t, os.WriteFile(file, []byte("var n=0\nfunc update(){n+=1\nif n==15 {y=1/0}}"), 0600))
	e, app := openViews(t, root, project.FirstScene)
	defer func() { logicCheck(t, e.tester.close()); logicCheck(t, e.scene.Document.Close()) }()
	m := &historyEntry{Number: 1, Method: agent.MethodPlayDo, Step: 1, Count: 1, Held: "idle", Requested: 20, To: 15, Event: "fault", EventTick: 15, Ended: agent.PlayEnded}
	h := &agentHistory{Scene: e.scene.Path, Mode: "3d", Steps: 1, Entries: []*historyEntry{m}}
	e.showAgentReplay(&historyArchive{}, h, m, e.openAgentPlaytest)
	clickField(t, e, "sheet/foot/Compare run")
	wait := func() {
		until(t, e, app, "replay comparison", func() bool { return e.tester.cancel == nil })
		e.paint(testSize)
		if e.sheet.name != "agent-comparison" {
			t.Fatal(e.sheet.name, e.sheet.problem)
		}
	}
	wait()
	if !strings.Contains(sheetText(e), "Failure reproduced") {
		t.Fatal(sheetText(e))
	}
	logicCheck(t, os.WriteFile(file, []byte("func update(){y=1}"), 0600))
	clickField(t, e, "sheet/foot/Run again")
	wait()
	if !strings.Contains(sheetText(e), "different result") || !strings.Contains(e.sheet.all[1].note, "Completed") || e.scene.Document.Dirty() {
		t.Fatal(sheetText(e))
	}
	saveLayer(t, e, "mcp-comparison.png")
}

func TestAgentReplayTapAndHold(t *testing.T) {
	root := filepath.Join(t.TempDir(), "game")
	logicCheck(t, project.CreateFrom(root, "Test", "platformer"))
	ctx := t.Context()
	s := NewPlaySession(root, project.FirstScene, "2d")
	// Let the character land before the first jump tap.
	_, err := s.Step(ctx, AgentStep{Action: "idle", Ticks: 10})
	logicCheck(t, err)
	_, err = s.Step(ctx, AgentStep{Action: "right+jump", Ticks: 1})
	logicCheck(t, err)
	rep, err := s.Step(ctx, AgentStep{Action: "right", Ticks: 19})
	logicCheck(t, err)
	end := rep.Observations[2].Position
	m := &historyEntry{Number: 2, From: 10, Method: agent.MethodPlayDo, Held: "right", Tapped: "jump", To: 30, Requested: 60, Ended: agent.PlayDone, After: &end, Until: true}
	h := &agentHistory{Scene: project.FirstScene, Mode: "2d", Steps: 2, Entries: []*historyEntry{{Number: 1, Method: agent.MethodPlayDo, Held: "idle", To: 10, Requested: 10, Ended: agent.PlayDone}, m}}
	r := newAgentReplay(nil, h)
	run, err := r.compare(ctx, root, h.Scene)
	logicCheck(t, err)
	if len(run) != 2 || run[1].changed || run[1].delta != 0 {
		t.Fatal("tap or actual duration changed", run)
	}
	r.entries[1].Tapped = ""
	run, err = r.compare(ctx, root, h.Scene)
	logicCheck(t, err)
	if !run[1].changed || run[1].delta < .1 {
		t.Fatal("missing jump was not detected", run)
	}
}
