package scene3d

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"io/fs"
	"net/url"
	"path"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/graphics/scene3d/internal/usd"
)

type usdLayer = usd.Layer
type usdStyle struct {
	src                       *Material
	doubleSided, blend, unlit bool
	pointSize, lineWidth      float32
}
type usdReader struct {
	subdivisionLevel                                    int
	strongBinding                                       bool
	visibility                                          []usd.Value
	skeletons                                           usdSkeletons
	instanceRoot                                        *Object
	spanWork, sampleCorners, instanceRows, instanceWork int
	styles                                              map[usdStyle]*Material
	tints                                               map[usdTint]*Material
	ctx                                                 context.Context
	root                                                *Object
	layers                                              map[string]*usdLayer
	archive                                             map[string]*zip.File
	resources                                           modelResources
	images                                              map[string]*image.NRGBA
	materials                                           map[*usd.Prim]*Material
	geometry                                            map[*usd.Prim][]usdSpan
	visiting                                            map[*usd.Prim]bool
	animation                                           usdAnimation
	pixels, vertices, indices, nodes, parts             int
	units                                               float32
}

// DecodeUSD reads a text or binary USD layer, or a USDZ package. The
// optional resolver is used only for resources beside a standalone layer.
// Packages are self-contained and are never extracted to the filesystem.
func DecodeUSD(ctx context.Context, data []byte, resolve ResourceResolver) (*Object, error) {
	return DecodeUSDWithOptions(ctx, data, resolve, USDOptions{SubdivisionLevel: defaultSubdivisionLevel})
}

const defaultSubdivisionLevel = 2

// USDOptions controls composition and tessellation at import. SubdivisionLevel is the
// number of uniform refinement steps, from zero (control cage) to five.
// Polygon meshes with subdivisionScheme "none" always keep their topology.
type USDOptions struct {
	SubdivisionLevel int
	// VariantSelections maps composed prim paths to set names and choices.
	// An empty choice disables the authored selection for that set.
	VariantSelections map[string]map[string]string
	// MaterialPurpose selects a purpose such as "preview" or "full".
	// Unspecified or missing purposes use all-purpose bindings.
	MaterialPurpose string
	// SkipPayloads leaves payloads unloaded, including external files.
	SkipPayloads bool
}

