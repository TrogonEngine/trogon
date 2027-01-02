package online_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/online"
	"github.com/trogonengine/trogon/foundation/core/saves"
)

func local(t *testing.T) *online.Local {
	t.Helper()
	l, err := online.OpenLocal(t.TempDir(), "player")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := l.Close(); err != nil {
			t.Error(err)
		}
	})
	return l
}

// computer is one of the player's computers.
type computer struct {
	*testing.T
	*saves.Store
	*online.Syncer
}

func newComputer(t *testing.T, cloud online.SaveCloud, schema int) computer {
	t.Helper()
	s, err := saves.Open(saves.Config{Dir: t.TempDir(), Schema: schema})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return computer{t, s, syncer(t, s, cloud)}
}

func syncer(t *testing.T, s *saves.Store, cloud online.SaveCloud) *online.Syncer {
	t.Helper()
	y, err := online.NewSyncer(s, cloud)
	if err != nil {
		t.Fatal(err)
	}
	return y
}

func (c computer) save(slot, payload string) {
	c.Helper()
	if _, err := c.Save(slot, saves.Meta{Name: payload}, []byte(payload)); err != nil {
		c.Fatal(err)
	}
}

func (c computer) has(slot, want string) {
	c.Helper()
	got, err := c.Load(slot)
	if want == "" && errors.Is(err, saves.ErrMissing) {
		return
	}
	if err != nil || string(got.Payload) != want {
		c.Errorf("%s holds %q, %v, not %q", slot, got.Payload, err, want)
	}
}

func (c computer) backup(slot, want string) {
	c.Helper()
	if got, err := c.LoadBackup(slot); err != nil || string(got.Payload) != want {
		c.Errorf("the backup of %s is %q, %v, not %q", slot, got.Payload, err, want)
	}
}

// sync syncs and compares what it did.
func (c computer) sync(want string) online.Report {
	c.Helper()
	r, err := c.Sync(c.Context())
	if err != nil {
		c.Fatal(err)
	}
	if got := does(r); got != want {
		c.Errorf("the sync did %q, not %q (%v)", got, want, r.Failed)
	}
	return r
}

func does(r online.Report) string {
	s := ""
	for _, l := range []struct {
		sign  string
		slots []string
	}{{"up", r.Uploaded}, {"down", r.Downloaded}, {"del", r.Deleted}, {"gone", r.Gone}} {
		for _, slot := range l.slots {
			s += l.sign + ":" + slot + " "
		}
	}
	for _, c := range r.Conflicts {
		s += "ask:" + c.Slot + " "
	}
	for _, f := range r.Failed {
		s += "fail:" + f.Slot + " "
	}
	return s
}

func (c computer) spoil(slot string) {
	c.Helper()
	name := filepath.Join(c.Dir(), "slot-"+slot+".save")
	b, err := os.ReadFile(name)
	if err != nil {
		c.Fatal(err)
	}
	b[len(b)-1] ^= 1
	if err := os.WriteFile(name, b, 0o600); err != nil {
		c.Fatal(err)
	}
}

func TestSync(t *testing.T) {
	cloud := local(t)
	a, b := newComputer(t, cloud, 1), newComputer(t, cloud, 1)
	a.save("auto", "a1")
	a.save("manual-1", "m1")
	a.sync("up:auto up:manual-1 ")
	a.sync("")
	b.sync("down:auto down:manual-1 ")
	b.has("auto", "a1")
	b.save("auto", "b2")
	b.sync("up:auto ")
	a.sync("down:auto ")
	a.has("auto", "b2")
	a.backup("auto", "a1")

	// Deleting reaches the other computer, which keeps its save.
	if err := a.Syncer.Delete("manual-1"); err != nil {
		t.Fatal(err)
	}
	a.sync("del:manual-1 ")
	a.sync("")
	b.sync("gone:manual-1 ")
	b.has("manual-1", "m1")
	b.save("manual-1", "m2")
	b.sync("up:manual-1 ")
	a.sync("down:manual-1 ")

	// Not if the other one has played on: nothing unseen is deleted.
	if err := a.Syncer.Delete("manual-1"); err != nil {
		t.Fatal(err)
	}
	b.save("manual-1", "m3")
	b.sync("up:manual-1 ")
	a.sync("down:manual-1 ")
	a.has("manual-1", "m3")

	// A save that vanished without Syncer.Delete comes back.
	if err := a.Store.Delete("auto"); err != nil {
		t.Fatal(err)
	}
	a.sync("down:auto ")
	a.has("auto", "b2")
}

