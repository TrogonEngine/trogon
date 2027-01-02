//go:build agentapi

package main

// The end-to-end test of the headless agent API: a headless App with the
// renderer and the agent API listening on a Unix socket, and this
// command's binary run as a child process speaking MCP over its real
// stdio. The agent creates a named world, builds the first reference-game
// room with one cmd.batch, steps a workspace, reads the state hash and
// verifies the room with a capture.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// TestMain runs the bridge's main when the test binary is started as the
// bridge child process.
func TestMain(m *testing.M) {
	if os.Getenv("GOD3_MCP_BRIDGE_RUN_MAIN") == "1" {
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

const builderToken = "builder-token-0123456789"

// Stand-ins for the world plugin's components, until it lands.
const (
	compTransform core.ComponentID = 200
	compShape     core.ComponentID = 201
)

// roomPlugin registers the room's components and uploads the cube mesh
// the capture scene draws them with: the composition root's stand-in for
// the world-to-render extraction of M2.
type roomPlugin struct {
	core.BasePlugin
	cube gfx.MeshID
}

func (*roomPlugin) ID() string                       { return "test.room" }
func (*roomPlugin) Requires() []core.Capability      { return []core.Capability{gfx.CapRenderer} }
func (*roomPlugin) Provides() []core.Capability      { return []core.Capability{"test.room"} }
func (*roomPlugin) OptionalAfter() []core.Capability { return nil }

func (p *roomPlugin) Build(app *core.App) error {
	for _, s := range []core.ComponentSchema{
		{ID: compTransform, Name: "room.transform", Version: 1, Fields: []core.FieldSchema{
			{ID: 1, Name: "position", Kind: core.KindVec3, Class: core.Authored, Unit: "m"},
			{ID: 2, Name: "scale", Kind: core.KindVec3, Class: core.Authored, HasMin: true, Min: 0, Unit: "m"},
		}},
		{ID: compShape, Name: "room.shape", Version: 1, Fields: []core.FieldSchema{
			{ID: 1, Name: "color", Kind: core.KindVec4, Class: core.Authored, HasMin: true, Min: 0, HasMax: true, Max: 1},
		}},
	} {
		if err := app.Schemas().Register(s); err != nil {
			return err
		}
	}
	return nil
}

func (p *roomPlugin) Init(app *core.App) error {
	id, err := app.MustResource[gfx.Renderer]().CreateMesh(shapes.CubeMesh())
	p.cube = id
	return err
}

// scene draws every entity with a transform and a shape as a box.
func (p *roomPlugin) scene(w *core.World, ents agentapi.Entities, dst *gfx.FramePacket) error {
	dst.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{-0.45, -1, -0.35}, Color: mgl32.Vec3{1, 1, 1}, Ambient: 0.3}
	var err error
	ents.Each(func(id uuid.UUID) bool {
		pos, e1 := ents.ReadField(core.FieldRef{Entity: id, Component: compTransform, Field: 1})
		scale, e2 := ents.ReadField(core.FieldRef{Entity: id, Component: compTransform, Field: 2})
		col, e3 := ents.ReadField(core.FieldRef{Entity: id, Component: compShape, Field: 1})
		if e1 != nil || e2 != nil || e3 != nil {
			return true
		}
		pv, sv := pos.Vec3(), scale.Vec3()
		dst.Instances = append(dst.Instances, gfx.Instance{Mesh: p.cube,
			Transform: mgl32.Translate3D(pv[0], pv[1], pv[2]).Mul4(mgl32.Scale3D(sv[0]/2, sv[1]/2, sv[2]/2)),
			Color:     mgl32.Vec4(col.Vec4())})
		return true
	})
	return err
}

// engine is a headless App serving the agent API on a socket.
type testEngine struct {
	app    *core.App
	api    *agentapi.Plugin
	group  *core.TaskGroup
	socket string
	tokens string
}

func startEngine(t *testing.T, device core.Plugin, schemas ...core.ComponentSchema) *testEngine {
	t.Helper()
	dir, err := os.MkdirTemp("", "g3b") // short: socket paths are limited to ~100 bytes
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	e := &testEngine{socket: filepath.Join(dir, "agent.sock"), tokens: filepath.Join(dir, "tokens.json")}
	tok, _ := json.Marshal(map[string]any{"tokens": []agentapi.Token{{AgentID: "builder", Token: builderToken,
		Scopes: []agent.Scope{agent.ScopeRead, agent.ScopeSim, agent.ScopeCapture, agent.EditScope("room1"), agent.ScopeFiles}}}})
	if err := os.WriteFile(e.tokens, tok, 0o600); err != nil {
		t.Fatal(err)
	}
	room := &roomPlugin{}
	e.api = agentapi.NewPlugin(agentapi.Config{SocketPath: e.socket, TokenFile: e.tokens, StepOnly: true, Scene: room.scene, Farm: waitFarm()})
	e.app = core.NewApp(device, render.NewPlugin(render.Config{}), room, e.api)
	for _, schema := range schemas {
		if err := e.app.Schemas().Register(schema); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.app.SetFrameConfig(core.FrameConfig{MaxTicksPerFrame: 100}); err != nil {
		t.Fatal(err)
	}
	if err := e.app.Start(); err != nil {
		if errors.Is(err, gfx.ErrNoAdapter) {
			t.Skip("no adapter:", err)
		}
		t.Fatal(err)
	}
	e.group = core.NewTaskGroup(context.Background(), "test.engine", nil)
	if err := e.group.Go("drive", func(ctx context.Context) error {
		return e.api.Driver(time.Millisecond).Drive(ctx, e.app)
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := e.group.Shutdown(10 * time.Second); err != nil {
			t.Errorf("driver: %v", err)
		}
		if err := e.app.Shutdown(); err != nil {
			t.Errorf("engine shutdown: %v", err)
		}
	})
	return e
}

// mcpClient drives the bridge child process over its stdio.
type mcpClient struct {
	t           *testing.T
	cmd         *exec.Cmd
	in          io.WriteCloser
	out         *bufio.Reader
	stderr      bytes.Buffer
	id          int
	toolChanges int
}

func startBridge(t *testing.T, e *testEngine, options ...string) *mcpClient {
	t.Helper()
	c := &mcpClient{t: t}
	args := []string{"-socket", e.socket, "-agent", "builder", "-token-file", e.tokens}
	c.cmd = exec.Command(os.Args[0], append(args, options...)...)
	c.cmd.Env = append(os.Environ(), "GOD3_MCP_BRIDGE_RUN_MAIN=1")
	c.cmd.Stderr = &c.stderr
	var err error
	if c.in, err = c.cmd.StdinPipe(); err != nil {
		t.Fatal(err)
	}
	out, err := c.cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	c.out = bufio.NewReaderSize(out, 1<<20)
	if err := c.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = c.in.Close() // EOF on stdin ends the bridge
		if err := c.cmd.Wait(); err != nil {
			t.Errorf("bridge exit: %v\n%s", err, c.stderr.String())
		}
	})
	return c
}

