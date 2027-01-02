package steam

import (
	"bytes"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core/online"
	"github.com/trogonengine/trogon/foundation/core/saves"
)

// store returns an empty store of saves, a computer of its own. Its clock
// stands still, so that saves of alike payloads have one size.
func store(t *testing.T) *saves.Store {
	t.Helper()
	s, err := saves.Open(saves.Config{Dir: t.TempDir(), Now: func() time.Time { return time.Unix(1, 0) }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ok(t, s.Close()) })
	return s
}

// save returns a save and its revision.
func save(t *testing.T, payload string) ([]byte, string) {
	t.Helper()
	s := store(t)
	_, err := s.Save("slot-1", saves.Meta{}, []byte(payload))
	ok(t, err)
	data, info, err := s.Export("slot-1")
	ok(t, err)
	return data, info.Revision
}

// TestCloudSync carries a save from one computer to another.
func TestCloudSync(t *testing.T) {
	c := openClient(t)
	here, there := store(t), store(t)
	_, err := here.Save("auto", saves.Meta{}, []byte("gold 5"))
	ok(t, err)
	for _, s := range []*saves.Store{here, there} {
		y, err := online.NewSyncer(s, c.Cloud())
		if err != nil {
			t.Fatal(err)
		}
		_, err = y.Sync(t.Context())
		ok(t, err)
	}
	got, err := there.Load("auto")
	ok(t, err)
	check(t, "payload", string(got.Payload), "gold 5")
}

func TestCloud(t *testing.T) {
	c := openClient(t)
	ctx := t.Context()
	cloud := c.Cloud()
	check(t, "Account", cloud.Account(), me.String())
	one, first := save(t, "1")
	two, second := save(t, "2")

	ok(t, cloud.Upload(ctx, "slot-1", first, one, ""))
	list, err := cloud.List(ctx)
	ok(t, err)
	if !slices.Equal(list, []online.CloudSave{{Slot: "slot-1", Revision: first}}) {
		t.Errorf("got %v", list)
	}
	if err := cloud.Upload(ctx, "slot-1", second, two, ""); !errors.Is(err, saves.ErrChanged) {
		t.Errorf("wrote over a save it did not know: %v", err)
	}
	ok(t, cloud.Upload(ctx, "slot-1", second, two, first))
	data, err := cloud.Download(ctx, "slot-1")
	ok(t, err)
	if !bytes.Equal(data, two) {
		t.Error("the save has changed on the way")
	}
	if err := cloud.Delete(ctx, "slot-1", first); !errors.Is(err, saves.ErrChanged) {
		t.Errorf("deleted a newer save: %v", err)
	}
	ok(t, cloud.Delete(ctx, "slot-1", second))
	if _, err := cloud.Download(ctx, "slot-1"); !errors.Is(err, saves.ErrMissing) {
		t.Errorf("an empty slot: %v", err)
	}

	// A file that is no save is not taken for an empty slot.
	ok(t, cloud.Upload(ctx, "slot-2", "", []byte("half a file"), ""))
	list, err = cloud.List(ctx)
	ok(t, err)
	if len(list) != 1 || list[0].Revision == "" {
		t.Errorf("a damaged file: %v", list)
	}

	fake(t, c, "quota", "20")
	if err := cloud.Upload(ctx, "slot-3", first, one, ""); !errors.Is(err, online.ErrFull) {
		t.Errorf("no room: %v", err)
	}
	if err := cloud.Upload(ctx, "slot-3", first, make([]byte, MaxCloudFile+1), ""); !errors.Is(err, online.ErrFull) {
		t.Errorf("a file that is too big: %v", err)
	}
	fake(t, c, "quota", "1000000")
	fake(t, c, "write_result", "25")
	if err := cloud.Upload(ctx, "slot-3", first, one, ""); !errors.Is(err, online.ErrFull) {
		t.Errorf("too much for Steam: %v", err)
	}
	fake(t, c, "cloud", "0")
	if _, err := cloud.List(ctx); !errors.Is(err, online.ErrOffline) {
		t.Errorf("switched off: %v", err)
	}
}

