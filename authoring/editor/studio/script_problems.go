package studio

import (
	"bytes"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/content/mods/scripting"
)

// Cache only linked files. Each source is bounded and shared across every
// instance in this scene, even if the controller fails to compile.
type controllerCheck struct {
	source   []byte
	readable bool
	err      error
}

func (e *studio) checkController(file string, previous controllerCheck) controllerCheck {
	src, err := project.EntityScriptSource(e.root, file)
	if err != nil {
		return controllerCheck{err: err}
	}
	if previous.readable && bytes.Equal(src, previous.source) {
		return previous
	}
	if _, err := scripting.CompileEntity(src); err != nil {
		return controllerCheck{src, true, fmt.Errorf("%s: %w", file, err)}
	}
	return controllerCheck{src, true, nil}
}

// An external editor can replace a file without touching the document,
// changing its size or even advancing the file system's timestamp.
func (e *studio) scriptsChanged(now time.Time) bool {
	o := &e.out
	if len(o.controllers) == 0 || now.Sub(o.checkedScripts) < time.Second {
		return false
	}
	o.checkedScripts = now
	for file, old := range o.controllers {
		src, err := project.EntityScriptSource(e.root, file)
		if err != nil {
			if old.readable || old.err.Error() != err.Error() {
				return true
			}
		} else if !old.readable || !bytes.Equal(src, old.source) {
			return true
		}
	}
	return false
}

func (e *studio) openController(file string, err error) func() {
	line := 1
	if loc, ok := errors.AsType[*scripting.SourceError](err); ok {
		line = loc.Line
	}
	return e.openControllerAt(file, line)
}

func (e *studio) openControllerAt(file string, line int) func() {
	return func() {
		// Recheck at click time in case the file was moved or replaced.
		if _, err := project.EntityScriptSource(e.root, file); err != nil {
			// The live check owns this error and clears it on repair.
			e.out.pending = true
			e.fail(errors.New(err.Error()))
			return
		}
		e.toCode(filepath.Join(e.root, filepath.FromSlash(file)), line)()
	}
}

// A load error already belongs to the live checks. Only initialization
// requires a Play event, which the next successful start will dismiss.
func (e *studio) scriptLoadFailed(failure *project.ScriptLoadError) {
	e.out.pending = true
	e.out.scanned = time.Time{}
	e.pollProblems(time.Now())
	if !failure.Initializing {
		return
	}
	scene, id, file := e.scene, failure.Entity, failure.File
	name := id.String()
	if n, ok := e.find(id); ok && n.name != "" {
		name = n.name
	}
	e.happened(problem{
		key: "play", where: name, raw: true, text: failure.Err.Error(),
		open: e.toObject(id), source: e.openController(file, failure),
		fixed: func() bool { return e.scene != scene || e.play != nil || e.linkedScript(id) != file },
	})
}

// Several instances can pause on the same tick. Keep a separate entry
// for each until it resumes or Play ends.
func (e *studio) scriptFaults(first error) string {
	bindings := e.play.Scripts
	var status string
	for id, fault := range bindings.NewFaults {
		name := id.String()
		if n, ok := e.find(id); ok && n.name != "" {
			name = n.name
		}
		file := e.linkedScript(id)
		detail := file + "    /    " + fault.Error()
		if status == "" {
			status = "Script paused    /    " + name + "    /    " + detail
		}
		e.happened(problem{
			key: "script/" + id.String(), where: name, raw: true, text: "Script paused    /    " + detail,
			open: e.toObject(id), source: e.openController(file, fault),
			fixed: func() bool { return e.play == nil || e.play.Scripts != bindings || bindings.Fault(id) == nil },
		})
	}
	if status == "" {
		return "Script paused    /    " + first.Error()
	}
	return status
}
