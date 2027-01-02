package studio

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/draw"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/authoring/editor/design/uiscreen/desk"
	"github.com/trogonengine/trogon/authoring/editor/gameui"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// The lists that UI Design offers beside a property: pictures of the project,
// what a button does, and the colours that have a name.

func (e *studio) choosePick(k desk.Pick, at image.Point) {
	set := func(v string) {
		if err := k.Set(v); err != nil {
			e.fail(err)
		}
		e.design.touched()
	}
	switch k.Kind {
	case desk.PickPicture:
		e.choosePicture(k.Value, at, set)
	case desk.PickAction:
		e.chooseAction(k.Value, at, set)
	case desk.PickColor:
		e.chooseNamed(k.Value, at, set)
	}
}

// Actions.

func (e *studio) chooseAction(now string, at image.Point, set func(string)) {
	l := &listBox{hint: "Search or type a name", none: "Letters, digits and dots, such as shop.buy", last: true}
	seen := map[string]bool{}
	add := func(icon, label, note, action string) {
		seen[action] = true
		l.items = append(l.items, listItem{icon: icon, label: label, note: note, words: action, on: action == now, do: func() { set(action) }})
	}
	add("minus", "Nothing", "", "")
	add("undo", "Go back", "Closes this screen", gameui.ActionBack)
	add("play", "Start the game", "The first scene", gameui.ActionPlay)
	add("play", "Go on playing", "Closes all screens", gameui.ActionResume)
	add("close", "Quit the game", "", gameui.ActionQuit)
	screens, err := e.projectFiles(screen.Ext)
	if err != nil {
		e.fail(err)
	}
	here := e.screenFolder()
	for _, f := range screens {
		// A game shows the screens of one folder.
		if a, ok := gameui.OpenAction(f); path.Dir(f) == here && ok && !isPart(f) {
			add("screen", "Open "+gameui.ScreenName(f), "Screen", a)
		}
	}
	scenes, _, err := project.SceneFiles(e.root)
	if err != nil {
		e.fail(err)
	}
	actions := gameui.SceneActions(scenes)
	for _, a := range slices.Sorted(maps.Keys(actions)) {
		add("scene-file", "Start "+strings.TrimSuffix(path.Base(actions[a]), ".scene"), "Scene", a)
	}
	for _, a := range e.usedActions(screens) {
		if !seen[a] {
			add("text", a, "Your program", a)
		}
	}
	if now != "" && !seen[now] {
		add("text", now, "Your program", now)
	}
	l.typed = func(text string) (listItem, bool) {
		if !gameui.IsAction(text) || seen[text] {
			return listItem{}, false
		}
		return listItem{icon: "text", label: text, note: "Your program", do: func() { set(text) }}, true
	}
	l.index = max(0, slices.IndexFunc(l.items, func(it listItem) bool { return it.on }))
	e.showBody("When clicked", at, l)
}

// isPart reports whether a screen file is a part of others: their names start
// with a capital letter.
func isPart(file string) bool {
	n := path.Base(file)
	return n[0] >= 'A' && n[0] <= 'Z'
}

// eachScreen reads the screens of the project, the open one as it is now.
func (e *studio) eachScreen(names []string, do func(name string, f *screen.File)) {
	files, open := os.DirFS(e.root), ""
	if e.design.s != nil {
		open = strings.ReplaceAll(e.design.s.Path(), "\\", "/")
		if f := e.design.s.File(); f != nil {
			do(open, f)
		}
	}
	for _, name := range names {
		if name == open {
			continue
		}
		data, err := fs.ReadFile(files, name)
		if err != nil {
			continue // it may just have gone
		}
		if f, err := screen.Parse(name, string(data)); err == nil {
			do(name, f)
		}
	}
}

func (e *studio) usedActions(names []string) []string {
	all := map[string]bool{}
	e.eachScreen(names, func(_ string, f *screen.File) {
		f.Root.Walk(func(n *screen.Node) bool {
			if n.Type == "Button" {
				if v := n.Get("action"); v.Kind == screen.Name {
					all[v.Text] = true
				}
			}
			return true
		})
	})
	return slices.Sorted(maps.Keys(all))
}

// Colours.

