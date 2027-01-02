// Package scenefmt is the canonical JSON formatter and checker for scene
// and prefab files (blueprint §7 and §11; rule W1 of
// docs/guides/conventions.md). It reads each file with world.ParseScene
// and writes it back with world.MarshalScene, so a canonical file is one
// that survives that round trip byte for byte.
//
//	scenefmt [-check | -w] [-ext .scene,.prefab] path ...
//
// A path is a file, or a directory searched for files with the -ext
// extensions (hidden directories skipped). With no flag the canonical form
// of each file goes to stdout. With -w a file that is not canonical is
// rewritten atomically (temporary file, sync, rename). With -check
// nothing is written, and the command fails, printing "<file>: <reason>",
// on:
//
//   - a file that does not parse (bad JSON, a duplicate key, a newer
//     schema_version, a duplicate entity, a bad value of an engine
//     component);
//   - a file that parses but is not canonical;
//   - an identity used twice across the files: an entity or prefab
//     instance is identified by (scene GUID, UUID) (blueprint §15.7 and
//     §15, "A scene file or .meta is copied by hand"). The scene GUID is
//     the one in the file's .meta sidecar; a file without one is
//     identified by its path, so only its own duplicates count.
//   - a link (Scene.Links) naming a scene among the files that does not
//     hold the linked entity. A link to a scene outside the files is not
//     checked.
//
// Duplicates and wrong links fail with -w too: they need a new scene GUID,
// new entity IDs or a rewritten link, which a formatter cannot choose.
//
// scenefmt knows the engine's component types (world.EngineTypes) and
// the extra types its caller passes to [Main]. Components of other types
// are checked as JSON and written in canonical JSON form (keys sorted), as
// world.ParseScene keeps them.
//
// With -merge scenefmt is git's merge driver for scene and prefab files
// (blueprint §7, "Structural Merge"; see docs/guides/scene-merge.md):
//
//	scenefmt -merge base ours theirs [-path name]
//
// It merges the three versions by entity and field and, when nothing
// conflicts, writes the canonical result over ours and exits 0. On a
// conflict ours is left as it was, every conflict is listed on stderr as
// "<name>: conflict <JSON pointer>: <reason> (...)", and the exit status
// is 1, so git marks the path unmerged; no conflict marker is ever
// written. With -path the conflicts also go to name+".conflict.json"
// (relative to the working directory, which git sets to the top of the
// work tree) for the editor's conflict view. A file that does not parse
// as a scene is not merged: ours stays and the exit status is 1.
//
// The exit status is 1 when a check fails and 2 on a usage or I/O error.
package scenefmt

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Main runs the formatter on the command-line arguments and returns the
// exit status. extra are a game's component types: their components are
// decoded and checked like the engine's instead of kept as opaque JSON. A
// game wraps Main in its own command to format its scenes.
func Main(args []string, stdout, stderr io.Writer, extra ...world.ComponentType) int {
	fl := flag.NewFlagSet("scenefmt", flag.ContinueOnError)
	fl.SetOutput(stderr)
	check := fl.Bool("check", false, "report files that are not canonical or repeat an identity; write nothing")
	write := fl.Bool("w", false, "rewrite files that are not canonical")
	exts := fl.String("ext", ".scene,.prefab", "comma-separated extensions of scene files, for directory arguments")
	mergeMode := fl.Bool("merge", false, "git merge driver: merge base, ours and theirs structurally into ours")
	mergePath := fl.String("path", "", "with -merge: the project-relative path of the merged file (git's %P)")
	driverCheck := fl.Bool("check-driver", false, "report a clone whose .gitattributes names the merge driver that git config lacks")
	fl.Usage = func() {
		fmt.Fprintln(stderr, "usage: scenefmt [-check | -w] [-ext .scene,.prefab] path ...")
		fmt.Fprintln(stderr, "       scenefmt -merge base ours theirs [-path name]")
		fmt.Fprintln(stderr, "       scenefmt -check-driver [dir]")
		fl.PrintDefaults()
	}
	if err := fl.Parse(args); err != nil {
		return 2
	}
	pos := fl.Args()
	if *driverCheck {
		if len(pos) > 1 {
			fl.Usage()
			return 2
		}
		return checkDriver(append(pos, ".")[0], stderr)
	}
	if *mergeMode && len(pos) > 3 {
		// git's driver line puts -path %P after the three files.
		if err := fl.Parse(pos[3:]); err != nil {
			return 2
		}
		pos = append(pos[:3:3], fl.Args()...)
	}
	if *check && *write || *mergeMode && (*check || *write) {
		fmt.Fprintln(stderr, "scenefmt: -check, -w and -merge exclude each other")
		return 2
	}
	if len(pos) == 0 || *mergeMode && len(pos) != 3 {
		fl.Usage()
		return 2
	}
	types := world.NewTypes()
	for _, ct := range append(world.EngineTypes(), extra...) {
		if err := types.Add(ct); err != nil {
			fmt.Fprintln(stderr, "scenefmt:", err)
			return 2
		}
	}
	if *mergeMode {
		return mergeFiles(types, [3]string(pos), *mergePath, stderr)
	}
	files, err := collect(pos, strings.Split(*exts, ","))
	if err != nil {
		fmt.Fprintln(stderr, "scenefmt:", err)
		return 2
	}
	f := formatter{types: types, ids: map[identity]string{}, scenes: map[string]string{}, out: stdout}
	status := 0
	for _, file := range files {
		if err := f.file(file, *check, *write); err != nil {
			var bad badFile
			if !errors.As(err, &bad) {
				fmt.Fprintln(stderr, "scenefmt:", err)
				return 2
			}
			for _, msg := range bad {
				fmt.Fprintf(stdout, "%s: %s\n", file, msg)
			}
			status = 1
		}
	}
	for _, l := range f.badLinks() {
		fmt.Fprintln(stdout, l)
		status = 1
	}
	return status
}

