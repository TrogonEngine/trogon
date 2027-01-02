//go:build agentapi

package agentapi_test

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

// Test component IDs.
const (
	compTransform core.ComponentID = 100
	compShape     core.ComponentID = 101
	compHealth    core.ComponentID = 102
)

// testSchemas are the components the tests build rooms from; the world
// plugin's real components replace them once it lands.
func testSchemas() []core.ComponentSchema {
	return []core.ComponentSchema{
		{ID: compTransform, Name: "test.transform", Version: 1, Fields: []core.FieldSchema{
			{ID: 1, Name: "position", Kind: core.KindVec3, Class: core.Authored, Unit: "m"},
			{ID: 2, Name: "rotation", Kind: core.KindQuat, Class: core.Authored},
			{ID: 3, Name: "scale", Kind: core.KindVec3, Class: core.Authored, HasMin: true, Min: 0},
			{ID: 4, Name: "folder", Kind: core.KindUint, Class: core.Editor},
		}},
		{ID: compShape, Name: "test.shape", Version: 1, Fields: []core.FieldSchema{
			{ID: 1, Name: "color", Kind: core.KindVec4, Class: core.Authored, HasMin: true, Min: 0, HasMax: true, Max: 1},
			{ID: 2, Name: "mesh", Kind: core.KindUint, Class: core.Authored},
		}},
		{ID: compHealth, Name: "test.health", Version: 1, Fields: []core.FieldSchema{
			{ID: 1, Name: "hp", Kind: core.KindInt, Class: core.Runtime, HasMin: true, Min: 0, HasMax: true, Max: 100},
		}},
	}
}

// inputLog is what the test simulation remembers of its input: every
// press of every tick, and the motion summed. It is part of the state
// hash, so injected input changes the hash.
type inputLog struct {
	presses uint64
	keys    uint64 // a rolling mix of the pressed codes and their ticks
	motionX float32
}

// gamePlugin registers the test components and a FixedUpdate system that
// reads the input snapshot, as gameplay would.
type gamePlugin struct{ core.BasePlugin }

func (gamePlugin) ID() string { return "test.game" }

func (gamePlugin) Build(app *core.App) error {
	for _, s := range testSchemas() {
		if err := app.Schemas().Register(s); err != nil {
			return err
		}
	}
	// Each world keeps its own log, fed from its own input snapshot on
	// the ticks it runs: a workspace's from its own input, any other play
	// world's from the App's.
	if err := app.AddWorldHooks(core.WorldHooks{Owner: "test.game", Create: func(w *core.World) error {
		log := &inputLog{}
		w.SetCheckpointResource[*inputLog](log, func() (func() error, error) {
			saved := *log
			return func() error { *log = saved; return nil }, nil
		})
		return w.AddStateHashSource("test.input", func(h *core.StateHasher) {
			h.Uint64(log.presses)
			h.Uint64(log.keys)
			h.Float32(log.motionX)
		})
	}}); err != nil {
		return err
	}
	return app.AddSystem(core.FixedUpdate, core.System{
		Name:     "test.read_input",
		ReadsRes: core.Types(core.T[*core.InputSnapshot]()),
		Run: func(ctx *core.SystemCtx) {
			for _, w := range app.Worlds() {
				l, ok := w.Resource[*inputLog]()
				if !ok || !w.Ticking() {
					continue
				}
				in := w.InputSnapshot()
				for code := range uint16(core.InputCodes) {
					if in.Pressed(core.DeviceKeyboard, code) {
						l.presses++
						l.keys = l.keys*31 + uint64(code)*1000 + in.Tick()
					}
				}
				dx, _ := in.Motion()
				l.motionX += dx
			}
		},
	})
}

const (
	tokenA = "token-aaaaaaaaaaaaaaaa"
	tokenB = "token-bbbbbbbbbbbbbbbb"
	tokenR = "token-rrrrrrrrrrrrrrrr"
)

// allScopes are the scopes of agents a and b in the tests.
func allScopes() []agent.Scope {
	return []agent.Scope{agent.ScopeRead, agent.ScopeSim, agent.ScopeCapture, agent.ScopeEditAll}
}

func testTokens() []agentapi.Token {
	return []agentapi.Token{
		{AgentID: "a", Token: tokenA, Scopes: allScopes()},
		{AgentID: "b", Token: tokenB, Scopes: allScopes()},
		{AgentID: "reader", Token: tokenR, Scopes: []agent.Scope{agent.ScopeRead}},
	}
}

// harness is a running headless App with the agent API, driven by the
// plugin's own driver.
type harness struct {
	t     *testing.T
	app   *core.App
	p     *agentapi.Plugin
	group *core.TaskGroup

	mu      sync.Mutex
	clients []*client
}

func newHarness(t *testing.T, cfg agentapi.Config, extra ...core.Plugin) *harness {
	t.Helper()
	if cfg.Tokens == nil {
		cfg.Tokens = testTokens()
	}
	cfg.StepOnly = true
	return startHarness(t, cfg, extra...)
}

