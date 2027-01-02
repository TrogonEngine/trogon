//go:build agentapi

package agentapi_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

// fakeWatcher reports the paths a test gives it.
type fakeWatcher struct {
	ready   chan struct{}
	fail    chan error
	changed func(context.Context, []string)
}

func (w *fakeWatcher) Ready() <-chan struct{} { return w.ready }
func (w *fakeWatcher) Run(ctx context.Context) error {
	close(w.ready)
	select {
	case <-ctx.Done():
		return nil
	case err := <-w.fail:
		return err
	}
}

type project struct {
	*harness
	c   *client
	w   *fakeWatcher
	dir string
}

// watched serves a folder that holds a.txt and scenes/room.scene.
func watched(t *testing.T) *project { return keeping(t, "") }

// keeping does so with a store of older versions.
func keeping(t *testing.T, store string) *project {
	p := &project{dir: t.TempDir(), w: &fakeWatcher{ready: make(chan struct{}), fail: make(chan error, 1)}}
	p.write(t, "a.txt", "a")
	p.write(t, "scenes/room.scene", "room")
	tokens := append(testTokens(), agentapi.Token{AgentID: "w", Token: tokenW, Scopes: []agent.Scope{agent.ScopeRead, agent.ScopeFiles}})
	p.harness = newHarness(t, agentapi.Config{Tokens: tokens, AssetRoot: p.dir, FileHistory: store,
		WatchFiles: func(root string, changed func(context.Context, []string)) agentapi.FileWatcher {
			if root != p.dir {
				t.Errorf("watches %s", root)
			}
			p.w.changed = changed
			return p.w
		}})
	p.c = p.session("w", tokenW)
	p.changes(agent.FilesChangesParams{}) // the first answer waits until the files are listed
	return p
}

func (p *project) write(t *testing.T, name, data string) {
	t.Helper()
	path := filepath.Join(p.dir, name)
	if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, []byte(data), 0o600)); err != nil {
		t.Fatal(err)
	}
}

func (p *project) remove(t *testing.T, name string) {
	t.Helper()
	if err := os.Remove(filepath.Join(p.dir, name)); err != nil {
		t.Fatal(err)
	}
}

func (p *project) report(t *testing.T, paths ...string) { p.w.changed(t.Context(), paths) }

func (p *project) changes(params agent.FilesChangesParams) (string, agent.FilesChangesResult) {
	var res agent.FilesChangesResult
	p.c.ok(agent.MethodFilesChanges, params, &res)
	return rows(res.Changes), res
}

func rows(changes []agent.FileChange) string {
	var out []string
	for _, c := range changes {
		out = append(out, fmt.Sprint(c.Change, " ", c.Path, " ", c.Size))
	}
	return strings.Join(out, ", ")
}