func TestConflict(t *testing.T) {
	ctx := context.Background()
	for name, tt := range map[string]struct {
		answer        func(a computer, c online.Conflict) error
		slot, other   string // what A holds afterwards
		backup, syncB string
	}{
		"keep local": {func(a computer, c online.Conflict) error { return a.KeepLocal(ctx, c) }, "here", "", "there", "down:auto "},
		"keep cloud": {func(a computer, c online.Conflict) error { return a.KeepCloud(c) }, "there", "", "here", ""},
		"keep both":  {func(a computer, c online.Conflict) error { return a.KeepBoth(ctx, c, "manual-9") }, "here", "there", "both", "down:auto "},
	} {
		t.Run(name, func(t *testing.T) {
			cloud := local(t)
			a, b := newComputer(t, cloud, 1), newComputer(t, cloud, 1)
			a.save("auto", "both")
			a.sync("up:auto ")
			b.sync("down:auto ")
			b.save("auto", "there")
			b.sync("up:auto ")
			a.save("auto", "here")
			r := a.sync("ask:auto ")
			c := r.Conflicts[0]
			if c.Local.Name != "here" || c.Cloud.Name != "there" {
				t.Fatalf("asked about %q and %q", c.Local.Name, c.Cloud.Name)
			}
			a.has("auto", "here") // until there is an answer
			a.sync("ask:auto ")
			if err := tt.answer(a, c); err != nil {
				t.Fatal(err)
			}
			a.has("auto", tt.slot)
			a.has("manual-9", tt.other)
			a.backup("auto", tt.backup)
			if tt.other != "" {
				a.sync("up:manual-9 ")
				tt.syncB += "down:manual-9 "
			}
			a.sync("")
			b.sync(tt.syncB)
			b.has("auto", tt.slot)
		})
	}
}