func (c *mcpClient) send(method string, params any, notify bool) json.RawMessage {
	c.t.Helper()
	msg := map[string]any{"jsonrpc": "2.0", "method": method}
	if params != nil {
		msg["params"] = params
	}
	if !notify {
		c.id++
		msg["id"] = c.id
	}
	b, _ := json.Marshal(msg)
	if _, err := c.in.Write(append(b, '\n')); err != nil {
		c.t.Fatalf("write: %v\n%s", err, c.stderr.String())
	}
	if notify {
		return nil
	}
	for {
		line, err := c.out.ReadBytes('\n')
		if err != nil {
			c.t.Fatalf("read: %v\n%s", err, c.stderr.String())
		}
		var resp struct {
			ID     int             `json:"id"`
			Method string          `json:"method"`
			Result json.RawMessage `json:"result"`
			Error  *rpcError       `json:"error"`
		}
		if err := json.Unmarshal(line, &resp); err != nil {
			c.t.Fatalf("bad response %q: %v", line, err)
		}
		if resp.ID == 0 && resp.Method == "notifications/tools/list_changed" {
			c.toolChanges++
			continue
		}
		if resp.ID != c.id || resp.Error != nil {
			c.t.Fatalf("%s: unexpected response %s", method, line)
		}
		return resp.Result
	}
}

