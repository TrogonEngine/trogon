package studio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"os"
	"slices"
	"sync"
	"unicode/utf8"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
)

const maxSavedViews = 12 // what fits in a menu of the smallest window

// viewMemory remembers where each scene was looked at from, and the positions
// the user saved. They live beside the session, never in a scene.
type viewMemory struct {
	scenes map[string]*sceneCameras // by scene path
	writer cameraWriter
}

type sceneCameras struct {
	project.Cameras
	written string // the JSON last handed to the writer
	broken  error  // the file cannot be read, so it is left alone
}

// cameraWriter keeps the newest cameras of each scene until they are on
// disk. A window change must not wait for the disk.
type cameraWriter struct {
	io      sync.Mutex // held while writing, so that the newest one wins
	mu      sync.Mutex
	waiting map[string]project.Cameras // by scene path
}

func (w *cameraWriter) add(scene string, c project.Cameras) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.waiting == nil {
		w.waiting = make(map[string]project.Cameras)
	}
	w.waiting[scene] = c
}

func (w *cameraWriter) flush(root string) error {
	w.io.Lock()
	defer w.io.Unlock()
	w.mu.Lock()
	waiting := w.waiting
	w.waiting = nil
	w.mu.Unlock()
	var err error
	for scene, c := range waiting {
		if failed := project.WriteCameras(root, scene, c); failed != nil {
			err = errors.Join(err, fmt.Errorf("camera of %s: %w", scene, failed))
		}
	}
	return err
}

func (v *viewport) camera3D() project.Camera {
	return project.Camera{Focus: v.focus, Distance: v.distance, Yaw: v.yaw, Pitch: v.pitch, Ortho: v.ortho}
}

func (v *viewport) setCamera3D(c project.Camera) {
	v.focus, v.distance, v.yaw, v.pitch, v.ortho = c.Focus, c.Distance, c.Yaw, c.Pitch, c.Ortho
}

func (e *studio) setCamera(c project.Camera) {
	e.view.focus, e.view.distance = c.Focus, c.Distance
	if e.flat {
		return
	}
	e.view.yaw, e.view.ortho = c.Yaw, c.Ortho
	if c.Pitch != 0 {
		e.view.pitch = c.Pitch
	}
}

// remembers reports whether the scene in front has cameras to keep. The
// scene of a program is made anew each time.
func (e *studio) remembers() bool {
	return e.view.w != nil && e.scene != nil && e.program == nil && e.view.distance > 0
}

func (e *studio) cameras() *sceneCameras {
	c := e.memory.scenes[e.scene.Path]
	if c != nil {
		return c
	}
	c = &sceneCameras{}
	var err error
	if c.Cameras, err = project.ReadCameras(e.root, e.scene.Path); err != nil && !errors.Is(err, os.ErrNotExist) {
		c.broken = fmt.Errorf("saved views cannot be read: %w", err)
		fmt.Fprintln(os.Stderr, project.CamerasPath(e.root, e.scene.Path), err)
	}
	c.SchemaVersion = 1
	if err == nil {
		c.written = c.text()
	}
	if e.memory.scenes == nil {
		e.memory.scenes = make(map[string]*sceneCameras)
	}
	e.memory.scenes[e.scene.Path] = c
	return c
}

// slot is where the view in front is kept.
func (e *studio) slot() **project.Camera {
	c := e.cameras()
	if e.flat {
		return &c.Map
	}
	return &c.Scene
}

// keepCamera notes where the view in front looks from, before it changes to
// another scene or between 2D and 3D. The view of a player is not kept: it
// ends with Play.
func (e *studio) keepCamera() {
	if e.remembers() {
		now := e.view.camera3D()
		if e.borrowed() {
			now, e.sim.eyes = e.sim.before, now
		}
		*e.slot() = &now
	}
}

// borrowed reports whether the 3D view in front belongs to a player.
func (e *studio) borrowed() bool {
	return e.sim != nil && e.sim.player != (uuid.UUID{}) && !e.flat
}

