// Command uiscreen edits, checks and shows the screen files of any program
// that uses package screen.
//
//	uiscreen edit settings.screen          open the visual editor; creates the file if it is missing
//	uiscreen check [-json] presentation/ui/...          report mistakes and what does not fit
//	uiscreen draw -o out.png menu.screen   draw a screen as a picture
//	uiscreen fmt ui/*.screen               format files in place
//	uiscreen docs                          print the reference of the format
//	uiscreen run ./mygame [arguments]      run a program, and build it again while it runs
//
// It does not know the program's values, so it shows their names instead.
// With -game, files can use the forms of package screen/game.
//
// A program shows changes of screen files itself, with Watch. For its Go code,
// run builds it when a file that it is made of is saved, also one of another
// module in go.work. With package hot, the new program goes on where the old
// one is, and the old one ends when the new one has drawn. If the new one does
// not build, the old one goes on.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image/png"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	gogpu "github.com/trogonengine/platform"

	_ "github.com/trogonengine/canvas/gpu" // draws on the GPU

	"github.com/trogonengine/trogon/presentation/ui/app"
	"github.com/trogonengine/trogon/presentation/ui/desktop"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/screen/designer"
	"github.com/trogonengine/trogon/presentation/ui/screen/game"
	"github.com/trogonengine/trogon/presentation/ui/theme/material3"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "uiscreen:", err)
		os.Exit(1)
	}
}

const usage = "usage: uiscreen edit|check|draw|fmt|docs|run [flags] files"

func run(args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	size := flags.String("size", "1280x720", "size of the window that the screen is for")
	forms := flags.Bool("game", false, "let screens use the forms for games, such as Meter and PauseMenu")
	switch cmd := args[0]; cmd {
	case "docs":
		_, err := io.WriteString(out, screen.NewLibrary().Reference())
		return err
	case "run":
		if len(args) < 2 {
			return errors.New("run needs a package, such as ./mygame")
		}
		return runProgram(args[1], args[2:], out)
	case "fmt":
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		return each(flags.Args(), format)
	case "check":
		asJSON := flags.Bool("json", false, "print one JSON object per problem")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		return check(flags.Args(), *size, *forms, *asJSON, out)
	case "draw":
		to := flags.String("o", "screen.png", "picture to write")
		scale := flags.Float64("scale", 1, "pixels for each pixel of the layout")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if flags.NArg() != 1 {
			return errors.New("draw needs one file")
		}
		return draw(flags.Arg(0), *size, *forms, *to, float32(*scale))
	case "edit":
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if flags.NArg() != 1 {
			return errors.New("edit needs one file")
		}
		return edit(flags.Arg(0), *size, *forms)
	}
	return errors.New(usage)
}

func parseSize(s string) (geometry.Size, error) {
	var w, h int
	if _, err := fmt.Sscanf(s, "%dx%d", &w, &h); err != nil || w < 1 || h < 1 || w > 16384 || h > 16384 {
		return geometry.Size{}, fmt.Errorf("%q is not a size such as 1280x720", s)
	}
	return geometry.Sz(float32(w), float32(h)), nil
}

// each calls fn for files, and for all screen files in folders.
func each(names []string, fn func(name string) error) error {
	if len(names) == 0 {
		names = []string{"."}
	}
	var errs []error
	for _, name := range names {
		name = strings.TrimSuffix(name, "...")
		if name == "" {
			name = "."
		}
		errs = append(errs, filepath.WalkDir(name, func(path string, d fs.DirEntry, err error) error { //nolint:gosec // the user names the file
			if err != nil || d.IsDir() || path != name && filepath.Ext(path) != screen.Ext {
				return err
			}
			errs = append(errs, fn(path))
			return nil
		}))
	}
	return errors.Join(errs...)
}

func format(name string) error {
	src, err := os.ReadFile(name) //nolint:gosec // the user names the file
	if err != nil {
		return err
	}
	f, err := screen.Parse(name, string(src))
	if err != nil {
		return err
	}
	if text := screen.Format(f); text != string(src) {
		return replace(name, text)
	}
	return nil
}

// replace writes a file so that a crash leaves the old one or the new one.
func replace(name, text string) error {
	mode := fs.FileMode(0o644)
	if info, err := os.Stat(name); err == nil { //nolint:gosec // the user names the file
		mode = info.Mode().Perm()
	}
	f, err := os.CreateTemp(filepath.Dir(name), ".uiscreen-*")
	if err != nil {
		return err
	}
	_, err = f.WriteString(text)
	err = errors.Join(err, f.Chmod(mode), f.Sync(), f.Close())
	if err == nil {
		err = os.Rename(f.Name(), name) //nolint:gosec // the user names the file
	}
	if err != nil {
		_ = os.Remove(f.Name()) //nolint:gosec // the user names the file
	}
	return err
}

