// Command finishes writes editable PBR material sources and their linked
// texture metadata into a new directory under a project's assets folder.
package main

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"

	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/surfaces"
)

var tints = map[surfaces.Finish][4]float32{
	surfaces.Cobble: {.31, .298, .275, 1}, surfaces.Timber: {.4, .152, .061, 1}, surfaces.Clay: {.65, .163, .067, 1},
	surfaces.Slate: {.13, .183, .24, 1}, surfaces.Brass: {1, .653, .217, 1}, surfaces.Plaster: {.87, .779, .605, 1},
	surfaces.Linen: {.83, .784, .63, 1}, surfaces.Enamel: {.031, .23, .275, 1},
}

func writeFinish(dir string, kind surfaces.Finish, size int) error {
	set, err := surfaces.Generate(kind, size)
	if err != nil {
		return err
	}
	var graph *gfx.SurfaceGraph
	if kind == surfaces.Cobble || kind == surfaces.Clay || kind == surfaces.Slate {
		graph = &gfx.SurfaceGraph{Parallax: .022, Detail: .12}
	}
	return writeSet(dir, string(kind), set, tints[kind], graph)
}

func writeSet(dir, name string, set surfaces.Set, tint [4]float32, graph *gfx.SurfaceGraph) error {
	size := int(set.Color.Width)
	one := float32(1)
	mat := bake.MaterialFile{SchemaVersion: 1, Name: name, BaseColor: &tint, Metallic: &one, Roughness: &one, Textures: map[string]bake.MaterialTexture{}}
	mat.Surface = graph
	for slot, tex := range []*gfx.TextureData{&set.Color, &set.Packed, &set.Normal} {
		key := assets.TextureSlot(slot).String()
		source := filepath.Join(dir, name+"-"+key+".png")
		f, err := os.OpenFile(source, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
		if err != nil {
			return err
		}
		img := &image.NRGBA{Pix: tex.Mips[0], Stride: size * 4, Rect: image.Rect(0, 0, size, size)}
		if err = errors.Join(png.Encode(f, img), f.Close()); err != nil {
			return err
		}
		settings := bake.TextureSettings{ColorSpace: "linear", NormalMap: assets.TextureSlot(slot) == assets.SlotNormal}
		if tex.Format == gfx.FormatRGBA8UnormSRGB {
			settings.ColorSpace = "srgb"
		}
		opts, err := json.Marshal(settings)
		if err != nil {
			return err
		}
		meta := bake.Meta{SchemaVersion: 1, GUID: assets.NewGUID(), Importer: "texture", Settings: opts}
		data, err := meta.Marshal()
		if err != nil {
			return err
		}
		if err = os.WriteFile(source+bake.MetaExt, data, 0644); err != nil {
			return err
		}
		mat.Textures[key] = bake.MaterialTexture{Texture: meta.GUID}
	}
	if _, err := mat.Material(); err != nil {
		return err
	}
	data, err := json.Marshal(mat, json.Deterministic(true), jsontext.WithIndent("  "))
	if err != nil {
		return err
	}
	source := filepath.Join(dir, name+".material")
	if err = os.WriteFile(source, append(data, '\n'), 0644); err != nil {
		return err
	}
	meta := bake.Meta{SchemaVersion: 1, GUID: assets.NewGUID(), Importer: "material"}
	data, err = meta.Marshal()
	if err != nil {
		return err
	}
	return os.WriteFile(source+bake.MetaExt, data, 0644)
}

func export(dir string, size int) error {
	if size < 32 || size > 2048 || size&(size-1) != 0 {
		return fmt.Errorf("choose a power of two from 32 to 2048")
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0755); err != nil {
		return err
	}
	if err := os.Mkdir(dir, 0755); err != nil {
		return err
	}
	for _, f := range surfaces.Library {
		if err := writeFinish(dir, f, size); err != nil {
			return fmt.Errorf("%s: %w", f, err)
		}
	}
	return nil
}

// Publish a complete library in a fresh directory. Never mix unrelated GUIDs.
func exportScans(src, dest string) (int, error) {
	entries, err := os.ReadDir(src)
	if err != nil {
		return 0, err
	}
	var names []string
	for _, entry := range entries {
		if name, ok := strings.CutSuffix(entry.Name(), "_diff_2k.jpg"); ok && name != "" && !entry.IsDir() {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return 0, fmt.Errorf("no *_diff_2k.jpg sets in %s", src)
	}
	dest = filepath.Clean(dest)
	if _, err = os.Lstat(dest); err == nil {
		return 0, fmt.Errorf("%s: %w", dest, os.ErrExist)
	} else if !os.IsNotExist(err) {
		return 0, err
	}
	parent := filepath.Dir(dest)
	if err = os.MkdirAll(parent, 0755); err != nil {
		return 0, err
	}
	stage, err := os.MkdirTemp(parent, ".finishes-")
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(stage)
	for _, name := range names {
		set, err := surfaces.Import(os.DirFS(src), name, surfaces.ScanMaps(".", name, "2k"))
		if err != nil {
			return 0, fmt.Errorf("%s: %w", name, err)
		}
		if err = writeSet(stage, name, set, [4]float32{1, 1, 1, 1}, &gfx.SurfaceGraph{Parallax: .007}); err != nil {
			return 0, err
		}
	}
	if err = os.Rename(stage, dest); err != nil {
		return 0, err
	}
	return len(names), nil
}
func main() {
	dir := flag.String("out", "assets/finishes", "new material directory")
	size := flag.Int("size", 512, "texture edge in pixels")
	scans := flag.String("scans", "", "import a directory of 2k diff/nor_gl/rough/disp JPEG sets")
	flag.Parse()
	count := len(surfaces.Library)
	var err error
	if *scans != "" {
		count, err = exportScans(*scans, *dir)
	} else {
		err = export(*dir, *size)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("Wrote %d materials in %s\n", count, *dir)
}
