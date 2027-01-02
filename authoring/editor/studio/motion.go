package studio

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/presentation/motion"
)

type motionState struct {
	doc          motion.Document
	index, frame int
	changed      bool
}

// The preview caches decoded source pictures. Scrubbing and playback only
// resample the transforms. A change to artwork recompiles the pictures.
type motionDesk struct {
	motionState
	e                                *studio
	s                                *sheet
	dir                              string
	asset                            project.MotionAsset
	canvas                           *motion.Canvas
	undo, redo                       []motionState
	started                          time.Time
	from                             int
	picture, rail                    image.Rectangle
	scrubbing, draggingKey, movedKey bool
}

func (e *studio) motionCanvas() {
	dir, err := e.authorDir()
	if err != nil {
		e.fail(err)
		return
	}
	m := &motionDesk{e: e, dir: dir, s: &sheet{name: "motion", chart: 246, note: "Drag in the preview to set a key or drag a marker to retime it. Space plays or pauses."}}
	if _, err := os.Lstat(filepath.Join(dir, "motion.json")); os.IsNotExist(err) {
		m.doc = motion.Document{Width: 960, Height: 540, Frames: 60, FPS: 30, Layers: []motion.Layer{
			{Kind: "text", Text: "Title", Size: 72, Color: color.NRGBA{R: 255, G: 255, B: 255, A: 255}, Keys: []motion.Key{
				{Frame: 0, X: 480, Y: 310, Scale: .9, Opacity: .35, Ease: motion.EaseOut},
				{Frame: 14, X: 480, Y: 270, Scale: 1, Opacity: 1},
				{Frame: 59, X: 480, Y: 270, Scale: 1, Opacity: 1},
			}},
		}}
	} else if err != nil {
		e.fail(err)
		return
	} else if err := readArt(dir, "motion.json", &m.doc); err != nil {
		e.fail(err)
		return
	}
	if err := m.compile(); err != nil {
		e.fail(err)
		return
	}

	s := m.s
	s.rows = m.rows
	s.paintChart = m.paint
	s.animate = m.advance
	s.key = m.key
	s.stroke = m.stroke
	e.artSheet(s, func() bool { m.pause(); return m.changed }, m.saveClose, m.restore)
}

func (m *motionDesk) active() *motion.Layer { return &m.doc.Layers[m.index] }

func (m *motionDesk) compile() error {
	root, err := os.OpenRoot(m.e.root)
	if err != nil {
		return err
	}
	defer root.Close()
	c, err := m.doc.Compile(root.FS())
	if err != nil {
		return err
	}
	m.canvas = c
	return nil
}

func pushMotion(stack []motionState, state motionState) []motionState {
	if len(stack) >= 40 {
		stack[0] = motionState{}
		stack = stack[1:]
	}
	return append(stack, state)
}

func (m *motionDesk) restore(redo bool) {
	m.pause()
	src, dst := &m.undo, &m.redo
	if redo {
		src, dst = dst, src
	}
	i := len(*src) - 1
	if i < 0 {
		return
	}
	before := m.motionState
	m.motionState = (*src)[i]
	if err := m.compile(); err != nil {
		m.motionState = before
		m.s.problem = err.Error()
		return
	}
	(*src)[i] = motionState{}
	*src = (*src)[:i]
	*dst = pushMotion(*dst, before)
	m.s.problem = ""
}

func (m *motionDesk) change(edit func() error) error {
	m.pause()
	before := m.motionState
	m.doc = before.doc.Clone()
	err := edit()
	if err == nil {
		err = m.compile()
	}
	if err != nil {
		m.motionState = before
		return err
	}
	m.changed = true
	m.undo = pushMotion(m.undo, before)
	m.redo = nil
	m.s.problem = ""
	return nil
}

func (m *motionDesk) ask(title, note, text string, apply func(string) error) {
	m.pause()
	back := func() { m.e.showSheet(m.s) }
	q := &sheet{name: "motion-input", title: title, note: note, ask: title, text: text, back: back, dismiss: back, done: "Apply"}
	q.enter = func(v string) error {
		if err := apply(v); err != nil {
			return err
		}
		back()
		return nil
	}
	m.e.showSheet(q)
}

func (m *motionDesk) saveClose() {
	m.pause()
	if err := saveArt(m.dir, "motion.json", m.doc); err != nil {
		m.s.problem = err.Error()
		return
	}
	m.e.closeSheet()
	m.e.status = "Saved .author/motion.json"
}

func (m *motionDesk) export(kind string) {
	m.pause()
	e := m.e
	e.openAssetPanel()
	if e.assetPanel == nil {
		m.s.problem = "Open a project with an asset library first"
		return
	}
	if err := m.compile(); err != nil {
		m.s.problem = err.Error()
		return
	}
	if err := saveArt(m.dir, "motion.json", m.doc); err != nil {
		m.s.problem = err.Error()
		return
	}
	out := filepath.Join(m.dir, "render-"+time.Now().Format("20060102-150405.000"))
	c, frame := m.canvas, m.frame
	e.closeSheet()
	e.assetJob("Rendering "+kind, func(ctx context.Context, _ *os.Root, res *assetResult, progress func(assetStep)) error {
		if err := c.Export(ctx, out, kind, frame, func(i, n int) { progress(assetStep{"Rendering " + kind, i, n}) }); err != nil {
			return err
		}
		res.note = "Saved " + out
		return nil
	})
}

// Resize retains all keys. Reject shortening that would silently delete one.
func (m *motionDesk) settings(text string) error {
	var w, h, fps, frames int
	if _, err := fmt.Sscan(text, &w, &h, &fps, &frames); err != nil {
		return errors.New("enter width, height, frames per second and total frames")
	}
	for _, l := range m.doc.Layers {
		if l.Keys[len(l.Keys)-1].Frame >= frames {
			return errors.New("move or remove later keys before shortening the timeline")
		}
	}
	return m.change(func() error {
		m.doc.Width, m.doc.Height, m.doc.FPS, m.doc.Frames = w, h, fps, frames
		m.frame = min(m.frame, frames-1)
		return nil
	})
}
