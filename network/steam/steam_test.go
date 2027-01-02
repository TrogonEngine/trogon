package steam

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/online"
	"github.com/trogonengine/trogon/network/steam/internal/fakesteam"
)

// The people of the fake library.
const (
	me        ID = 0x0110000100000001
	ana       ID = 0x0110000100000002
	bob       ID = 0x0110000100000003
	theServer ID = 0x0140000000000009
	coopLobby ID = 0x0186000000000001
)

func openClient(t *testing.T) *Client {
	t.Helper()
	c, err := Open(Config{App: 480, Library: fakesteam.Build(t)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := c.Close(); err != nil {
			t.Error(err)
		}
	})
	return c
}

// fake sets a switch of the fake library.
func fake(t *testing.T, c *Client, name, value string) {
	t.Helper()
	if err := c.SetPresence("fake:"+name, value); err != nil {
		t.Fatal(err)
	}
}

// push makes the fake library send a callback with the fields.
func push(t *testing.T, c *Client, id int, fields ...any) {
	t.Helper()
	var data []byte
	for _, f := range fields {
		var err error
		if data, err = binary.Append(data, binary.LittleEndian, f); err != nil {
			t.Fatal(err)
		}
	}
	fake(t, c, "push", fmt.Sprintf("%d %s", id, hex.EncodeToString(data)))
}

func check(t *testing.T, what string, got, want any) {
	t.Helper()
	if fmt.Sprintf("%#v", got) != fmt.Sprintf("%#v", want) {
		t.Errorf("%s: got %#v, want %#v", what, got, want)
	}
}

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Error(err)
	}
}

func events(t *testing.T, s *Session) []Event {
	t.Helper()
	ok(t, s.Frame())
	var list []Event
	for e, more := s.Next(); more; e, more = s.Next() {
		list = append(list, e)
	}
	return list
}