// DecodeUSDWithOptions is DecodeUSD with explicit import settings.
func DecodeUSDWithOptions(ctx context.Context, data []byte, resolve ResourceResolver, options USDOptions) (*Object, error) {
	if options.SubdivisionLevel < 0 || options.SubdivisionLevel > 5 {
		return nil, errors.New("scene3d: USD subdivision level must be in 0..5")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(data) > maxFile {
		return nil, errors.New("scene3d: USD exceeds 64 MiB")
	}
	d := &usdReader{ctx: ctx, subdivisionLevel: options.SubdivisionLevel, styles: map[usdStyle]*Material{}, tints: map[usdTint]*Material{}, root: Group("USD"), layers: map[string]*usdLayer{}, images: map[string]*image.NRGBA{},
		materials: map[*usd.Prim]*Material{}, geometry: map[*usd.Prim][]usdSpan{}, visiting: map[*usd.Prim]bool{},
		resources: modelResources{resolve: resolve, remaining: maxFile - len(data)}}
	file := ""
	if bytes.HasPrefix(data, []byte("PK\x03\x04")) {
		z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil || len(z.File) == 0 || len(z.File) > 1024 {
			return nil, errors.New("scene3d: invalid or oversized USDZ directory")
		}
		d.archive = map[string]*zip.File{}
		left := uint64(maxFile)
		for _, f := range z.File {
			if !usdPath(f.Name) || d.archive[f.Name] != nil || f.Method != zip.Store || f.Flags&1 != 0 || f.UncompressedSize64 > left || f.UncompressedSize64 != f.CompressedSize64 {
				return nil, fmt.Errorf("scene3d: invalid USDZ entry %.128q", f.Name)
			}
			left -= f.UncompressedSize64
			d.archive[f.Name] = f
		}
		file = z.File[0].Name
		switch strings.ToLower(path.Ext(file)) {
		case ".usda", ".usdc", ".usd":
		default:
			return nil, errors.New("scene3d: first USDZ entry must be a USD layer")
		}
		data, err = d.read(file)
		if err != nil {
			return nil, err
		}
	}
	main, err := d.layer(file, data)
	if err != nil {
		return nil, err
	}
	composition := usd.Composition{MaterialPurpose: options.MaterialPurpose, SkipPayloads: options.SkipPayloads, Selections: options.VariantSelections, Load: d.loadLayer}
	main, err = composition.Compose(ctx, file, main)
	if err != nil {
		return nil, fmt.Errorf("scene3d: USD composition: %w", err)
	}
	d.root.USDMaterialPurposes = main.MaterialPurposes
	d.units = float32(main.Root.Float("metersPerUnit", .01))
	if !(d.units > 0) {
		return nil, errors.New("scene3d: invalid USD scale")
	}
	d.root.Scale = Vec3{d.units, d.units, d.units}
	switch main.Root.Text("upAxis") {
	case "", "Y":
	case "Z":
		d.root.Rotation = mgl32.QuatRotate(-1.570796327, Vec3{1, 0, 0})
	default:
		return nil, errors.New("scene3d: expected Y or Z up")
	}
	d.animation.init(main.Root)
	d.skeletons.binding.space = newUSDSpace(nil)
	for _, p := range main.Root.Children {
		if err = d.prim(main, p, d.root, nil, 0); err != nil {
			return nil, fmt.Errorf("scene3d: USD %s: %w", p.Path, err)
		}
	}
	if d.parts == 0 {
		return nil, errors.New("scene3d: USD contains no visible geometry")
	}
	if err = d.bindSkeletons(); err != nil {
		return nil, fmt.Errorf("scene3d: USD skeleton: %w", err)
	}
	d.root.Mixer, err = d.animation.mixer()
	if err != nil {
		return nil, fmt.Errorf("scene3d: USD animation: %w", err)
	}
	return d.root, nil
}

func usdPath(name string) bool {
	return fs.ValidPath(name) && name != "." && !strings.ContainsAny(name, "\\:\x00?#")
}
func (d *usdReader) read(name string) ([]byte, error) {
	if err := d.ctx.Err(); err != nil {
		return nil, err
	}
	if !usdPath(name) {
		return nil, fmt.Errorf("invalid USD resource %.128q", name)
	}
	if d.archive != nil {
		f := d.archive[name]
		if f == nil {
			return nil, fmt.Errorf("missing package resource %.128q: %w", name, fs.ErrNotExist)
		}
		in, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer in.Close()
		return io.ReadAll(in)
	}
	return d.resources.read(d.ctx, (&url.URL{Path: name}).EscapedPath(), true)
}
func usdRelative(base, name string) (string, error) {
	joined := path.Join(path.Dir(base), name)
	if name == "" || len(name) > 4096 || path.IsAbs(name) || strings.ContainsAny(name, "\\:\x00?#") || !usdPath(joined) {
		return "", fmt.Errorf("invalid USD resource %.128q", name)
	}
	return joined, nil
}
func (d *usdReader) loadLayer(base, name string) (string, *usd.Layer, error) {
	file, err := usdRelative(base, name)
	if err != nil {
		return "", nil, err
	}
	l, err := d.layer(file, nil)
	return file, l, err
}
func (d *usdReader) layer(name string, data []byte) (*usdLayer, error) {
	if l := d.layers[name]; l != nil {
		return l, nil
	}
	if len(d.layers) >= 256 {
		return nil, errors.New("too many USD layers")
	}
	if data == nil {
		var err error
		data, err = d.read(name)
		if err != nil {
			return nil, err
		}
	}
	raw, err := usd.Parse(d.ctx, data)
	if err != nil {
		return nil, fmt.Errorf("scene3d: USD layer %.128q: %w", name, err)
	}
	d.layers[name] = raw
	return raw, nil
}

func (d *usdReader) prim(l *usdLayer, p *usd.Prim, parent *Object, mat *Material, depth int) error {
	if err := d.ctx.Err(); err != nil {
		return err
	}
	if depth > 124 || d.nodes >= 100000 || d.visiting[p] {
		return errors.New("cyclic or excessive USD hierarchy")
	}
	if _, ok := p.Fields["active"]; ok && !p.Bool("active") || p.Bool("abstract") || (p.Kind != "Skeleton" && (len(p.Fields["visibility"].Samples) == 0 && p.Text("visibility") == "invisible" || p.Text("purpose") == "guide")) {
		return nil
	}
	switch p.Kind {
	case "Material", "Shader", "NodeGraph", "GeomSubset", "SkelAnimation", "BlendShape":
		return nil
	}
	d.nodes++
	d.visiting[p] = true
	defer delete(d.visiting, p)
	name := p.Text("displayName")
	if name == "" {
		name = p.Name
	}
	node := Group(name)
	ops := p.Fields["xformOpOrder"].Strings
	if len(ops) > 0 && ops[0] == "!resetXformStack!" {
		parent = d.root
		if d.instanceRoot != nil {
			parent = d.instanceRoot
		}
		ops = ops[1:]
		// Resetting transforms does not reset inherited visibility.
		for _, v := range d.visibility {
			var err error
			parent, err = d.visibilityNode(parent, v)
			if err != nil {
				return err
			}
		}
	}
	if v := p.Fields["visibility"]; len(v.Samples) > 0 && p.Kind != "Skeleton" {
		var err error
		parent, err = d.visibilityNode(parent, v)
		if err != nil {
			return err
		}
		d.visibility = append(d.visibility, v)
		defer func() { d.visibility = d.visibility[:len(d.visibility)-1] }()
	}
	if err := d.animation.transform(node, p, ops); err != nil {
		return err
	}
	parent.Add(node)
	previous := d.skeletons.binding
	defer func() { d.skeletons.binding = previous }()
	if err := d.skeletons.binding.enter(l, p, node); err != nil {
		return err
	}
	if err := d.attachment(p, node); err != nil {
		return err
	}
	// Only an instancer can supply a fallback from outside this namespace.
	// Ordinary ancestors were already resolved for each exact prim path.
	fallback := mat
	if target := p.Material; target != "" && !d.strongBinding {
		if p.Kind == "PointInstancer" && p.MaterialStrong {
			d.strongBinding = true
			defer func() { d.strongBinding = false }()
		}
		var err error
		mat, err = d.material(l, target)
		if err != nil {
			return err
		}
	}
	if p.Kind == "PointInstancer" {
		return d.instances(l, p, node, mat, depth)
	}
	spans, ok := d.geometry[p.Identity()]
	if !ok {
		var err error
		spans, err = d.meshSpans(l, p)
		if err != nil {
			return fmt.Errorf("%s: %w", p.Name, err)
		}
		d.geometry[p.Identity()] = spans
	}
	if len(spans) > 1 && d.skeletons.binding.deforms(p) {
		return errors.New("changing topology or multiple cache pages on a skeletal mesh")
	}
	for i, span := range spans {
		parent := node
		if len(spans) > 1 {
			d.nodes++
			if d.nodes > 100000 {
				return errors.New("too many USD geometry branches")
			}
			var err error
			parent, err = d.animation.spanNode(node, span, i == len(spans)-1)
			if err != nil {
				return err
			}
		}
		if err := d.addParts(l, p, parent, name, mat, span.parts); err != nil {
			return err
		}
	}
	for _, child := range p.Children {
		if err := d.prim(l, child, node, fallback, depth+1); err != nil {
			return err
		}
	}
	return nil
}

func (d *usdReader) addParts(l *usdLayer, p *usd.Prim, node *Object, name string, mat *Material, parts []usdPart) error {
	first := len(node.children)
	for _, part := range parts {
		d.parts++
		if d.parts > 100000 {
			return errors.New("too many USD mesh instances")
		}
		m := mat
		if part.mat != nil && !d.strongBinding {
			m = part.mat
		}
		if m == nil {
			m = white
		}
		style := usdStyle{m, p.Bool("doubleSided"), m.Blend || part.translucent && m.AlphaCutoff == 0, p.Bool("trogon:unlit"),
			float32(p.Float("trogon:pointSize", 0)), float32(p.Float("trogon:lineWidth", 0))}
		if cached := d.styles[style]; cached != nil {
			m = cached
		} else {
			copy := *m
			copy.DoubleSided, copy.Blend, copy.Unlit = style.doubleSided, style.blend, style.unlit
			copy.PointSize, copy.LineWidth = style.pointSize, style.lineWidth
			m = &copy
			d.styles[style] = m
		}
		o := Mesh(part.g, m)
		o.Name = name
		node.Add(o)
	}
	if len(parts) > 0 && d.skeletons.binding.deforms(p) {
		d.skeletons.jobs = append(d.skeletons.jobs, usdSkinJob{d.skeletons.binding, l, p, node, node.children[first:], parts})
	} else if len(parts) > 0 && len(parts[0].times) > 1 {
		if err := d.animation.blendWeights(node, nil, nil, parts[0].times); err != nil {
			return err
		}
		for _, leaf := range node.children[first:] {
			leaf.Weights = node.Weights
		}
	}
	return nil
}
