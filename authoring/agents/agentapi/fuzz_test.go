//go:build agentapi

package agentapi_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

// fuzzServer is one App with the agent API and a session, shared by every
// input of a fuzz run: batches that apply leave their entities behind,
// so later inputs meet a populated world.
type fuzzServer struct {
	conn net.Conn
	r    *bufio.Reader
	id   int
}

func startFuzzServer(tb testing.TB) *fuzzServer {
	tb.Helper()
	s := startQueryServer(tb)
	if resp, err := s.call(agent.MethodCmdBatch, raw(agent.BatchParams{World: "edit:f", Commands: room()})); err != nil || resp.Error != nil {
		tb.Fatalf("seed room: %v %+v", err, resp.Error)
	}
	return s
}

func startQueryServer(tb testing.TB, extra ...core.Plugin) *fuzzServer {
	tb.Helper()
	p := agentapi.NewPlugin(agentapi.Config{Tokens: testTokens(), StepOnly: true, Limits: agent.Limits{
		Calls:    agent.Rate{PerSecond: 1e9, Burst: 1 << 40},
		Commands: agent.Rate{PerSecond: 1e9, Burst: 1 << 40},
		Entities: agent.Rate{PerSecond: 1e9, Burst: 1 << 40},
	}})
	app := core.NewApp(append([]core.Plugin{gamePlugin{}, p}, extra...)...)
	if err := app.Start(); err != nil {
		tb.Fatal(err)
	}
	group := core.NewTaskGroup(context.Background(), "fuzz.driver", nil)
	if err := group.Go("drive", func(ctx context.Context) error { return p.Driver(time.Millisecond).Drive(ctx, app) }); err != nil {
		tb.Fatal(err)
	}
	srv, cli := net.Pipe()
	if err := p.ServeConn(srv); err != nil {
		tb.Fatal(err)
	}
	s := &fuzzServer{conn: cli, r: bufio.NewReaderSize(cli, 1<<20)}
	tb.Cleanup(func() {
		_ = cli.Close()
		if err := group.Shutdown(10 * time.Second); err != nil {
			tb.Errorf("driver: %v", err)
		}
		if err := app.Shutdown(); err != nil {
			tb.Errorf("shutdown: %v", err)
		}
	})
	for _, c := range []struct {
		method string
		params any
	}{
		{agent.MethodSessionOpen, agent.OpenParams{AgentID: "a", Token: tokenA}},
		{agent.MethodWorldCreate, agent.CreateWorldParams{World: "ws:f"}},
		{agent.MethodWorldCreate, agent.CreateWorldParams{World: "edit:f"}},
	} {
		raw, _ := json.Marshal(c.params)
		if resp, err := s.call(c.method, raw); err != nil || resp.Error != nil {
			tb.Fatalf("%s: %v %+v", c.method, err, resp.Error)
		}
	}
	return s
}

func (s *fuzzServer) call(method string, params json.RawMessage) (agent.Response, error) {
	s.id++
	req, err := json.Marshal(agent.Request{JSONRPC: agent.JSONRPCVersion, ID: json.RawMessage(strconv.Itoa(s.id)), Method: method, Params: params})
	if err != nil {
		return agent.Response{}, err
	}
	_ = s.conn.SetDeadline(time.Now().Add(time.Minute))
	if _, err := s.conn.Write(append(req, '\n')); err != nil {
		return agent.Response{}, err
	}
	line, err := s.r.ReadBytes('\n')
	if err != nil {
		return agent.Response{}, err
	}
	var resp agent.Response
	err = json.Unmarshal(line, &resp)
	return resp, err
}

// stableCodes are the error codes an agent may see (§10).
var stableCodes = []core.ErrorCode{core.CodeConflict, core.CodeBusy, core.CodeInvalid, core.CodeDenied,
	core.CodeQuota, core.CodeNotFound, core.CodeRestarting, core.CodeInternal}

