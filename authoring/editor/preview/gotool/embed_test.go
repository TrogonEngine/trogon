package gotool

import (
	"path/filepath"
	"testing"
)

func TestEmbedChanges(t *testing.T) {
	root := t.TempDir()
	pkg := Package{
		EmbedPatterns: []string{"sprites/*.png", "settings.dat", "levels", "all:audio", "ui/*/panel?.txt"},
		EmbedFiles:    []string{"sprites/a.png", "levels/tutorial/first.dat"},
	}
	index := EmbedIndex{
		root:                          pkg.Embeds(),
		filepath.Join(root, "editor"): (&Package{EmbedPatterns: []string{"icons/[ab].svg"}}).Embeds(),
	}
	for _, name := range []string{
		"sprites/a.png", "sprites/b.png", "sprites", "sprites/_new.png",
		"settings.dat", "levels/tutorial", "levels/new/chapter/second.dat",
		"audio/_extras/file", "ui/large/panel1.txt", "editor/icons/a.svg",
	} {
		if !index.Matches(filepath.Join(root, name)) {
			t.Errorf("missed %s", name)
		}
	}
	for _, name := range []string{
		"sprites/a.txt", "sprites/sub/a.png", "settings.dat.bak", "levels/_private/file", "levels/.hidden/file",
		"levels2/game", "ui/panel1.txt", "ui/large/panel11.txt", "editor/icons/c.svg", "../sprites/b.png",
	} {
		if index.Matches(filepath.Join(root, name)) {
			t.Errorf("unrelated file hit %s", name)
		}
	}
}

func TestEmbedDirectoryDeletionAndInvalidPatterns(t *testing.T) {
	// Native file events can report a deleted directory alone even when
	// the pattern refers only to files in it.
	e := (&Package{EmbedFiles: []string{"a/b/file.txt"}, EmbedPatterns: []string{"a/b/*.txt", "["}}).Embeds()
	if !e.Match("a") || !e.Match("a/b") || !e.Match("a/b/new.txt") || e.Match("a/b/file.png") || e.Match("../a/b/new.txt") {
		t.Fatal("unexpected directory or glob match")
	}
}

func TestHiddenEmbedDirectories(t *testing.T) {
	root := t.TempDir()
	p := &Package{EmbedPatterns: []string{
		".settings", ".key*/[ab]/code.tmp", "sprites/*.png", "ordinary",
		"all:data", "assets/*", "note~", "4913", "tmp.swp", "bad/[",
	}}
	idx := EmbedIndex{root: p.Embeds()}
	match := idx.IncludeIgnored(root)
	for _, name := range []string{
		".settings", ".keys/a/code.tmp", "sprites/.icon.png",
		"data/.config/.values/test", "data/_draft/foo~", "assets/.dir/code",
		"note~", "4913", "tmp.swp",
	} {
		if !match(name, false) {
			t.Errorf("missed file %s", name)
		}
	}
	for _, name := range []string{".keys", ".keys/a", "data/.config", "data/.config/.values", "assets/.dir"} {
		if !match(name, true) || !idx.MightContain(filepath.Join(root, name)) {
			t.Errorf("skipped directory %q", name)
		}
	}
	for _, name := range []string{
		".keys/c", "data/.git", "data/.git/objects", "data/.svn", "data/.bzr", "data/.hg",
		"ordinary/.private", "ordinary/_hidden", "assets/.dir/.nested", "sprites/.cache", ".unrelated", "bad", "unrelated.tmp",
	} {
		if match(name, true) || match(name, false) {
			t.Errorf("unexpected match %q", name)
		}
	}
	if !idx.Equal(EmbedIndex{root: p.Embeds()}) || idx.Equal(EmbedIndex{root: {}}) {
		t.Fatal("did not compare package filters by contents")
	}
}
