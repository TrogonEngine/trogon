package browser

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/trogonengine/trogon/assets/bake"
	"github.com/trogonengine/trogon/core/contracts/assets"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/editor/character"
	projectcfg "github.com/trogonengine/trogon/editor/project"
	"github.com/trogonengine/ui/screen"
)

// Binding identifies a single consumer field. A zero GUID denotes a path.
// For a missing GUID, Target is empty. Paths here are project-relative.
type Binding struct {
	From, Field, Target string
	GUID                assets.GUID
	Node                string `json:",omitempty"`
	span                pathSpan
	form                bool   // Target is used by the name of its file, not by a path
	optional            bool   // it is no mistake if there is no such file
	widget              string // that got Target in a property of its own, which only a form can have
}

// Dependencies indexes one read-only project snapshot. Orphans have no
// known incoming reference. A game may still load them from code.
type Dependencies struct {
	Items             []Item
	Direct, Consumers map[string][]Binding
	Orphans           []string
	Broken            []bake.Problem
	files             map[string]bool
	hashes            map[string][32]byte
	incomplete        error
}

func linkOrder(a, b Binding) int {
	return cmp.Or(strings.Compare(a.From, b.From), strings.Compare(a.Field, b.Field), strings.Compare(a.Target, b.Target), bytes.Compare(a.GUID[:], b.GUID[:]))
}

func sourceDoc(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".material", ".scene", ".prefab", ".character", ".gltf", ".glb", ".wgsl", ".screen", ".mtlx":
		return true
	}
	return name == projectcfg.SettingsFile
}

// Inspect takes the project root (including assets, scenes and character
// libraries). Unlike opening a baker, this never creates sidecars or caches.
func Inspect(ctx context.Context, root *os.Root) (*Dependencies, error) {
	return new(inspector).inspect(ctx, root)
}

// inspector inspects one project several times in a row. It reads a file
// again only when it changed, and parses it only when its bytes did.
type inspector struct {
	items  map[string]trackedFile // by the name of the source
	docs   map[string]*sourceFile
	links  []Binding // room for those of the whole project
	parsed int       // documents and imported sources, for the tests
}

type trackedFile struct {
	stamp
	item Item
}

// sourceFile is what a document says, whatever other files there are.
type sourceFile struct {
	stamp
	sum   [32]byte
	links []Binding
	err   error
	nodes map[string]bool // of a model, once a link needs them
	side  [32]byte        // the sidecar that parts comes from
	parts []assets.GUID   // of a model, once a link needs them
}

// stamp tells whether a file is still the one that was read.
type stamp struct {
	info fs.FileInfo
	read time.Time
}

func (s stamp) holds(now fs.FileInfo) bool {
	// Two writes in quick succession can get the same time.
	return s.info != nil && os.SameFile(s.info, now) && s.info.Size() == now.Size() && s.info.ModTime().Equal(now.ModTime()) && s.read.Sub(now.ModTime()) > 2*time.Second
}

// tracked is the function tracked, from memory if the sidecar did not change.
func (c *inspector) tracked(root *os.Root, name string) (Item, bool, error) {
	at := time.Now()
	info, err := root.Lstat(name + bake.MetaExt)
	if errors.Is(err, fs.ErrNotExist) {
		return Item{}, false, nil
	}
	if err != nil {
		return tracked(root, name) // which says what is wrong
	}
	if old, ok := c.items[name]; ok && old.holds(info) {
		return old.item, true, nil
	}
	it, ok, err := tracked(root, name)
	if ok && err == nil {
		if c.items == nil {
			c.items = map[string]trackedFile{}
		}
		c.items[name] = trackedFile{stamp{info, at}, it}
	}
	return it, ok, err
}

// doc reads the links of a document. It fails if the file cannot be read; what
// is wrong inside of it is in err of the result.
func (c *inspector) doc(root *os.Root, types *world.Types, name string) (*sourceFile, error) {
	at := time.Now()
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	old := c.docs[name]
	if old != nil && old.holds(info) {
		return old, nil
	}
	data, err := read(root, name, assets.DefaultLimits().MaxFileBytes)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	if old != nil && old.sum == sum {
		old.stamp = stamp{info, at}
		return old, nil
	}
	c.parsed++
	f := &sourceFile{stamp: stamp{info, at}, sum: sum}
	var refs []bake.AssetReference
	switch strings.ToLower(path.Ext(name)) {
	case ".scene", ".prefab":
		refs, f.err = bake.SceneReferences(types, data)
	case ".material":
		refs, f.err = bake.MaterialReferences(data)
	default:
		f.links, f.err = pathLinks(name, data)
	}
	if f.err == nil {
		for _, ref := range refs {
			f.links = append(f.links, Binding{From: name, Field: ref.Field, GUID: ref.GUID})
		}
	}
	slices.SortFunc(f.links, linkOrder) // once, so that sorting them all is quick
	if c.docs == nil {
		c.docs = map[string]*sourceFile{}
	}
	c.docs[name] = f
	return f, nil
}