// TestCloudEmptyFile syncs next to a file without bytes and then over it.
func TestCloudEmptyFile(t *testing.T) {
	c := openClient(t)
	ctx := t.Context()
	cloud := c.Cloud()
	one, first := save(t, "1")
	ok(t, cloud.Upload(ctx, "auto", "", nil, ""))
	ok(t, cloud.Upload(ctx, "slot-1", first, one, ""))
	list, err := cloud.List(ctx)
	ok(t, err)
	if !slices.Equal(list, []online.CloudSave{{Slot: "slot-1", Revision: first}}) {
		t.Errorf("got %v", list)
	}

	s := store(t)
	auto, err := s.Save("auto", saves.Meta{}, []byte("gold 5"))
	ok(t, err)
	y, err := online.NewSyncer(s, cloud)
	if err != nil {
		t.Fatal(err)
	}
	r, err := y.Sync(ctx)
	ok(t, err)
	if !slices.Equal(r.Uploaded, []string{"auto"}) || !slices.Equal(r.Downloaded, []string{"slot-1"}) || len(r.Failed) > 0 {
		t.Errorf("the sync did %+v", r)
	}
	list, err = cloud.List(ctx)
	ok(t, err)
	if !slices.Contains(list, online.CloudSave{Slot: "auto", Revision: auto.Revision}) {
		t.Errorf("got %v", list)
	}
}

// TestCloudUnreadableFile syncs next to a file that Steam cannot read.
func TestCloudUnreadableFile(t *testing.T) {
	c := openClient(t)
	ctx := t.Context()
	cloud := c.Cloud()
	one, first := save(t, "1")
	ok(t, cloud.Upload(ctx, "bad", first, one, ""))
	ok(t, cloud.Upload(ctx, "slot-1", first, one, ""))
	s := store(t)
	_, err := s.Save("auto", saves.Meta{}, []byte("gold 5"))
	ok(t, err)
	y, err := online.NewSyncer(s, c.Cloud())
	ok(t, err)
	fake(t, c, "unreadable", "saves/bad.save")
	r, err := y.Sync(ctx)
	ok(t, err)
	if !slices.Equal(r.Uploaded, []string{"auto"}) || !slices.Equal(r.Downloaded, []string{"slot-1"}) ||
		len(r.Failed) != 1 || r.Failed[0].Slot != "bad" || !errors.Is(r.Failed[0].Err, Result(37)) {
		t.Errorf("the sync did %+v", r)
	}
	fake(t, c, "unreadable", "none")
	r, err = y.Sync(ctx)
	ok(t, err)
	if !slices.Equal(r.Downloaded, []string{"bad"}) || len(r.Failed) > 0 {
		t.Errorf("the next sync did %+v", r)
	}
}

// TestCloudSameSecond changes a slot faster than the times of its file tell.
func TestCloudSameSecond(t *testing.T) {
	c := openClient(t)
	ctx := t.Context()
	cloud := c.Cloud()
	one, first := save(t, "1")
	two, second := save(t, "2")
	if len(one) != len(two) {
		t.Fatalf("the saves have %d and %d bytes", len(one), len(two))
	}
	holds := func(revision string) {
		t.Helper()
		list, err := cloud.List(ctx)
		ok(t, err)
		if !slices.Equal(list, []online.CloudSave{{Slot: "slot-1", Revision: revision}}) {
			t.Errorf("got %v, want %s", list, revision)
		}
	}
	fake(t, c, "same_second", "1")
	ok(t, cloud.Upload(ctx, "slot-1", first, one, ""))
	holds(first)
	ok(t, cloud.Upload(ctx, "slot-1", second, two, first))
	if err := cloud.Delete(ctx, "slot-1", first); !errors.Is(err, saves.ErrChanged) {
		t.Errorf("deleted a newer save: %v", err)
	}
	holds(second)
	ok(t, cloud.Delete(ctx, "slot-1", second))
	ok(t, cloud.Upload(ctx, "slot-1", first, one, ""))
	holds(first)
}