// TestFirstSync: computers that never met ask, unless the saves are the same.
func TestFirstSync(t *testing.T) {
	cloud := local(t)
	a, b := newComputer(t, cloud, 1), newComputer(t, cloud, 1)
	a.save("auto", "a")
	b.save("auto", "b")
	a.sync("up:auto ")
	b.sync("ask:auto ")

	// Without its notes a computer knows only what is the same.
	if err := os.WriteFile(filepath.Join(a.Dir(), "cloud.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.Syncer = syncer(t, a.Store, cloud)
	a.sync("")
	a.save("auto", "a2")
	a.sync("up:auto ")
}

// TestAnswerTooLate: the cloud changed again while the player was asked.
func TestAnswerTooLate(t *testing.T) {
	cloud := local(t)
	a, b := newComputer(t, cloud, 1), newComputer(t, cloud, 1)
	a.save("auto", "a")
	b.save("auto", "b")
	a.sync("up:auto ")
	c := b.sync("ask:auto ").Conflicts[0]
	a.save("auto", "a2")
	a.sync("up:auto ")
	if err := b.KeepLocal(t.Context(), c); !errors.Is(err, saves.ErrChanged) {
		t.Fatal("replaced an unseen save:", err)
	}
	b.has("auto", "b")
	b.sync("ask:auto ")
	// The game saved again meanwhile: that save becomes the backup.
	b.save("auto", "b2")
	if err := b.KeepCloud(c); err != nil {
		t.Fatal(err)
	}
	b.backup("auto", "b2")
}

func TestDamagedSides(t *testing.T) {
	cloud := local(t)
	a, b := newComputer(t, cloud, 1), newComputer(t, cloud, 1)
	a.save("auto", "a")
	a.sync("up:auto ")
	b.sync("down:auto ")
	b.save("auto", "b")
	b.sync("up:auto ")
	a.spoil("auto")
	c := a.sync("ask:auto ").Conflicts[0]
	if !errors.Is(c.Local.Err, saves.ErrDamaged) || c.Cloud.Err != nil {
		t.Errorf("asked about %v and %v", c.Local.Err, c.Cloud.Err)
	}
	if err := a.KeepLocal(t.Context(), c); !errors.Is(err, saves.ErrDamaged) {
		t.Error("uploaded a damaged save:", err)
	}
	if err := a.KeepCloud(c); err != nil {
		t.Fatal(err)
	}
	a.has("auto", "b")
	a.sync("")

	// Damage on the way, in a download.
	bad := &spoiled{SaveCloud: cloud}
	d := newComputer(t, bad, 1)
	c = d.sync("ask:auto ").Conflicts[0]
	if !errors.Is(c.Cloud.Err, saves.ErrDamaged) {
		t.Error("took a damaged download:", c.Cloud.Err)
	}
	d.has("auto", "")
}

type spoiled struct{ online.SaveCloud }

func (s *spoiled) Download(ctx context.Context, slot string) ([]byte, error) {
	b, err := s.SaveCloud.Download(ctx, slot)
	return b[:len(b)/2], err
}

func TestNewerSave(t *testing.T) {
	cloud := local(t)
	old, updated := newComputer(t, cloud, 1), newComputer(t, cloud, 2)
	old.save("auto", "v1")
	old.sync("up:auto ")
	updated.sync("down:auto ")
	updated.save("auto", "v2")
	updated.sync("up:auto ")
	if r := old.sync("fail:auto "); !errors.Is(r.Failed[0].Err, saves.ErrNewer) {
		t.Error(r.Failed[0].Err)
	}
	old.has("auto", "v1")
	updated.sync("")
}

func TestOffline(t *testing.T) {
	cloud := local(t)
	a := newComputer(t, cloud, 1)
	a.save("auto", "a")
	a.save("manual-1", "m")
	cloud.SetOffline(true)
	if _, err := a.Sync(t.Context()); !errors.Is(err, online.ErrOffline) {
		t.Fatal(err)
	}
	if err := a.Syncer.Delete("manual-1"); err != nil {
		t.Error("deleting needs a connection:", err)
	}
	cloud.SetOffline(false)
	a.sync("up:auto ")
	if _, err := online.OpenLocal(t.TempDir(), "../x"); err == nil {
		t.Error("accepted an account that is a path")
	}
}

// TestFullDisk deletes a save while the disk takes nothing, and again when it
// does. The cloud's save must not come back, also after a restart.
func TestFullDisk(t *testing.T) {
	cloud := local(t)
	a := newComputer(t, cloud, 1)
	a.save("auto", "a")
	a.sync("up:auto ")

	// A folder in the place of the file refuses the write, for root too.
	name := filepath.Join(a.Dir(), "cloud.json")
	before, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	do(t, os.Remove(name), os.MkdirAll(filepath.Join(name, "full"), 0o700))
	if err := a.Syncer.Delete("auto"); err == nil {
		t.Fatal("deleted without writing it down")
	}
	a.has("auto", "a")
	do(t, os.RemoveAll(name), os.WriteFile(name, before, 0o600))

	do(t, a.Syncer.Delete("auto"))
	a.Syncer = syncer(t, a.Store, cloud)
	a.sync("del:auto ")
	a.has("auto", "")
}

// stops cancels or loses the connection at the n-th call.
type stops struct {
	online.SaveCloud
	n    int
	stop func() error
}

func (s *stops) step() error {
	if s.n--; s.n == 0 {
		return s.stop()
	}
	return nil
}

func (s *stops) Upload(ctx context.Context, slot, rev string, data []byte, replaces string) error {
	if err := s.step(); err != nil {
		return err
	}
	return errors.Join(s.SaveCloud.Upload(ctx, slot, rev, data, replaces), s.step())
}

func (s *stops) Download(ctx context.Context, slot string) ([]byte, error) {
	if err := s.step(); err != nil {
		return nil, err
	}
	b, err := s.SaveCloud.Download(ctx, slot)
	return b, errors.Join(err, s.step())
}

// TestLostAnswer: the cloud has the upload but the answer is lost, and the
// player plays on before the next sync. Nobody else has touched the slot, so
// there is nothing to ask.
func TestLostAnswer(t *testing.T) {
	cloud := local(t)
	a := newComputer(t, cloud, 1)
	// lose does the next upload with do and loses its answer. The computer
	// starts again after it.
	lose := func(do func() error) {
		t.Helper()
		a.Syncer = syncer(t, a.Store, &stops{SaveCloud: cloud, n: 2, stop: func() error { return online.ErrOffline }})
		if err := do(); !errors.Is(err, online.ErrOffline) {
			t.Fatal(err)
		}
		a.Syncer = syncer(t, a.Store, cloud)
	}
	sync := func() error { _, err := a.Sync(t.Context()); return err }

	a.save("auto", "1") // the first upload of the slot
	lose(sync)
	a.save("auto", "2")
	a.sync("up:auto ")
	a.save("auto", "3")
	lose(sync)
	a.save("auto", "4")
	lose(sync) // again
	a.save("auto", "5")
	a.sync("up:auto ")
	a.sync("")

	// Deleting works too, and the save does not come back.
	a.save("manual-1", "m")
	lose(sync)
	do(t, a.Syncer.Delete("manual-1"))
	a.sync("del:manual-1 ")
	a.has("manual-1", "")

	// An upload that another computer has replaced since is a real conflict.
	b := newComputer(t, cloud, 1)
	b.sync("down:auto ")
	a.save("auto", "6")
	lose(sync)
	b.sync("down:auto ")
	b.save("auto", "b")
	b.sync("up:auto ")
	a.save("auto", "7")
	c := a.sync("ask:auto ").Conflicts[0]

	// The answer to a conflict uploads as well.
	b.has("auto", "b")
	stopped := &stops{SaveCloud: cloud, n: 2, stop: func() error { return online.ErrOffline }}
	a.Syncer = syncer(t, a.Store, stopped)
	if err := a.KeepLocal(t.Context(), c); !errors.Is(err, online.ErrOffline) {
		t.Fatal(err)
	}
	a.Syncer = syncer(t, a.Store, cloud)
	a.save("auto", "8")
	a.sync("up:auto ")
	b.sync("down:auto ")
	b.has("auto", "8")
}

// TestInterrupted stops a sync before and after each transfer, also when the
// cloud has the upload but the answer is lost. The next one finishes it
// without a conflict.
func TestInterrupted(t *testing.T) {
	for n := 1; n <= 4; n++ {
		for _, cancelled := range []bool{true, false} {
			t.Run(fmt.Sprint(n, cancelled), func(t *testing.T) {
				cloud := local(t)
				a, b := newComputer(t, cloud, 1), newComputer(t, cloud, 1)
				b.save("auto", "b")
				b.sync("up:auto ")
				a.save("manual-1", "a")
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				want := error(online.ErrOffline)
				if cancelled {
					want = context.Canceled
				}
				a.Syncer = syncer(t, a.Store, &stops{SaveCloud: cloud, n: n, stop: func() error {
					if cancelled {
						cancel()
						return ctx.Err()
					}
					return online.ErrOffline
				}})
				if _, err := a.Sync(ctx); !errors.Is(err, want) {
					t.Fatalf("got %v, not %v", err, want)
				}
				a.Syncer = syncer(t, a.Store, cloud)
				if r, err := a.Sync(t.Context()); err != nil || len(r.Conflicts)+len(r.Failed) > 0 {
					t.Fatal(does(r), err)
				}
				a.has("auto", "b")
				b.sync("down:manual-1 ")
			})
		}
	}
}

// saving makes the game save while a download is running.
type saving struct {
	online.SaveCloud
	save func()
}

func (s saving) Download(ctx context.Context, slot string) ([]byte, error) {
	s.save()
	return s.SaveCloud.Download(ctx, slot)
}

func TestSaveDuringSync(t *testing.T) {
	cloud := local(t)
	a, b := newComputer(t, cloud, 1), newComputer(t, cloud, 1)
	a.save("auto", "a")
	a.sync("up:auto ")
	b.sync("down:auto ")
	b.save("auto", "b")
	b.sync("up:auto ")
	a.Syncer = syncer(t, a.Store, saving{cloud, func() { a.save("auto", "during") }})
	a.sync("fail:auto ")
	a.has("auto", "during")
	a.Syncer = syncer(t, a.Store, cloud)
	a.sync("ask:auto ")
}

// deleting makes the player delete a save while an upload is running.
type deleting struct {
	online.SaveCloud
	delete func()
}

func (d deleting) Upload(ctx context.Context, slot, rev string, data []byte, replaces string) error {
	d.delete()
	return d.SaveCloud.Upload(ctx, slot, rev, data, replaces)
}

// TestDeleteDuringSync: a running sync has listed the save already, and must
// not take it for one made after the deletion.
func TestDeleteDuringSync(t *testing.T) {
	cloud := local(t)
	a := newComputer(t, cloud, 1)
	a.save("a", "1")
	a.save("z", "1")
	a.sync("up:a up:z ")
	a.save("a", "2")
	a.Syncer = syncer(t, a.Store, deleting{cloud, func() { do(t, a.Syncer.Delete("z")) }})
	a.sync("up:a del:z ")
	a.has("z", "")
	a.sync("")
	a.has("z", "")
	// The slot being uploaded is deleted by the sync after it.
	a.save("a", "3")
	a.Syncer = syncer(t, a.Store, deleting{cloud, func() { do(t, a.Syncer.Delete("a")) }})
	a.sync("up:a ")
	a.sync("del:a ")
	a.has("a", "")
}

// TestAccounts: what one account has synced says nothing about another.
func TestAccounts(t *testing.T) {
	one, two := local(t), local(t)
	who := &account{one, "one"}
	a, b := newComputer(t, who, 1), newComputer(t, two, 1)
	a.save("auto", "mine")
	a.sync("up:auto ")
	b.save("auto", "theirs")
	b.sync("up:auto ")
	*who = account{two, "two"}
	c := a.sync("ask:auto ").Conflicts[0]
	*who = account{one, ""}
	if _, err := a.Sync(t.Context()); !errors.Is(err, online.ErrOffline) {
		t.Error("synced without an account:", err)
	}
	if err := a.KeepCloud(c); !errors.Is(err, saves.ErrChanged) {
		t.Error("answered for another account:", err)
	}
	a.has("auto", "mine")
}

type account struct {
	*online.Local
	name string
}

func (a *account) Account() string { return a.name }

func definitions(t *testing.T) []online.Definition {
	t.Helper()
	defs, err := online.ParseDefinitions([]byte(`[
		{"id": "first", "name": "First steps"},
		{"id": "crabs", "name": "Crab friend", "description": "Greet 10 crabs", "goal": 10, "hidden": true}
	]`))
	if err != nil {
		t.Fatal(err)
	}
	return defs
}

func TestDefinitions(t *testing.T) {
	for _, bad := range []string{
		`{}`, `[{"id": "a"}]`, `[{"name": "A"}]`, `[{"id": "a", "name": "A", "goal": -1}]`,
		`[{"id": "a", "name": "A"}, {"id": "a", "name": "B"}]`, `[{"id": "a", "name": "A", "gaol": 1}]`, `[] []`,
	} {
		if _, err := online.ParseDefinitions([]byte(bad)); err == nil {
			t.Error("accepted", bad)
		}
	}
}

func achievements(t *testing.T, dir string, defs []online.Definition) *online.Achievements {
	t.Helper()
	a, err := online.OpenAchievements(dir, defs, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := a.Close(); err != nil && !errors.Is(err, saves.ErrClosed) {
			t.Error(err)
		}
	})
	return a
}

// shown takes the names of the messages for the player.
func shown(a *online.Achievements) (names []string) {
	for {
		n, ok := a.Next()
		if !ok {
			return names
		}
		names = append(names, n.Name)
	}
}

func do(t *testing.T, errs ...error) {
	t.Helper()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
}

func TestAchievements(t *testing.T) {
	dir, defs := t.TempDir(), definitions(t)
	a := achievements(t, dir, defs)
	do(t, a.Add("crabs", 4), a.Reach("crabs", 6), a.Reach("crabs", 5), a.Add("crabs", -3), a.Unlock("first"), a.Unlock("first"))
	if a.Unlock("other") == nil {
		t.Error("unlocked an achievement that does not exist")
	}
	if got := shown(a); !slices.Equal(got, []string{"First steps"}) {
		t.Error("shown:", got)
	}
	if crabs := a.All()[1]; crabs.Value != 6 || crabs.Goal != 10 || !crabs.Unlocked.IsZero() {
		t.Errorf("%+v", crabs)
	}
	do(t, a.Close())

	// A damaged file falls back to the backup.
	a = achievements(t, dir, defs)
	do(t, a.Add("crabs", 1), a.Close())
	name := filepath.Join(dir, "slot-progress.save")
	do(t, os.WriteFile(name, []byte("noise"), 0o600))
	a = achievements(t, dir, defs)
	if all := a.All(); all[1].Value != 6 || all[0].Unlocked.IsZero() || shown(a) != nil {
		t.Errorf("%+v", all)
	}
	do(t, a.Add("crabs", 1<<62), a.Add("crabs", 1<<62))
	if got := shown(a); !slices.Equal(got, []string{"Crab friend"}) || a.All()[1].Value != 10 {
		t.Error("shown:", got, a.All()[1])
	}
	do(t, a.Close())

	// Nothing left: start over instead of refusing to run.
	do(t, os.WriteFile(name, nil, 0o600), os.Remove(name+".bak"))
	if a = achievements(t, dir, defs); a.All()[1].Value != 0 {
		t.Error(a.All())
	}
}

func TestAchievementsOffline(t *testing.T) {
	service, dir, defs := local(t), t.TempDir(), definitions(t)
	service.SetOffline(true)
	a := achievements(t, dir, defs)
	do(t, a.Unlock("first"), a.Add("crabs", 7))
	if err := a.Send(t.Context(), service); !errors.Is(err, online.ErrOffline) || !a.Pending() {
		t.Fatal(err, a.Pending())
	}
	do(t, a.Close())
	a = achievements(t, dir, defs) // still queued after a restart
	service.SetOffline(false)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := a.Send(ctx, service); !errors.Is(err, context.Canceled) || !a.Pending() {
		t.Fatal(err, a.Pending())
	}
	do(t, a.Send(t.Context(), service), a.Send(t.Context(), service))
	if a.Pending() {
		t.Error("still pending")
	}
	when := a.All()[0].Unlocked

	// Another computer learns it and shows no message again.
	b := achievements(t, t.TempDir(), defs)
	do(t, b.Reach("crabs", 3), b.Send(t.Context(), service))
	if all := b.All(); !all[0].Unlocked.Equal(when) || all[1].Value != 7 || shown(b) != nil || b.Pending() {
		t.Errorf("%+v, pending %t", all, b.Pending())
	}
	// Another account gets everything anew.
	do(t, a.Send(t.Context(), &account{local(t), "two"}))
	known, err := service.Report(t.Context(), nil)
	if err != nil || len(known) != 2 || known[0].Value != 7 {
		t.Error(known, err)
	}
}

// A Steam statistic can be at the goal without the achievement unlocked.
func TestServiceAtTheGoal(t *testing.T) {
	service, defs := local(t), definitions(t)
	if _, err := service.Report(t.Context(), []online.Progress{{ID: "crabs", Value: 12, Goal: 10}}); err != nil {
		t.Fatal(err)
	}
	a := achievements(t, t.TempDir(), defs)
	do(t, a.Reach("crabs", 4), a.Send(t.Context(), service))
	if crabs := a.All()[1]; crabs.Value != 10 || crabs.Unlocked.IsZero() || !a.Pending() {
		t.Errorf("%+v, pending %t", crabs, a.Pending())
	}
	if got := shown(a); !slices.Equal(got, []string{"Crab friend"}) {
		t.Error("shown:", got)
	}
	do(t, a.Send(t.Context(), service))
	known, err := service.Report(t.Context(), nil)
	if err != nil || len(known) != 1 || known[0].Unlocked.IsZero() || a.Pending() || shown(a) != nil {
		t.Errorf("the service knows %+v, %v, pending %t", known, err, a.Pending())
	}
}

// strict is a service that names what it cannot take and keeps the rest.
type strict struct {
	*online.Local
	bad string
}

func (s strict) Report(ctx context.Context, changed []online.Progress) ([]online.Progress, error) {
	is := func(p online.Progress) bool { return p.ID == s.bad }
	known, err := s.Local.Report(ctx, slices.DeleteFunc(slices.Clone(changed), is))
	return slices.DeleteFunc(known, is), errors.Join(err, fmt.Errorf("no achievement %q", s.bad))
}

// What a service refuses stays queued and holds up nothing else.
func TestServiceRefusesSome(t *testing.T) {
	service, defs := local(t), definitions(t)
	if _, err := service.Report(t.Context(), []online.Progress{{ID: "crabs", Value: 6, Goal: 10}}); err != nil {
		t.Fatal(err)
	}
	a := achievements(t, t.TempDir(), defs)
	do(t, a.Unlock("first"))
	if err := a.Send(t.Context(), strict{service, "first"}); err == nil || !a.Pending() || a.All()[1].Value != 6 {
		t.Errorf("%v, pending %t, %+v", err, a.Pending(), a.All())
	}
	do(t, a.Reach("crabs", 8))
	if err := a.Send(t.Context(), strict{service, "crabs"}); err == nil || !a.Pending() {
		t.Errorf("%v, pending %t", err, a.Pending())
	}
	do(t, a.Send(t.Context(), service))
	known, err := service.Report(t.Context(), nil)
	if err != nil || len(known) != 2 || known[0].Value != 8 || known[1].Unlocked.IsZero() || a.Pending() {
		t.Errorf("the service knows %+v, %v, pending %t", known, err, a.Pending())
	}
}

// picky knows only some achievements, as a store does before the others are
// set up there. It lists those it knows, locked or not.
type picky struct {
	*online.Local
	known []string
}

func (p *picky) Report(ctx context.Context, changed []online.Progress) ([]online.Progress, error) {
	kept, err := p.Local.Report(ctx, slices.DeleteFunc(slices.Clone(changed), func(c online.Progress) bool { return !slices.Contains(p.known, c.ID) }))
	var list []online.Progress
	for _, id := range p.known {
		i := slices.IndexFunc(kept, func(c online.Progress) bool { return c.ID == id })
		if i < 0 {
			list = append(list, online.Progress{ID: id})
		} else {
			list = append(list, kept[i])
		}
	}
	return list, err
}

func TestAchievementTheServiceLearnsLater(t *testing.T) {
	service := &picky{local(t), []string{"first"}}
	a := achievements(t, t.TempDir(), definitions(t))
	do(t, a.Unlock("first"), a.Unlock("crabs"), a.Send(t.Context(), service))
	if a.Pending() {
		t.Error("waits for a service that does not know the achievement")
	}
	service.known = append(service.known, "crabs")
	do(t, a.Send(t.Context(), service))
	if !a.Pending() {
		t.Error("missed that the service lacks the achievement")
	}
	do(t, a.Send(t.Context(), service))
	known, err := service.Report(t.Context(), nil)
	if err != nil || len(known) != 2 || known[1].Unlocked.IsZero() || a.Pending() {
		t.Errorf("the service knows %+v, %v, pending %t", known, err, a.Pending())
	}
}

// game is an app with both plugins.
type game struct {
	*testing.T
	*core.App
	saves  *saves.Plugin
	online *online.Plugin
}

func start(t *testing.T, dir string, cfg online.Config) game {
	t.Helper()
	g := game{T: t, saves: saves.NewPlugin(saves.Config{Dir: dir}), online: online.NewPlugin(cfg)}
	g.App = core.NewApp(g.online, g.saves)
	do(t, g.Start())
	return g
}

func (g game) until(what string, ok func() bool) {
	g.Helper()
	for end := time.Now().Add(10 * time.Second); !ok(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			g.Fatal("waited too long for", what)
		}
		do(g.T, core.ManualDriver{}.Step(g.App))
	}
}

