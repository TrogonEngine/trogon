package scene3d

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/png"
	"io"
	"math"
	"strconv"
)

type usdWriter struct {
	buf           bytes.Buffer
	err           error
	materials     []*Material
	ids           map[*Material]int
	textures      []*image.NRGBA
	files         map[*image.NRGBA]int
	packaged      bool
	nodes, meshes int
}

func (w *usdWriter) write(s string, args ...any) {
	if w.err != nil {
		return
	}
	if len(args) > 0 {
		fmt.Fprintf(&w.buf, s, args...)
	} else {
		w.buf.WriteString(s)
	}
	if w.buf.Len() > maxFile {
		w.err = errors.New("scene3d: USDA exceeds 64 MiB")
	}
}

// WriteUSDA saves the visible hierarchy at its current pose. A single
// text layer carries material factors. Use WriteUSDZ to include textures.
func (o *Object) WriteUSDA(dst io.Writer) error { return o.writeUSD(dst, false) }

// WriteUSDZ packages the current pose and PNG images as an aligned USDZ.
func (o *Object) WriteUSDZ(dst io.Writer) error { return o.writeUSD(dst, true) }

func (o *Object) writeUSD(dst io.Writer, packaged bool) error {
	w := usdWriter{packaged: packaged, ids: map[*Material]int{}, files: map[*image.NRGBA]int{}}
	w.write("#usda 1.0\n(\n    defaultPrim = \"Scene\"\n    metersPerUnit = 1\n    upAxis = \"Y\"\n)\n\ndef Xform \"Scene\"\n{\n")
	w.node(o, o.world(), "    ")
	if w.err != nil {
		return w.err
	}
	if w.meshes == 0 {
		return errors.New("scene3d: USD requires visible geometry")
	}
	w.write("    def Scope \"Looks\"\n    {\n")
	for i, m := range w.materials {
		w.material(i, m)
	}
	w.write("    }\n}\n")
	if w.err != nil {
		return w.err
	}
	if !packaged {
		_, err := w.buf.WriteTo(dst)
		return err
	}
	if len(w.textures) > 1023 {
		return errors.New("scene3d: too many USDZ textures")
	}
	var archive bytes.Buffer
	z := zip.NewWriter(&archive)
	offset := 0
	add := func(name string, data []byte) error {
		// Zip's local header occupies 30 bytes before the name and extra
		// fields. Store the length and CRC up front to avoid descriptors.
		pad := (64 - (offset+30+len(name))%64) % 64
		if pad > 0 && pad < 4 {
			pad += 64
		}
		extra := make([]byte, pad)
		if pad > 0 {
			binary.LittleEndian.PutUint16(extra, 0x1986)
			binary.LittleEndian.PutUint16(extra[2:], uint16(pad-4))
		}
		size := uint64(len(data))
		offset += 30 + len(name) + pad + len(data)
		if offset > maxFile {
			return errors.New("scene3d: USDZ exceeds 64 MiB")
		}
		file, err := z.CreateRaw(&zip.FileHeader{Name: name, Method: zip.Store, Extra: extra, CRC32: crc32.ChecksumIEEE(data),
			CompressedSize64: size, UncompressedSize64: size, CreatorVersion: 20, ReaderVersion: 20, ModifiedDate: 33})
		if err != nil {
			return err
		}
		_, err = file.Write(data)
		return err
	}
	if err := add("scene.usda", w.buf.Bytes()); err != nil {
		return err
	}
	for i, im := range w.textures {
		var buf bytes.Buffer
		if err := png.Encode(&buf, im); err != nil {
			return err
		}
		if err := add(fmt.Sprintf("textures/map%d.png", i), buf.Bytes()); err != nil {
			return err
		}
	}
	if err := z.Close(); err != nil {
		return err
	}
	if archive.Len() > maxFile {
		return errors.New("scene3d: USDZ exceeds 64 MiB")
	}
	_, err := archive.WriteTo(dst)
	return err
}

