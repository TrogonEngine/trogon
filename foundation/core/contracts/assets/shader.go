package assets

import (
	"fmt"
	"strings"
)

// ShaderFormatVersion is the version of the baked shader format.
const ShaderFormatVersion = 1

// Shader chunk tags.
var (
	ChunkShaderHeader = TagOf("SHDR")
	ChunkShaderSource = TagOf("WGSL")
	ChunkShaderLines  = TagOf("LMAP")
)

// LineOrigin is where one line of an expanded shader came from.
type LineOrigin struct {
	File uint32 // index into [Shader.Files]
	Line uint32 // 1-based line in that file
}

// Shader is a baked WGSL module with every #include expanded. Feature-key
// directives (#ifdef, #ifndef, #else, #endif) are left in place for the
// renderer's variant preprocessor.
//
// Lines maps each line of Source back to its file and line, so a WGSL
// validation error can name the file the author edited (§6 "on validation
// failure, log the line"). Files[0] is the shader's own file; the others
// are its includes, as asset-root paths. Every include is a bake
// dependency: changing one re-bakes and hot-reloads the shaders that use
// it.
type Shader struct {
	Name   string
	Source string
	Files  []string
	Lines  []LineOrigin // one per line of Source
}

// Kind returns [KindShader].
func (*Shader) Kind() Kind { return KindShader }

// Origin returns the file and 1-based line that 1-based line n of Source
// came from.
func (s *Shader) Origin(n int) (file string, line int, ok bool) {
	if n < 1 || n > len(s.Lines) {
		return "", 0, false
	}
	o := s.Lines[n-1]
	return s.Files[o.File], int(o.Line), true
}

// EncodeShader returns the bake container of s under guid.
func EncodeShader(guid GUID, s *Shader) []byte {
	c := &Container{Kind: KindShader, FormatVersion: ShaderFormatVersion, GUID: guid}
	var h enc
	h.str(s.Name)
	h.u32(uint32(len(s.Files)))
	for _, f := range s.Files {
		h.str(f)
	}
	// Copy the source string directly into the output without a temporary
	// byte slice. Only the pointer-free line table uses a native view.
	c.Chunks = []Chunk{{Tag: ChunkShaderHeader}, {Tag: ChunkShaderSource}, {Tag: ChunkShaderLines}}
	sizes := []int{len(h.b), len(s.Source), 4 + 8*len(s.Lines)}
	return c.encode(sizes, func(i int, dst []byte) {
		switch i {
		case 0:
			copy(dst, h.b)
		case 1:
			copy(dst, s.Source)
		case 2:
			l := enc{b: dst[:0]}
			l.u32(uint32(len(s.Lines)))
			if nativeBlocks() {
				copy(dst[4:], blockBytes(s.Lines))
				return
			}
			for _, o := range s.Lines {
				l.u32(o.File)
				l.u32(o.Line)
			}
		}
	})
}

// DecodeShader decodes a shader container.
func DecodeShader(b []byte, lim Limits) (GUID, *Shader, error) {
	c, err := decodeKind(b, lim, KindShader, ShaderFormatVersion)
	if err != nil {
		return GUID{}, nil, err
	}
	s, err := shaderFromContainer(c, lim)
	return c.GUID, s, err
}

func shaderFromContainer(c *Container, lim Limits) (*Shader, error) {
	var chunks [3][]byte
	for i, t := range []Tag{ChunkShaderHeader, ChunkShaderSource, ChunkShaderLines} {
		var err error
		if chunks[i], err = c.MustChunk(t); err != nil {
			return nil, err
		}
	}
	h := dec{b: chunks[0], maxStr: lim.MaxStringBytes}
	s := &Shader{Name: h.str()}
	n := h.count("files", lim.MaxIncludeDepth*64, 4)
	s.Files = make([]string, n)
	for i := range s.Files {
		s.Files[i] = h.str()
	}
	h.end()
	if h.err != nil {
		return nil, h.err
	}
	if len(chunks[1]) > lim.MaxStringBytes {
		return nil, fmt.Errorf("%w: %d-byte shader source (limit %d)", ErrLimit, len(chunks[1]), lim.MaxStringBytes)
	}
	s.Source = string(chunks[1])
	l := dec{b: chunks[2]}
	n = l.count("lines", lim.MaxShaderLines, 8)
	s.Lines = make([]LineOrigin, n)
	for i := range s.Lines {
		s.Lines[i] = LineOrigin{File: l.u32(), Line: l.u32()}
		if l.err == nil && int(s.Lines[i].File) >= len(s.Files) {
			l.fail("line %d names file %d of %d", i+1, s.Lines[i].File, len(s.Files))
		}
	}
	l.end()
	if l.err != nil {
		return nil, l.err
	}
	if want := countLines(s.Source); want != len(s.Lines) {
		return nil, fmt.Errorf("%w: shader has %d lines but %d line origins", ErrCorrupt, want, len(s.Lines))
	}
	return s, nil
}

// countLines counts lines the way a compiler numbers them: a final line
// without a newline counts, an empty source has none.
func countLines(s string) int {
	n := strings.Count(s, "\n")
	if len(s) > 0 && s[len(s)-1] != '\n' {
		n++
	}
	return n
}
