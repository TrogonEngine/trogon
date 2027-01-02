package hot

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

// tool is the other end of the socket.
type tool struct {
	t    *testing.T
	conn net.Conn
	in   *json.Decoder
}

func (o *tool) write(m Message) {
	o.t.Helper()
	if err := json.NewEncoder(o.conn).Encode(m); err != nil {
		o.t.Error(err)
	}
}

func (o *tool) want(do string) Message {
	o.t.Helper()
	_ = o.conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	var m Message
	if err := o.in.Decode(&m); err != nil || m.Do != do {
		o.t.Fatalf("the program writes %+v instead of %q: %v", m, do, err)
	}
	return m
}

func connect(t *testing.T) (*Program, *tool) {
	t.Helper()
	dir, err := os.MkdirTemp("", "hot") // t.TempDir can be too long for a socket
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	name := filepath.Join(dir, "s")
	l, err := net.Listen("unix", name)
	if err != nil {
		t.Skip(err)
	}
	t.Setenv(Env, name)
	p := Start()
	if p == nil {
		t.Fatal("it does not connect")
	}
	conn, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(); _ = l.Close() })
	if os.Getenv(Env) != "" {
		t.Error("programs that this one starts would connect too")
	}
	return p, &tool{t, conn, json.NewDecoder(conn)}
}

type state struct{ Level string }

func TestProgram(t *testing.T) {
	p, o := connect(t)
	for _, c := range []struct {
		text string
		want state
		ok   bool
	}{{"", state{}, false}, {`{"Level":"sea","Old":1}`, state{"sea"}, true}, {`{"Level":3}`, state{}, false}} {
		go func() { o.want(Load); o.write(Message{Do: State, State: json.RawMessage(c.text)}) }()
		var s state
		if ok := p.Load(&s); ok != c.ok || s != c.want {
			t.Errorf("%q loads as %v, %v", c.text, s, ok)
		}
	}

	var wakes atomic.Int32
	quit, level := 0, any(state{"cave"})
	p.Serve(Options{Save: func() any { return level }, Quit: func() { quit++ }, Wake: func() { wakes.Add(1) }, Alone: true})
	if !o.want(Serve).Alone {
		t.Error("the tool does not know that it is alone")
	}
	p.Frame()
	o.want(Ready)
	wait := func() {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); wakes.Load() == 0; time.Sleep(time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("nothing wakes the program")
			}
		}
		wakes.Store(0)
	}
	for _, c := range []struct {
		level any
		want  string
	}{{state{"cave"}, `{"Level":"cave"}`}, {func() {}, ""}} {
		level = c.level
		o.write(Message{Do: Save})
		wait()
		p.Frame()
		if got := o.want(State).State; string(got) != c.want {
			t.Errorf("it saves %s instead of %s", got, c.want)
		}
	}
	p.Frame()
	if quit != 0 {
		t.Error("it ends too early")
	}
	_ = o.conn.Close() // the tool is gone
	wait()
	p.Frame()
	p.Frame()
	if quit != 1 {
		t.Errorf("it ends %d times", quit)
	}
	if p.Load(&state{}) {
		t.Error("there is a state without a tool")
	}
}

// Without the tool, all calls do nothing.
func TestNil(t *testing.T) {
	for _, name := range []string{"", filepath.Join(t.TempDir(), "nothing")} {
		t.Setenv(Env, name)
		p := Start()
		if p != nil || p.Load(&state{}) {
			t.Error("there is a tool")
		}
		p.Serve(Options{Quit: func() { t.Error("it ends") }})
		p.Frame()
	}
}