// collect expands the arguments into a sorted list of files: a file
// argument as given, a directory into its files with one of exts. A file
// reached by two spellings (room.scene and ./room.scene, or a relative and
// an absolute path) is listed once, under its first spelling in sort order,
// so it is not checked against itself as a second file.
func collect(args, exts []string) ([]string, error) {
	var files []string
	for _, a := range args {
		fi, err := os.Stat(a)
		if err != nil {
			return nil, err
		}
		if !fi.IsDir() {
			files = append(files, filepath.Clean(a))
			continue
		}
		err = filepath.WalkDir(a, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if p != a && strings.HasPrefix(d.Name(), ".") {
					return filepath.SkipDir
				}
				return nil
			}
			for _, e := range exts {
				if e != "" && strings.HasSuffix(strings.ToLower(d.Name()), strings.ToLower(e)) {
					files = append(files, p)
					break
				}
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	slices.Sort(files)
	seen := make(map[string]bool, len(files))
	return slices.DeleteFunc(files, func(f string) bool {
		key := f
		if abs, err := filepath.Abs(f); err == nil {
			key = abs
		}
		if seen[key] {
			return true
		}
		seen[key] = true
		return false
	}), nil
}

// identity is an entity's or a prefab instance's identity across scene
// files: the scene (its GUID, or its path when it has no .meta) and the
// UUID.
type identity struct {
	scene string
	id    uuid.UUID
}

// badFile is the list of reasons a file fails the check.
type badFile []string

func (b badFile) Error() string { return strings.Join(b, "; ") }

type formatter struct {
	types  *world.Types
	ids    map[identity]string // identity -> first file with it
	scenes map[string]string   // scene key -> first file with it
	links  []link
	out    io.Writer
}

// link is one entry of a file's links table.
type link struct {
	file          string
	entity, scene uuid.UUID
}

// file formats or checks one file. It returns a badFile for problems with
// the file and another error when the file cannot be read or written.
func (f *formatter) file(name string, check, write bool) error {
	data, err := os.ReadFile(name)
	if err != nil {
		return err
	}
	sc, err := world.ParseScene(data, f.types, nil)
	if err != nil {
		return badFile{err.Error()}
	}
	canon, err := world.MarshalScene(sc, f.types)
	if err != nil {
		return badFile{err.Error()}
	}
	var bad badFile
	scene, err := sceneKey(name)
	if err != nil {
		bad = append(bad, err.Error())
	} else {
		bad = append(bad, f.identities(name, scene, sc)...)
		if _, ok := f.scenes[scene]; !ok {
			f.scenes[scene] = name
		}
	}
	for _, id := range slices.SortedFunc(maps.Keys(sc.Links), uuid.UUID.Compare) {
		f.links = append(f.links, link{name, id, sc.Links[id]})
	}
	same := bytes.Equal(data, canon)
	switch {
	case check:
		if !same {
			bad = append(bad, fmt.Sprintf("not canonical from line %d (scenefmt -w rewrites it)", firstDiffLine(data, canon)))
		}
	case write:
		if !same {
			if err := writeFileAtomic(name, canon); err != nil {
				return err
			}
		}
	default:
		if _, err := f.out.Write(canon); err != nil {
			return err
		}
	}
	if len(bad) > 0 {
		return bad
	}
	return nil
}

// sceneKey returns the scene part of the file's identities: "guid:" and
// the GUID of its .meta, or "path:" and its cleaned path when it has none.
func sceneKey(name string) (string, error) {
	b, err := os.ReadFile(name + bake.MetaExt)
	if errors.Is(err, fs.ErrNotExist) {
		return "path:" + filepath.ToSlash(filepath.Clean(name)), nil
	}
	if err != nil {
		return "", err
	}
	m, err := bake.ParseMeta(b)
	if err != nil {
		return "", fmt.Errorf("%s%s: %w", filepath.Base(name), bake.MetaExt, err)
	}
	return "guid:" + m.GUID.String(), nil
}

// identities records the UUIDs of sc (entities, prefab instances and the
// entities instances add) under scene, and reports, once per other file,
// the ones another file of the same scene already holds.
func (f *formatter) identities(name, scene string, sc *world.Scene) []string {
	var others []string           // files repeated, in order of first repeat
	dups := map[string][]string{} // file -> "entity <uuid>" it repeats
	add := func(what string, id uuid.UUID) {
		k := identity{scene, id}
		other, ok := f.ids[k]
		switch {
		case !ok:
			f.ids[k] = name
		case other != name:
			if dups[other] == nil {
				others = append(others, other)
			}
			dups[other] = append(dups[other], what+" "+id.String())
		}
	}
	for _, e := range sc.Entities {
		add("entity", e.ID)
	}
	for _, in := range sc.Instances {
		add("prefab instance", in.ID)
		for _, e := range in.Added {
			add("entity", e.ID)
		}
	}
	var bad []string
	for _, other := range others {
		d := dups[other]
		what := d[0] + " is"
		if len(d) > 1 {
			what = fmt.Sprintf("%d identities (%s, ...) are", len(d), d[0])
		}
		bad = append(bad, fmt.Sprintf("%s also in %s, which has the same scene GUID (a scene copied with its .meta?): give one scene a new GUID, or its entities new IDs", what, other))
	}
	return bad
}

// badLinks reports, as "<file>: <reason>", the links that name a scene
// among the files that does not hold the linked entity, and where the
// entity is when another file holds it.
func (f *formatter) badLinks() []string {
	where := map[uuid.UUID]string{}
	for k, file := range f.ids {
		if old, ok := where[k.id]; !ok || file < old {
			where[k.id] = file
		}
	}
	var bad []string
	for _, l := range f.links {
		key := "guid:" + l.scene.String()
		file, ok := f.scenes[key]
		if !ok {
			continue
		}
		if _, ok := f.ids[identity{key, l.entity}]; ok {
			continue
		}
		msg := fmt.Sprintf("%s: link %s names scene %s (%s), which does not hold it", l.file, l.entity, l.scene, file)
		if other, ok := where[l.entity]; ok {
			msg += "; it is in " + other
		}
		bad = append(bad, msg)
	}
	return bad
}

// firstDiffLine returns the 1-based line of a at which a and b first
// differ.
func firstDiffLine(a, b []byte) int {
	n := min(len(a), len(b))
	i := 0
	for i < n && a[i] == b[i] {
		i++
	}
	return bytes.Count(a[:i], []byte{'\n'}) + 1
}

// writeFileAtomic replaces the file p with data through a temporary file
// in the same directory: write, sync, rename (retried, for an antivirus
// holding the target), sync the directory (rule W6). A crash leaves the
// old file or the new one, never a torn one. The file keeps its mode; a
// new file gets 0644.
func writeFileAtomic(p string, data []byte) error {
	perm := fs.FileMode(0o644)
	fi, err := os.Stat(p)
	switch {
	case err == nil:
		perm = fi.Mode().Perm()
	case !errors.Is(err, fs.ErrNotExist):
		return err
	}
	dir := filepath.Dir(p)
	f, err := os.CreateTemp(dir, ".scenefmt-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, werr := f.Write(data)
	merr := f.Chmod(perm)
	if runtime.GOOS == "windows" {
		merr = nil // Chmod on Windows only toggles read-only
	}
	serr := f.Sync()
	cerr := f.Close()
	if err := errors.Join(werr, merr, serr, cerr); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	for attempt := 0; ; attempt++ {
		err = os.Rename(tmp, p)
		if err == nil || attempt == 4 {
			break
		}
		time.Sleep(time.Duration(10<<attempt) * time.Millisecond)
	}
	if err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if runtime.GOOS != "windows" {
		if d, err := os.Open(dir); err == nil {
			_ = d.Sync()
			_ = d.Close()
		}
	}
	return nil
}
