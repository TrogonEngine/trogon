// Package steam connects a game to Steam. It is optional: a game that does
// not import it has no Steam code, and one that does also runs without Steam.
//
// [Open] loads the library of the Steamworks SDK from beside the program. It
// always returns a [Client]. Where Steam is missing, its methods return
// nothing or [ErrUnavailable]. The library belongs to Valve and is not part of
// the engine.
//
// One thread makes all calls to Steam. The methods hand their work over to it
// and may be called from any goroutine.
package steam

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/online"
	"github.com/trogonengine/trogon/network/steam/internal/steamlib"
)

const (
	// ErrUnavailable reports that the game runs without Steam. It matches
	// [online.ErrOffline] too.
	ErrUnavailable unavailable = "steam: not available"
	// ErrRestart asks the game to end at once: Steam starts it again.
	ErrRestart core.Error = "steam: the game is started again through Steam"
	// ErrRefused reports a call that Steam did not accept, for example
	// because of a wrong name. Steam gives no reason.
	ErrRefused core.Error = "steam: the call was refused"
	// ErrOpen reports a second Client or Server. Steam allows one for each
	// process.
	ErrOpen core.Error = "steam: already open in this process"
)

type unavailable string

func (e unavailable) Error() string        { return string(e) }
func (e unavailable) Is(target error) bool { return target == online.ErrOffline }

// AppID is the number of a game or a DLC in the store.
type AppID uint32

// ID is a player, lobby or game server.
type ID uint64

// String returns the ID in decimal, as Steam writes it.
func (id ID) String() string { return strconv.FormatUint(uint64(id), 10) }

// Config says how to start Steam.
type Config struct {
	App AppID
	// Restart starts the game again through the Steam client if the player
	// started it another way. Set it in the build for the store. A file
	// steam_appid.txt in the working directory prevents it.
	Restart bool
	// Library is the path of the SDK's library. Empty means the library
	// beside the program: libsteam_api.so or steam_api64.dll.
	Library string
}