// recallCamera puts the view back where it was in this scene.
func (e *studio) recallCamera() {
	if !e.remembers() {
		return
	}
	if e.borrowed() {
		e.view.setCamera3D(e.sim.eyes)
		return
	}
	if was := *e.slot(); was != nil {
		e.setCamera(*was)
		return
	}
	// Nothing to write until the user looks somewhere else.
	e.keepCamera()
	c := e.cameras()
	c.written = c.text()
}

func (c *sceneCameras) text() string {
	data, _ := json.Marshal(c.Cameras)
	return string(data)
}

// storeCameras writes what changed: off the UI thread, or with wait before
// it returns.
func (e *studio) storeCameras(wait bool) error {
	e.keepCamera()
	for scene, c := range e.memory.scenes {
		if text := c.text(); c.broken == nil && text != c.written {
			c.written = text
			copied := c.Cameras
			copied.Saved, copied.Sets = slices.Clone(c.Saved), slices.Clone(c.Sets)
			e.memory.writer.add(scene, copied)
		}
	}
	root := e.root
	if !wait && e.saveGroup != nil && e.saveGroup.Go("studio cameras", func(context.Context) error { return e.memory.writer.flush(root) }) == nil {
		return nil
	}
	return e.memory.writer.flush(root)
}

// leaveCameras stores the cameras where a failure must not stop anything.
func (e *studio) leaveCameras(wait bool) {
	if err := e.storeCameras(wait); err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
}

// savedViews opens the menu of saved camera positions of this scene.
func (e *studio) savedViews(at image.Point) {
	if !e.canMenu() || !e.remembers() {
		return
	}
	c := e.cameras()
	items := []popupItem{{action{icon: "add", label: "Save this view", off: len(c.Saved) >= maxSavedViews || c.broken != nil}, e.saveView}}
	var remove []popupItem
	for _, s := range c.Saved {
		if s.Map != e.flat {
			continue
		}
		items = append(items, popupItem{action{icon: "selection", label: s.Name}, func() {
			e.setCamera(s.Camera)
			e.status = "View    /    " + s.Name
		}})
		remove = append(remove, popupItem{action{icon: "trash", label: s.Name}, func() { e.deleteView(s.Name) }})
	}
	if len(remove) > 0 {
		items = append(items, popupItem{action{icon: "trash", label: "Delete a view"}, func() { e.showMenu("Delete which view?", at, remove) }})
	}
	e.showMenu("Saved views", at, items)
}

// saveView asks for a name and saves where the view is now.
func (e *studio) saveView() {
	scene, c, flat, now := e.scene, e.cameras(), e.flat, e.view.camera3D()
	named := func(name string) bool {
		return slices.ContainsFunc(c.Saved, func(s project.SavedCamera) bool { return s.Name == name })
	}
	d := &dialogueDraft{heading: "Save this view", note: "Only you see saved views. They are not part of the scene."}
	for i := 1; ; i++ {
		if d.values[0] = fmt.Sprintf("View %d", i); !named(d.values[0]) {
			break
		}
	}
	d.rename = func(name string) error {
		switch {
		case name == "":
			return errors.New("Type a name.")
		case utf8.RuneCountInString(name) > 40:
			return errors.New("Use up to 40 characters.")
		case named(name):
			return errors.New("There is a view with this name already.")
		case e.scene != scene:
			return errors.New("The scene changed. Close this and try again.")
		}
		c.Saved = append(c.Saved, project.SavedCamera{Name: name, Map: flat, Camera: now})
		if err := e.storeCameras(true); err != nil {
			c.Saved = c.Saved[:len(c.Saved)-1]
			return err
		}
		e.status = "Saved view    /    " + name
		return nil
	}
	d.focus(0)
	e.char.draft = d
	e.buttons, e.access.order = nil, nil
	e.painted = image.Point{}
}

func (e *studio) deleteView(name string) {
	c := e.cameras()
	c.Saved = slices.DeleteFunc(slices.Clone(c.Saved), func(s project.SavedCamera) bool { return s.Name == name })
	e.status = "Deleted view    /    " + name
	if err := e.storeCameras(true); err != nil {
		e.fail(err)
	}
}