func TestWithoutSteam(t *testing.T) {
	c, err := Open(Config{App: 480, Library: filepath.Join(t.TempDir(), "libsteam_api.so")})
	if !errors.Is(err, ErrUnavailable) || !errors.Is(err, online.ErrOffline) {
		t.Errorf("a missing library: %v", err)
	}
	if c.Available() || c.ID() != 0 || c.Owned() || c.Friends() != nil || c.Name() != "" || c.Picture(ana) != nil {
		t.Error("something is there without Steam")
	}
	if _, more := c.Next(); more {
		t.Error("an event without Steam")
	}
	for name, err := range map[string]error{
		"Err": c.Err(), "Frame": c.Frame(), "SetPresence": c.SetPresence("status", "x"), "OpenOverlay": c.OpenOverlay("friends"),
		"StoreStats": c.StoreStats(t.Context()), "AddScreenshot": c.AddScreenshot(image.NewNRGBA(image.Rect(0, 0, 1, 1))),
		"CheckTicket": c.CheckTicket(ana, nil), "WaitConnected": c.WaitConnected(t.Context()),
	} {
		if !errors.Is(err, ErrUnavailable) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := c.Transport(TransportConfig{}); !errors.Is(err, ErrUnavailable) {
		t.Errorf("Transport: %v", err)
	}
	if _, err := c.Cloud().List(t.Context()); !errors.Is(err, online.ErrOffline) {
		t.Errorf("Cloud: %v", err)
	}
	if _, err := c.OpenInput(InputConfig{}); !errors.Is(err, ErrUnavailable) {
		t.Errorf("OpenInput: %v", err)
	}
	ok(t, c.Close())
}

func TestStart(t *testing.T) {
	c, err := Open(Config{App: 480, Library: fakesteam.Build(t, "INIT_RESULT=2")})
	if c.Available() || !errors.Is(err, ErrUnavailable) || !strings.Contains(err.Error(), "no Steam here") {
		t.Errorf("a failed start: %v", err)
	}

	restart := fakesteam.Build(t, "RESTART=1")
	if c, err := Open(Config{App: 480, Library: restart, Restart: true}); err != ErrRestart && !errors.Is(err, ErrRestart) || c.Available() {
		t.Errorf("a restart: %v", err)
	}
	c, err = Open(Config{App: 480, Library: restart})
	if err != nil {
		t.Errorf("without Restart: %v", err)
	}
	if other, err := Open(Config{App: 480, Library: restart}); !errors.Is(err, ErrOpen) || other.Available() {
		t.Errorf("a second client: %v", err)
	}
	ok(t, c.Close())
	ok(t, c.Close())
	if err := c.Frame(); !errors.Is(err, ErrUnavailable) {
		t.Errorf("a frame after the end: %v", err)
	}
	if c, err := Open(Config{Library: restart}); err == nil || c.Available() {
		t.Error("started without an app ID")
	}
}

func TestPlayer(t *testing.T) {
	c := openClient(t)
	check(t, "ID", c.ID(), me)
	check(t, "Name", c.Name(), "Jonas ☂")
	check(t, "Connected", c.Connected(), true)
	fake(t, c, "logged_on", "0")
	check(t, "Connected", c.Connected(), false)
	check(t, "Owned", c.Owned(), true)
	check(t, "Borrowed", c.Borrowed(), false)
	check(t, "Owner", c.Owner(), me)
	check(t, "Language", c.Language(), "portuguese")
	check(t, "Branch", c.Branch(), "nightly")
	lobby, found := c.LaunchLobby()
	check(t, "LaunchLobby", []any{lobby, found}, []any{ID(7), true})
	check(t, "OnSteamDeck", c.OnSteamDeck(), true)
	check(t, "BigPicture", c.BigPicture(), true)
}

func TestDLC(t *testing.T) {
	c := openClient(t)
	check(t, "DLC", c.DLC(), []DLC{{481, "Pack 1", true, true}, {482, "Pack 2", true, false}})
	check(t, "HasDLC", c.HasDLC(482), false)
	done, total, loading := c.DLCProgress(482)
	check(t, "DLCProgress", []any{done, total, loading}, []any{uint64(1), uint64(4), true})
	ok(t, c.InstallDLC(482))
	check(t, "events", events(t, c.Session), []Event{DLCInstalled{482}})
}

func TestFriendsAndOverlay(t *testing.T) {
	c := openClient(t)
	check(t, "Friends", c.Friends(), []Friend{{ana, "Ana", StateOnline, 480, coopLobby}, {bob, "Bob", StateOffline, 0, 0}})
	check(t, "Picture", c.Picture(ana).Pix, []byte{0, 1, 2, 3, 4, 5, 6, 7})
	if c.Picture(bob) != nil {
		t.Error("a picture that is not there")
	}
	ok(t, c.SetPresence("status", "At sea"))
	check(t, "PresenceOf", c.PresenceOf(me, "status"), "At sea")
	if err := c.SetPresence("status", strings.Repeat("x", 256)); !errors.Is(err, ErrRefused) {
		t.Errorf("a text that is too long: %v", err)
	}
	ok(t, c.ClearPresence())
	check(t, "PresenceOf", c.PresenceOf(me, "status"), "")
	ok(t, c.Invite(ana, "room 5"))
	ok(t, c.PlayedWith(ana))

	ok(t, c.SetOverlayCorner(TopLeft))
	for want, open := range map[string]func() error{
		"friends":             func() error { return c.OpenOverlay("friends") },
		"steamid":             func() error { return c.OpenProfile(ana) },
		"https://example.com": func() error { return c.OpenPage("https://example.com") },
		"store 481":           func() error { return c.OpenStore(481) },
		"invite":              func() error { return c.OpenInvite(coopLobby) },
	} {
		ok(t, open())
		check(t, "opened", c.PresenceOf(0, "fake:opened"), want)
	}
	fake(t, c, "overlay", "0")
	if err := c.OpenOverlay("friends"); c.OverlayEnabled() || !errors.Is(err, ErrRefused) {
		t.Errorf("an overlay that is off: %v", err)
	}
}

func TestEvents(t *testing.T) {
	c := openClient(t)
	var room [256]byte
	copy(room[:], "room 5")
	push(t, c, 331, uint8(1), [3]byte{}, uint32(480), uint32(0))
	push(t, c, 103, int32(3))
	push(t, c, 304, ana, int32(1))
	push(t, c, 333, coopLobby, ana)
	push(t, c, 337, ana, room)
	push(t, c, 503, ana, coopLobby, uint64(480))
	push(t, c, 506, coopLobby, bob, ana, uint32(8))
	push(t, c, 512, coopLobby, ana, uint32(0))
	push(t, c, 1014, uint8(0))
	push(t, c, 704, uint8(0))
	push(t, c, 331, uint8(1)) // cut short
	push(t, c, 99999, uint8(0))
	check(t, "events", events(t, c.Session), []Event{
		OverlayChanged{true}, ConnectionChanged{Err: Result(3)}, FriendChanged{ana}, LobbyJoinRequested{coopLobby, ana},
		JoinRequested{ana, "room 5"}, LobbyInvited{coopLobby, ana}, LobbyMemberChanged{coopLobby, bob, ana, false},
		LobbyLost{coopLobby}, LaunchChanged{}, QuitRequested{},
	})

	for range maxEvents/200 + 1 {
		for range 200 {
			push(t, c, 1014, uint8(0))
		}
		ok(t, c.Frame())
	}
	if n := len(events(t, c.Session)); n != maxEvents {
		t.Errorf("%d events are waiting", n)
	}
}

func TestKeyboardAndScreenshots(t *testing.T) {
	c := openClient(t)
	ok(t, c.ShowKeyboard(KeyboardLine, image.Rect(1, 2, 4, 6)))
	ok(t, c.HideKeyboard())
	ok(t, c.EnterText(TextEntry{Title: "Name", Text: "x", Max: 20}))
	check(t, "events", events(t, c.Session), []Event{TextEntered{"olá", true}})

	img := image.NewNRGBA(image.Rect(5, 5, 7, 6))
	img.Set(5, 5, color.NRGBA{10, 20, 30, 255})
	ok(t, c.AddScreenshot(img))
	ok(t, c.HookScreenshots(true))
	ok(t, c.TakeScreenshot())
	check(t, "events", events(t, c.Session), []Event{ScreenshotSaved{}, ScreenshotRequested{}})
	if err := c.AddScreenshot(image.NewNRGBA(image.Rect(0, 0, 1, 1))); !errors.Is(err, ErrRefused) {
		t.Errorf("a refused picture: %v", err)
	}
}

func TestTickets(t *testing.T) {
	c := openClient(t)
	ticket, err := c.AuthTicket(t.Context(), theServer)
	if err != nil {
		t.Fatal(err)
	}
	check(t, "ticket", string(ticket.Data), "ticket")
	ok(t, c.CheckTicket(ana, ticket.Data))
	push(t, c, 143, bob, int32(6), bob)
	check(t, "events", events(t, c.Session), []Event{PlayerChecked{ana, ana, nil}, PlayerChecked{bob, bob, TicketError(6)}})
	ok(t, c.EndTicket(ana))
	ok(t, ticket.Cancel())
	if c.CheckTicket(ana, []byte("made up")) == nil {
		t.Error("took a made-up ticket")
	}
	web, err := c.WebTicket(t.Context(), "shop")
	if err != nil || string(web.Data) != "web" {
		t.Errorf("%v, %v", web, err)
	}
}

func TestPlugin(t *testing.T) {
	c := openClient(t)
	app := core.NewApp(NewPlugin(c))
	ok(t, app.Start())
	push(t, c, 1014, uint8(0))
	ok(t, app.RunStage(core.PreUpdate))
	if got, _ := app.Resource[*Client](); got != c {
		t.Error("the client is no resource")
	}
	if e, _ := c.Next(); e != (LaunchChanged{}) {
		t.Errorf("got %v", e)
	}
	ok(t, app.Shutdown())
	if err := c.Frame(); !errors.Is(err, ErrUnavailable) {
		t.Errorf("Steam is open after the end of the app: %v", err)
	}
}

func TestWait(t *testing.T) {
	c := openClient(t)
	fake(t, c, "hold", "1")
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if err := c.StoreStats(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("no answer: %v", err)
	}
	_ = c.do(func() { check(t, "left behind", len(c.expected)+len(c.results), 0) })

	// The end of the game wakes those who wait.
	done := make(chan error)
	group := core.NewTaskGroup(t.Context(), "test", nil)
	ok(t, group.Go("store", func(ctx context.Context) error { done <- c.StoreStats(context.Background()); return nil }))
	time.Sleep(50 * time.Millisecond)
	ok(t, c.Close())
	if err := <-done; !errors.Is(err, ErrUnavailable) {
		t.Errorf("closed: %v", err)
	}
	ok(t, group.Shutdown(time.Second))
}

// TestLateLobby: a lobby that is made after the caller has given up is left,
// as nobody knows its ID.
func TestLateLobby(t *testing.T) {
	c := openClient(t)
	fake(t, c, "hold", "1")
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if id, err := c.CreateLobby(ctx, LobbyPublic, 4); id != 0 || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("CreateLobby: %v, %v", id, err)
	}
	own := coopLobby + 1
	check(t, "members before the answer", c.LobbyMembers(own), []ID{me})
	var call uint64
	_ = c.do(func() {
		for call = range c.results {
		}
	})
	push(t, c, 703, call, int32(513), uint32(12))
	events(t, c.Session)
	check(t, "members after the answer", len(c.LobbyMembers(own)), 0)
	_ = c.do(func() { check(t, "left behind", len(c.results), 0) })

	// The answer comes in the moment in which the caller gives up. It gets the
	// lobby or the error, and is in the lobby only with the first.
	fake(t, c, "hold", "0")
	for own++; own < coopLobby+8; own++ {
		ctx, cancel := context.WithCancel(t.Context())
		_ = c.do(func() { c.polls = []func(){cancel} })
		_, err := c.CreateLobby(ctx, LobbyPublic, 4)
		events(t, c.Session)
		if in := len(c.LobbyMembers(own)) > 0; in != (err == nil) {
			t.Errorf("in the lobby: %v, but the caller got %v", in, err)
		}
	}
}

