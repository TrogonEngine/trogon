package studio

import (
	"encoding/json"
	"errors"
	"image"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/trogonengine/trogon/foundation/core"
)

// assetKeep is how a person likes the assets panel, and the files they use
// most. It lives with the settings of that person: a project that is shared
// has nothing of it.
type assetKeep struct {
	assetLook
	projectFiles
	read    bool
	problem error // the file is damaged; it is left as it is
}

type assetLook struct {
	Mode      assetMode `json:"view"`
	Sort      assetSort `json:"sort"`
	Down      bool      `json:"down,omitempty"`  // the last one first
	Tree      treeWish  `json:"folders"`         // at the left
	Technical bool      `json:"technical_files"` // show them
}

type projectFiles struct {
	Favourites []string `json:"favourites,omitempty"`
	Recent     []string `json:"recent,omitempty"` // the last one first
}

type assetKeepFile struct {
	assetLook
	Projects map[string]projectFiles `json:"projects"` // by their folder on this computer
}

const (
	recentFiles    = 24
	favouriteFiles = 200
)

func (e *studio) assetKeepPath() string { return filepath.Join(e.userDir, "assets-panel.json") }

func (e *studio) readAssetKeep() (f assetKeepFile, err error) {
	data, err := readPersonalFile(e.assetKeepPath())
	if errors.Is(err, fs.ErrNotExist) {
		return f, nil
	}
	if err == nil {
		err = json.Unmarshal(data, &f)
	}
	if l := &f.assetLook; l.Mode < 0 || l.Mode > listMode || l.Sort < 0 || l.Sort > sortDate || l.Tree < 0 || l.Tree > treeHidden {
		*l = assetLook{}
	}
	return f, err
}

// assetProject names the project in the file of the person.
func (e *studio) assetProject() string {
	if dir, err := filepath.Abs(e.root); err == nil {
		return dir
	}
	return e.root
}

// loadAssetKeep reads the file once, when the panel opens first.
func (e *studio) loadAssetKeep() {
	k := &e.assetKeep
	if k.read || e.userDir == "" {
		return
	}
	k.read = true
	f, err := e.readAssetKeep()
	if k.problem = err; err != nil {
		e.fail(errors.New("your favourite files cannot be read. " + sentence(err)))
		return
	}
	k.assetLook, k.projectFiles = f.assetLook, f.Projects[e.assetProject()]
}

// saveAssetKeep writes what changed. Another window may have written the
// favourites of another project since, so the file is read again first.
func (e *studio) saveAssetKeep() {
	k := &e.assetKeep
	e.painted = image.Point{}
	if e.userDir == "" || k.problem != nil {
		return
	}
	f, err := e.readAssetKeep()
	if err == nil {
		f.assetLook = k.assetLook
		if f.Projects == nil {
			f.Projects = map[string]projectFiles{}
		}
		if f.Projects[e.assetProject()] = k.projectFiles; len(k.Favourites)+len(k.Recent) == 0 {
			delete(f.Projects, e.assetProject())
		}
		var data []byte
		if data, err = json.MarshalIndent(f, "", "  "); len(data) >= maxPresetBytes {
			// Recent files of other projects are the least loss.
			for key, p := range f.Projects {
				if p.Recent = nil; key != e.assetProject() {
					f.Projects[key] = p
				}
			}
			data, err = json.MarshalIndent(f, "", "  ")
		}
		switch {
		case err != nil:
		case len(data) >= maxPresetBytes:
			err = errors.New("there are too many favourite files")
		default:
			if err = os.MkdirAll(e.userDir, 0o700); err == nil {
				err = core.WriteFileAtomic(e.assetKeepPath(), append(data, '\n'))
			}
		}
	}
	if err != nil {
		e.fail(errors.New("the look of the assets panel is not kept. " + sentence(err)))
	}
}

// used puts files at the front of the recent ones.
func (e *studio) usedAsset(names ...string) {
	k := &e.assetKeep
	old := slices.Clone(k.Recent)
	for _, name := range names {
		k.Recent = slices.DeleteFunc(slices.Clone(k.Recent), func(n string) bool { return n == name })
		k.Recent = slices.Insert(k.Recent, 0, name)
	}
	k.Recent = k.Recent[:min(len(k.Recent), recentFiles)]
	if !slices.Equal(old, k.Recent) {
		e.saveAssetKeep()
	}
}

func (k *assetKeep) favourite(names []string) bool {
	return len(names) > 0 && !slices.ContainsFunc(names, func(n string) bool { return !slices.Contains(k.Favourites, n) })
}

// toggleFavourites makes the files favourites, or no longer when all are.
func (e *studio) toggleFavourites(names []string) {
	k := &e.assetKeep
	next := slices.DeleteFunc(slices.Clone(k.Favourites), func(n string) bool { return slices.Contains(names, n) })
	note := "No longer a favourite"
	if !k.favourite(names) {
		next, note = append(next, names...), "Added to your favourites"
	}
	if len(next) > favouriteFiles {
		e.assetPanel.say("There is no room for more favourites. Take some out first", true)
		return
	}
	k.Favourites = next
	e.assetPanel.say(note, false)
	e.saveAssetKeep()
}

// followMoves keeps the favourite and recent files that got another path.
func (e *studio) followMoves(to map[string]string) {
	k, changed := &e.assetKeep, false
	for _, list := range []*[]string{&k.Favourites, &k.Recent} {
		next := slices.Clone(*list)
		for i, name := range next {
			if now, ok := to[name]; ok {
				next[i], changed = now, true
			}
		}
		*list = next
	}
	if changed {
		e.saveAssetKeep()
	}
}
