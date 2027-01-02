package link

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Command converts files by running a program once for each.
type Command struct {
	Tool string `json:"name"` // as Name
	// From is the extensions it converts and To the one it writes.
	From []string `json:"from"`
	To   string   `json:"to"`
	// Args is the program and its arguments. {in} and {out} stand for the
	// two files. No shell reads them.
	Args []string `json:"command"`
}

// Name implements [Tool].
func (c *Command) Name() string { return c.Tool }

// Extensions implements [Tool].
func (c *Command) Extensions() []string { return c.From }

// Output implements [Tool].
func (c *Command) Output() string { return c.To }

// Close implements [Tool].
func (*Command) Close() error { return nil }

// Convert implements [Tool].
func (c *Command) Convert(ctx context.Context, in, out string) (Report, error) {
	return Report{}, replace(out, func(temp string) error {
		args := slices.Clone(c.Args)
		for i := range args[1:] {
			args[i+1] = strings.NewReplacer("{in}", in, "{out}", temp).Replace(args[i+1])
		}
		if err := run(ctx, args[0], args[1:]...); err != nil {
			return err
		}
		if _, err := os.Stat(temp); errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("%s wrote no file", c.Tool)
		}
		return nil
	})
}

func (c *Command) check() error {
	ext := func(e string) bool {
		return len(e) > 1 && e[0] == '.' && e == strings.ToLower(e) && !strings.ContainsAny(e, `/\`)
	}
	uses := func(v string) bool {
		return len(c.Args) > 1 && slices.ContainsFunc(c.Args[1:], func(a string) bool { return strings.Contains(a, v) })
	}
	switch {
	case c.Tool == "":
		return fmt.Errorf("a tool has no name")
	case len(c.From) == 0 || slices.ContainsFunc(c.From, func(e string) bool { return !ext(e) }):
		return fmt.Errorf("tool %q: from needs lower-case extensions such as \".hip\"", c.Tool)
	case !ext(c.To) || slices.Contains(c.From, c.To):
		return fmt.Errorf("tool %q: to needs one other lower-case extension such as \".glb\"", c.Tool)
	case !uses("{in}") || !uses("{out}"):
		return fmt.Errorf("tool %q: command needs a program and arguments with {in} and {out}", c.Tool)
	}
	return nil
}

// Inkscape draws .svg files as .png, at dpi pixels per inch. An SVG without
// units is one to one at 96, which 0 means.
func Inkscape(program string, dpi int) *Command {
	return &Command{Tool: "inkscape", From: []string{".svg"}, To: ".png", Args: []string{
		cmp.Or(program, "inkscape"), "--export-type=png", "--export-dpi=" + strconv.Itoa(cmp.Or(dpi, 96)), "--export-filename={out}", "{in}",
	}}
}

// FFmpeg decodes compressed audio to 16-bit .wav files.
func FFmpeg(program string) *Command {
	return &Command{Tool: "ffmpeg", From: []string{".flac", ".mp3", ".m4a", ".opus", ".aif", ".aiff"}, To: ".wav", Args: []string{
		cmp.Or(program, "ffmpeg"), "-nostdin", "-v", "error", "-y", "-i", "{in}", "-vn", "-map_metadata", "-1",
		"-fflags", "+bitexact", "-flags:a", "+bitexact", "-c:a", "pcm_s16le", "{out}",
	}}
}

// Tools returns every tool of this package with its default program. A
// program need not be installed until a file wants it.
func Tools() []Tool {
	tools := []Tool{&Blender{}, Inkscape("", 0), FFmpeg("")}
	program, err := exec.LookPath("trogon-author")
	if err != nil {
		return tools
	}
	convert := func(kind, to string, from ...string) *Command {
		return &Command{Tool: "trogon-" + kind, From: from, To: to, Args: []string{program, "{in}", "{out}"}}
	}
	native := []Tool{convert("audio", ".wav", ".mp3", ".flac"), convert("svg", ".png", ".svg")}
	// A deliberate opt-in for bare geometry. Keep full Blender conversions
	// (materials, animation and object transforms) as the normal path.
	if os.Getenv("TROGON_STATIC_MESHES") == "1" {
		native = append(native, convert("mesh", ".glb", ".obj", ".fbx"))
	}
	return append(native, tools...)
}

// ReadTools reads more tools from a JSON file:
//
//	{"tools": [{
//	  "name": "houdini", "from": [".hip"], "to": ".glb",
//	  "command": ["hython", "export.py", "{in}", "{out}"]
//	}]}
//
// A file that names a program runs it: read only files you trust. Put them
// before [Tools] in a [Config] to replace one for an extension.
func ReadTools(file string) ([]Tool, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var v struct {
		Tools []*Command `json:"tools"`
	}
	if err := json.Unmarshal(data, &v, json.RejectUnknownMembers(true)); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	out := make([]Tool, len(v.Tools))
	for i, c := range v.Tools {
		if c == nil {
			return nil, fmt.Errorf("%s: tool %d is null", file, i)
		}
		if err := c.check(); err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		out[i] = c
	}
	return out, nil
}

func run(ctx context.Context, program string, args ...string) error {
	var t tail
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Stdout, cmd.Stderr = &t, &t
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("%s: %w%s", filepath.Base(program), err, t.String())
	}
	return nil
}