// parts lists the assets inside a source. broken tells that the source cannot
// be imported.
func (c *inspector) parts(ctx context.Context, root *os.Root, name string) (ids []assets.GUID, broken bool, err error) {
	raw, err := read(root, name+bake.MetaExt, 1<<20)
	if err != nil {
		return nil, false, err
	}
	sum, f := sha256.Sum256(raw), c.docs[name]
	if f != nil && f.parts != nil && f.side == sum {
		return f.parts, false, nil
	}
	data, err := read(root, name, assets.DefaultLimits().MaxFileBytes)
	if err != nil {
		return nil, false, err
	}
	side, err := bake.ParseMeta(raw)
	if err != nil {
		return nil, false, err
	}
	c.parsed++
	out, err := parts(ctx, root, name, side, data)
	if err != nil {
		return nil, true, err
	}
	ids = make([]assets.GUID, len(out))
	for i := range out {
		ids[i] = out[i].GUID
	}
	if f != nil && f.sum == sha256.Sum256(data) {
		f.parts, f.side = ids, sum
	}
	return ids, false, nil
}

func (c *inspector) nodes(root *os.Root, name string) (map[string]bool, error) {
	f := c.docs[name]
	if f != nil && f.nodes != nil {
		return f.nodes, nil
	}
	names, err := modelNodes(root, name)
	if f != nil && err == nil {
		f.nodes = names
	}
	return names, err
}

