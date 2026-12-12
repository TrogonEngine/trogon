package bake

import (
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/plugins/assets/bake/vfs"
)

// Paths under an asset root are exact-case and NFC on every OS and in the
// pak (rule W12, §15.15). A tree that holds two paths differing only in
// case, or only in Unicode normalization, checks out as one file on
// Windows and macOS, so both are problems. The NFC check is the vfs
// package's (conservative: see vfs.NFCProblem), and so is the exact-case
// lookup the baker reads files through.

// nfcProblem says why the path element name may not be in NFC, or returns
// "" when it is.
func nfcProblem(name string) string { return vfs.NFCProblem(name) }

// foldKey returns s case-folded (vfs.FoldKey).
func foldKey(s string) string { return vfs.FoldKey(s) }

// PathProblems reports the paths among ps (slash-separated, relative to
// an asset root) that cannot live together on every OS: a file or
// directory whose name is not NFC (see nfcProblem) and two files or
// directories that differ only in case. Directories are the prefixes of
// ps. Each problem is reported once, on the later path in byte order:
// a directory that collides is reported, not every file under it, and
// a ".meta" whose source was reported is not reported again.
func PathProblems(ps []string) []Problem {
	nodes := map[string]bool{}
	for _, p := range ps {
		for i := range len(p) {
			if p[i] == '/' {
				nodes[p[:i]] = true
			}
		}
		nodes[p] = true
	}
	sorted := make([]string, 0, len(nodes))
	for n := range nodes {
		sorted = append(sorted, n)
	}
	// Parents before children: by depth, then in byte order.
	slices.SortFunc(sorted, func(a, b string) int {
		if c := strings.Count(a, "/") - strings.Count(b, "/"); c != 0 {
			return c
		}
		return strings.Compare(a, b)
	})
	var out []Problem
	reported := map[string]bool{}
	folded := map[string]string{} // fold key -> first path with it
	for _, n := range sorted {
		dir, name := path.Split(n)
		dir = strings.TrimSuffix(dir, "/")
		if reported[dir] {
			reported[n] = true // under a reported directory
			continue
		}
		if src, ok := strings.CutSuffix(n, MetaExt); ok && reported[src] {
			reported[n] = true
			continue
		}
		if msg := nfcProblem(name); msg != "" {
			out = append(out, Problem{Path: n, Msg: msg})
			reported[n] = true
			continue
		}
		key := foldKey(n)
		if other, ok := folded[key]; ok {
			out = append(out, Problem{Path: n, Msg: "differs from " + other + " only in case; paths are exact-case on every OS and in the pak"})
			reported[n] = true
			continue
		}
		folded[key] = n
	}
	return out
}

// walkTree lists the files of fsys the baker reads, skipping hidden paths
// (see hidden), split into sources and .meta files, both sorted.
func walkTree(fsys fs.FS) (files, metas []string, err error) {
	err = fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p != "." && hidden(p) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if strings.HasSuffix(p, MetaExt) {
			metas = append(metas, p)
		} else {
			files = append(files, p)
		}
		return nil
	})
	slices.Sort(files)
	slices.Sort(metas)
	return files, metas, err
}

// importerByExt returns the importer of p by its longest matching
// extension in byExt (lower-case extensions).
func importerByExt(byExt map[string]Importer, p string) Importer {
	lower := strings.ToLower(path.Base(p))
	var best Importer
	bestLen := 0
	for ext, imp := range byExt {
		if strings.HasSuffix(lower, ext) && len(ext) > bestLen {
			best, bestLen = imp, len(ext)
		}
	}
	return best
}

// Check inspects the asset tree in fsys the way [Baker.Scan] does, but
// only reads it: it never creates a .meta file. It is the CI check over a
// project's asset roots (tools/assetcheck). It reports, sorted by path:
//
//   - the path problems of [PathProblems];
//   - a source an importer claims that has no .meta (the baker would
//     create one on open; it belongs in version control);
//   - a .meta that does not parse, or, for a source an importer claims,
//     names an importer not in importers (as the baker reports it);
//   - two .meta files with one GUID (a copied .meta);
//   - an orphaned .meta, whose source file is missing.
//
// nil importers means [DefaultImporters]. The error is a walk failure.
func Check(fsys fs.FS, importers []Importer) ([]Problem, error) {
	if importers == nil {
		importers = DefaultImporters()
	}
	byExt := map[string]Importer{}
	names := map[string]bool{}
	for _, imp := range importers {
		names[imp.Name()] = true
		for _, e := range imp.Extensions() {
			byExt[strings.ToLower(e)] = imp
		}
	}
	files, metas, err := walkTree(fsys)
	if err != nil {
		return nil, err
	}
	out := PathProblems(append(slices.Clone(files), metas...))
	hasMeta := map[string]bool{}
	for _, m := range metas {
		hasMeta[m] = true
	}
	isFile := map[string]bool{}
	for _, f := range files {
		isFile[f] = true
		if importerByExt(byExt, f) != nil && !hasMeta[f+MetaExt] {
			out = append(out, Problem{Path: f, Msg: "has no .meta: open the asset root with the baker or the editor to create it, and commit it"})
		}
	}
	guids := map[string]string{} // GUID -> first .meta with it
	for _, m := range metas {
		src := strings.TrimSuffix(m, MetaExt)
		if !isFile[src] {
			out = append(out, Problem{Path: m, Msg: "orphaned .meta: its source file is missing"})
			continue
		}
		b, err := fs.ReadFile(fsys, m)
		if err != nil {
			out = append(out, Problem{Path: m, Msg: err.Error()})
			continue
		}
		meta, err := ParseMeta(b)
		if err != nil {
			out = append(out, Problem{Path: m, Msg: err.Error()})
			continue
		}
		if meta.Importer != "" && !names[meta.Importer] && importerByExt(byExt, src) != nil {
			out = append(out, Problem{Path: m, Msg: fmt.Sprintf("names importer %q, which is not registered", meta.Importer)})
		}
		g := meta.GUID.String()
		if other, ok := guids[g]; ok {
			out = append(out, Problem{Path: m, Msg: fmt.Sprintf("duplicate GUID %s, also in %s (a copied .meta?); give one a new GUID", g, other)})
			continue
		}
		guids[g] = m
	}
	slices.SortStableFunc(out, func(a, b Problem) int { return strings.Compare(a.Path, b.Path) })
	return out, nil
}
