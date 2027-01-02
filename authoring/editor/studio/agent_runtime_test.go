//go:build agentapi

package studio

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/authoring/agents/attach"
	"github.com/trogonengine/trogon/authoring/agents/mcpstdio"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// The client is a separate process. Only the test goroutine may pump
// Studio, just like the normal window loop.
func TestAgentPlaytestLive(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "mcp-bridge")
	cmd := exec.CommandContext(t.Context(), "go", "build", "-o", bin, "../../agents/cmd/mcp-bridge")
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build bridge: %v: %s", err, data)
	}
	for _, name := range []string{"platformer", "first-person", "lift", "checkpoint-platformer", "checkpoint-first-person", "checkpoint-lift", "spawn-first-person"} {
		t.Run(name, func(t *testing.T) {
			kind, checkpoint := strings.CutPrefix(name, "checkpoint-")
			kind, spawn := strings.CutPrefix(kind, "spawn-")
			cache, err := os.MkdirTemp("", "tro")
			logicCheck(t, err)
			defer os.RemoveAll(cache)
			t.Setenv("XDG_CACHE_HOME", cache)
			t.Setenv("LOCALAPPDATA", cache)
			t.Setenv("HOME", cache)
			root := filepath.Join(t.TempDir(), "game")
			logicCheck(t, project.CreateFrom(root, "Test", kind))
			if kind == "lift" {
				logicCheck(t, os.WriteFile(filepath.Join(root, "scripts/lift.tmod"), []byte("var n=0\nfunc update(){n+=1\nif n==15 {y=1/0}}"), 0600))
			}
			e := &studio{root: root, path: project.FirstScene}
			app := core.NewApp(store.NewPlugin(), previewTypes{}, logicTypes{})
			logicCheck(t, app.Start())
			defer func() { logicCheck(t, app.Shutdown()) }()
			logicCheck(t, e.Init(app))
			e.paint(testSize)
			defer func() {
				if e.play != nil {
					logicCheck(t, e.toggle())
				}
				e.endSim()
				logicCheck(t, e.scene.Document.Close())
			}()
			if e.flat != (kind == "platformer") {
				e.execute(keyFlat, false)
			}
			dir, err := e.runtimeDir()
			logicCheck(t, err)
			if kind == "platformer" {
				e.frameMap(testSize)
				e.openAgentPlaytest()
				clickField(t, e, "sheet/agent-playtest/runtime")
				for _, client := range []string{"codex", "claude"} {
					clickField(t, e, "sheet/agent-live/"+client)
					e.paint(testSize)
					if text := sheetText(e); !strings.Contains(text, "-attach") || !strings.Contains(text, "trogon-live") || strings.Contains(text, "tokens.json") {
						t.Fatal(text)
					}
					e.sheet.back()
				}
				clickField(t, e, "sheet/agent-live/access")
				clickField(t, e, "sheet/agent-access/codex-edit")
				if e.clientAccess()["codex"] != "edit" {
					t.Fatal("access unchanged")
				}
				e.paint(testSize)
				saveLayer(t, e, "mcp-access.png")
				e.sheet.back()
				clickField(t, e, "sheet/agent-live/share")
				if !e.held || e.runtimeMCP == nil {
					t.Fatal(e.status)
				}
				e.paint(testSize)
				saveLayer(t, e, "mcp-live.png")
				e.closeSheet()
				e.stepPlay()
				e.stepPlay()
			} else {
				e.execute(keyPlay, false)
				if !spawn {
					e.advance(7)
				}
				if e.runtimeMCP != nil || e.play == nil {
					t.Fatal(e.status)
				}
				clickField(t, e, "play/mcp")
				clickField(t, e, "sheet/agent-live/share")
				if e.runtimeMCP == nil {
					t.Fatal(e.status)
				}
				e.closeSheet()
			}
			p := e.play
			start := p.Tick
			if !spawn && start == 0 {
				t.Fatal("wanted an already running preview")
			}
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			bridge := exec.CommandContext(ctx, bin, "-attach", dir)
			in, err := bridge.StdinPipe()
			logicCheck(t, err)
			out, err := bridge.StdoutPipe()
			logicCheck(t, err)
			bridge.Stderr = os.Stderr
			logicCheck(t, bridge.Start())
			defer func() { _ = in.Close(); cancel(); _ = bridge.Wait() }()
			rd := bufio.NewReader(out)
			var profile profileResult
			var picture []byte
			var film []uint64
			var mark string
			var tried []struct{ State runtimeSnapshot }
			call := func(args string) runtimeSnapshot {
				t.Helper()
				picture = nil
				_, err := fmt.Fprintf(in, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"play","arguments":%s}}`+"\n", args)
				logicCheck(t, err)
				lines := make(chan string, 1)
				go func() { line, _ := rd.ReadString('\n'); lines <- line }()
				ticker := time.NewTicker(time.Millisecond)
				defer ticker.Stop()
				for {
					select {
					case <-ctx.Done():
						t.Fatal(ctx.Err(), args)
					case <-ticker.C:
						e.pollRuntimeMCP()
					case line := <-lines:
						var reply struct{ Result mcpstdio.ToolResult }
						if err := json.Unmarshal([]byte(line), &reply); err != nil || reply.Result.IsError || len(reply.Result.Content) == 0 {
							t.Fatalf("%s: %s %v", args, line, err)
						}
						content := reply.Result.Content
						if first := content[0]; first.Type == "image" {
							if first.MimeType != "image/png" || len(content) != 2 {
								t.Fatal("expected PNG and state")
							}
							data, err := base64.StdEncoding.DecodeString(first.Data)
							logicCheck(t, err)
							picture = data
						}
						if strings.Contains(args, `"op":"profile"`) {
							profile = profileResult{}
							logicCheck(t, json.Unmarshal([]byte(content[len(content)-1].Text), &profile))
							return runtimeSnapshot{}
						}
						var r struct {
							State struct {
								runtimeSnapshot
								Selected *AgentReport `json:"/report"`
							}
							NoPicture string `json:"no_picture"`
							Film      []uint64
							Mark      string
							Tried     []struct{ State runtimeSnapshot }
						}
						logicCheck(t, json.Unmarshal([]byte(content[len(content)-1].Text), &r))
						if r.NoPicture != "" {
							t.Fatal(r.NoPicture)
						}
						film = r.Film
						mark, tried = r.Mark, r.Tried
						if r.State.Selected != nil {
							return runtimeSnapshot{Report: r.State.Selected}
						}
						return r.State.runtimeSnapshot
					}
				}
			}
			call(`{"op":"profile","limit":1}`)
			if profile.Scope != "shared_play" || profile.Tick != start || profile.RAM == 0 || len(profile.Objects) != 1 || profile.Scene != e.scene.Path {
				t.Fatal("shared scene profile", profile)
			}
			target := profile.Objects[0].ID
			if profile.Process == nil || profile.Process.HeapBytes == 0 || profile.AfterTick != nil {
				t.Fatal("missing process counters or stale timing", profile)
			}
			count, ram := profile.AssetCount, profile.RAM
			call(`{"op":"profile","group_by":"asset","sort":"owners"}`)
			if profile.GroupBy != "asset" || profile.Matches != count || profile.RAM != ram || profile.Assets == nil || len(profile.Objects) != 0 {
				t.Fatal("asset grouping changed the scope", profile)
			}
			call(fmt.Sprintf(`{"op":"profile","object":"%s","baseline_ram_bytes":%d}`, target, profile.RAM))
			if profile.Change == nil || *profile.Change != 0 || len(profile.Objects) != 1 || len(profile.Objects[0].Components) == 0 {
				t.Fatal("object profile", profile)
			}
			before := call(`{"op":"look"}`)
			if before.Tick != start || before.Controlled || len(before.Objects) == 0 {
				t.Fatal(before)
			}
			if before.Report == nil || before.Report.Live == nil || before.Report.Live.EndTick != start || before.Report.Live.AgentTicks != 0 {
				t.Fatal("missing or incorrect initial live report", before.Report)
			}
			if checkpoint || spawn {
				move := map[string]string{
					"platformer":   `{"hold":["right"],"tap":["jump"],"ticks":12}`,
					"first-person": `{"hold":["forward"],"turn":[15,2],"ticks":12}`,
					"lift":         `{"ticks":12}`,
				}[kind]
				saved := call(`{"op":"mark"}`)
				if mark != "m1" || saved.Tick != start || !saved.Controlled {
					t.Fatal(mark, saved)
				}
				back := fmt.Sprintf(`{"op":"back","mark":%q}`, mark)
				do := `{"op":"do","steps":[` + move + `],"stop":["fault"]}`
				want := call(do)
				if want.Tick == start || kind == "lift" && (want.Tick != 15 || want.Report.Failures != 1) {
					t.Fatal(want)
				}
				var hash [32]byte
				if e.route != nil {
					hash = e.route.Result().Hash
				}
				check := func(want, got runtimeSnapshot) {
					t.Helper()
					if !reflect.DeepEqual(want, got) {
						a, _ := json.Marshal(want)
						b, _ := json.Marshal(got)
						t.Fatalf("want %s, got %s", a, b)
					}
				}
				check(saved, call(back))
				check(want, call(do))
				if e.route != nil && e.route.Result().Hash != hash {
					t.Fatal("route diverged")
				}
				check(saved, call(back))
				call(`{"op":"try","plans":[{"steps":[{"ticks":3}]},{"steps":[` + move + `],"stop":["fault"]}]}`)
				if len(tried) != 2 || tried[0].State.Tick != start+3 {
					t.Fatal(tried)
				}
				check(want, tried[1].State)
				check(saved, call(`{"op":"look"}`))
				l := e.runtimeMCP
				if len(l.archive.sessions) != 4 {
					t.Fatal("missing branches", len(l.archive.sessions))
				}
				for i, h := range l.archive.sessions[:2] {
					m := h.Entries[len(h.Entries)-2]
					if m.Method != agent.MethodPlayTry || m.Step != 2-i || m.Count != 2 {
						t.Fatal(m)
					}
					if spawn && newAgentReplay(e, h).replayLimit() != "" {
						t.Fatal("missing replay prefix")
					}
				}
				check(want, call(do))
				call(`{"op":"release"}`)
				if e.agentDriving() || e.scene.Document.Dirty() {
					t.Fatal("leaked agent control or modified authored scene")
				}
				if kind == "platformer" {
					e.showActivity(false, e.closeSheet)
					e.paint(testSize)
					if !strings.Contains(sheetText(e), "Connected clients") || !strings.Contains(sheetText(e), "play.do") {
						t.Fatal(sheetText(e))
					}
					saveLayer(t, e, "mcp-activity.png")
					e.showAgentHistory(l.archive, l.history, e.closeSheet)
					e.paint(testSize)
					saveLayer(t, e, "mcp-checkpoints.png")
					clickField(t, e, "sheet/agent-history/entry-3")
					e.paint(testSize)
					if e.sheet.name != "agent-trial" || len(e.sheet.all) != 2 {
						t.Fatal(sheetText(e))
					}
					saveLayer(t, e, "mcp-trial.png")
					clickField(t, e, "sheet/agent-trial/plan-2")
					if e.sheet.name != "agent-history" {
						t.Fatal(e.sheet.name)
					}
					e.showAgentSessions(l.archive, l.history, e.closeSheet, e.closeSheet)
					e.paint(testSize)
					saveLayer(t, e, "mcp-plans.png")
				}
				logicCheck(t, e.keepCheckpoint("moved"))
				logicCheck(t, e.stopRuntimeMCP())
				a := &historyArchive{path: l.archive.path}
				logicCheck(t, a.load(e.scene.Path))
				if len(a.sessions) != 5 {
					t.Fatal("lost archived plans")
				}
				h := a.sessions[0]
				e.showTrial(a, h, h.Entries[2], e.closeSheet)
				e.paint(testSize)
				if len(e.sheet.all) != 2 {
					t.Fatal("trial links lost after reload", sheetText(e))
				}
				if kind == "lift" {
					if n := e.sheet.all[1].note; !strings.Contains(n, "Script error") || !strings.Contains(n, "15") {
						t.Fatal(n)
					}
					saveLayer(t, e, "mcp-trial-fault.png")
				}
				dir, err := e.runtimeCache("checkpoints")
				logicCheck(t, err)
				files := pointFiles(dir)
				if len(files) != 2 {
					t.Fatalf("wanted automatic and manual points, got %d: %s", len(files), l.monitor.Problem)
				}
				e.closeSheet()
				logicCheck(t, e.toggle())
				e.endSim()
				// No preview, input tape or cached bindings from the recording instance.
				second := core.NewApp(store.NewPlugin(), previewTypes{}, logicTypes{})
				logicCheck(t, second.Start())
				defer func() { logicCheck(t, second.Shutdown()) }()
				reopened := &studio{root: root, path: project.FirstScene}
				logicCheck(t, reopened.Init(second))
				reopened.paint(testSize)
				defer func() {
					if reopened.play != nil {
						logicCheck(t, reopened.toggle())
						reopened.endSim()
					}
					logicCheck(t, reopened.scene.Document.Close())
				}()
				for i, file := range files {
					e := reopened
					point, err := readPoint(file)
					logicCheck(t, err)
					if e.play != nil {
						logicCheck(t, e.toggle())
						e.endSim()
						e.refresh(e.current().id)
					}
					logicCheck(t, e.resumePoint(point))
					if !e.held || e.play.Tick != []uint64{want.Tick, start}[i] || e.previewDigest() != point.Digest {
						t.Fatal("restored wrong preview", point.Name, e.play.Tick)
					}
					if i == 1 {
						logicCheck(t, e.toggle())
						e.endSim()
						point.Digest = strings.Repeat("0", 64)
						if e.resumePoint(point) == nil || e.play != nil || e.scene.Document.Dirty() {
							t.Fatal("diverged restore kept the preview")
						}
					}
				}
				return
			}
			if kind == "first-person" {
				installLiveRenderer(t, e)
				call(`{"op":"look","picture":true,"width":160}`)
				img, err := png.Decode(bytes.NewReader(picture))
				logicCheck(t, err)
				size := img.Bounds().Size()
				if size.X != 160 || img.At(size.X/2, size.Y/2) == img.At(0, 0) {
					t.Fatal("missing cube in 3D capture", size)
				}
			}
			if kind == "platformer" {
				e.openRuntimeMCP()
				if state := call(`{"op":"look","picture":true,"width":480}`); state.Tick != start || state.Controlled {
					t.Fatal("look changed play")
				}
				img, err := png.Decode(bytes.NewReader(picture))
				logicCheck(t, err)
				if img.Bounds().Dx() != 480 || img.Bounds().Dy() > 480 {
					t.Fatal(img.Bounds())
				}
				first := picture
				e.closeSheet()
				call(`{"op":"look","picture":true,"width":480}`)
				if !bytes.Equal(first, picture) {
					t.Fatal("the Play picture included the setup dialog")
				}
			}
			action := map[string]string{"first-person": "forward", "platformer": "right", "lift": "idle"}[kind]
			call(`{"op":"profile","sample_ticks":3}`)
			if profile.Remaining != 3 || profile.Tick != start {
				t.Fatal("profiling advanced play", profile)
			}
			got := call(fmt.Sprintf(`{"op":"do","steps":[{"hold":[%q],"ticks":20}],"stop":["fault"]}`, action))
			if !got.Controlled || e.play != p || got.Tick != p.Tick || e.scene.Document.Dirty() {
				t.Fatal(got, p.Tick)
			}
			call(`{"op":"profile","sort":"logic"}`)
			if profile.Remaining != 0 || profile.Timed != 3 || profile.Tick != got.Tick || profile.AfterTick == nil || *profile.AfterTick != start || profile.Seconds <= 0 {
				t.Fatal("incorrect sampling window", profile)
			}
			trace := got.Report.Live
			if trace.AgentTicks != int(got.Tick-start) || trace.EndTick != got.Tick || len(trace.Inputs) != 1 || trace.Inputs[0].Action != action || trace.Inputs[0].Tick != start+1 || trace.Inputs[0].Ticks != trace.AgentTicks {
				t.Fatalf("wrong inputs: %+v", trace)
			}
			if kind == "lift" {
				data, _ := json.Marshal(got)
				if got.Tick != 15 || !strings.Contains(string(data), "script_error") {
					t.Fatal(got)
				}
				if r := got.Report; r.Failures != 1 || len(r.Findings) != 1 || r.Findings[0].Tick != 15 || r.Findings[0].Source == nil || r.Findings[0].Source.File != "scripts/lift.tmod" || r.Findings[0].Source.Line != 3 {
					t.Fatal(string(data))
				}
				only := call(`{"op":"look","see":["/report"]}`)
				if only.Report == nil || only.Report.Failures != 1 || len(only.Objects) != 0 {
					t.Fatal("expected just the live report", only)
				}
			} else if p.Tick != start+20 || before.Position[0] == got.Position[0] && before.Position[2] == got.Position[2] {
				t.Fatal(before, got)
			}
			e.advance(5)
			if p.Tick != got.Tick {
				t.Fatal("local ticks leaked into agent hold")
			}
			if kind == "first-person" {
				turned := call(`{"op":"do","steps":[{"turn":[100,0],"ticks":1}]}`)
				if turned.Forward == got.Forward || turned.Tick != got.Tick+1 || len(turned.Report.Live.Inputs) != 2 || turned.Report.Live.Inputs[1].TurnX != 100 {
					t.Fatal("agent could not turn the player")
				}
				got = turned
			}
			if kind == "platformer" {
				prev := got.Tick
				got = call(`{"op":"do","steps":[{"hold":["right"],"ticks":18}],"film":6,"width":960}`)
				img, err := png.Decode(bytes.NewReader(picture))
				logicCheck(t, err)
				if len(film) != 3 || film[0] != 26 || film[2] != 38 || got.Tick != prev+18 {
					t.Fatal(film, got.Tick)
				}
				bounds := img.Bounds()
				cell := (bounds.Dx() - 8) / 3
				changed := 0
				for y := range bounds.Dy() {
					for x := range cell {
						if img.At(x, y) != img.At(x+cell+4, y) {
							changed++
						}
					}
				}
				if changed == 0 {
					t.Fatal("input made no visible movement")
				}
				if dir := os.Getenv("STUDIO_PICTURES"); dir != "" {
					logicCheck(t, os.WriteFile(filepath.Join(dir, "mcp-film.png"), picture, 0600))
				}
				clickField(t, e, "play/mcp")
				clickField(t, e, "sheet/agent-live/history")
				e.paint(testSize)
				if len(e.sheet.all) != 5 {
					t.Fatal(sheetText(e))
				}
				got = call(`{"op":"do","steps":[{"hold":["right"],"tap":["jump"],"ticks":5},{"hold":["right"],"ticks":7},{"hold":["left"],"ticks":4},{"ticks":6,"until":{"at":"/controlled","op":"eq","value":true}}]}`)
				e.paint(testSize)
				if len(e.sheet.all) != 9 || !strings.Contains(sheetText(e), "Tap jump") {
					t.Fatal("history did not refresh", sheetText(e))
				}
			}
			if r := call(`{"op":"release"}`); r.Controlled || r.Tick != got.Tick || r.Paused != before.Paused {
				t.Fatal(r)
			}
			history := e.runtimeMCP.history
			entries := history.Entries
			if entries[0].Method != agent.MethodPlayLook || entries[len(entries)-1].Method != agent.MethodPlayRelease {
				t.Fatal("missing inspection or release", entries)
			}
			switch kind {
			case "platformer":
				if history.Steps != 6 || !entries[1].Picture || entries[3].To != start+20 || entries[4].From != entries[3].To || entries[4].Film != 6 || entries[4].To != start+38 || entries[4].Before == nil || *entries[4].Before == *entries[4].After {
					t.Fatal("identical moves were lost", entries[3], entries[4])
				}
				if entries[5].Step != 1 || entries[5].Count != 4 || entries[5].Tapped != "jump" || entries[5].To-entries[5].From != 5 || entries[8].From != entries[8].To || entries[8].Ended != agent.PlayDone {
					t.Fatal("lost tap or skipped condition", entries[5], entries[8])
				}
				e.paint(testSize)
				saveLayer(t, e, "mcp-history.png")
				e.sheet.text = "31"
				e.paint(testSize)
				if len(e.sheet.all) != 1 || e.sheet.all[0].id != "entry-5" {
					t.Fatal("tick inside hold missing", sheetText(e))
				}
				e.sheet.text = "jump"
				e.paint(testSize)
				if len(e.sheet.all) != 1 {
					t.Fatal(sheetText(e))
				}
				clickField(t, e, "sheet/agent-history/entry-6")
				e.paint(testSize)
				saveLayer(t, e, "mcp-history-detail.png")
				if toolRow(t, e, "Ticks played").note != "5 / 5" {
					t.Fatal(sheetText(e))
				}
				clickField(t, e, "sheet/foot/Replay")
				e.paint(testSize)
				saveLayer(t, e, "mcp-replay.png")
				if history.bytes == 0 || len(history.Samples) < 8 || bytes.Equal(history.Samples[0].picture, history.Samples[len(history.Samples)-1].picture) {
					t.Fatal("missing live game pictures", history.bytes, len(history.Samples))
				}
				clickField(t, e, "sheet/agent-replay/play")
				e.sheet.animate(time.Now().Add(3 * time.Second))
				e.sheet.stroke(e.sheet.scrub.Min, true)
				clickField(t, e, "sheet/agent-replay/next")
				clickField(t, e, "sheet/agent-replay/speed")
				clickField(t, e, "sheet/foot/Keep pictures")
				if !history.keepPictures || e.play.Tick != got.Tick || e.runtimeState().Position != got.Position || e.agentDriving() || e.scene.Document.Dirty() {
					t.Fatal("replay affected live Play")
				}
				e.sheet.back()
				e.sheet.back()
				if e.sheet.text != "jump" {
					t.Fatal("filter lost")
				}
				e.closeSheet()
			case "first-person":
				if history.bytes == 0 {
					t.Fatal("no 3D frame recorded")
				}
				if m := entries[3]; m.Turn == nil || m.Turn[0] != 100 {
					t.Fatal("missing turn", m)
				}
			case "lift":
				m := entries[1]
				if m.From != 7 || m.To != 15 || m.Requested != 20 || m.Ended != agent.PlayEnded || m.Event != "fault" || m.EventTick != 15 || m.Source == nil || m.Source.Line != 3 {
					t.Fatal("expected early stop on script error", m)
				}
			}
			e.advance(1)
			if e.held && p.Tick != got.Tick || !e.held && p.Tick != got.Tick+1 {
				t.Fatal("wrong local clock after release", p.Tick)
			}
			if kind == "platformer" {
				clickField(t, e, "play/mcp")
				clickField(t, e, "sheet/agent-live/share")
				if e.runtimeMCP != nil || e.play != p {
					t.Fatal("stopping sharing must keep Play alive")
				}
			} else if kind == "first-person" {
				call(`{"op":"do","steps":[{"ticks":1}]}`)
				e.togglePause()
				if !e.held || e.runtimeMCP != nil || e.play != p {
					t.Fatal("local pause should take control back")
				}
			} else {
				e.execute(keyPlay, false)
				if e.runtimeMCP != nil || e.play != nil {
					t.Fatal("stop left the bridge running")
				}
				e.openAgentPlaytest()
				clickField(t, e, "sheet/agent-playtest/history")
				clickField(t, e, "sheet/agent-history/entry-2")
				e.paint(testSize)
				saveLayer(t, e, "mcp-history-fault.png")
				clickField(t, e, "sheet/foot/Replay")
				e.paint(testSize)
				saveLayer(t, e, "mcp-replay-fault.png")
				if history.Samples[len(history.Samples)-1].Event != "fault" {
					t.Fatal("missing fault frame")
				}
				e.sheet.back()
				if toolRow(t, e, "Ticks played").note != "8 / 20" {
					t.Fatal(sheetText(e))
				}
				e.sheet.back()
				e.sheet.back()
				clickField(t, e, "sheet/agent-playtest/live-report")
				e.paint(testSize)
				if strings.Contains(sheetText(e), "Run again") || e.tester.live.Failures != 1 {
					t.Fatal(sheetText(e))
				}
				saveLayer(t, e, "mcp-live-report.png")
				clickField(t, e, "sheet/agent-report/inputs")
				e.sheet.back()
				clickField(t, e, "sheet/agent-report/finding-0")
				e.closeSheet()
				e.execute(keyPlay, false)
				e.advance(18)
				logicCheck(t, e.shareRuntime())
				e.advance(1)
				late := e.runtimeState().Report
				if len(late.Findings) != 1 || !late.Findings[0].Preexisting || late.Findings[0].Tick != 0 || late.Live.StartTick != 18 {
					t.Fatal("lost or misdated existing fault", late)
				}
				e.openRuntimeMCP()
				clickField(t, e, "sheet/agent-live/history")
				clickField(t, e, "sheet/foot/Sessions")
				clickField(t, e, "sheet/agent-sessions/session-1")
				e.paint(testSize)
				if !strings.Contains(sheetText(e), "Idle") {
					t.Fatal(sheetText(e))
				}
				e.closeSheet()
				logicCheck(t, e.stopRuntimeMCP())
			}
			e.tester.history = nil
			archive := e.stepArchive()
			logicCheck(t, archive.problem)
			if len(archive.sessions) == 0 || (archive.sessions[0].bytes > 0) != (kind == "platformer") {
				t.Fatal("picture retention did not match opt-in")
			}
			if kind == "platformer" && archive.sessions[0].Samples[0].decode() == nil {
				t.Fatal("stored replay lost its image")
			}
			if len(archive.sessions) != 1 || archive.sessions[0].Steps != history.Steps || len(archive.sessions[0].Entries) != len(history.Entries) {
				t.Fatal("failed to restore history", archive.sessions)
			}
			if _, err := os.Stat(attach.Socket(dir)); !os.IsNotExist(err) {
				t.Fatal("stale runtime socket", err)
			}
		})
	}
}

// Supply a packet with a mesh on the Play camera's axis. This exercises
// offscreen rendering and readback without opening a Studio window.
func installLiveRenderer(t *testing.T, e *studio) {
	t.Helper()
	dev, err := wgpu.Open(wgpu.Config{Backend: gfx.BackendSoftware})
	logicCheck(t, err)
	t.Cleanup(func() { dev.Close() })
	r, err := render.New(dev, render.Config{AntiAliasing: render.AAOff, ShadowSize: 128, ProbeSize: 16, NoBackgroundPrewarm: true})
	logicCheck(t, err)
	t.Cleanup(func() { r.Close() })
	logicCheck(t, r.PrewarmBuiltins())
	cube, err := r.CreateMesh(shapes.CubeMesh())
	logicCheck(t, err)
	pos := e.view.eye().Add(e.view.rotation().Rotate(mgl32.Vec3{0, 0, -5}))
	packets := new(gfx.Packets)
	*packets.Back() = gfx.FramePacket{
		Instances: []gfx.Instance{{Mesh: cube, MotionID: 1, Color: mgl32.Vec4{1, .3, .1, 1}, Transform: mgl32.Translate3D(pos[0], pos[1], pos[2])}},
		Sun:       gfx.DirectionalLight{Direction: mgl32.Vec3{-.45, -1, -.35}, Color: mgl32.Vec3{1, 1, 1}, Ambient: .4},
	}
	packets.Publish()
	app := e.view.w.App()
	app.SetResource[gfx.Renderer](r)
	app.SetResource(packets)
}

func TestLiveTraceRetainsRecentInput(t *testing.T) {
	var trace LiveTrace
	for i := uint64(1); i <= 50; i += 2 {
		trace.record(LiveInput{Tick: i, Action: "left", Ticks: 1})
	}
	trace.record(LiveInput{Tick: 50, Action: "left", Ticks: 1})
	if len(trace.Inputs) != 24 || !trace.Truncated || trace.Inputs[0].Tick != 3 || trace.Inputs[23].Ticks != 2 || trace.AgentTicks != 26 {
		t.Fatal(trace)
	}
}