func libraryPath(path string) (string, error) {
	if path != "" {
		return filepath.Abs(path)
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	name := "libsteam_api.so"
	if runtime.GOOS == "windows" {
		name = "steam_api64.dll"
	}
	return filepath.Join(filepath.Dir(exe), name), nil
}

// Client is Steam for the player of this computer.
type Client struct {
	*Session
	app   AppID
	input *Input
}

// Session is what a [Client] and a [Server] have in common: the callbacks and
// the network.
type Session struct {
	lib    *steamlib.Lib // nil without Steam
	why    error         // the reason
	server bool
	group  *core.TaskGroup
	thread *core.ThreadExecutor
	stop   func() // the library's own, on the thread
	closed sync.Once

	// Only the thread uses these.
	ended    bool
	pipe     int32
	results  map[uint64]func(data []byte, err error) // by call
	expected []*expectation
	polls    []func()          // run with the callbacks
	writing  map[uint64][]byte // by call, as Steam may still read the data

	mu         sync.Mutex
	events     []Event
	transports []*Transport
}

// opened holds back a second session: the library's state is the process's.
var opened atomic.Bool

// Open starts Steam. Call it at the start of main, before the window is made,
// so that the overlay can attach to it. The client is never nil. On
// [ErrRestart] the game has to end. After any other error it can go on
// without Steam.
func Open(cfg Config) (*Client, error) {
	c := &Client{app: cfg.App}
	var err error
	c.Session, err = open(cfg.Library, func(s *Session) error {
		if cfg.App == 0 {
			return errors.New("steam: Config.App is missing")
		}
		if cfg.Restart && s.lib.Call("SteamAPI_RestartAppIfNecessary", uint32(cfg.App)).Bool() {
			return ErrRestart
		}
		if err := started("SteamAPI_InitFlat", func(message []byte) int {
			return s.lib.Call("SteamAPI_InitFlat", message).Int()
		}); err != nil {
			return err
		}
		s.stop = func() { s.lib.Call("SteamAPI_Shutdown") }
		s.pipe = int32(s.lib.Call("SteamAPI_GetHSteamPipe").Int())
		return s.lib.Bind(steamlib.ClientInterfaces)
	})
	return c, err
}

// started runs an init function of the library.
func started(name string, f func(message []byte) int) error {
	message := make([]byte, 1024)
	if code := f(message); code != 0 {
		return fmt.Errorf("%w: %s: %s", ErrUnavailable, name, cmp.Or(steamlib.Text(message), "error "+strconv.Itoa(code)))
	}
	return nil
}

// open loads the library and runs start on the thread of its own that makes
// all calls. The session it returns is without Steam if there is an error.
func open(library string, start func(*Session) error) (*Session, error) {
	without := func(err error) (*Session, error) {
		if !errors.Is(err, ErrUnavailable) && !errors.Is(err, ErrRestart) {
			err = fmt.Errorf("%w: %w", ErrUnavailable, err)
		}
		return &Session{why: err}, err
	}
	path, err := libraryPath(library)
	if err != nil {
		return without(err)
	}
	if !opened.CompareAndSwap(false, true) {
		return without(ErrOpen)
	}
	s := &Session{results: map[uint64]func([]byte, error){}, writing: map[uint64][]byte{}}
	s.group = core.NewTaskGroup(context.Background(), "steam", nil)
	s.thread, err = core.StartThreadExecutor(s.group, "steam", 0)
	if err == nil {
		err = s.thread.Call(context.Background(), func() error {
			lib, err := steamlib.Open(path)
			if err != nil {
				return err
			}
			s.lib = lib
			if err := start(s); err != nil {
				return err
			}
			lib.Call("SteamAPI_ManualDispatch_Init")
			return nil
		})
	}
	if err != nil {
		return without(errors.Join(err, s.close()))
	}
	return s, nil
}

// Available reports whether Steam is there.
func (s *Session) Available() bool { return s.lib != nil }

// Err returns why Steam is not available, or nil.
func (s *Session) Err() error { return s.why }

// Close ends the connection to Steam. Calls that wait return
// [ErrUnavailable], as do all later ones.
func (s *Session) Close() error {
	if s.lib == nil {
		return nil
	}
	return s.close()
}

func (s *Session) close() (err error) {
	s.closed.Do(func() {
		if s.thread != nil && s.lib != nil {
			err = s.thread.Call(context.Background(), func() error {
				s.ended = true
				if s.stop != nil {
					s.stop()
				}
				return s.lib.Close()
			})
		}
		err = errors.Join(err, s.group.Shutdown(5*time.Second))
		opened.Store(false)
	})
	return err
}

// do runs f on the thread that makes all calls and waits for it. Without
// Steam f does not run.
func (s *Session) do(f func()) error {
	if s.lib == nil {
		return cmp.Or(s.why, error(ErrUnavailable))
	}
	err := s.thread.Call(context.Background(), func() error {
		if s.ended {
			return core.ErrThreadClosed
		}
		f()
		return nil
	})
	if errors.Is(err, core.ErrThreadClosed) {
		return fmt.Errorf("%w: closed", ErrUnavailable)
	}
	if p, ok := errors.AsType[*core.PanicError](err); ok {
		panic(p) // a mistake in this package or in a function of the game
	}
	return err
}

// get returns what f returns on the thread, or a zero value without Steam.
func get[T any](s *Session, f func() T) (v T) {
	_ = s.do(func() { v = f() })
	return v
}

// ask runs a call that reports success as a bool.
func (s *Session) ask(name string, args ...any) error {
	ok := false
	if err := s.do(func() { ok = s.lib.Call(name, args...).Bool() }); err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: %s", ErrRefused, name)
	}
	return nil
}

// tell runs a call without a result.
func (s *Session) tell(name string, args ...any) error {
	return s.do(func() { s.lib.Call(name, args...) })
}

// Frame takes the callbacks that arrived. [Plugin] calls it once a frame. A
// program without an app calls it itself, about 60 times a second.
func (s *Session) Frame() error { return s.do(s.pump) }

func (s *Session) pump() {
	s.lib.Call("SteamAPI_ManualDispatch_RunFrame", s.pipe)
	for s.lib.NextCallback(s.pipe, s.callback) {
	}
	for _, f := range s.polls {
		f()
	}
	s.mu.Lock()
	transports := s.transports
	s.mu.Unlock()
	for _, t := range transports {
		t.receive()
	}
}