func (e *studio) chooseNamed(now string, at image.Point, set func(string)) {
	l := &listBox{hint: "Search or type #RRGGBB", none: "No colour by that name"}
	l.items = append(l.items, listItem{icon: "minus", label: "None", on: now == "", do: func() { set("") }})
	own := gameui.Theme{}
	if t, err := gameui.ReadTheme(os.DirFS(e.root)); err == nil {
		own = t
	}
	look := e.design.s.Options().Look
	add := func(name, note string) {
		l.items = append(l.items, listItem{label: name, note: note, on: now == name, swatch: true, ink: inkOf(look.Colors[name]), do: func() { set(name) }})
	}
	for _, name := range slices.Sorted(maps.Keys(own.Colors)) {
		add(name, own.Colors[name])
	}
	for _, name := range slices.Sorted(maps.Keys(look.Colors)) {
		if _, ok := own.Colors[name]; !ok {
			add(name, "")
		}
	}
	if strings.HasPrefix(now, "#") {
		if c, ok := look.Color(screen.StringValue(now)); ok {
			l.items = append(l.items, listItem{label: now, on: true, swatch: true, ink: inkOf(c), do: func() { set(now) }})
		}
	}
	l.items = append(l.items, listItem{icon: "add", label: "New named colour", words: "add theme", do: func() { e.askThemeName(false) }})
	l.typed = func(text string) (listItem, bool) {
		if len(text) == 6 && !strings.HasPrefix(text, "#") {
			text = "#" + text
		}
		c, ok := look.Color(screen.StringValue(text))
		if !ok || !strings.HasPrefix(text, "#") {
			return listItem{}, false
		}
		return listItem{label: text, swatch: true, ink: inkOf(c), do: func() { set(text) }}, true
	}
	l.index = max(0, slices.IndexFunc(l.items, func(it listItem) bool { return it.on }))
	l.top = max(0, l.index-listRows+1)
	e.showBody("Colour", at, l)
}

func inkOf(c widget.Color) uint32 {
	part := func(x float32) uint32 { return uint32(max(0, min(1, x))*255 + .5) }
	return part(c.R)<<16 | part(c.G)<<8 | part(c.B)
}

// Pictures.

const (
	pictureCell  = 92
	pictureName  = 18
	pictureCols  = 4
	pictureRows  = 3
	mostPictures = 500
	mostBytes    = 32 << 20 // of one picture that is drawn small
)

type picturePicker struct {
	search lineEdit
	files  []string // of the project
	here   string   // the folder of the screen
	now    string
	set    func(string)
	index  int // of what is shown
	top    int // in rows
	thumbs map[string]*image.RGBA
	drawn  chan pictureThumb
	stop   context.CancelFunc
}

type pictureThumb struct {
	file string
	img  *image.RGBA // nil if it cannot be read
}

func isPicture(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".png", ".jpg", ".jpeg":
		return true
	}
	return false
}

// pictureFiles lists the pictures of the project, those a screen in folder can
// use at once first.
func (e *studio) pictureFiles(folder string) ([]string, error) {
	var near, far []string
	err := fs.WalkDir(os.DirFS(e.root), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil //nolint:nilerr // a folder that cannot be read has no pictures to show
		}
		if d.IsDir() {
			if name != "." && (strings.HasPrefix(d.Name(), ".") || d.Name() == "build" || d.Name() == "node_modules") {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || !isPicture(name) {
			return nil
		}
		if inFolder(name, folder) {
			near = append(near, name)
		} else {
			far = append(far, name)
		}
		if len(near)+len(far) >= mostPictures {
			return fs.SkipAll
		}
		return nil
	})
	return append(near, far...), err
}

func inFolder(name, folder string) bool { return folder == "." || strings.HasPrefix(name, folder+"/") }

func (e *studio) choosePicture(now string, at image.Point, set func(string)) {
	b := &picturePicker{here: e.screenFolder(), now: now, set: set, thumbs: map[string]*image.RGBA{}}
	files, err := e.pictureFiles(b.here)
	if err != nil {
		e.fail(err)
	}
	b.files = files
	if i := slices.Index(files, path.Join(b.here, now)); i >= 0 {
		b.index = i
	}
	b.drawn = make(chan pictureThumb, len(files))
	ctx, stop := context.WithCancel(context.Background())
	b.stop = stop
	root := e.root
	go func() {
		defer close(b.drawn)
		files := os.DirFS(root)
		for _, name := range b.files {
			if ctx.Err() != nil {
				return
			}
			img, _ := smallPicture(files, name) // a broken one shows its name
			b.drawn <- pictureThumb{name, img}
		}
	}()
	e.showBody("Pictures", at, b)
}

