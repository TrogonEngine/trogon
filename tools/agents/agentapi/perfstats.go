//go:build agentapi

package agentapi

// perf.stats and perf.hitch (blueprint §10; M5.1). The figures come from
// the App's diagnostics plugin, through the perf.Source resource its
// contract defines; the plugin measures nothing itself. An App without one
// answers not_found.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/perf"
)

const (
	// maxPerfFrames caps the frames of one perf.stats answer: the
	// diagnostics plugin's default history.
	maxPerfFrames = 300
	// maxTraceChunk caps the trace bytes of one perf.hitch answer.
	maxTraceChunk = 1 << 20
)

// perfSource returns the App's frame statistics. It runs on the App
// goroutine; the source's own methods are safe on any.
func (p *Plugin) perfSource() (perf.Source, error) {
	src, ok := p.app.Resource[perf.Source]()
	if !ok || src == nil {
		return nil, errorf(core.CodeNotFound, "this host collects no frame statistics: it runs without the diagnostics plugin")
	}
	return src, nil
}

// baseName is a path's last element, or "" for no path: agents are not
// told where the host keeps its files.
func baseName(path string) string {
	if path == "" {
		return ""
	}
	return filepath.Base(path)
}

func (p *Plugin) perfStats(ctx context.Context, _ *conn, params json.RawMessage) (any, error) {
	prm, err := decode[agent.PerfStatsParams](params)
	if err != nil {
		return nil, err
	}
	if prm.Frames < 0 || prm.Frames > maxPerfFrames {
		return nil, errorf(core.CodeInvalid, "frames: a number from 0 to %d", maxPerfFrames)
	}
	res := &agent.PerfStatsResult{}
	var src perf.Source
	err = p.do(ctx, func() error {
		var err error
		if src, err = p.perfSource(); err != nil {
			return err
		}
		e := &res.Engine
		for _, w := range p.app.Worlds() {
			e.Worlds++
			if ws, ok := w.Resource[*worldState](); ok {
				e.Entities += ws.ents.Len()
			}
		}
		if reg, ok := p.app.Resource[assets.Registry](); ok && reg != nil {
			n := reg.Pending()
			e.PendingLoads = &n
		}
		if v, ok := p.app.Resource[assets.VRAM](); ok && v != nil {
			s := v.Stats()
			e.VRAM = &s
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	res.Engine.Texts = core.TextTableLen()
	res.Stats = src.Stats()
	res.Stats.LastHitchReport = baseName(res.Stats.LastHitchReport)
	res.Stats.LastHitchTrace = baseName(res.Stats.LastHitchTrace)
	if prm.Frames > 0 {
		f := src.Frames(nil)
		res.Frames = f[max(len(f)-prm.Frames, 0):]
	}
	return res, nil
}

// perfHitch serves perf.hitch. The files are the ones the diagnostics
// plugin names; the agent's parameters never become a path.
func (p *Plugin) perfHitch(ctx context.Context, _ *conn, params json.RawMessage) (any, error) {
	prm, err := decode[agent.PerfHitchParams](params)
	if err != nil {
		return nil, err
	}
	switch {
	case prm.Offset < 0 || prm.Limit < 0:
		return nil, errorf(core.CodeInvalid, "offset and limit must not be negative")
	case !prm.Trace && (prm.Offset != 0 || prm.Limit != 0):
		return nil, errorf(core.CodeInvalid, "offset and limit page the trace: send trace: true with them")
	}
	var src perf.Source
	if err := p.do(ctx, func() (err error) { src, err = p.perfSource(); return err }); err != nil {
		return nil, err
	}
	st := src.Stats()
	if st.LastHitchReport == "" {
		return nil, errorf(core.CodeNotFound, "no hitch report was saved (%d hitches counted since the start)", st.Hitches)
	}
	res := &agent.PerfHitchResult{Name: baseName(st.LastHitchReport)}
	if prm.Report != "" && prm.Report != res.Name {
		return nil, errorf(core.CodeConflict, "that is not the last hitch's report, which is %s: start again with it", res.Name)
	}
	var trace *os.File
	if st.LastHitchTrace != "" {
		if trace, res.TraceBytes, err = openSaved(st.LastHitchTrace); err == nil {
			defer trace.Close()
		} else if prm.Trace { // the report stands without its trace
			return nil, err
		}
	}
	room := p.limits.MaxResponseBytes - 4096
	if !prm.Trace {
		f, size, err := openSaved(st.LastHitchReport)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		// Read one byte past the cap: the file may have grown.
		b, err := io.ReadAll(io.LimitReader(f, int64(room)+1))
		if err != nil {
			return nil, errorf(core.CodeInternal, "reading the hitch report failed")
		}
		if len(b) > room {
			return nil, errorf(core.CodeQuota, "the hitch report is %d bytes; the cap is %d", max(size, int64(len(b))), room)
		}
		if !json.Valid(b) {
			return nil, errorf(core.CodeInternal, "the hitch report %s is not JSON", res.Name)
		}
		res.Report = b
		return res, nil
	}
	if trace == nil {
		return nil, errorf(core.CodeNotFound, "no trace was saved with %s: the host runs without the flight recorder", res.Name)
	}
	if prm.Offset > res.TraceBytes {
		return nil, errorf(core.CodeInvalid, "offset %d is past the trace's %d bytes", prm.Offset, res.TraceBytes)
	}
	n := max(min(maxTraceChunk, room/4*3), 1) // base64 in JSON
	if prm.Limit > 0 {
		n = min(n, prm.Limit)
	}
	res.Trace = make([]byte, min(int64(n), res.TraceBytes-prm.Offset))
	got, err := trace.ReadAt(res.Trace, prm.Offset)
	if err != nil && !errors.Is(err, io.EOF) || got < len(res.Trace) {
		return nil, errorf(core.CodeInternal, "reading the trace failed")
	}
	res.Offset = prm.Offset
	if end := prm.Offset + int64(got); end < res.TraceBytes {
		res.NextOffset = end
	}
	return res, nil
}

// openSaved opens a file the diagnostics plugin saved: a regular one, so a
// read never waits.
func openSaved(path string) (*os.File, int64, error) {
	name := baseName(path)
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, 0, errorf(core.CodeNotFound, "%s is no longer on disk", name)
	}
	if err != nil || !info.Mode().IsRegular() {
		return nil, 0, errorf(core.CodeInternal, "%s cannot be read", name)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, errorf(core.CodeInternal, "%s cannot be read", name)
	}
	return f, info.Size(), nil
}