func TestFilesChanges(t *testing.T) {
	p := watched(t)
	got, start := p.changes(agent.FilesChangesParams{})
	if got != "" || start.Changes == nil || start.NextCursor == "" {
		t.Fatalf("at the start: %q %+v", got, start)
	}

	p.write(t, "a.txt", "longer")
	p.write(t, "b.txt", "bb")
	p.write(t, "brief.txt", "x")
	p.report(t, "a.txt", "b.txt", "brief.txt", "scenes", "scenes/room.scene", "never.txt")
	p.remove(t, "brief.txt")
	p.remove(t, "scenes/room.scene")
	p.write(t, "b.txt", "bbb")
	p.report(t, "b.txt", "brief.txt", "scenes/room.scene")
	got, all := p.changes(agent.FilesChangesParams{Cursor: start.NextCursor})
	if want := "edited a.txt 6, added b.txt 3, deleted scenes/room.scene 0"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if again, _ := p.changes(agent.FilesChangesParams{}); again != got {
		t.Errorf("since the start: %q", again)
	}
	if got, _ := p.changes(agent.FilesChangesParams{Cursor: all.NextCursor}); got != "" {
		t.Errorf("told twice: %q", got)
	}
	if got, _ := p.changes(agent.FilesChangesParams{Under: "scenes"}); got != "deleted scenes/room.scene 0" {
		t.Errorf("under scenes: %q", got)
	}
	if got, _ := p.changes(agent.FilesChangesParams{Under: "scene"}); got != "" {
		t.Errorf("a name is not a folder: %q", got)
	}

	// Written again after it was deleted: an edit to who knew the old file.
	p.write(t, "scenes/room.scene", "new room")
	p.report(t, "scenes/room.scene")
	if got, _ := p.changes(agent.FilesChangesParams{Under: "scenes"}); got != "edited scenes/room.scene 8" {
		t.Errorf("replaced: %q", got)
	}

	// Pages add up to the whole, in the order things happened.
	var pages []string
	for cursor := ""; ; {
		got, res := p.changes(agent.FilesChangesParams{Cursor: cursor, Limit: 1})
		if got != "" {
			pages = append(pages, got)
		}
		if cursor = res.NextCursor; !res.Truncated {
			break
		}
	}
	if got := strings.Join(pages, ", "); got != "edited a.txt 6, added b.txt 2, added brief.txt 1, edited b.txt 3, deleted brief.txt 0, edited scenes/room.scene 8" {
		t.Errorf("pages: %q", got)
	}
}

func TestFilesHistory(t *testing.T) {
	p := watched(t)
	for i := range 3 {
		p.write(t, "a.txt", strings.Repeat("a", i+2))
		p.report(t, "a.txt")
	}
	p.remove(t, "a.txt")
	p.write(t, "b.txt", "b")
	p.report(t, "a.txt", "b.txt")

	read := func(params agent.FilesHistoryParams) (string, agent.FilesHistoryResult) {
		var res agent.FilesHistoryResult
		p.c.ok(agent.MethodFilesHistory, params, &res)
		return rows(res.Changes), res
	}
	got, all := read(agent.FilesHistoryParams{})
	if want := "added b.txt 1, deleted a.txt 0, edited a.txt 4, edited a.txt 3, edited a.txt 2"; got != want || all.NextCursor != "" {
		t.Errorf("got %q %q, want %q", got, all.NextCursor, want)
	}
	since, err := time.Parse(time.RFC3339Nano, all.Since)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range all.Changes {
		if at, err := time.Parse(time.RFC3339Nano, c.Time); err != nil || at.Before(since) {
			t.Errorf("%+v, %v, since %s", c, err, since)
		}
	}
	var pages []string
	for cursor := ""; ; {
		got, res := read(agent.FilesHistoryParams{Under: "a.txt", Cursor: cursor, Limit: 3})
		pages = append(pages, got)
		if cursor = res.NextCursor; cursor == "" {
			break
		}
	}
	if got := strings.Join(pages, " | "); got != "deleted a.txt 0, edited a.txt 4, edited a.txt 3 | edited a.txt 2" {
		t.Errorf("pages: %q", got)
	}
}

// Old changes make room for new ones, and the answers say so.
func TestFilesHistoryIsBounded(t *testing.T) {
	p := watched(t)
	_, start := p.changes(agent.FilesChangesParams{})
	for i := range 10_001 {
		p.write(t, "a.txt", strings.Repeat("a", i%2+2))
		p.report(t, "a.txt")
	}
	got, res := p.changes(agent.FilesChangesParams{Cursor: start.NextCursor})
	if got != "edited a.txt 2" || !res.Missed {
		t.Errorf("%q %+v", got, res)
	}
	if _, res := p.changes(agent.FilesChangesParams{Cursor: res.NextCursor}); res.Missed {
		t.Error("missed nothing since")
	}
	var h agent.FilesHistoryResult
	p.c.ok(agent.MethodFilesHistory, agent.FilesHistoryParams{Limit: 5000}, &h)
	if len(h.Changes) != 500 || h.NextCursor == "" {
		t.Errorf("%d changes", len(h.Changes))
	}
}

