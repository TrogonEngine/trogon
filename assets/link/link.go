// Package link turns the files of other programs into sources that package
// bake imports. It runs the program that owns a format and writes the result
// beside the file or into another folder: crate.blend becomes
// crate.blend.glb, logo.svg becomes logo.svg.png.
//
// The results are ordinary sources. Commit them with their .meta files, and
// only those who edit the originals need the programs: a build never runs
// them. With a [bake.Baker] watching the folder, saving in the program
// changes the running game.
//
// [Blender] converts .blend, .fbx, .obj, .usd, .stl and .ply files,
// [Inkscape] .svg and [FFmpeg] compressed audio. [Command] adds any other
// program. Krita, Photoshop and Aseprite files need no link: package bake
// reads them.
package link

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// Tool converts files of some formats with one program.
type Tool interface {
	// Name identifies the tool in messages and records.
	Name() string
	// Extensions lists the lower-case extensions it converts, with the dot.
	Extensions() []string
	// Output is the extension of what it writes, with the dot: ".glb".
	Output() string
	// Convert reads the file in and writes out, which appears whole or not
	// at all. Both are absolute. It is not called concurrently.
	Convert(ctx context.Context, in, out string) (Report, error)
	// Close ends the program if it is still running.
	Close() error
}

// Report is what a conversion has to say.
type Report struct {
	// Deps are the other files it read, absolute. A change to one converts
	// again.
	Deps     []string
	Warnings []string
}

// Config configures a [Link].
type Config struct {
	// From is the folder of the originals.
	From string
	// To is the folder of the results, in the same tree. Empty is From.
	To string
	// Records remembers what was converted from what; it may be deleted.
	// Empty is To/.engine/link.
	Records string
	// Tools, of which the first that has an extension converts it.
	Tools []Tool
	// Log receives results and warnings; nil means slog.Default().
	Log *slog.Logger
}

// Result is one conversion.
type Result struct {
	Source   string // relative to From, with forward slashes
	Output   string // relative to To
	Warnings []string
	Err      error
}

// Link keeps the results of a folder up to date. Its methods may be called
// from any goroutine; conversions run one at a time.
type Link struct {
	cfg  Config
	log  *slog.Logger
	mu   sync.Mutex
	deps map[string][]string // absolute path of a dependency -> sources
	// blind holds the sources whose dependencies are unknown, and whether
	// asking the tool for them failed.
	blind map[string]bool
}

// record is what a result was made from.
type record struct {
	Tool   string            `json:"tool"`
	Source string            `json:"source"` // SHA-256
	Deps   map[string]string `json:"deps"`   // path -> SHA-256, "" when missing
	// Trusted is when a result that was already there was taken for up to
	// date. Deps is unknown then.
	Trusted time.Time `json:"trusted,omitzero"`
}

// New opens the folders.
func New(cfg Config) (*Link, error) {
	for _, dir := range []*string{&cfg.From, &cfg.To} {
		*dir = cmp.Or(*dir, cfg.From)
		abs, err := filepath.Abs(*dir)
		if err != nil {
			return nil, err
		}
		if info, err := os.Stat(abs); err != nil {
			return nil, fmt.Errorf("link: %w", err)
		} else if !info.IsDir() {
			return nil, fmt.Errorf("link: %s is not a folder", abs)
		}
		*dir = realPath(abs)
	}
	cfg.Records = cmp.Or(cfg.Records, filepath.Join(cfg.To, ".engine", "link"))
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	return &Link{cfg: cfg, log: cfg.Log, deps: map[string][]string{}, blind: map[string]bool{}}, nil
}

// Close ends the tools' programs.
func (l *Link) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	var errs []error
	for _, t := range l.cfg.Tools {
		errs = append(errs, t.Close())
	}
	return errors.Join(errs...)
}

// realPath follows the symbolic links in p. A tool and a watcher may name one
// file through different links.
func realPath(p string) string {
	if real, err := filepath.EvalSymlinks(p); err == nil {
		return real
	}
	return p // missing
}

func (l *Link) tool(name string) Tool {
	ext := strings.ToLower(path.Ext(name))
	for _, t := range l.cfg.Tools {
		if slices.Contains(t.Extensions(), ext) {
			return t
		}
	}
	return nil
}

func hidden(p string) bool { return strings.HasPrefix(p, ".") || strings.Contains(p, "/.") }

// Sync converts every original whose result is missing or out of date, and
// returns what it converted, by name. A result without a record, as in a
// fresh checkout, counts as up to date. Once another file is edited after
// that, the tool runs to tell whether the original reads it. One failure
// does not stop the rest.
func (l *Link) Sync(ctx context.Context) ([]Result, error) {
	return l.all(ctx, false)
}