func TestPlugin(t *testing.T) {
	cloud, dir := local(t), t.TempDir()
	g := start(t, dir, online.Config{Cloud: cloud, Service: cloud, Achievements: definitions(t), Retry: time.Millisecond})
	_, err := g.saves.Store().Save("auto", saves.Meta{}, []byte("x"))
	do(t, err)

	// Offline the game goes on and achievements wait.
	cloud.SetOffline(true)
	do(t, g.online.Achievements().Unlock("first"))
	g.until("offline", func() bool { return g.online.Status().State == online.Offline })
	cloud.SetOffline(false)
	g.until("the achievement", func() bool { return !g.online.Achievements().Pending() })

	// A slow cloud holds up no frame, and the player can cancel.
	cloud.SetDelay(time.Hour)
	var result error
	done := false
	cancel := g.online.Sync(func(_ online.Report, err error) { result, done = err, true })
	g.until("work", func() bool { return g.online.Status().State == online.Working })
	for range 10 {
		do(t, core.ManualDriver{}.Step(g.App))
	}
	if done {
		t.Fatal("done before the cloud answered")
	}
	cancel()
	g.until("the cancellation", func() bool { return done })
	if !errors.Is(result, context.Canceled) {
		t.Error(result)
	}

	// Quitting does not wait for the cloud and keeps the achievements.
	g.online.Sync(func(online.Report, error) { t.Error("called after the end") })
	g.until("work", func() bool { return g.online.Status().State == online.Working })
	do(t, g.online.Achievements().Add("crabs", 2))
	quit := time.Now()
	do(t, g.Shutdown())
	if d := time.Since(quit); d > 3*time.Second {
		t.Error("quitting took", d)
	}

	cloud.SetDelay(0)
	g = start(t, dir, online.Config{Cloud: cloud, Achievements: definitions(t)})
	if v := g.online.Achievements().All()[1].Value; v != 2 {
		t.Error("the achievement has", v)
	}
	var r online.Report
	done = false
	g.online.Sync(func(got online.Report, err error) { r, result, done = got, err, true })
	g.until("the sync", func() bool { return done })
	if result != nil || does(r) != "up:auto " {
		t.Error(does(r), result)
	}
	do(t, g.Shutdown())
}