func TestWaitConnected(t *testing.T) {
	c := openClient(t)
	ok(t, c.WaitConnected(t.Context()))
	fake(t, c, "logged_on", "0")
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if err := c.WaitConnected(ctx); !errors.Is(err, online.ErrOffline) {
		t.Errorf("offline: %v", err)
	}
	push(t, c, 101, uint8(0))
	ok(t, c.WaitConnected(t.Context()))

	// One callback wakes everybody.
	ctx, cancel = context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan error, 3)
	for range cap(done) {
		go func() { done <- c.WaitConnected(ctx) }()
	}
	for get(c.Session, func() int { return len(c.expected) }) < cap(done) {
		time.Sleep(time.Millisecond)
	}
	push(t, c, 101, uint8(0))
	for range cap(done) {
		ok(t, <-done)
	}
}

func TestResult(t *testing.T) {
	if result(1) != nil || !errors.Is(result(3), online.ErrOffline) || errors.Is(result(15), online.ErrOffline) || result(15) != ResultDenied {
		t.Error("a result has the wrong meaning")
	}
	if !strings.Contains(Result(777).Error(), "777") {
		t.Error("an unknown result does not say its number")
	}
}

func TestLobbies(t *testing.T) {
	c := openClient(t)
	ctx := t.Context()
	found, err := c.FindLobbies(ctx, LobbySearch{Data: map[string]string{"mode": "coop"}, Numbers: []LobbyNumber{{"level", AtMost, -3}}, Slots: 1, Within: Worldwide, Max: 10})
	ok(t, err)
	check(t, "found", found, []ID{coopLobby})
	check(t, "LobbyData", c.LobbyData(coopLobby, "mode"), "coop")
	ok(t, c.JoinLobby(ctx, coopLobby))
	check(t, "members", c.LobbyMembers(coopLobby), []ID{ana, me})
	check(t, "owner", c.LobbyOwner(coopLobby), ana)
	if err := c.SetLobbyData(coopLobby, "mode", "x"); !errors.Is(err, ErrRefused) {
		t.Errorf("changed another player's lobby: %v", err)
	}
	ok(t, c.LeaveLobby(coopLobby))
	if err := c.JoinLobby(ctx, 5); err != LobbyGone {
		t.Errorf("a lobby that is gone: %v", err)
	}
	events(t, c.Session)

	own, err := c.CreateLobby(ctx, LobbyFriends, 4)
	ok(t, err)
	ok(t, c.SetLobbyKind(own, LobbyPublic))
	ok(t, c.SetLobbyLimit(own, 6))
	check(t, "limit", c.LobbyLimit(own), 6)
	ok(t, c.SetLobbyOpen(own, false))
	ok(t, c.InviteToLobby(own, ana))
	ok(t, c.SetMemberData(own, "ready", "yes"))
	check(t, "MemberData", c.MemberData(own, me, "ready"), "yes")
	ok(t, c.SetLobbyData(own, "mode", "race"))
	ok(t, c.SendLobbyMessage(own, []byte("hello\x00!")))
	if c.SendLobbyMessage(own, make([]byte, 5000)) == nil || c.SendLobbyMessage(own, nil) == nil {
		t.Error("sent a message of a wrong size")
	}
	check(t, "events", events(t, c.Session), []Event{LobbyChanged{own, own}, LobbyMessage{own, me, []byte("hello\x00!")}})

	if _, _, set := c.LobbyServer(own); set {
		t.Error("a server that nobody set")
	}
	address := mustAddress(t, "10.1.2.3:27015")
	ok(t, c.SetLobbyServer(own, theServer, address))
	server, at, set := c.LobbyServer(own)
	check(t, "LobbyServer", []any{server, at.String(), set}, []any{theServer, "10.1.2.3:27015", true})
	if c.SetLobbyServer(own, 0, mustAddress(t, "[::1]:1")) == nil {
		t.Error("took an IPv6 address")
	}
	ok(t, c.SetLobbyOwner(own, ana))
}