// tool calls a tool and returns its result.
func (c *mcpClient) tool(name, op string, args map[string]any) toolResult {
	c.t.Helper()
	a := map[string]any{"op": op}
	for k, v := range args {
		a[k] = v
	}
	var r toolResult
	if err := json.Unmarshal(c.send("tools/call", map[string]any{"name": name, "arguments": a}, false), &r); err != nil {
		c.t.Fatal(err)
	}
	return r
}

// ok calls a tool that must succeed and decodes its text into out.
func (c *mcpClient) ok(name, op string, args map[string]any, out any) toolResult {
	c.t.Helper()
	r := c.tool(name, op, args)
	if r.IsError {
		c.t.Fatalf("%s.%s: %s", name, op, r.Content[0].Text)
	}
	if out != nil {
		text := r.Content[len(r.Content)-1].Text
		if err := json.Unmarshal([]byte(text), out); err != nil {
			c.t.Fatalf("%s.%s: %v in %s", name, op, err, text)
		}
	}
	return r
}

// fail calls a tool that must fail with code.
func (c *mcpClient) fail(name, op string, args map[string]any, code core.ErrorCode) {
	c.t.Helper()
	r := c.tool(name, op, args)
	var e struct {
		Code core.ErrorCode `json:"code"`
	}
	if !r.IsError || json.Unmarshal([]byte(r.Content[0].Text), &e) != nil || e.Code != code {
		c.t.Fatalf("%s.%s: %+v, want error %s", name, op, r, code)
	}
}

func uid(n int) string { return fmt.Sprintf("00000000-0000-7000-8000-%012x", n) }

// roomCommands is the first reference-game room as cmd.batch commands.
func roomCommands() []map[string]any {
	box := func(n int, name string, parent int, pos, size [3]float32, color [4]float32) map[string]any {
		c := map[string]any{"op": "spawn", "entity": uid(n), "name": name, "components": map[string]any{
			"room.transform": map[string]any{"position": pos, "scale": size},
			"room.shape":     map[string]any{"color": color},
		}}
		if parent != 0 {
			c["parent"] = uid(parent)
		}
		return c
	}
	stone, plaster := [4]float32{0.5, 0.5, 0.55, 1}, [4]float32{0.85, 0.8, 0.7, 1}
	return []map[string]any{
		box(1, "floor", 0, [3]float32{0, -0.05, 0}, [3]float32{8, 0.1, 6}, stone),
		box(2, "wall north", 1, [3]float32{0, 1.5, -3}, [3]float32{8, 3, 0.2}, plaster),
		box(3, "wall west", 1, [3]float32{-4, 1.5, 0}, [3]float32{0.2, 3, 6}, plaster),
		box(4, "pillar", 1, [3]float32{1, 1, 0}, [3]float32{0.6, 2, 0.6}, [4]float32{0.8, 0.2, 0.15, 1}),
		box(5, "crate", 1, [3]float32{-1.5, 0.5, 1}, [3]float32{1, 1, 1}, [4]float32{0.6, 0.4, 0.2, 1}),
	}
}

// decodeCapture returns the image of a capture tool result.
func decodeCapture(t *testing.T, r toolResult) *image.NRGBA {
	t.Helper()
	if len(r.Content) != 2 || r.Content[0].Type != "image" || r.Content[0].MimeType != "image/png" {
		t.Fatalf("capture content: %+v", r.Content)
	}
	b, err := base64.StdEncoding.DecodeString(r.Content[0].Data)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	n, ok := img.(*image.NRGBA)
	if !ok {
		out := image.NewNRGBA(img.Bounds())
		for y := img.Bounds().Min.Y; y < img.Bounds().Max.Y; y++ {
			for x := img.Bounds().Min.X; x < img.Bounds().Max.X; x++ {
				out.Set(x, y, img.At(x, y))
			}
		}
		n = out
	}
	return n
}

