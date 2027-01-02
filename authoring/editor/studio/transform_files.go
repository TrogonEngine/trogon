package studio

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/trogonengine/trogon/authoring/editor/examples"
	"github.com/trogonengine/trogon/content/mods/scripting"
)

func (e *studio) transformTools() {
	if err := e.canEditObjects(); err != nil {
		e.fail(err)
		return
	}
	if _, err := e.transformSelection(); err != nil {
		e.fail(err)
		return
	}
	s := &sheet{name: "transform-tools", title: "Transform tools (.tmod)", note: "Preview changes in selection order. Selected children follow their parents."}
	var rows []sheetRow
	add := func(name, label, note string, builtin bool) {
		id := "project/" + name
		if builtin {
			id = "builtin/" + name
		}
		rows = append(rows, sheetRow{label: label, note: note, raw: !builtin, id: id, do: func() {
			tool, err := e.loadTool(name, builtin)
			if err == nil {
				err = e.previewTool(tool)
			}
			if err != nil {
				s.problem = sentence(err)
			}
		}})
	}
	rows = append(rows, sheetRow{label: "Built-in tools", heading: true})
	add("line.tmod", "Line up on X", "Equal spacing", true)
	add("stairs.tmod", "Build stairs", "Rise and run", true)
	add("grid.tmod", "Snap to grid", "Local coordinates", true)
	add("scale.tmod", "Scale objects", "Keep proportions", true)
	add("fan.tmod", "Fan out rotations", "Local Y axis", true)
	rows = append(rows, sheetRow{label: "Project tools", heading: true})
	files, err := toolFiles(e.root)
	if err != nil {
		s.problem = sentence(err)
	}
	for _, name := range files {
		add(name, name, "tools/"+name, false)
	}
	if len(files) == 0 {
		rows = append(rows, sheetRow{label: "Save a built-in tool to the project to start editing it.", heading: true})
	}
	rows = append(rows, sheetRow{label: "Refresh project tools", do: e.transformTools})
	s.rows = func(string) []sheetRow { return rows }
	e.showSheet(s)
}

func toolFiles(dir string) ([]string, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	entries, err := fs.ReadDir(root.FS(), "tools")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var names []string
	for _, f := range entries {
		if f.Type().IsRegular() && strings.HasSuffix(f.Name(), ".tmod") {
			names = append(names, f.Name())
		}
	}
	return names, nil
}

func (e *studio) loadTool(name string, builtin bool) (*transformScript, error) {
	if builtin {
		tools, err := examples.Files("distribute/tools")
		if err != nil {
			return nil, err
		}
		src, err := fs.ReadFile(tools, name)
		if err != nil {
			return nil, err
		}
		return compileTool(name, true, src)
	}
	src, err := readTool(e.root, name)
	if err != nil {
		return nil, err
	}
	return compileTool(name, false, src)
}

func readTool(dir, name string) ([]byte, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	path := filepath.Join("tools", name)
	st, err := root.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, errors.New("choose a regular .tmod file")
	}
	file, err := root.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	src, err := io.ReadAll(io.LimitReader(file, scripting.MaxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(src) > scripting.MaxBytes {
		return nil, fmt.Errorf("%s exceeds 16 KiB", name)
	}
	return src, nil
}

// Only the installed examples have a save command. Never overwrite a
// previously customized tool.
func (tool *transformScript) copyTo(dir string) error {
	if !tool.builtin {
		return errors.New("choose a built-in tool")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.Mkdir("tools", 0755); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	path := filepath.Join("tools", tool.name)
	file, err := root.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%s already exists", path)
	}
	if err != nil {
		return err
	}
	_, err = file.Write(tool.source)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = root.Remove(path)
	}
	return err
}