func TestStats(t *testing.T) {
	c := openClient(t)
	ok(t, c.SetStat("crabs", 3))
	ok(t, c.SetStatFloat("distance", 1.5))
	crabs, _ := c.Stat("crabs")
	distance, _ := c.StatFloat("distance")
	check(t, "stats", []any{crabs, distance}, []any{int32(3), float32(1.5)})
	if _, found := c.Stat("nothing"); found || !errors.Is(c.SetStat("nothing", 1), ErrRefused) {
		t.Error("found a statistic that is not there")
	}
	ok(t, c.StoreStats(t.Context()))
	fake(t, c, "store_result", "3")
	if err := c.StoreStats(t.Context()); !errors.Is(err, online.ErrOffline) {
		t.Errorf("stored without a connection: %v", err)
	}
	ok(t, c.ResetStats(true))
	crabs, _ = c.Stat("crabs")
	check(t, "crabs", crabs, int32(0))
}

func TestAchievements(t *testing.T) {
	c := openClient(t)
	s := c.Achievements(map[string]AchievementName{"win": {Achievement: "WIN"}, "crabs": {Achievement: "CRABS", Stat: "crabs"}})
	check(t, "Account", s.Account(), me.String())
	ok(t, c.SetStat("crabs", 5))
	known, err := s.Report(t.Context(), []online.Progress{
		{ID: "win", Value: 1, Unlocked: time.Now()}, {ID: "crabs", Value: 3}, {ID: "local", Value: 9},
	})
	ok(t, err)
	want := []online.Progress{{ID: "crabs", Value: 5}, {ID: "win", Unlocked: time.Unix(1700000000, 0).UTC()}}
	if !slices.Equal(known, want) {
		t.Errorf("got %v, want %v", known, want)
	}
	bad := c.Achievements(map[string]AchievementName{"win": {Achievement: "WNI"}})
	if _, err := bad.Report(t.Context(), nil); !errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), "WNI") {
		t.Errorf("a wrong name: %v", err)
	}
}