// newFreeHarness is newHarness with the App's clock running free, as in
// the live editor: ticks happen whether or not an agent asks for them.
func newFreeHarness(t *testing.T, cfg agentapi.Config, extra ...core.Plugin) *harness {
	t.Helper()
	if cfg.Tokens == nil {
		cfg.Tokens = testTokens()
	}
	return startHarness(t, cfg, extra...)
}

func startHarness(t *testing.T, cfg agentapi.Config, extra ...core.Plugin) *harness {
	t.Helper()
	p := agentapi.NewPlugin(cfg)
	app := core.NewApp(append([]core.Plugin{gamePlugin{}, p}, extra...)...)
	if err := app.SetFrameConfig(core.FrameConfig{MaxTicksPerFrame: 100}); err != nil {
		t.Fatal(err)
	}
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t, app: app, p: p, group: core.NewTaskGroup(context.Background(), "test.driver", nil)}
	if err := h.group.Go("drive", func(ctx context.Context) error {
		return p.Driver(time.Millisecond).Drive(ctx, app)
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.close)
	return h
}

func (h *harness) close() {
	h.mu.Lock()
	for _, c := range h.clients {
		c.close()
	}
	h.mu.Unlock()
	if err := h.group.Shutdown(10 * time.Second); err != nil {
		h.t.Errorf("driver: %v", err)
	}
	if err := h.app.Shutdown(); err != nil {
		h.t.Errorf("shutdown: %v", err)
	}
}

// client is a JSON-RPC client on one end of a pipe.
type client struct {
	t    *testing.T
	conn net.Conn
	r    *bufio.Reader
	id   int
}

// connect serves a new pipe and returns its client end.
func (h *harness) connect() *client {
	h.t.Helper()
	srv, cli := net.Pipe()
	if err := h.p.ServeConn(srv); err != nil {
		h.t.Fatal(err)
	}
	c := &client{t: h.t, conn: cli, r: bufio.NewReaderSize(cli, 1<<20)}
	h.mu.Lock()
	h.clients = append(h.clients, c)
	h.mu.Unlock()
	return c
}

// dial connects to the plugin's listener.
func (h *harness) dial(addr net.Addr) *client {
	h.t.Helper()
	conn, err := net.Dial(addr.Network(), addr.String())
	if err != nil {
		h.t.Fatal(err)
	}
	c := &client{t: h.t, conn: conn, r: bufio.NewReaderSize(conn, 1<<20)}
	h.mu.Lock()
	h.clients = append(h.clients, c)
	h.mu.Unlock()
	return c
}

// session connects and opens a session for agent id.
func (h *harness) session(agentID, token string) *client {
	h.t.Helper()
	c := h.connect()
	c.ok(agent.MethodSessionOpen, agent.OpenParams{AgentID: agentID, Token: token, APIVersion: agent.APIVersion}, nil)
	return c
}

func (c *client) close() { _ = c.conn.Close() }

// call sends one request and returns the raw response.
func (c *client) call(method string, params any) agent.Response {
	c.t.Helper()
	c.id++
	raw, err := json.Marshal(params)
	if err != nil {
		c.t.Fatal(err)
	}
	req := agent.Request{JSONRPC: "2.0", ID: json.RawMessage(strconv.Itoa(c.id)), Method: method, Params: raw}
	b, _ := json.Marshal(req)
	return c.raw(append(b, '\n'))
}

// raw sends bytes and reads one response line.
func (c *client) raw(b []byte) agent.Response {
	c.t.Helper()
	_ = c.conn.SetDeadline(time.Now().Add(30 * time.Second))
	if _, err := c.conn.Write(b); err != nil {
		c.t.Fatalf("write: %v", err)
	}
	line, err := c.r.ReadBytes('\n')
	if err != nil {
		c.t.Fatalf("read: %v", err)
	}
	var resp agent.Response
	if err := json.Unmarshal(line, &resp); err != nil {
		c.t.Fatalf("bad response %q: %v", line, err)
	}
	return resp
}

// ok calls a method that must succeed and decodes its result into out.
func (c *client) ok(method string, params, out any) {
	c.t.Helper()
	resp := c.call(method, params)
	if resp.Error != nil {
		c.t.Fatalf("%s: %v (details %v)", method, resp.Error, resp.Error.Data.Details)
	}
	if out != nil {
		if err := json.Unmarshal(resp.Result, out); err != nil {
			c.t.Fatalf("%s: decoding %s: %v", method, resp.Result, err)
		}
	}
}

// fail calls a method that must fail with code and returns the error.
func (c *client) fail(method string, params any, code core.ErrorCode) *agent.Error {
	c.t.Helper()
	resp := c.call(method, params)
	if resp.Error == nil {
		c.t.Fatalf("%s: succeeded (%s), want %s", method, resp.Result, code)
	}
	if resp.Error.Data == nil || resp.Error.Data.Code != code {
		c.t.Fatalf("%s: error %v, want code %s", method, resp.Error, code)
	}
	return resp.Error
}
