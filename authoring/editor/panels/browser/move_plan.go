package browser

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json/v2"
	"encoding/xml"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/trogonengine/trogon/authoring/editor/internal/materialfile"
	"github.com/trogonengine/trogon/authoring/editor/workspace/checkout"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	projectcfg "github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// MovePlan contains all affected links, even those that keep their GUID.
// Rewrites names only documents whose bytes will change. A moved model
// may itself need new relative paths to its existing dependencies.
type MovePlan struct {
	From, To string
	Sidecar  bool
	Links    []Binding
	Rewrites []string
	Token    string
}

type rewrite struct {
	name          string
	before, after []byte
}
type moveWork struct {
	MovePlan
	hashes map[string][32]byte
	edits  []rewrite
}

// ReviewMove never writes to the project. Discarding a plan cancels it.
func ReviewMove(ctx context.Context, root *os.Root, from, to string) (MovePlan, error) {
	work, err := planMove(ctx, root, new(inspector), from, to)
	if err != nil {
		return MovePlan{}, err
	}
	if err := apart(work.Links, []Moved{{from, to}}); err != nil {
		return MovePlan{}, err
	}
	return work.MovePlan, nil
}

// apart refuses moves that part a screen from a picture it shows, or from a
// screen it uses as a widget, or a volume from the later frames of its sequence.
// A screen opens only pictures in its own folder and
// those below it, and finds widgets by their names beside it.
func apart(links []Binding, moves []Moved) error {
	to := map[string]string{}
	for _, m := range moves {
		to[m.From] = m.To
	}
	reaches := func(screen, file string) bool {
		dir := path.Dir(screen)
		return dir == "." || strings.HasPrefix(file, dir+"/")
	}
	for _, l := range links {
		if !strings.EqualFold(path.Ext(l.From), ".screen") && !l.form || !reaches(l.From, l.Target) {
			continue
		}
		from, target := cmp.Or(to[l.From], l.From), cmp.Or(to[l.Target], l.Target)
		if l.form {
			if target != path.Join(path.Dir(from), path.Base(l.Target)) {
				return fmt.Errorf("%s uses %s by its name, from the same folder. Keep the name and move them together", l.From, path.Base(l.Target))
			}
			continue
		}
		if !reaches(from, target) {
			return fmt.Errorf("%s shows %s, and a screen finds pictures only in its own folder. Move them together", l.From, path.Base(l.Target))
		}
	}
	return nil
}