// FuzzCmdBatch sends arbitrary JSON as cmd.batch's parameters, real and
// dry run, to edit and play worlds. The server must answer every one,
// never panic, never close the connection, and fail only with a stable
// code; an internal error, an engine fault, fails the input too. The
// seeds run as a test in every go test.
func FuzzCmdBatch(f *testing.F) {
	enc := func(v any) []byte { b, _ := json.Marshal(v); return b }
	for _, w := range []string{"ws:f", "edit:f"} {
		f.Add(enc(agent.BatchParams{World: w, Commands: room()}))
		f.Add(enc(agent.BatchParams{World: w, DryRun: true, Label: "dry", Commands: room()}))
		f.Add(enc(agent.BatchParams{World: w, IdempotencyKey: "k1", Commands: []agent.BatchCommand{
			{Op: agent.OpSpawn, Entity: id(40), Parent: id(1), Name: "a‮b", Components: map[string]map[string]json.RawMessage{
				"test.transform": {"position": raw([3]float32{1, 2, 3}), "rotation": raw([4]float32{0, 0, 0, 1})},
				"test.health":    {"hp": raw(50)}}},
			{Op: agent.OpReparent, Entity: id(40), Parent: id(2), KeepWorld: true},
			{Op: agent.OpSet, Entity: id(40), Component: "test.shape", Field: "color", Value: raw([4]float32{2, 0, 0, 1})},
		}}))
		f.Add(enc(agent.BatchParams{World: w, Preconditions: []agent.Precondition{{Entity: id(1), Rev: 99}}, Commands: []agent.BatchCommand{
			{Op: agent.OpDespawn, Entity: id(1)},
			{Op: agent.OpReparent, Entity: id(1), Parent: id(2)},
			{Op: agent.OpRemove, Entity: id(6), Component: "test.nope"},
			{Op: agent.OpAdd, Entity: id(6), Component: "test.health", Values: map[string]json.RawMessage{"hp": []byte("1e400")}},
		}}))
	}
	for _, s := range []string{
		`{}`, `null`, `[]`, `{"world":"ws:f"}`, `{"world":"ws:f","commands":[]}`,
		`{"world":"ws:f","commands":[{"op":"spawn"}]}`,
		`{"world":"ws:f","commands":[{"op":"set","entity":"00000000-0000-7000-8000-000000000006","component":"test.transform","field":"position","value":["NaN",1,2]}]}`,
		`{"world":"ws:f","commands":[{"op":"set","entity":"00000000-0000-7000-8000-000000000006","component":"test.transform","field":"position","value":[1e39,1,2]}]}`,
		`{"world":"edit:f","commands":[{"op":"reparent","entity":"00000000-0000-7000-8000-000000000001","parent":"00000000-0000-7000-8000-000000000006"}]}`,
		`{"world":"edit:f","commands":[{"op":"spawn","entity":"00000000-0000-7000-8000-000000000050","components":{"test.transform":{"scale":[-1,0,0]}}}],"extra":1}`,
		`{"world":"pie","commands":[{"op":"despawn","entity":"00000000-0000-0000-0000-000000000000"}]}`,
		`{"world":"ws:f","commands":[{"op":"add","entity":"00000000-0000-7000-8000-000000000002","component":"test.health","values":{"hp":101}}],"preconditions":[{"entity":"00000000-0000-7000-8000-000000000002","rev":18446744073709551615}]}`,
	} {
		f.Add([]byte(s))
	}

	s := startFuzzServer(f)
	f.Fuzz(func(t *testing.T, params []byte) {
		var compact bytes.Buffer
		if json.Compact(&compact, params) != nil {
			return // not JSON: the request would not parse, which is not cmd.batch's validation
		}
		resp, err := s.call(agent.MethodCmdBatch, compact.Bytes())
		if err != nil {
			t.Fatalf("no answer to %s: %v", params, err)
		}
		switch {
		case resp.Error == nil && len(resp.Result) == 0:
			t.Fatalf("neither result nor error for %s", params)
		case resp.Error == nil:
			var res agent.BatchResult
			if err := json.Unmarshal(resp.Result, &res); err != nil || (!res.Applied && !res.DryRun) {
				t.Fatalf("result %s for %s", resp.Result, params)
			}
		case resp.Error.Data == nil:
			t.Fatalf("error without data for %s: %+v", params, resp.Error)
		case resp.Error.Data.Code == core.CodeInternal:
			t.Fatalf("internal error for %s: %s %q", params, resp.Error.Message, resp.Error.Data.Details)
		default:
			ok := false
			for _, c := range stableCodes {
				ok = ok || resp.Error.Data.Code == c
			}
			if !ok {
				t.Fatalf("code %q for %s", resp.Error.Data.Code, params)
			}
		}
	})
}