// full has no room for one slot.
type full struct {
	online.SaveCloud
	slot string
}

func (f full) Upload(ctx context.Context, slot, rev string, data []byte, replaces string) error {
	if slot == f.slot {
		return fmt.Errorf("%w: 3 bytes over", online.ErrFull)
	}
	return f.SaveCloud.Upload(ctx, slot, rev, data, replaces)
}

func TestFullCloud(t *testing.T) {
	a := newComputer(t, full{local(t), "auto"}, 1)
	a.save("auto", "a")
	a.save("manual-1", "m")
	if r := a.sync("up:manual-1 fail:auto "); !errors.Is(r.Failed[0].Err, online.ErrFull) {
		t.Error(r.Failed[0].Err)
	}
	a.has("auto", "a")
}

// pumped answers only through callbacks that a system of the app runs, as the
// libraries of stores do.
type pumped struct {
	core.BasePlugin
	*online.Local
	calls chan func()
	mute  atomic.Bool // no callback arrives any more
}

func (*pumped) ID() string { return "store" }

func (p *pumped) Build(app *core.App) error {
	return app.AddSystem(core.Update, core.System{Name: "store.callbacks", Run: func(*core.SystemCtx) {
		for !p.mute.Load() {
			select {
			case call := <-p.calls:
				call()
			default:
				return
			}
		}
	}})
}