func (s *Session) callback(id int32, data []byte) {
	if id == steamlib.IDCallCompleted {
		done, err := steamlib.Decode[steamlib.CallCompleted](data)
		delete(s.writing, done.Call)
		f := s.results[done.Call]
		if err != nil || f == nil {
			return // nobody waits any more
		}
		delete(s.results, done.Call)
		result, failed := make([]byte, max(done.Size, 1)), false
		if !s.lib.Call("SteamAPI_ManualDispatch_GetAPICallResult", s.pipe, done.Call, result, int32(len(result)), done.ID, &failed).Bool() || failed {
			err = fmt.Errorf("steam: the connection was lost: %w", online.ErrOffline)
		}
		f(result, err)
		return
	}
	taken := false
	s.expected = slices.DeleteFunc(s.expected, func(e *expectation) bool {
		if e.id != id || taken && !e.shared || !e.take(data) {
			return false
		}
		taken = true
		return true
	})
	s.event(id, data)
}

// expectation is somebody who waits for a callback. take reports whether it
// was the right one. The answer to a call goes to one of those who wait for
// it, but news that is shared goes to all.
type expectation struct {
	id     int32
	shared bool
	take   func(data []byte) bool
}

// call starts an asynchronous call and waits for its result. then, if not nil,
// runs on the thread once the result is there.
func call[T any](ctx context.Context, s *Session, start func() uint64, then func(T) error) (result T, err error) {
	return callLate(ctx, s, start, then, nil)
}

// callLate is call for something that has to be undone if nobody hears of it:
// late, if not nil, runs on the thread with a result that comes after ctx has
// ended.
func callLate[T any](ctx context.Context, s *Session, start func() uint64, then func(T) error, late func(T)) (result T, err error) {
	done := make(chan error, 1)
	var handle uint64
	err = s.do(func() {
		handle = start()
		if handle == 0 {
			done <- ErrRefused
			return
		}
		s.results[handle] = func(data []byte, err error) {
			if err == nil {
				result, err = steamlib.Decode[T](data)
			}
			if err == nil && then != nil {
				err = then(result)
			}
			done <- err
		}
	})
	if err == nil {
		err = s.wait(ctx, done, func() {
			_, waits := s.results[handle]
			delete(s.results, handle)
			switch {
			case late == nil:
			case waits:
				s.results[handle] = func(data []byte, err error) {
					if err != nil {
						return
					}
					if v, err := steamlib.Decode[T](data); err == nil {
						late(v)
					}
				}
			case <-done == nil: // it came in the same moment
				late(result)
			}
		})
	}
	if err != nil {
		var zero T
		return zero, err
	}
	return result, nil
}

// expect runs start on the thread and waits for a callback that match accepts.
func expect[T any](ctx context.Context, s *Session, id int32, start func() error, match func(T) bool) (result T, err error) {
	done := make(chan error, 1)
	e := &expectation{id: id, shared: id == steamlib.IDServersConnected, take: func(data []byte) bool {
		v, err := steamlib.Decode[T](data)
		if err != nil || !match(v) {
			return false
		}
		result = v
		done <- nil
		return true
	}}
	forget := func() {
		for i, other := range s.expected {
			if other == e {
				s.expected = append(s.expected[:i:i], s.expected[i+1:]...)
				return
			}
		}
	}
	var refused error
	err = s.do(func() {
		s.expected = append(s.expected, e)
		if refused = start(); refused != nil {
			forget()
		}
	})
	if err = cmp.Or(err, refused); err == nil {
		err = s.wait(ctx, done, forget)
	}
	if err != nil {
		var zero T
		return zero, err
	}
	return result, nil
}

// wait waits for done. It takes callbacks itself, as no frame may run: while
// the game loads or ends, or in a program without an app. forget runs on the
// thread if ctx ends first, so nothing is written after the return.
func (s *Session) wait(ctx context.Context, done <-chan error, forget func()) error {
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case err := <-done:
			return err
		case <-ctx.Done():
			_ = s.do(forget)
			return ctx.Err()
		case <-tick.C:
			if err := s.do(s.pump); err != nil {
				return err
			}
		}
	}
}
