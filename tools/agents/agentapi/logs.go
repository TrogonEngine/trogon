//go:build agentapi

package agentapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"strconv"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

// maxLogText caps the message and the attributes of one logs.tail record.
const maxLogText = 2048

// logsTail serves logs.tail (blueprint §10, §3: the ring-buffer sink
// feeds it): the newest records of the plugin's ring, or those after a
// cursor, with secrets masked (§15.9). The ring's records went through
// the host's redact handler already; they are redacted again here with
// every token, so a ring fed by a logger that does not know them still
// gives none away.
func (p *Plugin) logsTail(_ context.Context, _ *conn, params json.RawMessage) (any, error) {
	prm, err := decode[agent.LogsParams](params)
	if err != nil {
		return nil, err
	}
	if prm.Limit < 0 {
		return nil, errorf(core.CodeInvalid, "limit must not be negative")
	}
	limit := p.limits.MaxLogRecords
	if prm.Limit > 0 {
		limit = min(limit, prm.Limit)
	}
	level := slog.LevelDebug
	if prm.Level != "" {
		if err := level.UnmarshalText([]byte(prm.Level)); err != nil {
			return nil, errorf(core.CodeInvalid, "level must be debug, info, warn or error")
		}
	}
	res := &agent.LogsResult{Records: []agent.LogRecord{}}
	var ents []core.LogEntry
	var next uint64
	if prm.Cursor != "" {
		after, err := strconv.ParseUint(prm.Cursor, 10, 64)
		if err != nil {
			return nil, errorf(core.CodeInvalid, "malformed cursor")
		}
		if after > p.logs.Newest() {
			return nil, errorf(core.CodeInvalid, "the cursor is newer than every record: it is from another server run; call again without it")
		}
		ents, next, res.Missed, res.Truncated = p.logs.After(after, level, limit)
	} else {
		var older bool
		ents, older = p.logs.Tail(level, limit)
		next, res.Truncated = p.logs.Newest(), older
	}
	// Leave room for the envelope under the response cap.
	budget := p.limits.MaxResponseBytes - 4096
	recs := make([]agent.LogRecord, len(ents))
	sizes := make([]int, len(ents))
	total := 0
	for i := range ents {
		recs[i], sizes[i] = p.logRecord(&ents[i])
		total += sizes[i]
	}
	if total > budget {
		res.Truncated = true
		if prm.Cursor != "" {
			// Keep the oldest: the next call goes on from the last kept.
			n, size := 0, 0
			for n < len(recs) && size+sizes[n] <= budget {
				size += sizes[n]
				n++
			}
			recs = recs[:n]
			next, _ = strconv.ParseUint(prm.Cursor, 10, 64)
			if n > 0 {
				next = recs[n-1].Seq
			}
		} else {
			// Keep the newest: a tail is about now.
			n, size := len(recs), 0
			for n > 0 && size+sizes[n-1] <= budget {
				size += sizes[n-1]
				n--
			}
			recs = recs[n:]
		}
	}
	res.Records = append(res.Records, recs...)
	res.NextCursor = strconv.FormatUint(next, 10)
	return res, nil
}

// logRecord returns one record for logs.tail, redacted and capped, and
// its JSON size.
func (p *Plugin) logRecord(e *core.LogEntry) (agent.LogRecord, int) {
	r := agent.LogRecord{Seq: e.Seq, Time: e.Time.UTC().Format(time.RFC3339Nano), Level: e.Level.String(),
		Message: logText(core.Redact(e.Message, p.secrets...))}
	if e.Attrs != "" {
		r.Attrs = logText(core.Redact(e.Attrs, p.secrets...))
	}
	b, _ := json.Marshal(r)
	return r, len(b) + 1
}

// logText wraps a log line in its typed, capped field (blueprint §10,
// "Untrusted content").
func logText(s string) agent.Text {
	t := agent.Text{Text: s, Source: "log"}
	if len(s) > maxLogText {
		cut := maxLogText
		for cut > 0 && s[cut]&0xC0 == 0x80 {
			cut--
		}
		t.Text, t.Truncated = s[:cut], true
	}
	return t
}