func (p *pumped) wait(ctx context.Context) error {
	answered := make(chan struct{})
	p.calls <- func() { close(answered) }
	select {
	case <-answered:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (p *pumped) Upload(ctx context.Context, slot, rev string, data []byte, replaces string) error {
	if err := p.wait(ctx); err != nil {
		return err
	}
	return p.Local.Upload(ctx, slot, rev, data, replaces)
}

func (p *pumped) Report(ctx context.Context, changed []online.Progress) ([]online.Progress, error) {
	if err := p.wait(ctx); err != nil {
		return nil, err
	}
	return p.Local.Report(ctx, changed)
}

func TestCallbacks(t *testing.T) {
	store := &pumped{Local: local(t), calls: make(chan func(), 8)}
	sp := saves.NewPlugin(saves.Config{Dir: t.TempDir()})
	op := online.NewPlugin(online.Config{Cloud: store, Service: store, Achievements: definitions(t), Retry: time.Millisecond})
	g := game{t, core.NewApp(store, op, sp), sp, op}
	do(t, g.Start())
	_, err := sp.Store().Save("auto", saves.Meta{}, []byte("x"))
	do(t, err, op.Achievements().Unlock("first"))
	did := ""
	op.Sync(func(r online.Report, err error) { did = fmt.Sprint(does(r), err) })
	g.until("both", func() bool { return did != "" && !op.Achievements().Pending() })
	if did != "up:auto <nil>" {
		t.Error(did)
	}
	// Quitting with an answer outstanding does not hang.
	store.mute.Store(true)
	do(t, op.Achievements().Unlock("crabs"))
	g.until("work", func() bool { return op.Status().State == online.Working })
	quit := time.Now()
	do(t, g.Shutdown())
	if d := time.Since(quit); d > 3*time.Second {
		t.Error("quitting took", d)
	}
}

func TestPluginWithoutServices(t *testing.T) {
	g := start(t, t.TempDir(), online.Config{Achievements: definitions(t)})
	do(t, g.online.Achievements().Unlock("first"))
	var result error
	g.online.Sync(func(_ online.Report, err error) { result = err })
	g.until("an answer", func() bool { return result != nil })
	if !errors.Is(result, online.ErrOff) || g.online.Status().State != online.Off {
		t.Error(result, g.online.Status())
	}
	do(t, g.Shutdown())
}
