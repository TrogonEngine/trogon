package browser

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"image"
	imagedraw "image/draw"
	"image/png"
	"io/fs"
	"os"
	"path"
	"strings"

	"github.com/trogonengine/trogon/authoring/editor/design/uiscreen"
	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/presentation/ui/screen"
)

// ThumbDir holds the cached previews, under the project root. Each is a
// Size × Size PNG named by its key.
const ThumbDir = ".engine/thumbs"

// thumbVersion changes whenever previews are drawn differently, as an
// importer's version does for its bakes.
const thumbVersion = 2

// ErrNoPreview is the error of a source that has no picture, such as a
// sound or a scene. Show its kind instead.
var ErrNoPreview = errors.New("no preview for this kind of asset")

// Previewable reports whether [Preview] draws the source name: textures,
// models, materials and screens.
func Previewable(name string) bool {
	if strings.EqualFold(path.Ext(name), ".screen") {
		return true
	}
	imp := importer(name)
	if imp == nil {
		return false
	}
	switch imp.Name() {
	case (bake.TextureImporter{}).Name(), (bake.GLTFImporter{}).Name(), (bake.MaterialImporter{}).Name():
		return true
	}
	return false
}

// ThumbKey names the preview of item: a hash of the source, of what its
// sidecar's settings say, of the importer and its version, and of the files
// it links to as index lists them (a material's textures, a model's
// buffers). A screen also hashes the screens and pictures of its folder,
// where its forms come from, and what those forms link to. A change to any
// of them makes a new key.
func ThumbKey(ctx context.Context, root *os.Root, item Item, index *Dependencies) (string, error) {
	if !Previewable(item.Path) || !valid(item.Path) {
		return "", ErrNoPreview
	}
	h := sha256.New()
	fmt.Fprintf(h, "trogon.thumb.v%d\x00%d\x00", thumbVersion, Size)
	if imp := importer(item.Path); imp != nil {
		fmt.Fprintf(h, "%s\x00%d\x00", imp.Name(), imp.Version())
	}
	m, err := meta(root, item.Path)
	switch {
	case err == nil:
		if m.GUID != item.ID {
			return "", fmt.Errorf("%s changed identity", item.Path)
		}
		// Not the GUID: a duplicate shares its original's preview.
		if len(m.Settings) > 0 {
			v := m.Settings.Clone()
			if err := v.Canonicalize(); err != nil {
				return "", err
			}
			h.Write(v)
		}
	case !errors.Is(err, fs.ErrNotExist) || !item.ID.IsZero():
		return "", err
	}
	h.Write([]byte{0})
	add := func(name string) error {
		sum, err := digest(root, name)
		if err != nil {
			return err
		}
		fmt.Fprintf(h, "%s\x00", name)
		h.Write(sum[:])
		return nil
	}
	// Not the name either, for the same reason.
	sum, err := digest(root, item.Path)
	if err != nil {
		return "", err
	}
	h.Write(sum[:])
	if index != nil {
		seen := map[string]bool{item.Path: true} // forms can use the same ones
		for next := []string{item.Path}; len(next) > 0; next = next[1:] {
			for _, l := range index.Direct[next[0]] {
				if err := ctx.Err(); err != nil {
					return "", err
				}
				if l.Target != "" && seen[l.Target] {
					continue
				}
				seen[l.Target] = true
				if l.Target == "" || add(l.Target) != nil {
					fmt.Fprintf(h, "missing %s %s\x00", l.Target, l.GUID)
				} else if l.form {
					next = append(next, l.Target)
				}
			}
		}
	}
	if strings.EqualFold(path.Ext(item.Path), ".screen") {
		if err := folderSums(ctx, root, h, path.Dir(item.Path)); err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// folderSums adds the screens and pictures of dir that a screen can use.
func folderSums(ctx context.Context, root *os.Root, h hash.Hash, dir string) error {
	entries, err := fs.ReadDir(root.FS(), dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := path.Join(dir, e.Name())
		switch strings.ToLower(path.Ext(name)) {
		case ".screen", ".png", ".jpg", ".jpeg":
		default:
			continue
		}
		if !e.Type().IsRegular() {
			continue
		}
		sum, err := digest(root, name)
		if err != nil {
			return err
		}
		fmt.Fprintf(h, "%s\x00", name)
		h.Write(sum[:])
	}
	return nil
}

// Preview returns the picture of item from the cache under [ThumbDir], or
// draws it and keeps it there. hit reports a cached picture. Drawing runs on
// the CPU: textures are scaled down, models shaded from a three-quarter
// view, materials shown on a sphere and screens drawn as a game shows them.
// Call it on a worker, never on the UI thread. index (from [Inspect]) adds
// the linked files to the key; nil leaves them out.
func Preview(ctx context.Context, root *os.Root, item Item, index *Dependencies) (img *image.RGBA, hit bool, err error) {
	key, err := ThumbKey(ctx, root, item, index)
	if err != nil {
		return nil, false, err
	}
	name := path.Join(ThumbDir, key[:2], key+".png")
	if b, err := read(root, name, 1<<20); err == nil {
		if src, err := png.Decode(bytes.NewReader(b)); err == nil && src.Bounds() == image.Rect(0, 0, Size, Size) {
			out := image.NewRGBA(src.Bounds())
			imagedraw.Draw(out, out.Rect, src, image.Point{}, imagedraw.Src)
			return out, true, nil
		}
	}
	var list []Item
	if index != nil {
		list = index.Items
	}
	if img, err = draw(ctx, root, item, list); err != nil {
		return nil, false, err
	}
	// A cache that cannot be written only costs another drawing.
	var buf bytes.Buffer
	if png.Encode(&buf, img) == nil && root.MkdirAll(path.Dir(name), 0o755) == nil {
		tmp := name + ".tmp-" + key[:8]
		if root.WriteFile(tmp, buf.Bytes(), 0o644) == nil && root.Rename(tmp, name) != nil {
			_ = root.Remove(tmp)
		}
	}
	return img, false, nil
}

// draw renders the preview. list, when not nil, is the project's items,
// where a material finds its textures.
func draw(ctx context.Context, root *os.Root, item Item, list []Item) (*image.RGBA, error) {
	if strings.EqualFold(path.Ext(item.Path), ".screen") {
		return screenPicture(root, item.Path)
	}
	imp := importer(item.Path)
	lim := assets.DefaultLimits()
	data, err := read(root, item.Path, lim.MaxFileBytes)
	if err != nil {
		return nil, err
	}
	if imp.Name() == (bake.TextureImporter{}).Name() {
		pixels, w, h, err := bake.DecodeImage(data, lim)
		if err != nil {
			return nil, err
		}
		return fit(&image.NRGBA{Pix: pixels, Stride: 4 * w, Rect: image.Rect(0, 0, w, h)}), nil
	}
	item, outputs, err := importOnce(ctx, root, item, data)
	if err != nil {
		return nil, err
	}
	return thumbnail(ctx, root, item, list, data, outputs)
}

// importOnce runs the importer of item over data. A file without a sidecar
// gets a GUID for this one time.
func importOnce(ctx context.Context, root *os.Root, item Item, data []byte) (Item, []bake.Output, error) {
	m, err := meta(root, item.Path)
	if errors.Is(err, fs.ErrNotExist) && item.ID.IsZero() {
		m, err = &bake.Meta{SchemaVersion: bake.MetaSchemaVersion, GUID: assets.NewGUID()}, nil
		item.ID = m.GUID
	}
	if err != nil {
		return item, nil, err
	}
	outputs, err := decode(ctx, root, importer(item.Path), item.Path, m, data)
	return item, outputs, err
}

// screenPicture draws a screen in a 16:9 window and fits it in the preview.
func screenPicture(root *os.Root, name string) (*image.RGBA, error) {
	img, err := uiscreen.Picture(root.FS(), name, 4*Size*16/9, 4*Size, screen.Options{})
	if err != nil {
		return nil, err
	}
	return fit(img), nil
}

// fit scales src down into a Size × Size picture, centred and keeping its
// proportions, by averaging the pixels each one covers (premultiplied).
func fit(src image.Image) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, Size, Size))
	b := src.Bounds()
	if b.Empty() {
		return dst
	}
	w, h := Size, Size
	if b.Dx() > b.Dy() {
		h = max(1, Size*b.Dy()/b.Dx())
	} else {
		w = max(1, Size*b.Dx()/b.Dy())
	}
	ox, oy := (Size-w)/2, (Size-h)/2
	for y := range h {
		y0, y1 := b.Min.Y+y*b.Dy()/h, b.Min.Y+max((y+1)*b.Dy()/h, y*b.Dy()/h+1)
		for x := range w {
			x0, x1 := b.Min.X+x*b.Dx()/w, b.Min.X+max((x+1)*b.Dx()/w, x*b.Dx()/w+1)
			// Step over large areas so a huge texture stays cheap.
			step := max(1, (x1-x0)/8, (y1-y0)/8)
			var r, g, bl, a, n uint32
			for sy := y0; sy < y1; sy += step {
				for sx := x0; sx < x1; sx += step {
					cr, cg, cb, ca := src.At(sx, sy).RGBA()
					r, g, bl, a, n = r+cr, g+cg, bl+cb, a+ca, n+1
				}
			}
			i := dst.PixOffset(ox+x, oy+y)
			dst.Pix[i], dst.Pix[i+1], dst.Pix[i+2], dst.Pix[i+3] = byte(r/n>>8), byte(g/n>>8), byte(bl/n>>8), byte(a/n>>8)
		}
	}
	return dst
}