// Achievements that the app's settings lack, or a wrong name of a statistic,
// do not hold up the others.
func TestAchievementsWithWrongNames(t *testing.T) {
	c := openClient(t)
	defs := []online.Definition{
		{ID: "crabs", Name: "Crabs", Goal: 9}, {ID: "early", Name: "Early"}, {ID: "stat", Name: "Statistic"}, {ID: "win", Name: "Win"},
	}
	a, err := online.OpenAchievements(t.TempDir(), defs, nil)
	ok(t, err)
	defer func() { ok(t, a.Close()) }()
	s := c.Achievements(map[string]AchievementName{
		"win": {Achievement: "WIN"}, "crabs": {Achievement: "CRABS", Stat: "crabs"},
		"early": {Achievement: "NOT_PUBLISHED"}, "stat": {Achievement: "CRABS", Stat: "crusb"},
	})
	ok(t, c.SetStat("crabs", 5)) // from another computer
	ok(t, a.Unlock("early"))
	ok(t, a.Unlock("stat"))
	ok(t, a.Unlock("win"))
	for range 2 {
		err := a.Send(t.Context(), s)
		if !errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), "NOT_PUBLISHED") || !strings.Contains(err.Error(), "crusb") {
			t.Fatalf("wrong names: %v", err)
		}
		if n := strings.Count(err.Error(), "NOT_PUBLISHED"); n != 1 {
			t.Errorf("the error names it %d times", n)
		}
	}
	if crabs := a.All()[0]; crabs.Value != 5 {
		t.Errorf("progress from Steam is not taken over: %+v", crabs)
	}
	good := c.Achievements(map[string]AchievementName{"win": {Achievement: "WIN"}})
	known, err := good.Report(t.Context(), nil)
	if err != nil || len(known) != 1 || known[0].Unlocked.IsZero() {
		t.Errorf("Steam knows %v, %v", known, err)
	}
	if !a.Pending() {
		t.Error("what Steam refused is no longer queued")
	}
	// Once the names are right, the rest follows.
	fixed := c.Achievements(map[string]AchievementName{"win": {Achievement: "WIN"}, "crabs": {Achievement: "CRABS", Stat: "crabs"}})
	ok(t, a.Send(t.Context(), fixed))
	if a.Pending() {
		t.Error("still queued")
	}
}