func planMove(ctx context.Context, root *os.Root, c *inspector, from, to string) (*moveWork, error) {
	if !valid(from) || !valid(to) || from == "." || to == "." || from == to || from == projectcfg.SettingsFile || to == projectcfg.SettingsFile ||
		!strings.EqualFold(path.Ext(from), path.Ext(to)) || strings.ContainsAny(to, "#\x00\r\n:") {
		return nil, fmt.Errorf("choose a different project path with the same extension: %w", fs.ErrInvalid)
	}
	// Moving into or out of the baker's root would change asset ownership.
	if assetRoot(from) != assetRoot(to) {
		return nil, fmt.Errorf("keep the asset in its original library")
	}
	for dir := path.Dir(to); dir != "."; dir = path.Dir(dir) {
		info, err := root.Lstat(dir)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("expected a project directory: %s", dir)
		}
	}
	if err := checkDestination(root, from, to); err != nil {
		return nil, err
	}
	g, err := c.inspect(ctx, root)
	if err != nil {
		return nil, err
	}
	if g.incomplete != nil {
		return nil, g.incomplete
	}
	if !slices.ContainsFunc(g.Items, func(i Item) bool { return i.Path == from }) {
		return nil, fmt.Errorf("unknown asset %s", from)
	}
	if len(g.Consumers[to]) > 0 {
		return nil, fmt.Errorf("destination already referenced: %s", to)
	}
	w := &moveWork{MovePlan: MovePlan{From: from, To: to, Sidecar: g.files[from+bake.MetaExt]}, hashes: map[string][32]byte{}}
	docs := map[string]bool{from: true}
	if w.Sidecar {
		docs[from+bake.MetaExt] = true
	}
	var changes = map[string][]replacement{}
	for _, l := range append(slices.Clone(g.Consumers[from]), g.Direct[from]...) {
		if l.From == from && l.Target == from {
			return nil, fmt.Errorf("self-reference in %s", from)
		}
		w.Links = append(w.Links, l)
		docs[l.From] = true
		if !l.GUID.IsZero() || l.form {
			continue
		}
		newFrom, newTarget := l.From, l.Target
		if l.From == from {
			newFrom = to
		}
		if l.Target == from {
			newTarget = to
		}
		if newTarget == l.Target && (!l.span.relative || path.Dir(l.From) == path.Dir(newFrom) || l.span.absolute) {
			continue
		}
		ref, err := l.spelling(newFrom, newTarget)
		if err != nil {
			return nil, err
		}
		changes[l.From] = append(changes[l.From], replacement{l.span, ref})
	}
	slices.SortFunc(w.Links, linkOrder)
	hash := sha256.New()
	for _, name := range slices.Sorted(maps.Keys(docs)) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		sum, err := digest(root, name)
		if err != nil {
			return nil, err
		}
		if scanned, ok := g.hashes[name]; ok && scanned != sum {
			return nil, document.ErrExternal
		}
		w.hashes[name] = sum
		fmt.Fprintf(hash, "%q %x\n", name, sum)
		if len(changes[name]) == 0 {
			continue
		}
		data, err := read(root, name, assets.DefaultLimits().MaxFileBytes)
		if err != nil {
			return nil, err
		}
		if sha256.Sum256(data) != sum {
			return nil, document.ErrExternal
		}
		after, err := replaceLinks(name, data, changes[name])
		if err != nil {
			return nil, err
		}
		dst := name
		if name == from {
			dst = to
		}
		if _, err = pathLinks(dst, after); err != nil {
			return nil, err
		}
		if dst == projectcfg.SettingsFile {
			// Settings refuse some names that a file may have, such as one
			// with a comma.
			if _, err := projectcfg.ParseSettings(data); err == nil {
				if _, err = projectcfg.ParseSettings(after); err != nil {
					return nil, fmt.Errorf("the project settings name this file and cannot hold the new name: %w", err)
				}
			}
		}
		w.edits = append(w.edits, rewrite{dst, data, after})
		w.Rewrites = append(w.Rewrites, dst)
		fmt.Fprintf(hash, "%q %x\n", dst, sha256.Sum256(after))
	}
	plan, err := json.Marshal(w.MovePlan)
	if err != nil {
		return nil, err
	}
	hash.Write(plan)
	w.Token = fmt.Sprintf("%x", hash.Sum(nil))
	return w, ctx.Err()
}

type replacement struct {
	pathSpan
	value string
}

func replaceLinks(name string, data []byte, changes []replacement) ([]byte, error) {
	glb := strings.EqualFold(path.Ext(name), ".glb")
	body := data
	if glb {
		var err error
		body, err = glbJSON(data)
		if err != nil {
			return nil, err
		}
	}
	slices.SortFunc(changes, func(a, b replacement) int { return a.start - b.start })
	var out bytes.Buffer
	pos := 0
	for _, change := range changes {
		if change.start < pos || change.end > len(body) || change.start >= change.end {
			return nil, fs.ErrInvalid
		}
		out.Write(body[pos:change.start])
		if strings.EqualFold(path.Ext(name), ".wgsl") {
			out.WriteString(strconv.Quote(change.value))
		} else if strings.EqualFold(path.Ext(name), ".mtlx") {
			out.WriteByte('"')
			if err := xml.EscapeText(&out, []byte(change.value)); err != nil {
				return nil, err
			}
			out.WriteByte('"')
		} else {
			encoded, err := json.Marshal(change.value)
			if err != nil {
				return nil, err
			}
			out.Write(encoded)
		}
		pos = change.end
	}
	out.Write(body[pos:])
	if !glb {
		return out.Bytes(), nil
	}
	for out.Len()%4 != 0 {
		out.WriteByte(' ')
	}
	next := append(slices.Clone(data[:20]), out.Bytes()...)
	next = append(next, data[20+len(body):]...)
	binary.LittleEndian.PutUint32(next[8:], uint32(len(next)))
	binary.LittleEndian.PutUint32(next[12:], uint32(out.Len()))
	return next, nil
}