// buildAndVerify is the agent's session: it is the same on every backend.
// It returns the captures before and after the room was built.
func buildAndVerify(t *testing.T, c *mcpClient) (before, after *image.NRGBA) {
	init := c.send("initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{},
		"clientInfo": map[string]any{"name": "test-agent", "version": "0"}}, false)
	if !strings.Contains(string(init), `"tools"`) || !strings.Contains(string(init), "2025-06-18") {
		t.Fatalf("initialize: %s", init)
	}
	c.send("notifications/initialized", nil, true)
	var list struct {
		Tools []tool `json:"tools"`
	}
	if err := json.Unmarshal(c.send("tools/list", nil, false), &list); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tl := range list.Tools {
		names = append(names, tl.Name)
	}
	// One tool per method group, in the order the groups first appear:
	// the M2 tools first, then the groups later milestones add.
	var groups []string
	for _, m := range agent.Methods() {
		if !slices.Contains(groups, m.Group()) {
			groups = append(groups, m.Group())
		}
	}
	got := strings.Join(names, ",")
	if got != strings.Join(groups, ",") || !strings.HasPrefix(got, "help,session,schema,world,cmd,viewport,sim,assets,logs") {
		t.Errorf("tools = %s, want %s", got, strings.Join(groups, ","))
	}
	// Every sim.* method of §10 is an op of the sim tool.
	for _, tl := range list.Tools {
		if tl.Name != "sim" {
			continue
		}
		ops, _ := json.Marshal(tl.InputSchema["properties"].(map[string]any)["op"])
		for _, op := range []string{"reset", "step", "run_until", "inject_input", "query", "snapshot", "restore", "state_hash"} {
			if !strings.Contains(string(ops), `"`+op+`"`) || !strings.Contains(tl.Description, op+": ") {
				t.Errorf("the sim tool lacks op %s: %s\n%s", op, ops, tl.Description)
			}
		}
	}

	var guide agent.GuideResult
	c.ok("help", "guide", nil, &guide)
	if !strings.Contains(guide.Text, "Y up") {
		t.Errorf("guide: %.60q", guide.Text)
	}
	// logs.tail is op tail of the logs tool.
	var logs agent.LogsResult
	c.ok("logs", "tail", map[string]any{"level": "info"}, &logs)
	if logs.NextCursor == "" || logs.Records == nil {
		t.Errorf("logs.tail: %+v", logs)
	}
	var schema agent.SchemaResult
	c.ok("schema", "components", nil, &schema)
	if !strings.Contains(string(schema.Schema), `"room.transform"`) {
		t.Errorf("schema.components lacks the room components: %.200s", schema.Schema)
	}

	// A named world, built through one batch, verified as text and image.
	c.ok("world", "create", map[string]any{"world": "edit:room1"}, nil)
	cam := map[string]any{"eye": [3]float32{7, 6, 9}, "target": [3]float32{0, 0.5, 0}}
	// Compare completed frames. Under the race detector a software draw can
	// exhaust the per-attempt settle time while pipelines are still pending.
	before = decodeCapture(t, c.ok("viewport", "capture", map[string]any{"world": "edit:room1", "camera": cam, "width": 160, "height": 90, "settle": true}, nil))
	var br agent.BatchResult
	c.ok("cmd", "batch", map[string]any{"world": "edit:room1", "label": "first room", "idempotency_key": "room1-v1",
		"commands": roomCommands()}, &br)
	if !br.Applied || br.Spawned != 5 || br.Revision != 1 {
		t.Fatalf("batch: %+v", br)
	}
	var tree agent.TreeResult
	c.ok("world", "tree", map[string]any{"world": "edit:room1"}, &tree)
	if tree.Total != 5 || tree.Entities[1].Parent.String() != uid(1) {
		t.Errorf("tree: %+v", tree)
	}
	var desc agent.DescribeResult
	c.ok("viewport", "describe", map[string]any{"world": "edit:room1", "width": 160, "height": 90}, &desc)
	if len(desc.Visible) != 5 {
		t.Errorf("describe: %d visible, want the 5 parts of the room: %+v", len(desc.Visible), desc.Visible)
	}
	r := c.ok("viewport", "capture", map[string]any{"world": "edit:room1", "width": 160, "height": 90, "with_ids": true, "settle": true}, nil)
	after = decodeCapture(t, r)
	if b := after.Bounds(); b.Dx() != 160 || b.Dy() != 90 {
		t.Errorf("capture size %v", b)
	}

	// Errors keep their codes through the bridge.
	c.fail("cmd", "batch", map[string]any{"world": "edit:room2", "commands": roomCommands()}, core.CodeDenied)
	c.fail("sim", "step", map[string]any{"world": "edit:room1", "ticks": 1}, core.CodeInvalid)
	c.fail("world", "tree", map[string]any{"world": "ws:nowhere"}, core.CodeNotFound)

	// A workspace: the same room, simulated deterministically.
	c.ok("world", "create", map[string]any{"world": "ws:play", "seed": 7}, nil)
	c.ok("cmd", "batch", map[string]any{"world": "ws:play", "commands": roomCommands()}, nil)
	c.ok("sim", "inject_input", map[string]any{"world": "ws:play", "events": []map[string]any{{"kind": "press", "code": 4}}}, nil)
	var step, hash agent.SimResult
	c.ok("sim", "step", map[string]any{"world": "ws:play", "ticks": 120}, &step)
	c.ok("sim", "state_hash", map[string]any{"world": "ws:play"}, &hash)
	if step.Tick != 120 || hash.Tick != 120 || hash.StateHash != step.StateHash || len(step.StateHash) != 16 {
		t.Errorf("step %+v, hash %+v", step, hash)
	}

	// A checkpoint, through the bridge: restore, then the same step gives
	// the same hash.
	var snap, again, back agent.SimResult
	c.ok("sim", "snapshot", map[string]any{"world": "ws:play"}, &snap)
	c.ok("sim", "step", map[string]any{"world": "ws:play", "ticks": 10}, &step)
	c.ok("sim", "restore", map[string]any{"world": "ws:play", "snapshot": snap.Snapshot}, &back)
	c.ok("sim", "step", map[string]any{"world": "ws:play", "ticks": 10}, &again)
	if back.StateHash != snap.StateHash || again.StateHash != step.StateHash || again.Tick != 130 {
		t.Errorf("snapshot %+v, step %+v, restore %+v, step again %+v", snap, step, back, again)
	}
	var q agent.QueryResult
	c.ok("sim", "query", map[string]any{"world": "ws:play", "ids": []string{uid(5)}, "components": []string{"room.transform"},
		"where": map[string]any{"op": "gt", "entity": uid(5), "component": "room.transform", "field": "position", "index": 1, "value": 0.25}}, &q)
	if q.Holds == nil || !*q.Holds || len(q.Entities) != 1 {
		t.Errorf("query: %+v", q)
	}
	return before, after
}

