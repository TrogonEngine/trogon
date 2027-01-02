package arch_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Walk the module independently of folderImports. Otherwise omitting a new
// subsystem from that table would also omit it from the dependency checks.
func TestFolderLayout(t *testing.T) {
	index, err := os.ReadFile("docs/guides/conventions.md")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	err = walkModuleGoFiles(".", func(name string) error {
		name = filepath.ToSlash(name)
		area, rest, ok := strings.Cut(name, "/")
		if !ok {
			return nil
		}
		switch area {
		case "cmd", "examples", "internal":
			return nil
		}
		subsystem, rel, ok := strings.Cut(rest, "/")
		if !ok {
			t.Errorf("%s: put source in an area/subsystem folder", name)
			return nil
		}
		root := area + "/" + subsystem
		// Studio and agents share tools/ with standalone utilities. Exempt
		// only the utilities so new subsystems still need a boundary and docs.
		switch root {
		case "tools/apigolden", "tools/assetcheck", "tools/canary", "tools/fakeim",
			"tools/macapp", "tools/scenefmt", "tools/sdkverify", "tools/upstream", "tools/winmanifest":
			return nil
		}
		if !seen[root] {
			seen[root] = true
			if _, ok := folderImports[root]; !ok {
				t.Errorf("%s: classify the new Go folder and declare its imports", root)
				return nil
			}
			if !strings.Contains(string(index), "](../../"+root+"/README.md)") {
				t.Errorf("%s: add the subsystem to docs/guides/conventions.md", root)
			}
			checkFolderDocs(t, root)
		}
		// Studio's embedded examples, the release fixture and commands that
		// use local internals or tool paths are described in the folder guide.
		switch {
		case strings.HasPrefix(name, "foundation/core/tools/schemagen/example/"),
			strings.HasPrefix(name, "tools/editor/examples/"), strings.HasPrefix(name, "testing/playtest/example/lamps/"),
			strings.HasPrefix(name, "tools/agents/cmd/mcp-bridge/"), strings.HasPrefix(name, "tools/editor/cmd/"), strings.HasPrefix(name, "graphics/render/cmd/qualify/"):
			return nil
		}
		for _, part := range strings.Split(rel, "/") {
			switch part {
			case "cmd":
				t.Errorf("%s: put standalone commands in the SDK cmd folder", name)
			case "example", "examples":
				t.Errorf("%s: put standalone demos in examples/%s", name, subsystem)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Check local inline file links in the entry documents. Skip code blocks,
// URLs, fragments and inline expressions that resemble Markdown links.
var localLink = regexp.MustCompile(`\[[^\]\n]+\]\(([a-zA-Z0-9_./-]+)(?:#[^)]*)?\)`)

func checkFolderDocs(t *testing.T, root string) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(root, "*.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		switch filepath.Base(file) {
		case "README.md", "GUIDE.md", "LICENSE.md", "NOTICE.md", "AGENTS.md", "CLAUDE.md":
		default:
			t.Errorf("%s: place additional topics in %s/docs", file, root)
		}
	}
	for _, name := range []string{"README.md", "GUIDE.md"} {
		file := filepath.Join(root, name)
		data, err := os.ReadFile(file)
		if err != nil {
			t.Error(err)
			continue
		}
		if name == "README.md" && !strings.Contains(string(data), "](GUIDE.md") {
			t.Errorf("%s: link the guide from the overview", file)
		}
		code := false
		for line := range strings.Lines(string(data)) {
			if strings.HasPrefix(strings.TrimSpace(line), "```") {
				code = !code
				continue
			}
			if code {
				continue
			}
			for _, link := range localLink.FindAllStringSubmatch(line, -1) {
				target := filepath.Join(root, filepath.FromSlash(link[1]))
				if !filepath.IsLocal(target) {
					t.Errorf("%s: link leaves the SDK: %s", file, link[1])
					continue
				}
				if _, err := os.Stat(target); err != nil {
					t.Errorf("%s: %v", file, err)
				}
			}
		}
	}
}
