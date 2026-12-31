package project

import (
	"embed"
	"errors"
	"fmt"
	"go/token"
	"io/fs"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

//go:embed component
var componentFiles embed.FS

// ComponentDir holds the components that Studio makes, one Go package each.
const ComponentDir = "components"

const (
	firstGameID    = 1_000_000 // where the component IDs of a game begin
	maxGoFiles     = 5000
	maxGoFileBytes = 4 << 20
)

var (
	componentWord = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]*$`)
	componentLine = regexp.MustCompile(`(?m)^//god3:component\s+(.*)$`)
)

// NewComponent writes a Go component and its rule into a package of the
// project and returns the path of the file to edit. It runs nothing. The
// project gets a go.mod if it has none.
func NewComponent(dir, name string) (string, error) {
	words := strings.FieldsFunc(name, func(r rune) bool { return r == ' ' || r == '_' || r == '-' })
	kind := ""
	for i, w := range words {
		if i == 0 && !componentWord.MatchString(w) || !componentWord.MatchString("a"+w) {
			return "", errors.New("use letters and numbers, and begin with a letter")
		}
		kind += strings.ToUpper(w[:1]) + w[1:]
	}
	pkg := strings.ToLower(kind)
	switch {
	case kind == "":
		return "", errors.New("write a name first")
	case len(kind) > 40:
		return "", errors.New("use a shorter name")
	case token.IsKeyword(pkg) || slices.Contains([]string{"main", "new", "internal", "vendor", "testdata"}, pkg):
		return "", fmt.Errorf("Go keeps the name %q for itself: choose another one", pkg)
	}
	id, err := nextComponentID(dir, "game."+strings.ToLower(strings.Join(words, "_")))
	if err != nil {
		return "", err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	defer root.Close()
	folder := path.Join(ComponentDir, pkg)
	if _, err := root.Lstat(folder); err == nil {
		return "", fmt.Errorf("%s exists already", folder)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	if err := WriteModule(dir); err != nil {
		return "", err
	}
	if err := root.MkdirAll(folder, 0o755); err != nil {
		return "", err
	}
	fill := strings.NewReplacer("@pkg@", pkg, "@Type@", kind, "@name@", strings.ToLower(strings.Join(words, "_")), "@id@", strconv.Itoa(id))
	file := path.Join(folder, pkg+".go")
	for from, to := range map[string]string{"component.go.txt": file, "schema_gen.go.txt": path.Join(folder, "schema_gen.go")} {
		data, err := componentFiles.ReadFile("component/" + from)
		if err == nil {
			err = createFile(root, to, []byte(fill.Replace(string(data))))
		}
		if err != nil {
			return "", errors.Join(err, root.RemoveAll(folder))
		}
	}
	if managedComponents(root) {
		if err := SyncComponents(dir); err != nil {
			return file, fmt.Errorf("created %s but could not update starter: %w", file, err)
		}
	}
	return file, nil
}

// nextComponentID reads the component lines in the project's Go files. An ID
// or a name that is used twice would stop the game when it starts.
func nextComponentID(dir, name string) (int, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return 0, err
	}
	defer root.Close()
	next, seen := firstGameID, 0
	err = fs.WalkDir(root.FS(), ".", func(file string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if file != "." && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules" || d.Name() == "vendor") {
				return fs.SkipDir
			}
			return nil
		}
		if path.Ext(file) != ".go" || !d.Type().IsRegular() {
			return nil
		}
		if seen++; seen > maxGoFiles {
			return errors.New("the project has too many Go files to find a free component ID")
		}
		if info, err := d.Info(); err != nil || info.Size() > maxGoFileBytes {
			return err
		}
		data, err := root.ReadFile(file)
		if err != nil {
			return err
		}
		for _, line := range componentLine.FindAllSubmatch(data, -1) {
			for _, part := range strings.Fields(string(line[1])) {
				key, value, _ := strings.Cut(part, "=")
				if key == "name" && value == name {
					return fmt.Errorf("%s has a component with this name already", file)
				}
				if id, err := strconv.ParseUint(value, 10, 31); key == "id" && err == nil && int(id) >= next {
					next = int(id) + 1
				}
			}
		}
		return nil
	})
	return next, err
}