func TestLeaderboards(t *testing.T) {
	c := openClient(t)
	ctx := t.Context()
	if _, err := c.Leaderboard(ctx, "worst"); err != ResultNotFound {
		t.Errorf("a missing board: %v", err)
	}
	_, err := c.CreateLeaderboard(ctx, "best", HighestFirst, FormatNumber)
	ok(t, err)
	board, err := c.Leaderboard(ctx, "best")
	if err != nil {
		t.Fatal(err)
	}
	rank, kept, err := board.Submit(ctx, 400, false, 1, -2)
	check(t, "a worse score", []any{rank, kept, err}, []any{1, false, nil})
	_, kept, _ = board.Submit(ctx, 950, false, 1, -2)
	check(t, "a better score", kept, true)
	check(t, "Count", board.Count(), 2)
	for name, f := range map[string]func() ([]Score, error){
		"Top":     func() ([]Score, error) { return board.Top(ctx, 1, 10) },
		"Around":  func() ([]Score, error) { return board.Around(ctx, 1, 1) },
		"Friends": func() ([]Score, error) { return board.Friends(ctx) },
	} {
		scores, err := f()
		ok(t, err)
		check(t, name, scores, []Score{{ana, 1, 900, []int32{11, -12}}, {me, 2, 950, []int32{11, -12}}})
	}
}