// problem is a line of "check -json".
type problem struct {
	File    string `json:"file"`
	Line    int    `json:"line"`
	Column  int    `json:"column"`
	Kind    string `json:"kind"` // "mistake" or "layout"
	Message string `json:"message"`
}

func check(names []string, size string, forms, asJSON bool, out io.Writer) error { //nolint:gocognit // the steps belong together
	window, err := parseSize(size)
	if err != nil {
		return err
	}
	count := 0
	seen := map[problem]bool{}
	report := func(p problem) error {
		if seen[p] {
			return nil // a form that several screens use
		}
		seen[p] = true
		count++
		if asJSON {
			return json.NewEncoder(out).Encode(p)
		}
		_, err := fmt.Fprintf(out, "%s:%d:%d: %s\n", p.File, p.Line, p.Column, p.Message)
		return err
	}
	err = each(names, func(name string) error {
		ed, err := open(name, forms)
		if err != nil {
			return err
		}
		ed.SetSize(window)
		known := map[screen.Pos]string{}
		if all := screen.Errors(nil); errors.As(ed.Err(), &all) {
			for _, e := range all {
				if err := report(problem{filepath.Join(filepath.Dir(name), e.File), e.Pos.Line, e.Pos.Column, "mistake", e.Msg}); err != nil {
					return err
				}
			}
		} else if one := (*screen.Error)(nil); errors.As(ed.Err(), &one) {
			return report(problem{name, one.Pos.Line, one.Pos.Column, "mistake", one.Msg})
		} else if ed.Err() != nil {
			return ed.Err()
		}
		for i, size := range ed.Sizes() {
			at := ""
			if i > 0 { // where a when block changes the layout
				ed.SetSize(size)
				at = fmt.Sprintf(" at %v x %v", size.Width, size.Height)
			}
			for _, p := range ed.Problems() {
				text := p.Node.Type + " " + p.Text
				if known[p.Node.Pos] == text {
					continue
				}
				known[p.Node.Pos] = text
				if err := report(problem{name, p.Node.Pos.Line, p.Node.Pos.Column, "layout", text + at}); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err == nil && count > 0 {
		err = fmt.Errorf("%d problems", count)
	}
	return err
}

func open(name string, forms bool) (*designer.Editor, error) {
	return designer.Open(filepath.Base(name), options(name, forms))
}

func options(name string, forms bool) screen.Options {
	files := os.DirFS(filepath.Dir(name))
	if forms {
		return screen.Options{Files: game.Files(files), Look: game.Look()}
	}
	return screen.Options{Files: files}
}

func draw(name, size string, forms bool, to string, scale float32) error {
	window, err := parseSize(size)
	if err != nil {
		return err
	}
	if scale <= 0 || scale > 8 {
		return errors.New("the scale must be from 0 to 8")
	}
	ed, err := open(name, forms)
	if err != nil {
		return err
	}
	if ed.Err() != nil {
		return ed.Err()
	}
	ed.SetSize(window)
	f, err := os.Create(to) //nolint:gosec // the user names the file
	if err != nil {
		return err
	}
	return errors.Join(png.Encode(f, ed.Picture(scale)), f.Close())
}

func edit(name, size string, forms bool) error {
	window, err := parseSize(size)
	if err != nil {
		return err
	}
	ed, err := open(name, forms)
	if errors.Is(err, fs.ErrNotExist) {
		ed, err = designer.NewEditor(filepath.Base(name), "", options(name, forms)), nil
	}
	if err != nil {
		return err
	}
	ed.SetSize(window)
	ed.WriteFile = designer.Folder(filepath.Dir(name))
	save := saver(ed, name)

	win := gogpu.NewApp(gogpu.DefaultConfig().WithTitle(filepath.Base(name)+" - Screen editor").WithSize(1440, 900))
	ui := app.New(app.WithWindowProvider(win), app.WithPlatformProvider(win), app.WithEventSource(win.EventSource()),
		app.WithTheme(material3.NewDark(widget.Hex(0x6750A4)).AsTheme()))
	ui.SetRoot(designer.New(ed, designer.Style{}, save).Watch(300 * time.Millisecond))
	return desktop.Run(win, ui)
}

// saver returns what the save button does. If somebody else has changed the
// file, the first time only says so.
func saver(ed *designer.Editor, name string) func() {
	last, warned := ed.SavedText(), ""
	return func() {
		if ed.WriteLook() != nil { // it says why
			return
		}
		src, err := os.ReadFile(name) //nolint:gosec // the user names the file
		disk := string(src)
		switch {
		case err != nil && !errors.Is(err, fs.ErrNotExist):
			ed.Say(err.Error())
			return
		case err == nil && disk != last && disk != ed.SavedText() && disk != warned:
			warned = disk
			ed.Say("The file has changed on the disk. Save again to replace it.")
			return
		}
		text := ed.Text()
		if err := replace(name, text); err != nil {
			ed.Say(err.Error())
			return
		}
		last = text
		ed.Saved(text)
	}
}
