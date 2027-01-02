package merge

import (
	"bytes"
	"crypto/sha256"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"path"
	"strings"

	"github.com/trogonengine/trogon/content/assets/bake/vfs"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

const (
	GitSidecarSuffix   = ".conflict.json"
	MaxGitSceneBytes   = 32 << 20
	MaxGitSidecarBytes = 64 << 20
)

var ErrGitConflictChanged = errors.New("Git conflict inputs changed, reopen the conflict")

// The worktree file is canonical ours, not the merge preview. The two
// other stages preserve even edits outside the conflicts. Store just
// paths and reasons in the index: recompute all values before display.
// The checksum detects accidental changes, not malicious authors.
type gitSidecarV1 struct {
	Version   int            `json:"version"`
	Path      string         `json:"path"`
	Base      jsontext.Value `json:"base"`
	Theirs    jsontext.Value `json:"theirs"`
	Conflicts jsontext.Value `json:"conflicts"`
	Checksum  string         `json:"sha256"`
}

type gitRow struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

func checkGitName(name string) error {
	if validSource(name) && !strings.ContainsAny(name, "\n\r") && (path.Ext(name) == ".scene" || path.Ext(name) == ".prefab") {
		for part := range strings.SplitSeq(name, "/") {
			if msg := vfs.NFCProblem(part); msg != "" {
				return &vfs.NFCError{Path: name, Msg: msg}
			}
		}
		return nil
	}
	return fmt.Errorf("invalid Git conflict path %q", name)
}

// Use scenefmt's engine-only registry for the bytes on disk. With the
// complete game schema, field order for game components can differ.
func gitCanonical(data []byte) ([]byte, error) {
	if err := CheckMarkers(data); err != nil {
		return nil, err
	}
	types := world.NewTypes()
	for _, ct := range world.EngineTypes() {
		if err := types.Add(ct); err != nil {
			return nil, err
		}
	}
	scene, err := world.ParseScene(data, types, world.SceneMigrations())
	if err != nil {
		return nil, err
	}
	return world.MarshalScene(scene, types)
}

// MarshalGitSidecar encodes a deterministic v1 companion for a project-relative
// slash path. Supply the exact canonical ours file and the other two stages.
// This codec never accesses the worktree or reads Git configuration.
func MarshalGitSidecar(types *world.Types, name string, base, ours, theirs []byte) ([]byte, error) {
	if err := checkGitName(name); err != nil {
		return nil, err
	}
	if max(len(base), len(ours), len(theirs)) > MaxGitSceneBytes {
		return nil, errors.New("Git conflict input exceeds scene size limit")
	}
	canonical, err := gitCanonical(ours)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(ours, canonical) {
		return nil, errors.New("Git conflict requires canonical ours")
	}
	for _, stage := range [][]byte{base, theirs} {
		if err := CheckMarkers(stage); err != nil {
			return nil, err
		}
	}
	r, err := Scene(types, base, ours, theirs, nil)
	if err != nil {
		return nil, err
	}
	if len(r.Conflicts) == 0 {
		return nil, errors.New("no structural conflicts")
	}
	rows := make([]gitRow, len(r.Conflicts))
	for i, c := range r.Conflicts {
		rows[i] = gitRow{c.Path, c.Reason}
	}
	index, err := json.Marshal(rows)
	if err != nil {
		return nil, err
	}
	wire := gitSidecarV1{Version: 1, Path: name, Base: base, Theirs: theirs, Conflicts: index}
	// Hash the deterministic encoding with an empty checksum and the
	// digest of the exact bytes left in the worktree.
	raw, err := json.Marshal(wire)
	if err != nil {
		return nil, err
	}
	oursHash := sha256.Sum256(ours)
	wire.Checksum = fmt.Sprintf("%x", sha256.Sum256(append(raw, oursHash[:]...)))
	data, err := json.Marshal(wire)
	if err != nil {
		return nil, err
	}
	if len(data)+1 > MaxGitSidecarBytes {
		return nil, errors.New("Git conflict sidecar exceeds size limit")
	}
	return append(data, '\n'), nil
}

// GitConflict binds a review to the exact pair opened by the editor.
type GitConflict struct {
	types         *world.Types
	ours, sidecar [32]byte
	base, theirs  jsontext.Value
}

// OpenGitConflict validates a worktree file and its adjacent GitSidecarSuffix
// file. name comes from the project, never from the sidecar. The caller owns
// bounded, rooted file reads and must recheck both files before publication.
func OpenGitConflict(types *world.Types, name string, ours, sidecar []byte) (*GitConflict, error) {
	if err := checkGitName(name); err != nil {
		return nil, err
	}
	if len(sidecar) > MaxGitSidecarBytes || len(ours) > MaxGitSceneBytes {
		return nil, errors.New("Git conflict pair exceeds size limit")
	}
	if err := CheckMarkers(ours); err != nil {
		return nil, err
	}
	if err := CheckMarkers(sidecar); err != nil {
		return nil, err
	}
	var wire gitSidecarV1
	if err := json.Unmarshal(sidecar, &wire, json.RejectUnknownMembers(true)); err != nil {
		return nil, err
	}
	if wire.Version != 1 || wire.Path != name {
		return nil, errors.New("unsupported Git conflict version or mismatched path")
	}
	// Rebuilding the manifest also rejects missing, invented, duplicated
	// or reordered conflicts without allocating an untrusted list of rows.
	want, err := MarshalGitSidecar(types, name, wire.Base, ours, wire.Theirs)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(sidecar, want) {
		return nil, errors.New("Git conflict sidecar does not match canonical inputs and conflicts")
	}
	return &GitConflict{types: types, ours: sha256.Sum256(ours), sidecar: sha256.Sum256(sidecar), base: wire.Base, theirs: wire.Theirs}, nil
}

// Resolve accepts the freshly read pair and per-path choices. Pass nil
// choices to inspect the conflict values. Data stays nil until every
// conflict is resolved, including any cycles a new choice introduces.
func (g *GitConflict) Resolve(ours, sidecar []byte, choices map[string]Side) (Result, error) {
	if len(ours) > MaxGitSceneBytes || len(sidecar) > MaxGitSidecarBytes || sha256.Sum256(ours) != g.ours || sha256.Sum256(sidecar) != g.sidecar {
		return Result{}, ErrGitConflictChanged
	}
	for _, side := range choices {
		if side != Ours && side != Theirs {
			return Result{}, fmt.Errorf("invalid Git conflict choice %q", side)
		}
	}
	r, err := Scene(g.types, g.base, ours, g.theirs, choices)
	if err != nil {
		return Result{}, err
	}
	if len(r.Conflicts) != 0 {
		return Result{Conflicts: r.Conflicts}, nil
	}
	data, err := gitCanonical(r.Data)
	if err != nil {
		return Result{}, err
	}
	if len(data) > MaxGitSceneBytes {
		return Result{}, errors.New("merged Git scene exceeds size limit")
	}
	return Result{Data: data}, nil
}