// Rebuild is Sync for every original, up to date or not.
func (l *Link) Rebuild(ctx context.Context) ([]Result, error) {
	return l.all(ctx, true)
}

func (l *Link) all(ctx context.Context, force bool) ([]Result, error) {
	var names []string
	edited := map[string]time.Time{}
	err := fs.WalkDir(os.DirFS(l.cfg.From), ".", func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case p != "." && hidden(p) && d.IsDir():
			return fs.SkipDir
		case d.Type().IsRegular() && !hidden(p):
			if l.tool(p) != nil {
				names = append(names, p)
			}
			if info, err := d.Info(); err == nil && l.readable(p) {
				edited[l.from(p)] = info.ModTime()
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("link: %w", err)
	}
	return l.convert(ctx, names, edited, force)
}

// from returns the absolute path of the file p of From.
func (l *Link) from(p string) string { return filepath.Join(l.cfg.From, filepath.FromSlash(p)) }

// readable reports whether an original may read the file p: it is not a
// result, nor a document that only Trogon reads.
func (l *Link) readable(p string) bool {
	switch strings.ToLower(path.Ext(p)) {
	case ".meta", ".scene", ".prefab", ".material", ".screen", ".wgsl":
		return false
	}
	return !slices.ContainsFunc(l.cfg.Tools, func(t Tool) bool {
		source, ok := strings.CutSuffix(p, t.Output())
		return ok && l.tool(source) == t
	})
}

// Changed converts what a change to these files affects: originals, and
// those that read one of them. Paths are relative to From, with forward
// slashes, as a watcher of From reports them; others are ignored.
func (l *Link) Changed(ctx context.Context, paths []string) ([]Result, error) {
	var names []string
	edited := map[string]time.Time{}
	l.mu.Lock()
	for _, p := range paths {
		if hidden(p) {
			continue
		}
		if l.tool(p) != nil {
			names = append(names, p)
		}
		names = append(names, l.deps[l.from(p)]...)
		if l.readable(p) {
			edited[l.from(p)] = time.Now()
		}
	}
	if len(edited) > 0 {
		for name := range l.blind {
			names = append(names, name)
		}
	}
	l.mu.Unlock()
	slices.Sort(names)
	return l.convert(ctx, slices.Compact(names), edited, false)
}

// convert converts those of the originals that need it. edited says when
// files that they may read last changed.
func (l *Link) convert(ctx context.Context, names []string, edited map[string]time.Time, force bool) ([]Result, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []Result
	for _, name := range names {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		t := l.tool(name)
		r, done := l.one(ctx, t, name, edited, force)
		if !done {
			continue
		}
		if ctx.Err() != nil {
			return out, ctx.Err() // interrupted, not failed
		}
		out = append(out, r)
		if r.Err != nil {
			l.log.Error("link: "+name, "tool", t.Name(), "err", r.Err)
			continue
		}
		l.log.Info("link: "+name, "tool", t.Name(), "output", r.Output)
		for _, w := range r.Warnings {
			l.log.Warn("link: "+name, "tool", t.Name(), "warning", w)
		}
	}
	return out, nil
}

// one converts a file unless that would change nothing.
func (l *Link) one(ctx context.Context, t Tool, name string, edited map[string]time.Time, force bool) (Result, bool) {
	r := Result{Source: name, Output: name + t.Output()}
	in := l.from(name)
	out := filepath.Join(l.cfg.To, filepath.FromSlash(r.Output))
	sum, err := hashFile(in)
	if errors.Is(err, fs.ErrNotExist) {
		return r, false // deleted: the result stays until someone removes it
	}
	if err != nil {
		r.Err = err
		return r, true
	}
	_, err = os.Stat(out)
	exists := err == nil
	rec, recorded := l.load(name)
	if !recorded && exists {
		rec = record{Tool: t.Name(), Source: sum}
		if _, alone := t.(*Command); !alone { // which never reports dependencies
			rec.Trusted = time.Now()
		}
		if err := l.save(name, rec); err != nil {
			r.Err = err
			return r, true
		}
	}
	l.remember(name, rec)
	if exists && !force && rec.Tool == t.Name() && rec.Source == sum && current(rec.Deps) {
		if rec.Trusted.IsZero() {
			return r, false
		}
		var stale bool
		if rec, stale = l.learn(ctx, t, name, rec, edited); !stale {
			return r, false
		}
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		r.Err = err
		return r, true
	}
	// Verify dependencies on both sides of conversion. A newly discovered
	// path needs a second pass because the first read may already be stale.
	before := make(map[string]string, len(rec.Deps))
	for d := range rec.Deps {
		before[d], _ = hashFile(d)
	}
	// Publish only a stable result. A failed retry leaves the previous output intact.
	r.Err = replace(out, func(tmp string) error {
		for range 3 {
			if err := ctx.Err(); err != nil {
				return err
			}
			rep, err := t.Convert(ctx, in, tmp)
			r.Warnings = rep.Warnings
			if err != nil {
				return err
			}
			after := make(map[string]string, len(rep.Deps))
			stable := true
			for _, d := range rep.Deps {
				d = realPath(d)
				after[d], _ = hashFile(d)
				if prior, known := before[d]; !known || prior != after[d] {
					stable = false
				}
			}
			// Keep the pre-conversion source sum so edits retrigger Sync.
			rec = record{Tool: t.Name(), Source: sum, Deps: after}
			l.remember(name, rec)
			if stable {
				return nil
			}
			before = after
		}
		return errors.New("dependencies changed repeatedly during conversion")
	})
	if r.Err == nil {
		r.Err = l.save(name, rec)
	}
	return r, true
}

// learn asks the tool what an original with a trusted result reads, once a
// file that it may read was edited after that. It reports whether one that
// it does read was. The result stays as it is: another version of the
// program may write other bytes than those that were committed.
func (l *Link) learn(ctx context.Context, t Tool, name string, rec record, edited map[string]time.Time) (record, bool) {
	since := rec.Trusted
	if l.blind[name] || !slices.ContainsFunc(slices.Collect(maps.Values(edited)), since.Before) {
		return rec, false
	}
	temp := filepath.Join(l.cfg.Records, "learn-"+path.Base(name)+t.Output())
	defer os.Remove(temp)
	rep, err := t.Convert(ctx, l.from(name), temp)
	if ctx.Err() != nil {
		return rec, false
	}
	if err != nil {
		l.blind[name] = true // ask once, not on every save
		l.log.Warn("link: "+name, "tool", t.Name(), "warning", "cannot tell which files it reads, so a change to one of them will not convert it again", "err", err)
		return rec, false
	}
	next, stale := record{Tool: rec.Tool, Source: rec.Source, Deps: map[string]string{}}, false
	for _, d := range rep.Deps {
		d = realPath(d)
		next.Deps[d], _ = hashFile(d)
		stale = stale || edited[d].After(since)
		if info, err := os.Stat(d); err == nil && info.ModTime().After(since) {
			stale = true // outside the folder, or during the conversion
		}
	}
	if !stale {
		if err := l.save(name, next); err != nil {
			l.log.Warn("link: "+name, "tool", t.Name(), "err", err)
			return rec, false
		}
	}
	l.remember(name, next)
	return next, stale
}

func current(deps map[string]string) bool {
	for p, want := range deps {
		if got, _ := hashFile(p); got != want {
			return false
		}
	}
	return true
}

func (l *Link) remember(name string, rec record) {
	if rec.Trusted.IsZero() {
		delete(l.blind, name)
	} else if _, known := l.blind[name]; !known {
		l.blind[name] = false
	}
	for p, names := range l.deps {
		if _, still := rec.Deps[p]; !still {
			l.deps[p] = slices.DeleteFunc(names, func(n string) bool { return n == name })
		}
	}
	for p := range rec.Deps {
		if !slices.Contains(l.deps[p], name) {
			l.deps[p] = append(l.deps[p], name)
		}
	}
}

func (l *Link) recordPath(name string) string {
	sum := sha256.Sum256([]byte(name))
	return filepath.Join(l.cfg.Records, hex.EncodeToString(sum[:16])+".json")
}

func (l *Link) load(name string) (record, bool) {
	data, err := os.ReadFile(l.recordPath(name))
	var rec record
	if err != nil || json.Unmarshal(data, &rec) != nil {
		return record{}, false
	}
	return rec, true
}

func (l *Link) save(name string, rec record) error {
	data, err := json.Marshal(rec, json.Deterministic(true))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(l.cfg.Records, 0o755); err != nil {
		return err
	}
	return replace(l.recordPath(name), func(temp string) error { return os.WriteFile(temp, data, 0o644) })
}

// replace writes a file through a hidden one beside it, so readers see the
// old or the new one whole. The temporary name keeps the extension, which
// some programs choose the format by. Equal content leaves the old file.
func replace(out string, write func(temp string) error) error {
	dir, base := filepath.Split(out)
	temp := filepath.Join(dir, fmt.Sprintf(".%d-%s", os.Getpid(), base))
	defer os.Remove(temp)
	if err := write(temp); err != nil {
		return err
	}
	a, err := hashFile(temp)
	if err != nil {
		return err
	}
	if b, err := hashFile(out); err == nil && a == b {
		return nil
	}
	return os.Rename(temp, out)
}

func hashFile(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
