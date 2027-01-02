package scene3d

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"io"
	"maps"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core"
)

// LoadResult holds a detached model. Attach it with Scene.Add on the frame thread.
type LoadResult struct {
	Model *Object
	Err   error
}

// Progress describes requests managed by a Loader. Unknown counts active
// requests without a content length. Failed includes canceled requests.
type Progress struct {
	Started, Finished, Failed, Unknown int
	Bytes, TotalBytes                  int64
}

// Codec handles one model format. Decode runs in a managed task. Encode
// runs on the calling thread so it can safely inspect the scene.
type Codec struct {
	Decode func(context.Context, []byte) (*Object, error)
	Encode func(*Object, io.Writer) error
}

// Loader manages concurrent downloads. Its zero value is ready for use.
type Loader struct {
	mu         sync.Mutex
	progress   Progress
	tasks      *core.TaskGroup
	codecs     map[string]Codec
	usdOptions *USDOptions
}

// SetUSDOptions affects future USD loads. A new loader uses level two.
func (l *Loader) SetUSDOptions(options USDOptions) {
	l.mu.Lock()
	defer l.mu.Unlock()
	options.VariantSelections = maps.Clone(options.VariantSelections)
	for path, choices := range options.VariantSelections {
		options.VariantSelections[path] = maps.Clone(choices)
	}
	l.usdOptions = &options
}

func formatName(ext string) string {
	return strings.TrimPrefix(strings.ToLower(strings.TrimSpace(ext)), ".")
}

