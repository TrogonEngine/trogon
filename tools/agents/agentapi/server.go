//go:build agentapi

package agentapi

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

// conn is one client connection. It is served by one goroutine, one
// request at a time, so its session needs no lock.
type conn struct {
	p    *Plugin
	rwc  io.ReadWriteCloser
	sess *session
	w    *bufio.Writer
}

// handler serves one method. It returns the result (a struct embedding
// agent.Meta) or an error.
type handler func(ctx context.Context, c *conn, params json.RawMessage) (any, error)

// handlerFor returns the handler of a method.
func (p *Plugin) handlerFor(name string) handler {
	switch name {
	case agent.MethodHelpGuide:
		return p.helpGuide
	case agent.MethodSessionOpen:
		return p.sessionOpen
	case agent.MethodSessionClose:
		return p.sessionClose
	case agent.MethodSessionList:
		return p.sessionListCall
	case agent.MethodSchemaComponents:
		return p.schemaComponents
	case agent.MethodSchemaCommands:
		return p.schemaCommands
	case agent.MethodWorldList:
		return p.worldList
	case agent.MethodWorldCreate:
		return p.worldCreate
	case agent.MethodWorldDestroy:
		return p.worldDestroy
	case agent.MethodWorldRevision:
		return p.worldRevision
	case agent.MethodWorldTree:
		return p.worldTree
	case agent.MethodWorldDiff:
		return p.worldDiff
	case agent.MethodCmdBatch:
		return p.cmdBatch
	case agent.MethodViewportDescribe:
		return p.viewportDescribe
	case agent.MethodViewportCapture:
		return p.viewportCapture
	case agent.MethodSimReset:
		return p.simReset
	case agent.MethodSimRunUntil:
		return p.simRunUntil
	case agent.MethodSimQuery:
		return p.simQuery
	case agent.MethodSimSnapshot:
		return p.simSnapshot
	case agent.MethodSimRestore:
		return p.simRestore
	case agent.MethodSimStep:
		return p.simStep
	case agent.MethodSimStateHash:
		return p.simStateHash
	case agent.MethodSimInjectInput:
		return p.simInjectInput
	case agent.MethodWorldDiagnostics:
		return p.worldDiagnostics
	case agent.MethodAssetsList:
		return p.assetsList
	case agent.MethodAssetsMove:
		return p.assetsMove
	case agent.MethodAssetsDelete:
		return p.assetsDelete
	case agent.MethodAssetsDuplicate:
		return p.assetsDuplicate
	case agent.MethodLogsTail:
		return p.logsTail
	// Later milestones, one file per feature; listed here, not
	// registered from init.
	case agent.MethodSessionResume:
		return p.sessionResume // control.go
	case agent.MethodDocSave:
		return p.docSave // docsave.go
	case agent.MethodTestRun:
		return p.testRun // scenario.go
	case agent.MethodTestSave:
		return p.testSave
	case agent.MethodWorkspaceFork:
		return p.workspaceFork // workspace.go
	case agent.MethodWorkspaceDiff:
		return p.workspaceDiff
	case agent.MethodWorkspaceMerge:
		return p.workspaceMerge
	case agent.MethodWorkspaceDiscard:
		return p.workspaceDiscard
	case agent.MethodHistoryUndo:
		return p.historyUndo
	case agent.MethodHistoryRevertSession:
		return p.historyRevertSession
	case agent.MethodSelectionGet:
		return p.selectionGet // selection.go
	case agent.MethodSelectionSet:
		return p.selectionSet
	case agent.MethodSelectionTransform:
		return p.selectionTransform
	case agent.MethodSimFarm:
		return p.simFarm // farm.go
	case agent.MethodEntityGet:
		return p.entityGet // query.go
	case agent.MethodNavigation:
		return p.probeNavigation
	case agent.MethodEntityFind:
		return p.entityFind
	case agent.MethodPerfStats:
		return p.perfStats // perfstats.go
	case agent.MethodPerfHitch:
		return p.perfHitch
	case agent.MethodJobStatus:
		return p.jobStatus // jobs.go
	case agent.MethodJobCancel:
		return p.jobCancel
	case agent.MethodSceneReload:
		return p.sceneReload // reload.go
	case agent.MethodAssetsReload:
		return p.assetsReload
	case agent.MethodAudioListen:
		return p.audioListen // audio.go
	case agent.MethodAudioClip:
		return p.audioClip
	case agent.MethodFilesChanges:
		return p.filesChanges // files.go
	case agent.MethodFilesHistory:
		return p.filesHistory
	case agent.MethodFilesRead:
		return p.filesRead
	case agent.MethodFilesRestore:
		return p.filesRestore
	case agent.MethodPlayProfile:
		return p.playProfile
	case agent.MethodPlayHistory:
		return p.playHistory
	case agent.MethodPlayEdit:
		return p.playEdit
	case agent.MethodPlayLook:
		return p.playLook // play.go
	case agent.MethodPlayDo:
		return p.playDo
	case agent.MethodPlayTry:
		return p.playTry
	case agent.MethodPlaySave:
		return p.playSave
	case agent.MethodPlayMark:
		return p.playMark
	case agent.MethodPlayBack:
		return p.playBack
	case agent.MethodPlayRelease:
		return p.playRelease
	}
	return nil
}

