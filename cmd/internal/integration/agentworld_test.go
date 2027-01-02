//go:build agentapi

package integration_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"slices"
	"strconv"
	"testing"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
)

const token = "token-integration-0000"

// TestAgentAPIOverWorldStore drives the agent API over the world plugin's
// store: spawn with names and parents, read them back, reparent, refuse
// direct writes to the property components, roll a failed despawn back,
// and save the result as a scene.
func TestAgentAPIOverWorldStore(t *testing.T) {
	app, api := start(t)
	c := connect(t, api)
	c.ok(agent.MethodSessionOpen, agent.OpenParams{AgentID: "a", Token: token, APIVersion: agent.APIVersion}, nil)
	const w = "edit:room1"
	c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: w}, nil)

	wallName := "parede é ✓ \"quoted\""
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: w, Commands: []agent.BatchCommand{
		{Op: agent.OpSpawn, Entity: id(1), Name: "floor", Components: map[string]map[string]json.RawMessage{
			"world.transform": {"position": raw([3]float32{0, -0.05, 0})}}},
		{Op: agent.OpSpawn, Entity: id(2), Parent: id(1), Name: wallName},
		{Op: agent.OpSpawn, Entity: id(3), Parent: id(2)}, // unnamed
	}}, nil)

	tree := func() map[uuid.UUID]agent.Entity {
		var res agent.TreeResult
		c.ok(agent.MethodWorldTree, agent.TreeParams{World: w}, &res)
		out := map[uuid.UUID]agent.Entity{}
		for _, e := range res.Entities {
			out[e.ID] = e
		}
		return out
	}
	check := func(when string) {
		t.Helper()
		got := tree()
		if len(got) != 3 {
			t.Fatalf("%s: %d entities, want 3", when, len(got))
		}
		if e := got[id(1)]; e.Name.Text != "floor" || e.Parent != (uuid.UUID{}) || !slices.Equal(e.Components, []string{"world.transform", "world.global_transform"}) {
			t.Errorf("%s: floor = %+v", when, e)
		}
		if e := got[id(2)]; e.Name.Text != wallName || e.Parent != id(1) || len(e.Components) != 0 {
			t.Errorf("%s: wall = %+v", when, e)
		}
		if e := got[id(3)]; e.Name.Text != "" || e.Parent != id(2) {
			t.Errorf("%s: lamp = %+v", when, e)
		}
	}
	check("after spawn")

	// The entities, names and links live in the world plugin's store.
	inStore(t, app, w, func(s world.Store) {
		e, ok := s.Lookup(id(2))
		if !ok {
			t.Fatal("wall is not in the store")
		}
		n, _ := s.Get(e, world.NameComponentID).(*world.Name)
		p, _ := s.Get(e, world.ParentComponentID).(*world.Parent)
		if n == nil || n.Text.String() != wallName || p == nil || p.Entity != id(1) {
			t.Errorf("store: name %v, parent %v", n, p)
		}
		lamp, _ := s.Lookup(id(3))
		if s.Has(lamp, world.NameComponentID) {
			t.Error("an unnamed entity got a world.name")
		}
	})

	// Parent and name are properties: the components are not written directly.
	for _, cmd := range []agent.BatchCommand{
		{Op: agent.OpAdd, Entity: id(3), Component: "world.parent"},
		{Op: agent.OpRemove, Entity: id(2), Component: "world.name"},
		{Op: agent.OpSet, Entity: id(2), Component: "world.name", Field: "text", Value: raw("renamed")},
		{Op: agent.OpSet, Entity: id(2), Component: "world.parent", Field: "entity", Value: raw(id(3))},
	} {
		c.fail(agent.MethodCmdBatch, agent.BatchParams{World: w, Commands: []agent.BatchCommand{cmd}}, core.CodeInvalid)
	}
	// A cycle is refused; a name over the protocol's limit too.
	c.fail(agent.MethodCmdBatch, agent.BatchParams{World: w, Commands: []agent.BatchCommand{
		{Op: agent.OpReparent, Entity: id(1), Parent: id(3)}}}, core.CodeInvalid)
	c.fail(agent.MethodCmdBatch, agent.BatchParams{World: w, Commands: []agent.BatchCommand{
		{Op: agent.OpSpawn, Entity: id(9), Name: string(bytes.Repeat([]byte("n"), 129))}}}, core.CodeInvalid)
	check("after refused batches")

	// A despawn of the floor's subtree, then a write to a despawned
	// entity: the batch fails and everything comes back, names and links
	// included.
	c.fail(agent.MethodCmdBatch, agent.BatchParams{World: w, Commands: []agent.BatchCommand{
		{Op: agent.OpDespawn, Entity: id(1)},
		{Op: agent.OpSet, Entity: id(1), Component: "world.transform", Field: "position", Value: raw([3]float32{1, 2, 3})},
	}}, core.CodeNotFound)
	check("after rollback")

	// Removing world.transform takes world.global_transform with it in the
	// store; a failed batch puts both back.
	c.fail(agent.MethodCmdBatch, agent.BatchParams{World: w, Commands: []agent.BatchCommand{
		{Op: agent.OpRemove, Entity: id(1), Component: "world.transform"},
		{Op: agent.OpSet, Entity: id(1), Component: "world.transform", Field: "position", Value: raw([3]float32{1, 2, 3})},
	}}, core.CodeNotFound)
	check("after remove rollback")

	// Reparent to the root and back.
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: w, Commands: []agent.BatchCommand{
		{Op: agent.OpReparent, Entity: id(3)}}}, nil)
	if e := tree()[id(3)]; e.Parent != (uuid.UUID{}) {
		t.Errorf("reparent to root: parent %s", e.Parent)
	}
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: w, Commands: []agent.BatchCommand{
		{Op: agent.OpReparent, Entity: id(3), Parent: id(2)}}}, nil)
	check("after reparent")

	// The names survive a scene round trip, escaped as JSON.
	inStore(t, app, w, func(s world.Store) {
		data, err := world.MarshalScene(world.Capture(s, core.ScenePersist), s.Types())
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(data, []byte(`"world.name"`)) || !bytes.Contains(data, []byte(`\"quoted\"`)) {
			t.Errorf("scene lacks the names:\n%s", data)
		}
		sc, err := world.ParseScene(data, s.Types(), nil)
		if err != nil {
			t.Fatal(err)
		}
		again, err := world.MarshalScene(sc, s.Types())
		if err != nil || !bytes.Equal(again, data) {
			t.Errorf("scene round trip differs (%v):\n%s\n%s", err, data, again)
		}
	})

	// The whole subtree despawns.
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: w, Commands: []agent.BatchCommand{
		{Op: agent.OpDespawn, Entity: id(1)}}}, nil)
	if n := len(tree()); n != 0 {
		t.Errorf("%d entities left after despawning the root", n)
	}
}