func (c *inspector) inspect(ctx context.Context, root *os.Root) (*Dependencies, error) {
	list, err := listItems(ctx, root, c.tracked)
	if err != nil {
		return nil, err
	}
	g := &Dependencies{Direct: map[string][]Binding{}, Consumers: map[string][]Binding{}, files: map[string]bool{}, hashes: map[string][32]byte{}}
	owners := map[assets.GUID]string{}
	byPath := map[string]Item{}
	for _, item := range list {
		owners[item.ID] = item.Path
		byPath[item.Path] = item
	}
	types, err := bake.SceneReferenceTypes()
	if err != nil {
		return nil, err
	}
	links := c.links[:0]
	defer func() { c.links = links }()
	problem := func(name, msg string) { g.Broken = append(g.Broken, bake.Problem{Path: name, Msg: msg}) }
	unreadable := func(name string, err error) {
		problem(name, err.Error())
		if g.incomplete == nil {
			g.incomplete = fmt.Errorf("cannot inspect %s: %w", name, err)
		}
	}
	count := 0
	err = fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		count++
		if count > 100000 {
			return fmt.Errorf("too many files")
		}
		if name != "." && strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		g.files[name] = true
		if source, side := strings.CutSuffix(name, bake.MetaExt); side {
			if _, ok := byPath[source]; !ok {
				problem(name, "missing source "+source)
			}
			return nil
		}
		if !valid(name) {
			return nil
		}
		item, tracked := byPath[name]
		if !tracked {
			if !sourceDoc(name) && importer(name) == nil && path.Ext(name) != ".bin" {
				return nil
			}
			item.Path = name
		}
		g.Items = append(g.Items, item)
		if tracked && strings.EqualFold(path.Ext(name), ".vdb") {
			m, err := meta(root, name)
			if err != nil {
				return err
			}
			frames, err := bake.VDBFrames(name, m.Settings)
			if err != nil {
				unreadable(name, err)
			}
			for i, f := range frames {
				links = append(links, Binding{From: name, Field: fmt.Sprintf("frame[%d]", i+1), Target: f, form: true})
			}
		}
		if !sourceDoc(name) {
			return nil
		}
		f, err := c.doc(root, types, name)
		if err != nil {
			unreadable(name, err)
			return nil
		}
		g.hashes[name] = f.sum
		links = append(links, f.links...)
		if f.err != nil {
			unreadable(name, f.err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	links = forms(links, g.files)
	// A scene can use a mesh, material or texture inside a source, with no
	// sidecar of its own. Dry-import only while a reference needs an owner.
	homeless := func(l Binding) bool { return !l.GUID.IsZero() && owners[l.GUID] == "" }
	if slices.ContainsFunc(links, homeless) {
		for _, m := range list {
			if !hasParts(m.Path) || !character.IsSource(m.Path) && !slices.ContainsFunc(links, homeless) {
				continue
			}
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			sub, broken, err := c.parts(ctx, root, m.Path)
			if broken {
				unreadable(m.Path, err)
				continue
			}
			if err != nil {
				return nil, err
			}
			for _, id := range sub {
				if old := owners[id]; old != "" && old != m.Path {
					return nil, fmt.Errorf("duplicate asset %s in %s and %s", id, old, m.Path)
				}
				owners[id] = m.Path
			}
		}
	}
	slices.SortFunc(links, linkOrder)
	nodes := map[string]map[string]bool{}
	for _, l := range links {
		if !l.GUID.IsZero() {
			l.Target = owners[l.GUID]
		}
		g.Direct[l.From] = append(g.Direct[l.From], l)
		if l.Target == "" {
			problem(l.From, l.Field+": missing asset "+l.GUID.String())
			continue
		}
		if !g.files[l.Target] {
			problem(l.From, l.Field+": missing file "+l.Target)
		} else if l.Node != "" {
			if nodes[l.Target] == nil {
				names, err := c.nodes(root, l.Target)
				if err != nil {
					unreadable(l.Target, err)
				}
				nodes[l.Target] = names
			}
			if !nodes[l.Target][l.Node] {
				problem(l.From, l.Field+": missing part "+l.Target+"#"+l.Node)
			}
		}
		g.Consumers[l.Target] = append(g.Consumers[l.Target], l)
	}
	for _, item := range g.Items {
		if len(g.Consumers[item.Path]) == 0 && item.Path != projectcfg.SettingsFile {
			g.Orphans = append(g.Orphans, item.Path)
		}
	}
	return g, ctx.Err()
}

// hasParts reports whether a source can bake more assets than the one that has
// the GUID of its sidecar.
func hasParts(name string) bool {
	imp := importer(name)
	return imp != nil && (imp.Name() == (bake.GLTFImporter{}).Name() || imp.Name() == (bake.MaterialXImporter{}).Name())
}

// parts imports a source as the baker of its asset folder does.
func parts(ctx context.Context, root *os.Root, name string, side *bake.Meta, data []byte) ([]bake.Output, error) {
	if rel, ok := strings.CutPrefix(name, "assets/"); ok {
		dir, err := root.OpenRoot("assets")
		if err != nil {
			return nil, err
		}
		defer dir.Close()
		return decode(ctx, dir, importer(name), rel, side, data)
	}
	return decode(ctx, root, importer(name), name, side, data)
}

// forms leaves out the widgets of screens that are not other screens of the
// project: those of the toolkit, and those that only the game knows. It also
// leaves out the optional files that the project does not have.
func forms(links []Binding, files map[string]bool) []Binding {
	var lib *screen.Library
	// A form comes before a look with its name, but after a widget.
	stock := func(name string) bool {
		if lib == nil {
			lib = screen.NewLibrary()
		}
		t := lib.Type(name)
		return t != nil && !t.IsLook()
	}
	return slices.DeleteFunc(links, func(l Binding) bool {
		if !l.form {
			return l.optional && !files[l.Target] || l.widget != "" && stock(l.widget)
		}
		return !files[l.Target] || l.Target == l.From || stock(strings.TrimSuffix(path.Base(l.Target), screen.Ext))
	})
}

// Character presets name mesh nodes, so a present file can still contain
// a broken part reference. No mesh buffers need to be imported to check it.
func modelNodes(root *os.Root, name string) (map[string]bool, error) {
	data, err := read(root, name, assets.DefaultLimits().MaxFileBytes)
	if err != nil {
		return nil, err
	}
	if strings.EqualFold(path.Ext(name), ".glb") {
		data, err = glbJSON(data)
		if err != nil {
			return nil, err
		}
	}
	var model struct {
		Nodes []struct {
			Name string `json:"name"`
			Mesh *int   `json:"mesh"`
		} `json:"nodes"`
	}
	if err := json.Unmarshal(data, &model); err != nil {
		return nil, err
	}
	names := map[string]bool{}
	for _, n := range model.Nodes {
		if n.Mesh != nil {
			names[n.Name] = true
		}
	}
	return names, nil
}