func TestInput(t *testing.T) {
	c := openClient(t)
	in, err := c.OpenInput(InputConfig{Manifest: "actions.vdf", Buttons: []string{"jump", "missing"}, Sticks: []string{"move"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.OpenInput(InputConfig{}); err == nil {
		t.Error("opened input twice")
	}
	pads := in.Controllers()
	if len(pads) != 1 || pads[0].Handle != 77 || pads[0].Kind != KindDualSense || pads[0].Pressed("jump") {
		t.Fatalf("before an action set: %+v", pads)
	}
	in.UseSet(0, "walk")
	ok(t, c.Frame())
	pad := in.Controllers()[0]
	x, y := pad.Stick("move")
	check(t, "state", []any{pad.Pressed("jump"), pad.Pressed("missing"), x, y}, []any{true, false, float32(0.25), float32(-0.5)})
	ok(t, in.Vibrate(77, 2, 0.5))
	ok(t, in.ShowBindings(77))
	check(t, "Prompts", in.Prompts(77, "walk", "jump"), []Prompt{{"A button", "/glyphs/a.png"}})
	check(t, "Prompts", in.Prompts(77, "walk", "move"), []Prompt(nil))
}

func TestWorkshop(t *testing.T) {
	c := openClient(t)
	ctx := t.Context()
	fake(t, c, "item_folder", "1700000000@/mods/1001")
	items, err := c.Items()
	ok(t, err)
	at := time.Unix(1700000000, 0).UTC()
	if len(items) != 1 || items[0] != (Item{ID: 1001, Installed: true, Folder: "/mods/1001", Size: 99, Updated: at}) {
		t.Errorf("got %+v", items)
	}
	ok(t, c.DownloadItem(1001))
	check(t, "events", events(t, c.Session), []Event{ItemDownloaded{1001, nil}})
	done, total := c.ItemProgress(1001)
	check(t, "progress", []uint64{done, total}, []uint64{5, 10})
	found, count, err := c.FindItems(ctx, ItemSearch{Text: "snow", Tags: []string{"maps"}, Order: BySearch})
	ok(t, err)
	check(t, "found", []any{count, len(found)}, []any{31, 1})
	check(t, "item", found[0], ItemInfo{1001, "Snow", "Cold.", ana, []string{"maps", "winter"}, at, at.Add(100 * time.Second), 12345, 7, 1, 0.75})

	p := Publication{Title: "Snow", Tags: []string{"maps", "winter"}, Visibility: VisiblePrivate, Folder: "mod", Preview: "p.png", Note: "First"}
	id, err := c.Publish(ctx, p)
	check(t, "Publish", []any{id, err}, []any{ItemID(1002), nil})
	p.ID, p.Title = 1002, "Ice"
	if id, err := c.Publish(ctx, p); id != 1002 || err != ResultInvalid {
		t.Errorf("a failed upload: %d, %v", id, err)
	}
	p.Visibility = VisiblePublic
	if _, err := c.Publish(ctx, p); !errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), "visibility") {
		t.Errorf("a refused field: %v", err)
	}
	if _, err := c.Publish(ctx, Publication{Title: "Snow"}); err == nil {
		t.Error("published nothing")
	}
	ok(t, c.Unsubscribe(ctx, 1001))
	items, _ = c.Items()
	check(t, "items", len(items), 0)
	ok(t, c.Subscribe(ctx, 1003))
}