func (w *usdWriter) node(o *Object, m Mat4, indent string) {
	if o.Hidden || o.Scale == (Vec3{}) || w.err != nil {
		return
	}
	if len(indent) > 480 || w.nodes >= 100000 {
		w.err = errors.New("scene3d: USD hierarchy exceeds limits")
		return
	}
	for _, v := range m {
		if !finite(v) {
			w.err = errors.New("scene3d: invalid USD transform")
			return
		}
	}
	w.nodes++
	w.write("%sdef Xform \"Node%d\" (\n%s    displayName = %s\n%s)\n%s{\n", indent, w.nodes, indent, strconv.Quote(o.Name), indent, indent)
	in := indent + "    "
	w.write("%smatrix4d xformOp:transform = (", in)
	for i := range 4 {
		if i > 0 {
			w.write(", ")
		}
		v := m.Col(i)
		w.write("(%g, %g, %g, %g)", v[0], v[1], v[2], v[3])
	}
	w.write(")\n%suniform token[] xformOpOrder = [\"xformOp:transform\"]\n", in)
	if o.Geometry != nil {
		material := o.Material
		if material == nil {
			material = white
		}
		id, ok := w.ids[material]
		if !ok {
			id = len(w.materials)
			w.ids[material] = id
			w.materials = append(w.materials, material)
		}
		w.geometry(o.posed(), material, id, o.Name, in)
		w.meshes++
	}
	if c := o.Lens; c != nil {
		if err := c.Validate(); err != nil {
			w.err = err
			return
		}
		w.write("%sdef Camera \"Camera\" (\n%s    displayName = %q\n%s)\n%s{\n", in, in, c.Name, in, in)
		if c.Kind == OrthographicLens {
			w.write("%s    token projection = \"orthographic\"\n%s    float horizontalAperture = %g\n%s    float verticalAperture = %g\n", in, in, c.XMag*20, in, c.YMag*20)
		} else {
			aspect := c.Aspect
			if aspect == 0 {
				aspect = 1.5
			}
			w.write("%s    float horizontalAperture = %g\n%s    float verticalAperture = 24\n%s    float focalLength = %g\n", in, 24*aspect, in, in, 12/math.Tan(float64(c.FovY)/2))
		}
		far := c.Far
		if far == 0 {
			far = 1e6
		}
		w.write("%s    float2 clippingRange = (%g, %g)\n%s}\n", in, c.Near, far, in)
	}
	if light := o.Punctual; light != nil {
		kind := "SphereLight"
		if light.Kind == PunctualDirectional {
			kind = "DistantLight"
		}
		w.write("%sdef %s \"Light\" (\n%s    displayName = %q\n%s)\n%s{\n", in, kind, in, light.Name, in, in)
		c := light.Color
		w.write("%s    color3f inputs:color = (%g, %g, %g)\n%s    float inputs:intensity = %g\n", in, c[0], c[1], c[2], in, light.Intensity)
		if light.Kind == PunctualSpot && light.Outer > 0 {
			w.write("%s    float inputs:shaping:cone:angle = %g\n%s    float inputs:shaping:cone:softness = %g\n", in, light.Outer*180/math.Pi, in, 1-light.Inner/light.Outer)
		}
		w.write("%s}\n", in)
	}
	for _, child := range o.children {
		w.node(child, child.local(), in)
	}
	w.write("%s}\n", indent)
}
func (w *usdWriter) geometry(g *Geometry, m *Material, id int, name, in string) {
	kind := "Mesh"
	count := len(g.vertices) / stride
	index := func(i int) int { return i }
	if g.primitive == PointList {
		kind = "Points"
		count = g.Points()
		index = func(i int) int { return int(g.indices[i]) }
	} else if g.primitive != TriangleList {
		kind = "BasisCurves"
		count = 2 * g.Lines()
		index = func(i int) int {
			a, b := g.endpoints(i / 2)
			if i%2 == 1 {
				return int(b)
			}
			return int(a)
		}
	}
	w.write("%sdef %s \"Shape\" (\n%s    displayName = %q\n%s    prepend apiSchemas = [\"MaterialBindingAPI\"]\n%s)\n%s{\n", in, kind, in, name, in, in, in)
	tab := in + "    "
	w.write("%srel material:binding = </Scene/Looks/Mat%d>\n%suniform bool doubleSided = %t\n", tab, id, tab, m.DoubleSided)
	if m.Unlit {
		w.write("%scustom bool trogon:unlit = true\n", tab)
	}
	list := func(key string, n int, interpolation string, emit func(int)) {
		w.write("%s%s = [", tab, key)
		for i := 0; i < n && w.err == nil; i++ {
			if i > 0 {
				w.write(", ")
			}
			emit(i)
		}
		w.write("]")
		if interpolation != "" {
			w.write(" (\n%s    interpolation = %q\n%s)", tab, interpolation, tab)
		}
		w.write("\n")
	}
	switch g.primitive {
	case TriangleList:
		w.write("%suniform token subdivisionScheme = \"none\"\n", tab)
		list("int[] faceVertexCounts", g.Triangles(), "", func(int) { w.write("3") })
		list("int[] faceVertexIndices", len(g.indices), "", func(i int) { w.write("%d", g.indices[i]) })
	case PointList:
		w.write("%scustom float trogon:pointSize = %g\n", tab, m.PointSize)
	default:
		w.write("%scustom float trogon:lineWidth = %g\n%suniform token type = \"linear\"\n%suniform token wrap = \"nonperiodic\"\n", tab, m.LineWidth, tab, tab)
		list("int[] curveVertexCounts", g.Lines(), "", func(int) { w.write("2") })
	}
	if g.primitive != TriangleList {
		list("float[] widths", 1, "constant", func(int) { w.write("0.01") })
	}
	v := func(i int) []float32 { return g.vertices[index(i)*stride:] }
	list("point3f[] points", count, "", func(i int) { a := v(i); w.write("(%g, %g, %g)", a[0], a[1], a[2]) })
	if g.primitive == TriangleList {
		list("normal3f[] normals", count, "vertex", func(i int) { a := v(i); w.write("(%g, %g, %g)", a[3], a[4], a[5]) })
	}
	list("texCoord2f[] primvars:st", count, "vertex", func(i int) { a := v(i); w.write("(%g, %g)", a[6], 1-a[7]) })
	if len(g.uv1) != 0 {
		list("texCoord2f[] primvars:st1", count, "vertex", func(i int) { a := g.uv1[index(i)]; w.write("(%g, %g)", a[0], 1-a[1]) })
	}
	if len(g.colors) != 0 {
		list("color3f[] primvars:displayColor", count, "vertex", func(i int) { a := g.colors[index(i)]; w.write("(%g, %g, %g)", a[0], a[1], a[2]) })
		list("float[] primvars:displayOpacity", count, "vertex", func(i int) { w.write("%g", g.colors[index(i)][3]) })
	}
	w.write("%s}\n", in)
}
