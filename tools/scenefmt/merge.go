package scenefmt

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"unicode/utf8"

	"github.com/trogonengine/trogon/authoring/editor/workspace/merge"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// emptyBase stands in for a missing common ancestor: git passes an empty
// base when both branches added the file.
var emptyBase = fmt.Appendf(nil, `{"schema_version":%d}`, world.SceneVersion)

// mergeFiles is the -merge mode, git's merge driver contract: files are
// base (%O), ours (%A) and theirs (%B), and name is the file's path in the
// project (%P), or "" when not given. The canonical merge goes to ours and
// the status is 0. On a conflict, or when an input is not a scene, ours is
// left as it is, the reasons go to stderr and the status is 1: git then
// marks the path unmerged, and the file holds valid JSON, never markers.
// With a name the conflicts are also written to name+GitSidecarSuffix, and
// one that is there from before goes: when the branches have several common
// ancestors git first merges those, under the same name.
func mergeFiles(types *world.Types, files [3]string, name string, stderr io.Writer) int {
	shown := name
	if shown == "" {
		shown = files[1]
	}
	var data [3][]byte
	for i, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			fmt.Fprintln(stderr, "scenefmt:", err)
			return 2
		}
		data[i] = b
	}
	if name != "" {
		if err := os.Remove(filepath.FromSlash(name) + merge.GitSidecarSuffix); err != nil && !errors.Is(err, fs.ErrNotExist) {
			fmt.Fprintf(stderr, "%s: old conflict file not removed: %v\n", shown, err)
		}
	}
	if len(bytes.TrimSpace(data[0])) == 0 {
		data[0] = emptyBase
	}
	r, err := merge.Scene(types, data[0], data[1], data[2], nil)
	if err != nil {
		fmt.Fprintf(stderr, "%s: not merged, ours kept: %v\n", shown, err)
		return 1
	}
	if len(r.Conflicts) == 0 {
		if err := writeFileAtomic(files[1], r.Data); err != nil {
			fmt.Fprintln(stderr, "scenefmt:", err)
			return 2
		}
		return 0
	}
	fmt.Fprintf(stderr, "%s: %d structural conflicts, ours kept\n", shown, len(r.Conflicts))
	for _, c := range r.Conflicts {
		fmt.Fprintf(stderr, "%s: conflict %s: %s (base %s, ours %s, theirs %s)\n",
			shown, c.Path, c.Reason, brief(c.Base), brief(c.Ours), brief(c.Theirs))
	}
	if name != "" {
		if err := writeSidecar(types, name, data); err != nil {
			fmt.Fprintf(stderr, "%s: no %s written: %v\n", shown, merge.GitSidecarSuffix, err)
		}
	}
	return 1
}

// writeSidecar writes the editor's conflict file next to the merged file.
// It needs ours in its canonical form, as committed files are.
func writeSidecar(types *world.Types, name string, data [3][]byte) error {
	side, err := merge.MarshalGitSidecar(types, name, data[0], data[1], data[2])
	if err != nil {
		return err
	}
	return writeFileAtomic(filepath.FromSlash(name)+merge.GitSidecarSuffix, side)
}

// brief shortens a conflict value to one line for the conflict list.
func brief(v []byte) string {
	if v == nil {
		return "absent"
	}
	v = bytes.Join(bytes.Fields(v), []byte(" "))
	n := 60
	if len(v) <= n {
		return string(v)
	}
	for !utf8.RuneStart(v[n]) {
		n--
	}
	return string(v[:n]) + "..."
}
