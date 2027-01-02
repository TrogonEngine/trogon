package studio

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/trogonengine/trogon/foundation/core"
)

// desktopState is how a project's window looked when it closed. The desktop
// chooses where a window opens, so only its size is kept, not its place.
type desktopState struct {
	Width     int       `json:"width"`
	Height    int       `json:"height"`
	Maximized bool      `json:"maximized,omitempty"`
	Set       [2]int    `json:"set"` // the size in the settings then; a new one there wins
	Assets    bool      `json:"assets,omitempty"`
	Output    outputTab `json:"output,omitempty"`
	Tall      int       `json:"assets_height,omitempty"`
}

func desktopPath(root string) string { return filepath.Join(root, ".engine", "window.json") }

func readDesktop(root string) (s desktopState, ok bool) {
	data, err := os.ReadFile(desktopPath(root))
	if err != nil || len(data) > 4096 || json.Unmarshal(data, &s) != nil {
		return desktopState{}, false
	}
	ok = s.Width >= 640 && s.Width <= 16384 && s.Height >= 400 && s.Height <= 16384 && s.Output <= logTab && s.Tall >= 0
	return s, ok
}

// openSize is the size of the window of this project.
func (e *studio) openSize() (int, int) {
	o := e.options()
	if s, ok := readDesktop(e.root); ok && s.Set == [2]int{o.WindowWidth, o.WindowHeight} {
		return s.Width, s.Height
	}
	return o.WindowWidth, o.WindowHeight
}

// startSize is openSize for the window that opens now. It keeps the setting
// the size came from: one that changes while Studio runs is for next time.
func (e *studio) startSize() (int, int) {
	o := e.options()
	e.sizeSet = [2]int{o.WindowWidth, o.WindowHeight}
	return e.openSize()
}

// openDesktop brings back the panels. The window has to exist.
func (e *studio) openDesktop() {
	s, ok := readDesktop(e.root)
	if !ok {
		return
	}
	e.out.tab, e.assetTall = s.Output, s.Tall
	if s.Assets && e.assetPanel == nil {
		e.toggleAssets()
	}
	if s.Maximized && e.win != nil && !e.win.IsMaximized() {
		e.win.ToggleMaximize()
	}
}

func (e *studio) keepDesktop() error {
	if e.win == nil || e.program != nil || e.root == "" {
		return nil
	}
	s := desktopState{Set: e.sizeSet, Maximized: e.win.IsMaximized(), Assets: e.assetPanel != nil, Output: e.out.tab, Tall: e.assetTall}
	if s.Width, s.Height = e.win.Size(); s.Maximized {
		s.Width, s.Height = e.openSize() // what it goes back to
	}
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(desktopPath(e.root)), 0o755); err != nil {
		return err
	}
	return core.WriteFileAtomic(desktopPath(e.root), append(data, '\n'))
}
