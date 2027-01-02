package studio

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/trogonengine/trogon/authoring/editor/design/uiscreen"
	"github.com/trogonengine/trogon/foundation/core"
)

func (e *studio) scenario() {
	d := e.design.s
	if d == nil || d.Edited() {
		e.fail(errors.New("save the screen first"))
		return
	}
	file := filepath.Join(e.root, d.Path())
	folder, name := filepath.Split(file)
	files := os.DirFS(folder)
	s := &sheet{name: "scenario", title: "Pin UI scenario", note: "Example   focus=use accept wait=250 click=40,120", ask: "Space-separated controls", done: "Pin"}
	s.enter = func(text string) error {
		sample, err := os.ReadFile(strings.TrimSuffix(file, ".screen") + ".preview.json")
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		v := d.Size()
		test := uiscreen.Scenario{Width: int(v.Width), Height: int(v.Height), Sample: sample}
		for _, word := range strings.Fields(text) {
			kind, id, _ := strings.Cut(word, "=")
			input := uiscreen.Input{Kind: kind, ID: id}
			switch kind {
			case "click":
				if _, err := fmt.Sscanf(id, "%f,%f", &input.X, &input.Y); err != nil {
					return errors.New("use click=100,200 for pixel coordinates")
				}
			case "wait":
				ms, err := strconv.Atoi(id)
				if err != nil {
					return errors.New("use wait=250 for milliseconds")
				}
				input.Milliseconds = ms
			}
			test.Inputs = append(test.Inputs, input)
		}
		test, err = uiscreen.Capture(files, name, test)
		if err != nil {
			return err
		}
		b, err := json.Marshal(test)
		if err != nil {
			return err
		}
		if err = core.WriteFileAtomic(file+".scenario.json", b); err != nil {
			return err
		}
		e.closeSheet()
		e.status = "Pinned screen, focus and actions"
		return nil
	}
	e.showSheet(s)
}

func (e *studio) replayScenario() {
	d := e.design.s
	if d == nil || d.Edited() {
		e.fail(errors.New("save the screen first"))
		return
	}
	file := filepath.Join(e.root, d.Path())
	b, err := os.ReadFile(file + ".scenario.json")
	if err != nil {
		e.fail(err)
		return
	}
	test, err := uiscreen.DecodeScenario(b)
	if err == nil {
		_, err = uiscreen.CheckScenario(os.DirFS(filepath.Dir(file)), filepath.Base(file), test)
	}
	if err != nil {
		e.fail(err)
		return
	}
	e.status = "Scenario passed · identical pixels, focus and actions"
}