func TestFilesWait(t *testing.T) {
	p := watched(t)
	_, start := p.changes(agent.FilesChangesParams{})
	began := time.Now()
	if got, res := p.changes(agent.FilesChangesParams{Cursor: start.NextCursor, WaitMS: 50}); got != "" || res.NextCursor != start.NextCursor || time.Since(began) < 50*time.Millisecond {
		t.Errorf("%q after %s", got, time.Since(began))
	}
	timer := time.AfterFunc(50*time.Millisecond, func() {
		p.report(t, "a.txt") // no change
		p.write(t, "a.txt", "other folder")
		p.report(t, "a.txt")
		p.write(t, "scenes/hall.scene", "hall")
		p.report(t, "scenes/hall.scene")
	})
	defer timer.Stop()
	if got, _ := p.changes(agent.FilesChangesParams{Cursor: start.NextCursor, Under: "scenes", WaitMS: 20_000}); got != "added scenes/hall.scene 4" {
		t.Errorf("waited for %q", got)
	}
}

// A waiting call does not hold up the end of the engine.
func TestFilesWaitEndsWithEngine(t *testing.T) {
	p := watched(t)
	_, start := p.changes(agent.FilesChangesParams{})
	done := make(chan agent.Response, 1)
	go func() {
		done <- p.c.call(agent.MethodFilesChanges, agent.FilesChangesParams{Cursor: start.NextCursor, WaitMS: 30_000})
	}()
	time.Sleep(50 * time.Millisecond)
	began := time.Now()
	p.app.RequestQuit()
	if err := p.group.Shutdown(10 * time.Second); err != nil {
		t.Fatal(err)
	}
	if err := p.app.Shutdown(); err != nil {
		t.Fatal(err)
	}
	if r := <-done; r.Error == nil || r.Error.Data.Code != core.CodeRestarting || time.Since(began) > 5*time.Second {
		t.Errorf("%+v after %s", r, time.Since(began))
	}
}

func TestFilesRefuses(t *testing.T) {
	p := watched(t)
	_, start := p.changes(agent.FilesChangesParams{})
	_, other := watched(t).changes(agent.FilesChangesParams{})
	for _, params := range []agent.FilesChangesParams{
		{Under: "../x"}, {Under: "/etc"}, {Under: "."}, {Under: "scenes/"}, {Limit: -1}, {WaitMS: -1}, {WaitMS: 30_001},
		{Cursor: "x"}, {Cursor: start.NextCursor + "9"}, {Cursor: other.NextCursor},
	} {
		p.c.fail(agent.MethodFilesChanges, params, core.CodeInvalid)
	}
	p.c.fail(agent.MethodFilesHistory, agent.FilesHistoryParams{Cursor: other.NextCursor}, core.CodeInvalid)
	p.session("reader", tokenR).fail(agent.MethodFilesChanges, struct{}{}, core.CodeDenied)

	p.w.fail <- errors.New("no more events")
	timeout := time.Now().Add(10 * time.Second)
	for p.c.call(agent.MethodFilesHistory, struct{}{}).Error == nil {
		if time.Now().After(timeout) {
			t.Fatal("a dead watcher goes unnoticed")
		}
		time.Sleep(time.Millisecond)
	}
	p.c.fail(agent.MethodFilesChanges, struct{}{}, core.CodeInternal)

	tokens := []agentapi.Token{{AgentID: "w", Token: tokenW, Scopes: []agent.Scope{agent.ScopeFiles}}}
	newHarness(t, agentapi.Config{Tokens: tokens, AssetRoot: p.dir}).session("w", tokenW).fail(agent.MethodFilesChanges, struct{}{}, core.CodeNotFound)
	newHarness(t, agentapi.Config{Tokens: tokens}).session("w", tokenW).fail(agent.MethodFilesChanges, struct{}{}, core.CodeInvalid)
}