// smallPicture reads a picture and fits it into a cell.
func smallPicture(files fs.FS, name string) (*image.RGBA, error) {
	f, err := files.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, mostBytes+1))
	if err != nil {
		return nil, err
	}
	c, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if len(data) > mostBytes || c.Width < 1 || c.Height < 1 || c.Width*c.Height > 64<<20 {
		return nil, errors.New("the picture is too large to show")
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	b := src.Bounds()
	rgba := image.NewRGBA(image.Rectangle{Max: b.Size()})
	draw.Draw(rgba, rgba.Rect, src, b.Min, draw.Src)
	const most = 2 * (pictureCell - 8) // sharp on a dense display
	k := min(1, most/float64(max(b.Dx(), b.Dy())))
	return scaleImage(rgba, image.Pt(max(1, int(float64(b.Dx())*k)), max(1, int(float64(b.Dy())*k)))), nil
}

func (b *picturePicker) shown() []string {
	want := strings.Fields(strings.ToLower(b.search.text))
	return slices.DeleteFunc(slices.Clone(b.files), func(name string) bool {
		return slices.ContainsFunc(want, func(w string) bool { return !strings.Contains(strings.ToLower(name), w) })
	})
}

// poll takes the pictures that are ready.
func (b *picturePicker) poll(e *studio) {
	for b.drawn != nil {
		select {
		case t, ok := <-b.drawn:
			if !ok {
				b.drawn = nil
			} else {
				b.thumbs[t.file] = t.img
			}
			e.painted = image.Point{}
		default:
			return
		}
	}
}

func (b *picturePicker) leave(*studio) { b.stop() }

func (b *picturePicker) text(e *studio, r rune) {
	if err := b.search.insert(string(r), 60); err != nil {
		e.fail(err)
	}
	b.index, b.top = 0, 0
}

func (b *picturePicker) scroll(by int) {
	if by != 0 {
		b.top += by / max(1, max(by, -by))
	}
}

func (b *picturePicker) key(e *studio, key platform.Key, ctrl bool) {
	all := b.shown()
	step := map[platform.Key]int{platform.KeyLeft: -1, platform.KeyRight: 1, platform.KeyUp: -pictureCols, platform.KeyDown: pictureCols, platform.KeyTab: 1}[key]
	switch {
	case key == platform.KeyEnter || key == platform.KeyNumpadEnter:
		if b.index < len(all) {
			b.take(e, all[b.index])
		}
	case step != 0:
		if n := b.index + step; n >= 0 && n < len(all) {
			b.index = n
		}
		row := b.index / pictureCols
		b.top = max(row-pictureRows+1, min(b.top, row))
	default:
		was := b.search.text
		if _, err := e.lineKey(&b.search, key, ctrl, 60); err != nil {
			e.fail(err)
		}
		if b.search.text != was {
			b.index, b.top = 0, 0
		}
	}
}

// take gives the picture to the widget. A screen finds pictures in its own
// folder, so one from elsewhere is copied there.
func (b *picturePicker) take(e *studio, name string) {
	b.stop()
	e.closeMenu()
	if !inFolder(name, b.here) {
		to, copied, err := copyBeside(e.root, name, b.here)
		if err != nil {
			e.fail(err)
			return
		}
		if copied {
			e.status = "Copied the picture beside the screen    /    " + to
			e.rereadAssets()
		}
		name = to
	}
	b.set(strings.TrimPrefix(name, b.here+"/"))
	e.redraw()
}

// copyBeside copies a file of the project into a folder of it, under a free
// name. A file that is the same already serves too.
func copyBeside(root, name, folder string) (to string, copied bool, err error) {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return "", false, err
	}
	defer dir.Close()
	data, err := dir.ReadFile(name)
	if err != nil {
		return "", false, err
	}
	ext := path.Ext(name)
	base := strings.TrimSuffix(path.Base(name), ext)
	for i := 1; ; i++ {
		to = path.Join(folder, base+ext)
		if i > 1 {
			to = path.Join(folder, fmt.Sprintf("%s-%d%s", base, i, ext))
		}
		f, err := dir.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, fs.ErrExist) {
			if have, err := dir.ReadFile(to); err == nil && bytes.Equal(have, data) {
				return to, false, nil
			}
			continue
		}
		if err != nil {
			return "", false, err
		}
		_, err = f.Write(data)
		if err = errors.Join(err, f.Close()); err != nil {
			err = errors.Join(err, dir.Remove(to))
		}
		return to, true, err
	}
}