// serve reads requests until the connection closes.
func (c *conn) serve(ctx context.Context) {
	defer func() {
		if c.sess != nil {
			c.p.detach(c.sess) // control.go: it waits for session.resume
		}
	}()
	sc := bufio.NewScanner(c.rwc)
	sc.Buffer(make([]byte, 0, min(64<<10, c.p.limits.MaxRequestBytes)), c.p.limits.MaxRequestBytes)
	c.w = bufio.NewWriter(c.rwc)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		c.p.requestStarted()
		resp, ok := c.handle(ctx, line)
		var err error
		if ok { // not a notification
			err = c.write(resp)
		}
		c.p.requestDone()
		if err != nil {
			return
		}
	}
	if errors.Is(sc.Err(), bufio.ErrTooLong) {
		_ = c.write(c.p.errorResponse(nil, agent.CodeInvalidRequest,
			errorf(core.CodeQuota, "request larger than %d bytes; the connection is closed", c.p.limits.MaxRequestBytes)))
	}
}

func (c *conn) write(r *agent.Response) error {
	b, err := json.Marshal(r)
	if err != nil {
		b, _ = json.Marshal(c.p.errorResponse(r.ID, agent.CodeServerError, errorf(core.CodeInternal, "encoding the response failed")))
	}
	b = append(b, '\n')
	if _, err := c.w.Write(b); err != nil {
		return err
	}
	return c.w.Flush()
}

// handle serves one request line. ok is false for a notification, which
// gets no response.
func (c *conn) handle(ctx context.Context, line []byte) (*agent.Response, bool) {
	p := c.p
	var req agent.Request
	start := p.now()
	if err := json.Unmarshal(line, &req); err != nil {
		err := errorf(core.CodeInvalid, "malformed JSON")
		c.logCall(c.unknownRecord(start, err))
		return p.errorResponse(nil, agent.CodeParseError, err), true
	}
	if req.JSONRPC != agent.JSONRPCVersion || req.Method == "" {
		err := errorf(core.CodeInvalid, "not a JSON-RPC 2.0 request")
		c.logCall(c.unknownRecord(start, err))
		if len(req.ID) == 0 {
			return nil, false
		}
		return p.errorResponse(req.ID, agent.CodeInvalidRequest, err), true
	}
	if len(req.ID) == 0 {
		return nil, false
	}
	m, known := agent.Method(req.Method)
	h := p.handlerFor(req.Method)
	if !known || h == nil {
		err := errorf(core.CodeInvalid, "unknown method %q; see help.guide", req.Method)
		c.logFailure(req.Method, err)
		c.logCall(c.unknownRecord(start, err)) // never the raw name: it may hold a token
		return p.errorResponse(req.ID, agent.CodeMethodNotFound, err), true
	}

	result, err := c.call(ctx, m, h, req.Params)
	c.logCall(c.callRecord(start, m, req.Params, result, err))
	if err != nil {
		c.logFailure(m.Name, err)
		jcode := agent.CodeServerError
		if core.CodeOf(err) == core.CodeInvalid {
			jcode = agent.CodeInvalidParams
		}
		return p.errorResponse(req.ID, jcode, err), true
	}
	raw, err := p.encodeResult(result)
	if err != nil {
		return p.errorResponse(req.ID, agent.CodeServerError, err), true
	}
	return &agent.Response{JSONRPC: agent.JSONRPCVersion, ID: req.ID, Result: raw}, true
}