// ConfirmMove re-scans before publication, so changes to the source,
// sidecar, consumers or their membership invalidate an earlier review.
// Callers serialize publication with other edits and the asset watcher.
func ConfirmMove(ctx context.Context, root *os.Root, from, to, token string) error {
	w, err := planMove(ctx, root, new(inspector), from, to)
	if err != nil {
		return err
	}
	if err := apart(w.Links, []Moved{{from, to}}); err != nil {
		return err
	}
	if w.Token != token {
		return fmt.Errorf("asset links changed, review again: %w", document.ErrExternal)
	}
	return w.commit(ctx, root)
}

func checkDigest(root *os.Root, name string, expected [32]byte) error {
	got, err := digest(root, name)
	if err != nil {
		return err
	}
	if got != expected {
		return fmt.Errorf("%s: %w", name, document.ErrExternal)
	}
	return nil
}

func (r rewrite) publish(ctx context.Context, root *os.Root) error {
	dir, err := root.OpenRoot(path.Dir(r.name))
	if err != nil {
		return err
	}
	defer dir.Close()
	base := path.Base(r.name)
	return materialfile.Publish(ctx, dir, base, r.after, func() (bool, error) {
		return true, checkDigest(dir, base, sha256.Sum256(r.before))
	})
}

// Link the destination exclusively, publish individual consumer edits,
// and retire the old name last. Rollback also checks bytes before writing.
func (w *moveWork) commit(ctx context.Context, root *os.Root) (err error) {
	if err = checkout.Check(root.Name(), false); err != nil {
		return err
	}
	for name, sum := range w.hashes {
		if err = checkDigest(root, name, sum); err != nil {
			return err
		}
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = checkDestination(root, w.From, w.To); err != nil {
		return err
	}
	if err = publishLinks(root, w.From, w.To, w.Sidecar); err != nil {
		return err
	}
	var undo []rewrite
	defer func() {
		if err == nil {
			return
		}
		for i := len(undo) - 1; i >= 0; i-- {
			r := undo[i]
			if e := checkDigest(root, r.name, sha256.Sum256(r.before)); e == nil {
				err = errors.Join(err, r.publish(context.WithoutCancel(ctx), root))
			} else if checkDigest(root, r.name, sha256.Sum256(r.after)) != nil {
				err = errors.Join(err, e)
			}
		}
		remove := func(suffix string) error {
			if e := checkDigest(root, w.To+suffix, w.hashes[w.From+suffix]); e != nil {
				return e
			}
			return root.Remove(w.To + suffix)
		}
		err = errors.Join(err, remove(""))
		if w.Sidecar {
			err = errors.Join(err, remove(bake.MetaExt))
		}
	}()
	for _, edit := range w.edits {
		undo = append(undo, rewrite{edit.name, edit.after, edit.before})
		if err = edit.publish(ctx, root); err != nil {
			return err
		}
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	// Verify both sides again before retiring the source. A concurrent
	// edit or disappearance of a new link must not destroy the old file.
	expected := maps.Clone(w.hashes)
	expected[w.To] = expected[w.From]
	if w.Sidecar {
		expected[w.To+bake.MetaExt] = expected[w.From+bake.MetaExt]
	}
	for _, edit := range w.edits {
		expected[edit.name] = sha256.Sum256(edit.after)
	}
	for name, sum := range expected {
		if err = checkDigest(root, name, sum); err != nil {
			return err
		}
	}
	if err = checkout.Check(root.Name(), false); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if w.Sidecar {
		if err = checkDigest(root, w.From+bake.MetaExt, w.hashes[w.From+bake.MetaExt]); err != nil {
			return err
		}
		if err = root.Remove(w.From + bake.MetaExt); err != nil {
			return err
		}
	}
	if err = root.Remove(w.From); err != nil && w.Sidecar {
		err = errors.Join(err, root.Link(w.To+bake.MetaExt, w.From+bake.MetaExt))
	}
	return err
}