func TestBridgeEndToEndNull(t *testing.T) {
	if runtime.GOOS == "js" || runtime.GOOS == "wasip1" {
		t.Skip("no processes or sockets")
	}
	e := startEngine(t, null.NewPlugin(null.Config{}))
	c := startBridge(t, e)
	buildAndVerify(t, c)
}

// TestBridgeEndToEndSoftware runs the same session on wgpu's software
// backend, where the capture shows the room: the agent verifies it by
// comparing the captures before and after the batch.
func TestBridgeEndToEndSoftware(t *testing.T) {
	if testing.Short() || runtime.GOOS == "js" || runtime.GOOS == "wasip1" {
		t.Skip("software rendering is slow; -short skips it")
	}
	e := startEngine(t, wgpu.NewPlugin(wgpu.Config{Backend: gfx.BackendSoftware}))
	c := startBridge(t, e)
	before, after := buildAndVerify(t, c)
	changed := 0
	for i := 0; i < len(after.Pix); i += 4 {
		d := 0
		for k := range 3 {
			d += abs(int(after.Pix[i+k]) - int(before.Pix[i+k]))
		}
		if d > 30 {
			changed++
		}
	}
	total := len(after.Pix) / 4
	if changed < total/10 {
		t.Errorf("the room changed %d of %d pixels; want at least 10%%", changed, total)
	}
	// The centre of the image looks at the room, not the background.
	cx, cy := after.Bounds().Dx()/2, after.Bounds().Dy()/2
	if p := after.NRGBAAt(cx, cy); p == before.NRGBAAt(cx, cy) {
		t.Errorf("centre pixel unchanged by the room: %v", p)
	}
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func TestBridgeBadToken(t *testing.T) {
	if runtime.GOOS == "js" || runtime.GOOS == "wasip1" {
		t.Skip("no processes or sockets")
	}
	e := startEngine(t, null.NewPlugin(null.Config{}))
	bad := filepath.Join(filepath.Dir(e.tokens), "bad.token")
	if err := os.WriteFile(bad, []byte("not-the-token-at-all\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.tokens = bad
	c := startBridge(t, e)
	c.send("initialize", map[string]any{"protocolVersion": "2024-11-05"}, false)
	if got := c.send("tools/list", nil, false); !strings.Contains(string(got), `"tools":[]`) {
		t.Fatal("bad token received a catalog")
	}
	c.fail("world", "list", nil, core.CodeDenied)
}

// A disconnect after the host received a write is ambiguous. Reconnect
// for the next request without ever issuing that write to the new engine.
func TestBridgeLostWriteReply(t *testing.T) {
	if runtime.GOOS == "js" || runtime.GOOS == "wasip1" {
		t.Skip("no sockets")
	}
	next := startEngine(t, null.NewPlugin(null.Config{}))
	client, host := net.Pipe()
	defer host.Close()
	old := []agent.MethodInfo{{Name: agent.MethodWorldCreate}, {Name: agent.MethodWorldList}}
	e := &engine{socket: next.socket, agentID: "builder", token: builderToken, timeout: 3 * time.Second,
		conn: client, r: bufio.NewReader(client), methods: old}
	defer e.shutdown()
	var out bytes.Buffer
	b := &bridge{eng: e, out: bufio.NewWriter(&out), log: newLogger(io.Discard, builderToken), initialized: true, listed: old}
	received := make(chan string, 1)
	go func() {
		var req agent.Request
		_ = json.NewDecoder(host).Decode(&req)
		received <- req.Method
		host.Close()
	}()
	result, rpcErr := b.callTool(json.RawMessage(`{"name":"world","arguments":{"op":"create","world":"ws:retry"}}`))
	if rpcErr != nil || !result.IsError || !strings.Contains(result.Content[0].Text, `"code":"restarting"`) || e.conn != nil {
		t.Fatalf("interrupted write: %+v, %v", result, rpcErr)
	}
	if got := <-received; got != agent.MethodWorldCreate {
		t.Fatalf("host received %q", got)
	}
	if err := b.handle([]byte(`{"id":1,"method":"tools/call","params":{"name":"world","arguments":{"op":"list"}}}`)); err != nil {
		t.Fatal(err)
	}
	var response struct{ Result toolResult }
	dec := json.NewDecoder(&out)
	if err := dec.Decode(&response); err != nil || response.Result.IsError || len(response.Result.Content) != 1 {
		t.Fatalf("reconnect: %+v, %v", response, err)
	}
	var worlds agent.WorldListResult
	if err := json.Unmarshal([]byte(response.Result.Content[0].Text), &worlds); err != nil || len(worlds.Worlds) != 0 {
		t.Fatalf("unexpected worlds after reconnect: %+v, %v", worlds, err)
	}
	var event rpcMessage
	if err := dec.Decode(&event); err != nil || event.Method != "notifications/tools/list_changed" {
		t.Fatalf("missing reconnect notification: %+v, %v", event, err)
	}
}