func start(t *testing.T) (*core.App, *agentapi.Plugin) {
	t.Helper()
	return startWithAssets(t, "", agent.Limits{})
}

type prefabTypes struct{ core.BasePlugin }

func (prefabTypes) ID() string                  { return "test.prefabtypes" }
func (prefabTypes) Requires() []core.Capability { return []core.Capability{world.Capability} }
func (prefabTypes) Build(a *core.App) error {
	return world.Register(a, world.Define[gfx.MeshInstance](gfx.DefaultMeshInstance()))
}

func startWithAssets(t *testing.T, root string, limits agent.Limits) (*core.App, *agentapi.Plugin) {
	t.Helper()
	api := agentapi.NewPlugin(agentapi.Config{AssetRoot: root, Limits: limits, StepOnly: true, Tokens: []agentapi.Token{
		{AgentID: "a", Token: token, Scopes: []agent.Scope{agent.ScopeRead, agent.ScopeSim, agent.ScopeEditAll}}}})
	app := core.NewApp(store.NewPlugin(), prefabTypes{}, api)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	group := core.NewTaskGroup(context.Background(), "test.driver", nil)
	if err := group.Go("drive", func(ctx context.Context) error {
		return api.Driver(time.Millisecond).Drive(ctx, app)
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := group.Shutdown(10 * time.Second); err != nil {
			t.Errorf("driver: %v", err)
		}
		if err := app.Shutdown(); err != nil {
			t.Errorf("shutdown: %v", err)
		}
	})
	return app, api
}

// inStore runs fn with the store of the named world, on the App goroutine.
func inStore(t *testing.T, app *core.App, name string, fn func(world.Store)) {
	t.Helper()
	err := app.Do(context.Background(), func() error {
		w, ok := app.World(name)
		if !ok {
			return fmt.Errorf("no world %q", name)
		}
		s, ok := world.StoreOf(w)
		if !ok {
			return fmt.Errorf("world %q has no store", name)
		}
		fn(s)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// client is a JSON-RPC client on one end of a pipe.
type client struct {
	t    *testing.T
	conn net.Conn
	r    *bufio.Reader
	id   int
}

func connect(t *testing.T, api *agentapi.Plugin) *client {
	t.Helper()
	srv, cli := net.Pipe()
	if err := api.ServeConn(srv); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cli.Close() })
	return &client{t: t, conn: cli, r: bufio.NewReaderSize(cli, 1<<20)}
}

func (c *client) call(method string, params any) agent.Response {
	c.t.Helper()
	c.id++
	req := agent.Request{JSONRPC: "2.0", ID: json.RawMessage(strconv.Itoa(c.id)), Method: method, Params: raw(params)}
	b, _ := json.Marshal(req)
	_ = c.conn.SetDeadline(time.Now().Add(30 * time.Second))
	if _, err := c.conn.Write(append(b, '\n')); err != nil {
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

func (c *client) fail(method string, params any, code core.ErrorCode) {
	c.t.Helper()
	resp := c.call(method, params)
	if resp.Error == nil {
		c.t.Fatalf("%s: succeeded (%s), want %s", method, resp.Result, code)
	}
	if resp.Error.Data == nil || resp.Error.Data.Code != code {
		c.t.Fatalf("%s: error %v, want code %s", method, resp.Error, code)
	}
}
