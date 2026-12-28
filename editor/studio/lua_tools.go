package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/world"
)

// Re-read the project tool on each preview. Only the inspected set of
// positions can be committed, and only to the revision used as input.
func (e *studio) luaTool() {
	if e.play != nil || e.none() {
		e.fail(errors.New("select objects in Edit mode"))
		return
	}
	if e.ownProgram() && !e.mayRun(e.luaTool) {
		return
	}
	ids := e.subjects()
	if _, err := e.transformObjects(ids); err != nil {
		e.fail(err)
		return
	}
	doc := e.scene.Document
	rev := doc.Revision()
	at := make([]vec, len(ids))
	for i, id := range ids {
		n, _ := e.find(id)
		at[i] = n.local
	}
	root, err := os.OpenRoot(e.root)
	if err != nil {
		e.fail(err)
		return
	}
	defer root.Close()
	files, err := root.Open("tools")
	if err != nil {
		e.fail(errors.New("add a Lua file to the project's tools folder"))
		return
	}
	defer files.Close()
	entries, err := files.ReadDir(-1)
	if err != nil {
		e.fail(err)
		return
	}
	s := &sheet{name: "lua", title: "Lua tools", note: "Preview local positions from a trusted project script."}
	s.rows = func(string) []sheetRow {
		var rows []sheetRow
		for _, f := range entries {
			if !f.Type().IsRegular() || filepath.Ext(f.Name()) != ".lua" {
				continue
			}
			name := f.Name()
			rows = append(rows, sheetRow{label: name, raw: true, do: func() {
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				defer cancel()
				cmd := exec.CommandContext(ctx, "trogon-author", "lua", filepath.Join(e.root, "tools", name))
				data, _ := json.Marshal(at)
				cmd.Stdin = bytes.NewReader(data)
				out, err := cmd.Output()
				if err != nil {
					var exit *exec.ExitError
					if errors.As(err, &exit) {
						err = fmt.Errorf("%.250s", exit.Stderr)
					}
					s.problem = err.Error()
					return
				}
				var positions []vec
				if err = json.Unmarshal(out, &positions); err != nil || len(positions) != len(ids) {
					s.problem = "Invalid tool output"
					return
				}
				preview := &sheet{name: "preview-lua", title: name, note: "Preview only. Esc discards all moves.", back: e.luaTool}
				preview.rows = func(string) []sheetRow {
					rows := []sheetRow{{label: "Apply in one undo step", icon: "check", do: func() {
						if doc != e.scene.Document || rev != doc.Revision() || e.play != nil {
							preview.problem = "Scene changed. Reopen the preview."
							return
						}
						if _, err := e.transformObjects(ids); err != nil {
							preview.problem = err.Error()
							return
						}
						var moves []core.Command
						for i, id := range ids {
							if at[i] != positions[i] {
								moves = append(moves, core.SetField(id, world.TransformComponentID, 1, core.Vec3Value(positions[i])))
							}
						}
						e.closeSheet()
						if len(moves) > 0 {
							e.edited(ids[0], doc.Edit(name, moves...), "Applied "+name)
						}
					}}}
					for i, id := range ids {
						n, _ := e.find(id)
						rows = append(rows, sheetRow{raw: true, label: n.name, note: fmt.Sprintf("%.2f → %.2f", [3]float32(at[i]), [3]float32(positions[i]))})
					}
					return rows
				}
				e.showSheet(preview)
			}})
		}
		return rows
	}
	e.showSheet(s)
}
