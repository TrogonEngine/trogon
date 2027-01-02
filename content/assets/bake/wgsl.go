package bake

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// IncludeError reports a bad #include, at the file and line that holds it.
type IncludeError struct {
	File string
	Line int
	Msg  string
	Err  error
}

func (e *IncludeError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s:%d: %s: %v", e.File, e.Line, e.Msg, e.Err)
	}
	return fmt.Sprintf("%s:%d: %s", e.File, e.Line, e.Msg)
}

func (e *IncludeError) Unwrap() error { return e.Err }

// ExpandIncludes expands the #include directives of the WGSL file at
// asset-root path name (§6 shader hot reload: #include preprocessing).
//
//	#include "lighting.wgsl"        // relative to this file's directory
//	#include "/shaders/common.wgsl" // relative to the asset root
//
// The directive line is replaced by the included file, expanded in turn.
// A file is included at most once per shader: a second #include of it
// expands to nothing, so shared headers need no guards. A file that
// includes itself, directly or through others, is an error naming the
// chain. Feature-key directives (#ifdef and the rest) pass through for the
// renderer's variant preprocessor.
//
// read returns a file's bytes; the importer passes ImportContext.ReadFile
// so every include becomes a bake dependency.
func ExpandIncludes(name string, src []byte, read func(p string) ([]byte, error), lim assets.Limits) (*assets.Shader, error) {
	x := &expander{read: read, lim: lim, done: map[string]bool{}}
	x.sh.Name = name
	if err := x.file(name, src); err != nil {
		return nil, err
	}
	x.sh.Source = x.out.String()
	return &x.sh, nil
}

type expander struct {
	read  func(string) ([]byte, error)
	lim   assets.Limits
	sh    assets.Shader
	out   strings.Builder
	stack []string
	done  map[string]bool
}

func (x *expander) file(name string, src []byte) error {
	if len(src) > x.lim.MaxStringBytes {
		return fmt.Errorf("%w: %s is %d bytes", assets.ErrLimit, name, len(src))
	}
	x.stack = append(x.stack, name)
	defer func() { x.stack = x.stack[:len(x.stack)-1] }()
	x.done[name] = true
	idx := uint32(len(x.sh.Files))
	x.sh.Files = append(x.sh.Files, name)
	text := strings.ReplaceAll(string(src), "\r\n", "\n")
	n := 0
	for line := range strings.Lines(text) {
		n++
		body := strings.TrimSuffix(line, "\n")
		trimmed := strings.TrimSpace(body)
		if rest, ok := strings.CutPrefix(trimmed, "#include"); ok && (rest == "" || rest[0] == ' ' || rest[0] == '\t' || rest[0] == '"') {
			if err := x.include(name, n, strings.TrimSpace(rest)); err != nil {
				return err
			}
			continue
		}
		if len(x.sh.Lines) >= x.lim.MaxShaderLines {
			return fmt.Errorf("%w: expanded shader %s has over %d lines", assets.ErrLimit, x.sh.Name, x.lim.MaxShaderLines)
		}
		x.out.WriteString(body)
		x.out.WriteByte('\n')
		x.sh.Lines = append(x.sh.Lines, assets.LineOrigin{File: idx, Line: uint32(n)})
	}
	return nil
}

func (x *expander) include(from string, line int, arg string) error {
	ref, err := strconv.Unquote(arg)
	if err != nil || !strings.HasPrefix(arg, `"`) || ref == "" {
		return &IncludeError{File: from, Line: line, Msg: fmt.Sprintf("#include needs a quoted path, got %q", arg)}
	}
	p, err := resolvePath(from, ref)
	if err != nil {
		return &IncludeError{File: from, Line: line, Msg: "bad include path", Err: err}
	}
	if i := slices.Index(x.stack, p); i >= 0 {
		chain := strings.Join(append(slices.Clone(x.stack[i:]), p), " -> ")
		return &IncludeError{File: from, Line: line, Msg: "include cycle: " + chain}
	}
	if x.done[p] {
		return nil
	}
	if len(x.stack) >= x.lim.MaxIncludeDepth {
		return &IncludeError{File: from, Line: line, Msg: fmt.Sprintf("includes nest deeper than %d", x.lim.MaxIncludeDepth), Err: assets.ErrLimit}
	}
	b, err := x.read(p)
	if err != nil {
		return &IncludeError{File: from, Line: line, Msg: "cannot read " + p, Err: err}
	}
	return x.file(p, b)
}

// ShaderImporter imports WGSL files as [assets.Shader] with their includes
// expanded. It does not validate the WGSL: the renderer does, when it
// builds the pipeline, and keeps the last good pipeline on failure (§6).
type ShaderImporter struct{}

// Name implements [Importer].
func (ShaderImporter) Name() string { return "wgsl" }

// Version implements [Importer].
func (ShaderImporter) Version() int { return 1 }

// Extensions implements [Importer].
func (ShaderImporter) Extensions() []string { return []string{".wgsl"} }

// Import implements [Importer].
func (ShaderImporter) Import(_ context.Context, in *ImportContext) error {
	if err := in.DecodeSettings(&struct{}{}); err != nil {
		return err
	}
	sh, err := ExpandIncludes(in.Path, in.Source, in.ReadFile, in.Limits)
	if err != nil {
		return err
	}
	in.Emit("", sh)
	return nil
}
