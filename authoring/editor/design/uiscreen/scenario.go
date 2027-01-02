package uiscreen

import (
	"bytes"
	"encoding/json/v2"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/screen/game"
)

// Scenario keeps the state and input sequence independent of the current
// preview data. Use Capture once and CheckScenario after editing the UI.
type Scenario struct {
	Width, Height int
	DPI           float64
	Sample        []byte
	Inputs        []Input
	Focus         string
	Actions       []string
	PNG           []byte
}

type Input struct {
	Kind         string
	ID           string
	X, Y         float32
	Milliseconds int
}

type Observation struct {
	Focus         string
	Actions       []string
	Image         *image.RGBA
	ChangedPixels int
}

func PlayScenario(files fs.FS, name string, s Scenario) (Observation, error) {
	var got Observation
	if s.Width < 1 || s.Width > 4096 || s.Height < 1 || s.Height > 4096 || len(s.Inputs) > 1800 || s.DPI < 0 || s.DPI > 4 {
		return got, fmt.Errorf("invalid viewport or input count")
	}
	if s.DPI == 0 {
		s.DPI = 1
	}
	if len(s.Sample) == 0 {
		s.Sample = []byte("{}")
	}
	data, err := parsePreview(s.Sample, func(action string) { got.Actions = append(got.Actions, action) })
	if err != nil {
		return got, err
	}
	ui := game.New(game.Options{Options: screen.Options{Files: files, Data: data}})
	defer ui.CloseAll()
	ui.ResizeDPI(s.Width, s.Height, s.DPI)
	if err := ui.Open(strings.TrimSuffix(filepath.Base(name), screen.Ext)); err != nil {
		return got, err
	}
	buttons := map[string]game.Button{"accept": game.Accept, "back": game.Back, "next": game.Next, "previous": game.Previous, "up": game.Up, "down": game.Down, "left": game.Left, "right": game.Right}
	ui.Step(0)
	for _, in := range s.Inputs {
		switch in.Kind {
		case "focus":
			if !ui.Focus(in.ID) {
				return got, fmt.Errorf("missing control %q", in.ID)
			}
		case "click":
			ui.Pointer(in.X, in.Y)
			ui.Click(true)
			ui.Click(false)
		case "wait":
			if in.Milliseconds < 0 || in.Milliseconds > 10000 {
				return got, fmt.Errorf("invalid delay")
			}
			ui.Step(time.Duration(in.Milliseconds) * time.Millisecond)
		default:
			b, ok := buttons[in.Kind]
			if !ok {
				return got, fmt.Errorf("unknown input %q", in.Kind)
			}
			ui.Button(b, true)
			ui.Button(b, false)
		}
		ui.Step(time.Second / 60)
	}
	got.Focus = ui.Focused()
	img, _ := ui.Image()
	if err := ui.Err(); err != nil {
		return got, err
	}
	if img == nil {
		return got, fmt.Errorf("no final screen")
	}
	got.Image = img
	return got, nil
}

func Capture(files fs.FS, name string, s Scenario) (Scenario, error) {
	got, err := PlayScenario(files, name, s)
	if err != nil {
		return s, err
	}
	var b bytes.Buffer
	if err = png.Encode(&b, got.Image); err != nil {
		return s, err
	}
	s.Focus, s.Actions, s.PNG = got.Focus, got.Actions, b.Bytes()
	return s, nil
}

func CheckScenario(files fs.FS, name string, s Scenario) (Observation, error) {
	got, err := PlayScenario(files, name, s)
	if err != nil {
		return got, err
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(s.PNG))
	if err != nil || cfg.Width != got.Image.Bounds().Dx() || cfg.Height != got.Image.Bounds().Dy() {
		return got, fmt.Errorf("baseline size changed or invalid")
	}
	base, err := png.Decode(bytes.NewReader(s.PNG))
	if err != nil {
		return got, err
	}
	for y := range cfg.Height {
		for x := range cfg.Width {
			if color.NRGBAModel.Convert(base.At(x, y)) != color.NRGBAModel.Convert(got.Image.At(x, y)) {
				got.ChangedPixels++
			}
		}
	}
	if got.ChangedPixels > 0 || got.Focus != s.Focus || !slices.Equal(got.Actions, s.Actions) {
		return got, fmt.Errorf("%d pixels changed, focus %q, actions %v", got.ChangedPixels, got.Focus, got.Actions)
	}
	return got, nil
}

func DecodeScenario(data []byte) (Scenario, error) {
	var s Scenario
	err := json.Unmarshal(data, &s, json.RejectUnknownMembers(true))
	return s, err
}
