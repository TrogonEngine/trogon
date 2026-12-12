package world

import "os"

// ProjectFS lets tests make any step of RewriteFiles fail.
type ProjectFS = projectFS

// RootFS returns the ProjectFS RewriteFiles uses on root.
func RootFS(root *os.Root) ProjectFS { return rootFS{root} }

// RewriteFilesWith is RewriteFiles on fsys.
func RewriteFilesWith(fsys ProjectFS, paths []string, fn Rewrite) ([]string, error) {
	return rewriteFiles(fsys, paths, fn)
}