func TestFilesRestore(t *testing.T) {
	p := keeping(t, filepath.Join(t.TempDir(), "history"))
	p.write(t, "a.txt", "wrong")
	p.write(t, "b.txt", "keep me")
	p.report(t, "a.txt", "b.txt")
	var h agent.FilesHistoryResult
	p.c.ok(agent.MethodFilesHistory, agent.FilesHistoryParams{Under: "a.txt"}, &h)
	bad := h.Changes[0].Version
	if !h.Changes[0].Kept || bad == "" {
		t.Fatalf("%+v", h)
	}
	content := func(name string) string {
		b, err := os.ReadFile(filepath.Join(p.dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	var old agent.FilesReadResult
	p.c.ok(agent.MethodFilesRead, agent.FilesReadParams{Path: "a.txt", Version: bad, Before: true}, &old)
	if old.Text == nil || old.Text.Text != "a" || old.Size != 1 || old.Binary {
		t.Errorf("%+v", old)
	}
	undo := agent.FilesRestoreParams{Version: bad, Before: true, Under: "a.txt", DryRun: true}
	var res agent.FilesRestoreResult
	p.c.ok(agent.MethodFilesRestore, undo, &res)
	if rows(res.Changes) != "edited a.txt 1" || res.Total != 1 || res.Undo != "" || content("a.txt") != "wrong" {
		t.Errorf("dry run: %+v, %q", res, content("a.txt"))
	}
	undo.DryRun = false
	p.c.ok(agent.MethodFilesRestore, undo, &res)
	if content("a.txt") != "a" || content("b.txt") != "keep me" || res.Undo == "" {
		t.Errorf("%+v, %q", res, content("a.txt"))
	}
	p.c.ok(agent.MethodFilesRestore, agent.FilesRestoreParams{Version: res.Undo, All: true}, &res)
	if content("a.txt") != "wrong" {
		t.Errorf("undone: %q", content("a.txt"))
	}

	p.write(t, "text", strings.Repeat("é", 200_000))
	p.write(t, "picture", "\xff\x00")
	p.report(t, "text", "picture")
	_, now := p.changes(agent.FilesChangesParams{})
	p.c.ok(agent.MethodFilesRead, agent.FilesReadParams{Path: "text", Version: now.NextCursor}, &old)
	if old.Binary || !old.Text.Truncated || len(old.Text.Text) != 256<<10 || old.Size != 400_000 {
		t.Errorf("long text: %d of %d", len(old.Text.Text), old.Size)
	}
	old = agent.FilesReadResult{}
	p.c.ok(agent.MethodFilesRead, agent.FilesReadParams{Path: "picture", Version: now.NextCursor}, &old)
	if !old.Binary || old.Text != nil {
		t.Errorf("%+v", old)
	}

	for _, params := range []agent.FilesRestoreParams{
		{Version: bad}, {Version: bad, All: true, Under: "a.txt"}, {Version: bad, Under: "../a.txt"}, {Under: "a.txt"}, {Version: bad + "00", Under: "a.txt"},
	} {
		p.c.fail(agent.MethodFilesRestore, params, core.CodeInvalid)
	}
	p.c.fail(agent.MethodFilesRead, agent.FilesReadParams{Path: "none", Version: bad}, core.CodeNotFound)
	p.session("reader", tokenR).fail(agent.MethodFilesRestore, undo, core.CodeDenied)
	p.p.SetReadOnly(true)
	p.c.fail(agent.MethodFilesRestore, undo, core.CodeDenied)

	plain := watched(t)
	_, start := plain.changes(agent.FilesChangesParams{})
	plain.c.fail(agent.MethodFilesRestore, agent.FilesRestoreParams{Version: start.NextCursor, All: true}, core.CodeNotFound)
}