func (b *picturePicker) paint(e *studio, p painter, m *popup) {
	rows := min(pictureRows, max(1, (p.size.Y-140)/(pictureCell+pictureName)))
	r := p.sheet(m, image.Pt(pictureCols*pictureCell+8, ctlH+8+rows*(pictureCell+pictureName)+20))
	field := image.Rect(r.Min.X, r.Min.Y, r.Max.X-8, r.Min.Y+ctlH)
	in := p.well(field, true)
	p.icon("search", in.Min.X+5, (field.Min.Y+field.Max.Y)/2, 13, theme.Quiet)
	in.Min.X += 18
	if b.search.text == "" {
		p.text(in, "Search", theme.Small, theme.Quiet, false)
	} else {
		p.line(in, &b.search)
	}
	p.register(field, button{name: "Search", role: "searchbox", field: "menu/search", editing: true, do: func() {}})
	all := b.shown()
	y0 := field.Max.Y + 8
	foot := image.Rect(r.Min.X, r.Max.Y-18, r.Max.X, r.Max.Y)
	if len(all) == 0 {
		say := "No picture by that name"
		if len(b.files) == 0 {
			say = "The project has no PNG or JPEG pictures yet. Drop one on the window to add it"
		}
		p.paragraph(r.Min.X, r.Max.X-8, y0, say, theme.Quiet, 3)
		return
	}
	lines := (len(all) + pictureCols - 1) / pictureCols
	b.top = max(0, min(b.top, lines-rows))
	b.index = min(b.index, len(all)-1)
	for i := b.top * pictureCols; i < min(len(all), (b.top+rows)*pictureCols); i++ {
		name := all[i]
		x, y := r.Min.X+(i%pictureCols)*pictureCell, y0+(i/pictureCols-b.top)*(pictureCell+pictureName)
		cell := image.Rect(x, y, x+pictureCell-4, y+pictureCell+pictureName-4)
		edge := uint32(theme.Seam)
		switch {
		case i == b.index:
			edge = theme.Jade
		case p.over(cell):
			edge = theme.Bevel
		}
		p.box(cell, 4, theme.Coal, edge)
		box := image.Rect(cell.Min.X+4, cell.Min.Y+4, cell.Max.X-4, cell.Max.Y-pictureName)
		if img := b.thumbs[name]; img != nil {
			size := img.Rect.Size()
			k := min(1, float64(box.Dx())/float64(size.X), float64(box.Dy())/float64(size.Y))
			w, h := max(1, int(float64(size.X)*k)), max(1, int(float64(size.Y)*k))
			at := image.Rect(0, 0, w, h).Add(box.Min).Add(image.Pt((box.Dx()-w)/2, (box.Dy()-h)/2))
			p.picture(at, scaleImage(img, p.px(at).Size()))
		} else {
			p.icon("tile", (box.Min.X+box.Max.X)/2, (box.Min.Y+box.Max.Y)/2, 20, theme.Quiet)
		}
		ink := uint32(theme.Soft)
		if path.Join(b.here, b.now) == name {
			ink = theme.Jade
		}
		p.own().text(image.Rect(cell.Min.X+5, cell.Max.Y-pictureName, cell.Max.X-3, cell.Max.Y), path.Base(name), theme.Caption, ink, false)
		p.register(cell, button{name: path.Base(name), role: "option", value: path.Dir(name), field: "menu/picture/" + name, do: func() { b.take(e, name) }})
	}
	p.scroll(r.Max.X+6, y0, foot.Min.Y-2, b.top, rows, lines)
	note := all[b.index]
	if !inFolder(note, b.here) {
		p.text(foot, "Copied beside the screen when you choose it", theme.Caption, theme.Quiet, false)
	} else {
		p.own().text(foot, note, theme.Caption, theme.Quiet, false)
	}
}