// Register installs an importer or exporter on this loader only.
func (l *Loader) Register(ext string, c Codec) error {
	key := formatName(ext)
	if key == "" || c.Decode == nil && c.Encode == nil {
		return errors.New("scene3d: missing format or codec")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.codecs == nil {
		l.codecs = map[string]Codec{}
	}
	l.codecs[key] = c
	return nil
}
func (l *Loader) codec(ext string, resolve ResourceResolver) Codec {
	l.mu.Lock()
	defer l.mu.Unlock()
	k := formatName(ext)
	if c, ok := l.codecs[k]; ok {
		return c
	}
	switch k {
	case "glb":
		return Codec{decodeGLB, (*Object).WriteSceneGLB}
	case "gltf":
		return Codec{func(ctx context.Context, data []byte) (*Object, error) {
			return DecodeGLTF(ctx, data, resolve)
		}, (*Object).WriteSceneGLTF}
	case "usd", "usda", "usdc", "usdz":
		options := USDOptions{SubdivisionLevel: defaultSubdivisionLevel}
		if l.usdOptions != nil {
			options = *l.usdOptions
		}
		c := Codec{Decode: func(ctx context.Context, data []byte) (*Object, error) {
			return DecodeUSDWithOptions(ctx, data, resolve, options)
		}}
		switch k {
		case "usd", "usda":
			c.Encode = (*Object).WriteUSDA
		case "usdz":
			c.Encode = (*Object).WriteUSDZ
		}
		return c
	case "fbx":
		return Codec{Decode: func(ctx context.Context, data []byte) (*Object, error) {
			return DecodeFBX(ctx, data, resolve)
		}}
	case "obj":
		return Codec{func(ctx context.Context, data []byte) (*Object, error) {
			return DecodeOBJ(ctx, data, resolve)
		}, (*Object).WriteOBJ}
	case "ply":
		return Codec{DecodePLY, (*Object).WritePLY}
	case "stl":
		return Codec{DecodeSTL, (*Object).WriteSTL}
	}
	return Codec{}
}

// Export uses the selected encoder. GLB, glTF, USDA, USDZ, OBJ, PLY and STL are built in.
func (l *Loader) Export(o *Object, format string, w io.Writer) error {
	encode := l.codec(format, nil).Encode
	if encode == nil {
		return fmt.Errorf("scene3d: no encoder for %q", format)
	}
	return encode(o, w)
}

func (l *Loader) Progress() Progress {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.progress
}

func (l *Loader) group() *core.TaskGroup {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.tasks == nil {
		l.tasks = core.NewTaskGroup(context.Background(), "scene3d.loader", nil)
	}
	return l.tasks
}

// start always delivers exactly one completion, even for a rejected task
// or a panic in a user-supplied decoder.
func (l *Loader) start(ctx context.Context, run func(context.Context, func(int, int64)) error, done func(error)) {
	l.mu.Lock()
	l.progress.Started++
	l.progress.Unknown++
	l.mu.Unlock()
	known := false
	update := func(n int, total int64) {
		l.mu.Lock()
		if total >= 0 && !known {
			known = true
			l.progress.Unknown--
			l.progress.TotalBytes += total
		}
		l.progress.Bytes += int64(n)
		l.mu.Unlock()
	}
	finish := func(err error) {
		l.mu.Lock()
		if !known {
			l.progress.Unknown--
		}
		l.progress.Finished++
		if err != nil {
			l.progress.Failed++
		}
		l.mu.Unlock()
		done(err)
	}
	err := l.group().Go("asset", func(group context.Context) error {
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		stop := context.AfterFunc(group, cancel)
		defer stop()
		var err error
		defer func() {
			if v := recover(); v != nil {
				err = fmt.Errorf("scene3d: decoder failed: %v", v)
			}
			if ctx.Err() != nil {
				err = ctx.Err()
			}
			finish(err)
		}()
		err = run(ctx, update)
		return nil
	})
	if err != nil {
		finish(err)
	}
}

func modelFormat(name string) string {
	base, _, _ := strings.Cut(name, "?")
	base, _, _ = strings.Cut(base, "#")
	switch ext := formatName(path.Ext(base)); ext {
	case "usd", "usda", "usdc", "usdz", "fbx", "obj", "stl", "ply", "glb":
		return ext
	}
	return "gltf"
}

// LoadModel attaches a model from a local path or URL. Unknown extensions
// use the glTF reader, which also recognizes GLB by its header.
func (s *Scene) LoadModel(name string) (*Object, error) {
	var loader Loader
	defer loader.Close()
	r := <-loader.Load(context.Background(), name, "")
	if r.Err != nil {
		return nil, r.Err
	}
	s.Add(r.Model)
	return r.Model, nil
}

// Load starts a local or HTTP load. Cancel ctx to stop pending I/O.
// An empty format selects USD, FBX, OBJ, PLY, STL, GLB or glTF from the path.
func (l *Loader) Load(ctx context.Context, path, format string) <-chan LoadResult {
	return l.load(ctx, path, format, nil)
}

// LoadGLTF reads JSON glTF with its resources or a self-contained GLB.
func (l *Loader) LoadGLTF(ctx context.Context, path string) <-chan LoadResult {
	return l.Load(ctx, path, "gltf")
}

// LoadBundle resolves resources only through the supplied paths or
// URLs. Use this for a set of files chosen in a browser file picker.
func (l *Loader) LoadBundle(ctx context.Context, path, format string, files map[string]string) <-chan LoadResult {
	if files == nil {
		files = map[string]string{}
	}
	return l.load(ctx, path, format, maps.Clone(files))
}

func (l *Loader) load(ctx context.Context, source, format string, files map[string]string) <-chan LoadResult {
	if format == "" {
		format = modelFormat(source)
	}
	ch := make(chan LoadResult, 1)
	var report func(int, int64)
	var selected map[string]string
	decoder := l.codec(format, func(ctx context.Context, name string) ([]byte, error) {
		if files == nil {
			return readRelative(ctx, source, name, report)
		}
		key := name
		if _, ok := files[key]; !ok {
			// Flat file selections drop subdirectories. Match a unique name
			// and reject two different references to the same flat file.
			key = path.Base(name)
		}
		url, ok := files[key]
		if !ok {
			return nil, fmt.Errorf("select %q alongside the model", name)
		}
		if selected == nil {
			selected = map[string]string{}
		}
		if previous, used := selected[key]; used && previous != name {
			return nil, fmt.Errorf("ambiguous file %q, use unique names or load from a URL", key)
		}
		selected[key] = name
		return readAsset(ctx, url, report)
	}).Decode
	var model *Object
	l.start(ctx, func(ctx context.Context, progress func(int, int64)) error {
		if decoder == nil {
			return fmt.Errorf("scene3d: no decoder for %q", format)
		}
		report = progress
		switch formatName(format) {
		case "usd", "usda", "usdc", "usdz", "fbx", "gltf", "obj":
			// The full length is unknown until the last referenced image.
			var bytes int64
			report = func(n int, _ int64) {
				bytes += int64(n)
				progress(n, -1)
			}
			defer func() { progress(0, bytes) }()
		}
		data, e := readAsset(ctx, source, report)
		if e != nil {
			return e
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		model, e = decoder(ctx, data)
		if e == nil && model == nil {
			return errors.New("scene3d: decoder returned no model")
		}
		return e
	}, func(e error) {
		if e != nil {
			model = nil
		}
		ch <- LoadResult{model, e}
		close(ch)
	})
	return ch
}

func (l *Loader) LoadGLB(ctx context.Context, path string) <-chan LoadResult {
	return l.Load(ctx, path, "glb")
}

// TextureLevel holds a progressively sharper replacement for an image map.
type TextureLevel struct {
	Image *image.NRGBA
	Path  string
	Err   error
}

// StreamTexture reads preview through full-resolution images in order. Apply
// each result to a copy of a material on the frame thread. Cancel ctx when
// abandoning the stream. A failed level leaves earlier results usable.
func (l *Loader) StreamTexture(ctx context.Context, paths ...string) <-chan TextureLevel {
	ch := make(chan TextureLevel, 1)
	paths = append([]string(nil), paths...)
	var path string
	l.start(ctx, func(ctx context.Context, progress func(int, int64)) error {
		if len(paths) == 0 {
			return errors.New("scene3d: no texture levels")
		}
		var last int
		for _, path = range paths {
			data, err := readAsset(ctx, path, func(n int, _ int64) { progress(n, -1) })
			if err != nil {
				return err
			}
			im, err := decodeTexture(ctx, data)
			if err != nil {
				return err
			}
			n := im.Rect.Dx() * im.Rect.Dy()
			if n <= last {
				return errors.New("scene3d: texture levels must increase in resolution")
			}
			select {
			case ch <- TextureLevel{Image: im, Path: path}:
				last = n
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return nil
	}, func(err error) {
		if err != nil {
			select {
			case ch <- TextureLevel{Err: err, Path: path}:
			case <-ctx.Done():
			case <-l.group().Context().Done():
			}
		}
		close(ch)
	})
	return ch
}

func decodeTexture(ctx context.Context, data []byte) (*image.NRGBA, error) {
	return decodeImageBudget(ctx, data, "", 16_777_216)
}

func decodeImageBudget(ctx context.Context, data []byte, codec string, remaining int) (*image.NRGBA, error) {
	if remaining <= 0 {
		return nil, errors.New("scene3d: texture budget exceeded")
	}
	if codec == "" {
		if bake.IsAVIF(data) {
			codec = avif
		} else if bytes.HasPrefix(data, []byte("\xabKTX 20\xbb\r\n\x1a\n")) {
			codec = basis
		}
	}
	if codec == avif || codec == basis {
		limits := decodeLimits()
		limits.MaxFileBytes = min(limits.MaxFileBytes, 4*int64(remaining))
		limits.MaxTextureSize = min(limits.MaxTextureSize, 4096)
		decode := bake.DecodeBasisKTX2
		if codec == avif {
			decode = bake.DecodeAVIF
		}
		pixels, w, h, e := decode(ctx, data, limits, assetDecoder())
		if e != nil {
			return nil, e
		}
		return &image.NRGBA{Pix: pixels, Stride: w * 4, Rect: image.Rect(0, 0, w, h)}, nil
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 8192 || cfg.Height > 8192 || cfg.Width*cfg.Height > remaining {
		return nil, errors.New("scene3d: texture budget exceeded")
	}
	im, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	out := image.NewNRGBA(image.Rect(0, 0, cfg.Width, cfg.Height))
	draw.Draw(out, out.Bounds(), im, im.Bounds().Min, draw.Src)
	return out, nil
}

// Close cancels pending downloads, waits for their results and prevents
// subsequent requests from starting.
func (l *Loader) Close() error { return l.group().Shutdown(5 * time.Second) }

func readFile(path string) ([]byte, error) {
	return readAsset(context.Background(), path, func(int, int64) {})
}