// call runs the checks every method shares, then the handler.
func (c *conn) call(ctx context.Context, m agent.MethodInfo, h handler, params json.RawMessage) (any, error) {
	p := c.p
	s := c.sess
	if m.Access != agent.AccessOpen {
		if s == nil {
			return nil, errorf(core.CodeDenied, "call session.open first")
		}
		p.maintain()
		if err := p.gate(s); err != nil {
			return nil, err
		}
		ctx = withCall(ctx, m, s)
		now := p.now()
		if err := s.calls.take(1, now, "calls"); err != nil {
			return nil, err
		}
		var w agent.WorldParams
		_ = json.Unmarshal(params, &w) // a malformed body is reported by the handler
		if err := p.access(s, m, w.World); err != nil {
			return nil, err
		}
		if err := p.touchWorld(s, w.World); err != nil {
			return nil, err
		}
		key := callKey(m.Name, params)
		if err := s.breaker.check(key, now); err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(ctx, time.Duration(p.limits.RequestTimeoutMS)*time.Millisecond)
		defer cancel()
		res, err := h(ctx, c, params)
		if kind, _, _ := agent.ParseWorld(w.World); err == nil && (kind == agent.WorldEdit || kind == agent.WorldPIE) { // the human's worlds
			p.updatePresence(s, w.World, func(v *sessionPresence) { v.active = p.now() })
		}
		if err == nil && m.Name == agent.MethodCmdBatch {
			p.notePingPong(s, params)
		}
		// Only errors the agent could repeat unchanged trip the breaker;
		// busy and restarting are expected to clear by themselves.
		code := core.CodeOf(err)
		s.breaker.record(key, err != nil && code != core.CodeBusy && code != core.CodeRestarting, p.now())
		return res, err
	}
	return h(ctx, c, params)
}

// stamper is every result type: they embed agent.Meta. Handlers set the
// revision; the epochs are stamped here.
type stamper interface {
	Stamp(schemaEpoch, serverEpoch string)
}

// encodeResult stamps the result's Meta and encodes it, refusing one over
// the response cap.
func (p *Plugin) encodeResult(result any) (json.RawMessage, error) {
	if st, ok := result.(stamper); ok {
		m := p.meta(0)
		st.Stamp(m.SchemaEpoch, m.ServerEpoch)
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return nil, errorf(core.CodeInternal, "encoding the result failed: %v", err)
	}
	if len(raw) > p.limits.MaxResponseBytes {
		return nil, errorf(core.CodeQuota, "the response would be %d bytes; the cap is %d: paginate, mask fields or crop", len(raw), p.limits.MaxResponseBytes)
	}
	return raw, nil
}

func (p *Plugin) meta(rev uint64) agent.Meta {
	return agent.Meta{Revision: rev, SchemaEpoch: p.schema.Load().(string), ServerEpoch: p.epoch}
}

// errorResponse builds an error response carrying the stable code.
func (p *Plugin) errorResponse(id json.RawMessage, jcode int, err error) *agent.Response {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	data := &agent.ErrorData{Code: core.CodeOf(err)}
	msg := err.Error()
	var rev uint64
	if ae, ok := errors.AsType[*apiError](err); ok {
		msg = ae.msg
		data.RetryAfterMS = ae.retry.Milliseconds()
		if ae.retry > 0 && data.RetryAfterMS == 0 {
			data.RetryAfterMS = 1
		}
		data.Details = ae.details
		rev = ae.rev
	} else if ce, ok := errors.AsType[*core.CodedError](err); ok {
		msg = ce.Msg
		data.Details = details(ce.Err)
	}
	data.Meta = p.meta(rev)
	return &agent.Response{JSONRPC: agent.JSONRPCVersion, ID: id,
		Error: &agent.Error{Code: jcode, Message: msg, Data: data}}
}

// details flattens a joined error into one line per problem.
func details(err error) []string {
	if err == nil {
		return nil
	}
	if j, ok := err.(interface{ Unwrap() []error }); ok {
		var out []string
		for _, e := range j.Unwrap() {
			out = append(out, details(e)...)
		}
		return out
	}
	return []string{err.Error()}
}

// logFailure logs a failed call: at debug level, since failing is
// normal for an agent and its answer already says why; a refused
// session.open at warn, and an engine fault at error. The message may echo
// what the agent sent, a token included: the plugin's logger masks every
// token (Plugin.installLogger).
func (c *conn) logFailure(method string, err error) {
	code := core.CodeOf(err)
	level := slog.LevelDebug
	switch {
	case code == core.CodeInternal:
		level = slog.LevelError
	case method == agent.MethodSessionOpen && code == core.CodeDenied:
		level = slog.LevelWarn
	}
	args := []any{"method", method, "code", code, "err", err}
	if c.sess != nil {
		args = append(args, "session", c.sess.id, "agent", c.sess.agentID)
	}
	c.p.log.Log(context.Background(), level, "agentapi: call failed", args...)
}

// decode reads a method's parameters, rejecting unknown fields.
func decode[T any](params json.RawMessage) (T, error) {
	var v T
	if len(params) == 0 {
		return v, nil
	}
	dec := json.NewDecoder(bytes.NewReader(params))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil {
		return v, errorf(core.CodeInvalid, "bad parameters: %v", err)
	}
	return v, nil
}
