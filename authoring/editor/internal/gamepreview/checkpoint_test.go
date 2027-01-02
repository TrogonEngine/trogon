package gamepreview

import (
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
)

const scoreGame = `package main
import (
	"errors"
	"image"
	"os"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/authoring/editor/preview"
)
func main() {
	app := core.NewApp()
	score := byte(7)
	state := preview.StateTransfer{
		Schema: "score",
		Capture: func() ([]byte, error) {
			if _, err := os.Stat("deny"); err == nil {panic("capture rejected")}
			return []byte{score}, nil
		},
		Restore: func(data []byte) error {
			if len(data) != 1 {return errors.New("invalid score")}
			score = data[0]
			return nil
		},
		// upgrade
	}
	if err := preview.RunWithState(app, func(img *image.RGBA) error {
		if app.Input().Snapshot().Down(core.DeviceKeyboard, 4) {score = 93}
		img.Pix[0] = score
		img.Pix[1] = 1
		return nil
	}, state); err != nil {panic(err)}
}`

func TestPreviewStateHandoff(t *testing.T) {
	if testing.Short() {
		t.Skip("rebuilds Go preview processes")
	}
	dir, project := fixture(t), t.TempDir()
	path := filepath.Join(dir, "main.go")
	write := func(src string) {
		t.Helper()
		if err := os.WriteFile(path+".tmp", []byte(src), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(path+".tmp", path); err != nil {
			t.Fatal(err)
		}
	}
	write(scoreGame)
	size := image.Pt(8, 8)
	h, err := Start(t.Context(), Config{Dir: dir, Project: project}, size)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	wait := func(label string, match func(Status, *image.RGBA) bool) Status {
		t.Helper()
		deadline := time.Now().Add(30 * time.Second)
		var pixels [2]byte
		for {
			s, img := h.Poll(size, nil)
			if img != nil {
				copy(pixels[:], img.Pix)
			}
			if !s.Building && match(s, img) {
				return s
			}
			if time.Now().After(deadline) || s.PID == 0 && s.Problem != "" {
				t.Fatalf("%s: pixels %v, %s", label, pixels, s)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	score := func(want, revision byte) func(Status, *image.RGBA) bool {
		return func(s Status, img *image.RGBA) bool {
			return img != nil && img.Pix[0] == want && img.Pix[1] == revision && s.Problem == ""
		}
	}
	first := wait("initial", score(7, 1))
	h.Input(core.InputEvent{Kind: core.InputPress, Code: 4})
	wait("gameplay", score(93, 1))
	h.Input(core.InputEvent{Kind: core.InputRelease, Code: 4})
	wait("released", score(93, 1))
	declined := func(pid int, problem string) {
		t.Helper()
		wait(problem, func(s Status, img *image.RGBA) bool {
			return s.PID == pid && strings.Contains(s.Problem, problem) && img != nil && img.Pix[0] == 93
		})
	}
	next := strings.Replace(scoreGame, "img.Pix[1] = 1", "img.Pix[1] = 2", 1)
	deny := filepath.Join(project, "deny")
	if err := os.WriteFile(deny, nil, 0600); err != nil {
		t.Fatal(err)
	}
	write(next)
	declined(first.PID, "capture rejected")
	if err := os.Remove(deny); err != nil {
		t.Fatal(err)
	}
	write(source)
	declined(first.PID, "did not opt into state transfer")
	write(strings.Replace(next, "score = data[0]", `return errors.New("restore rejected")`, 1))
	declined(first.PID, "restore rejected")
	write(strings.Replace(next, "img.Pix[1] = 2", `return errors.New("draw rejected")`, 1))
	declined(first.PID, "draw rejected")
	h.Pause(true)
	write(next)
	second := wait("paused same-schema transfer", score(93, 2))
	if second.PID == first.PID {
		t.Fatal("game was never replaced")
	}
	h.Pause(false)
	changed := strings.Replace(next, `Schema: "score"`, `Schema: "points"`, 1)
	write(changed)
	declined(second.PID, "incompatible state schema")
	write(strings.Replace(changed, "// upgrade", `Upgrade: func(from string, data []byte) ([]byte, error) {
		if from != "score" {return nil, errors.New("unexpected schema")}
		return []byte{data[0]+10}, nil
	},`, 1))
	third := wait("explicit schema change", score(103, 2))
	if third.PID == second.PID {
		t.Fatal("upgraded game was never launched")
	}
}
