// Package hot lets a program go on after its Go code has changed.
//
// "uiscreen run ./mygame" builds the program when a file of it is saved. With
// this package, the new program then takes over from the old one: it starts
// while the old one still shows, gets what that one had, and the old one ends
// when the new one has drawn. If the new one does not build, or ends before
// it has drawn, the old one goes on.
//
//	type saved struct { Level string; Menu string }
//
//	h := hot.Start()
//	// open the window, and load what takes long
//	var s saved
//	if h.Load(&s) {
//		// go on at s
//	}
//	h.Serve(hot.Options{
//		Save: func() any { return saved{level, menu} },
//		Quit: window.Quit,
//		Wake: window.RequestRedraw,
//	})
//
//	h.Frame() // after each frame
//
// Started in another way, such as by a player, [Start] returns nil, and the
// methods of nil do nothing. So the calls can stay in the program.
//
// The package needs only the standard library.
package hot

import (
	"bufio"
	"encoding/json"
	"log/slog"
	"net"
	"os"
	"sync"
	"time"
)

// Env is the environment variable with the socket of "uiscreen run".
const Env = "UISCREEN_HOT"

// Message is what a program and "uiscreen run" write to each other, one in a
// line. It is for tools that do the same as "uiscreen run".
type Message struct {
	// Do is what it is about. A program writes Load, Serve, Ready and State,
	// and it gets State, Save and Quit.
	Do string `json:"do"`
	// State is the state for State, or null if there is none.
	State json.RawMessage `json:"state,omitempty"`
	// Alone is for Serve, see [Options].
	Alone bool `json:"alone,omitempty"`
}

// What a [Message] is about.
const (
	Load  = "load"  // the program wants the state of the one before
	Serve = "serve" // the program can save its state
	Ready = "ready" // the program has drawn
	State = "state" // here is the state
	Save  = "save"  // the program should write its state
	Quit  = "quit"  // the program should end
)

// loadTime is how long [Program.Load] waits. "uiscreen run" answers before.
const loadTime = 5 * time.Second

// Options are what a program can do for the one after it. All functions are
// called in [Program.Frame], but for Wake.
type Options struct {
	// Save returns what the next program gets, for encoding/json. It is
	// also called every few seconds, for a start after a crash.
	Save func() any
	// Quit ends the program, like the button of its window. Without it the
	// program is stopped from outside.
	Quit func()
	// Wake makes a frame come soon, for a program that draws only when
	// something changes. It is called on another goroutine.
	Wake func()
	// Alone is for a program that cannot run twice at a time, such as one
	// that locks a file. The old one then ends before the new one starts, so
	// there is no window for a moment.
	Alone bool
}

// Program is a program that "uiscreen run" has started. nil is one that was
// started in another way.
type Program struct {
	conn   net.Conn
	states chan json.RawMessage

	// Those of Frame.
	ready bool

	mu         sync.Mutex // of what follows, and of writing to conn
	o          Options
	save, quit bool
}

// Start connects the program to "uiscreen run", and returns nil if it was not
// started by that. Call it once, before the program starts others.
func Start() *Program {
	name := os.Getenv(Env)
	if name == "" {
		return nil
	}
	_ = os.Unsetenv(Env)                                    // it is not for the programs that this one starts
	conn, err := net.DialTimeout("unix", name, time.Second) //nolint:gosec // the tool that started the program gives the socket
	if err != nil {
		slog.Warn("hot: the program runs without its tool", "err", err)
		return nil
	}
	p := &Program{conn: conn, states: make(chan json.RawMessage, 1)}
	go p.read()
	return p
}

// read gets the messages until "uiscreen run" ends, and the program with it.
func (p *Program) read() {
	in := json.NewDecoder(bufio.NewReader(p.conn))
	for {
		var m Message
		if err := in.Decode(&m); err != nil {
			_ = p.conn.Close()
			close(p.states)
			p.want(Quit)
			return
		}
		if m.Do == State {
			select {
			case p.states <- m.State:
			default: // nobody has asked
			}
			continue
		}
		p.want(m.Do)
	}
}

func (p *Program) want(do string) {
	p.mu.Lock()
	p.save, p.quit = p.save || do == Save, p.quit || do == Quit
	wake := p.o.Wake
	p.mu.Unlock()
	if wake != nil {
		wake()
	}
}

func (p *Program) write(m Message) {
	p.mu.Lock()
	defer p.mu.Unlock()
	_ = p.conn.SetWriteDeadline(time.Now().Add(time.Second))
	_ = json.NewEncoder(p.conn).Encode(m) // read sees the end of the connection
}

// Load reads into v, which is a pointer, what the program before has saved,
// and reports whether there was any. The old program saves it at this moment
// and goes on until the first [Program.Frame], so call Load late, after all
// that takes long. An earlier call is for what the program needs before, such
// as the size of its window, or to begin with what takes long in the state.
//
// The state is from other code. After a change of the type of v, encoding/json
// takes the fields that still fit. If it cannot, Load logs that, and returns
// false with a part of them in v.
func (p *Program) Load(v any) bool {
	if p == nil {
		return false
	}
	p.write(Message{Do: Load})
	select {
	case state := <-p.states:
		if len(state) == 0 || string(state) == "null" {
			return false
		}
		if err := json.Unmarshal(state, v); err != nil {
			slog.Warn("hot: the state of the program before does not fit", "err", err)
			return false
		}
		return true
	case <-time.After(loadTime):
		return false
	}
}

// Serve says what the program can do for the one after it.
func (p *Program) Serve(o Options) {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.o = o
	p.mu.Unlock()
	p.write(Message{Do: Serve, Alone: o.Alone})
}

// Frame saves and ends the program if that is wanted. Call it after each
// frame, on the goroutine that the functions of [Options] are for. The first
// call ends the program before.
func (p *Program) Frame() {
	if p == nil {
		return
	}
	if !p.ready {
		p.ready = true
		p.write(Message{Do: Ready})
	}
	p.mu.Lock()
	save, quit, o := p.save, p.quit, p.o
	p.save, p.quit = false, false
	p.mu.Unlock()
	if save {
		m := Message{Do: State}
		if o.Save != nil {
			var err error
			if m.State, err = json.Marshal(o.Save()); err != nil {
				slog.Warn("hot: the state cannot be saved", "err", err)
				m.State = nil
			}
		}
		p.write(m)
	}
	if quit && o.Quit != nil {
		o.Quit()
	}
}
