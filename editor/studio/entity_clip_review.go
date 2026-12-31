//go:build agentapi

package studio

import (
	"encoding/json"
	"errors"
	"os"
	"time"

	"github.com/trogonengine/trogon/animation/entity"
	"github.com/trogonengine/trogon/editor/clipreview"
)

func (d *clipDesk) addReviewRow(add func(string, string, func())) {
	add("Share animation", "Review via MCP", func() {
		if err := d.shareAnimation(); err != nil {
			d.s.problem = sentence(err)
		}
	})
}

func (d *clipDesk) reviewVariation(p clipreview.Proposal) error {
	if d.e.scene.Document.Revision() != d.edit.revision || d.e.conflict != nil || d.e.play != nil {
		return errors.New("the scene changed. Reopen the animation before sharing")
	}
	// Rebind the entire candidate to the live project's component schemas.
	// Other targets, timing and gameplay cues come from the editor.
	candidate := *d
	candidate.clip = d.clip.Clone()
	candidate.setTracks(p.Clip.Tracks)
	if err := candidate.bind(); err != nil {
		return err
	}
	if data, err := json.Marshal(candidate.clip); err != nil || len(data) > entity.MaxBytes {
		return errors.New("the complete animation exceeds the clip size limit")
	}
	if err := d.keepVariation(p.Name); err != nil {
		return err
	}
	d.comparing.clip, d.comparing.bound = candidate.clip, candidate.bound
	return nil
}

func (d *clipDesk) shareAnimation() error {
	d.pause()
	e := d.e
	if len(d.variations) >= 12 {
		return errors.New("discard a variation before sharing")
	}
	draft, err := clipreview.Snapshot(d.clip, d.targetName())
	if err != nil {
		return err
	}
	session, err := clipreview.Open(draft)
	if err != nil {
		return err
	}
	if err = e.buildJobs().Go("animation review", session.Serve); err != nil {
		session.Close()
		return err
	}
	back := func() { e.showSheet(d.s); d.preview() }
	title := draft.Target
	if title == "" {
		title = "Main"
	}
	s := &sheet{name: "animation-review", title: "Share animation", note: "Sharing " + title + " until a proposal arrives or you leave.", back: back, leavePreview: session.Close, width: 740}
	rows := textRows("A local MCP client can read this target's unsaved keys and cues and propose one variation. You decide which changes to keep.")
	exe, _ := os.Executable()
	bridge := mcpBridgePath(exe)
	copyConfig := func(client string) func() {
		return func() {
			_, config := mcpRegistration(client, "trogon-animation", bridge, []string{"-animation", session.Dir})
			if e.win == nil {
				s.problem = "Clipboard unavailable"
				return
			}
			if err := e.win.ClipboardWrite(config); err != nil {
				s.problem = sentence(err)
				return
			}
			e.status = "Copied MCP setup"
		}
	}
	rows = append(rows, sheetRow{label: "Copy Codex config", note: ".codex/config.toml", do: copyConfig("codex")},
		sheetRow{label: "Copy Claude config", note: ".mcp.json", do: copyConfig("claude")},
		sheetRow{heading: true, label: "MCP command"}, sheetRow{heading: true, raw: true, label: bridge + " -animation " + session.Dir},
		sheetRow{label: "Stop sharing", key: "Esc", do: back})
	s.rows = func(string) []sheetRow { return rows }
	s.animate = func(time.Time) bool {
		select {
		case proposal, ok := <-session.Pending:
			s.animate = nil
			s.index, s.top, s.placed, s.stale = 0, 0, false, true
			s.title = "Review variation"
			s.note = "Sharing stopped. Your working animation is unchanged."
			rows = []sheetRow{{label: "Discard and return", key: "Esc", do: back}}
			if !ok {
				s.problem = "Sharing ended without a proposal"
				return true
			}
			rows = append(rows, sheetRow{label: "Compare with current animation", note: proposal.Name, do: func() {
				if err := d.reviewVariation(proposal); err != nil {
					s.problem = sentence(err)
					return
				}
				back()
			}})
			for _, change := range proposal.Changes {
				for _, r := range textRows(change) {
					r.raw = true
					rows = append(rows, r)
				}
			}
			return true
		default:
			return false
		}
	}
	e.showSheet(s)
	if e.sheet != s {
		session.Close()
		return errors.New("close the current dialog before sharing")
	}
	return nil
}
