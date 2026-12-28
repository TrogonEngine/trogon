package bake

import (
	"fmt"
	"math"
	"strings"
)

// The nodes of MaterialX's standard library, as its specification describes
// them (version 1.39, materialx.org). Angles are in degrees.

// mxCall is one node being evaluated.
type mxCall struct {
	*mxDoc
	s      *mxScope
	n      *mxElem
	size   int // how many numbers the node gives
	output string
}

func (c *mxCall) input(name string) *mxValue { return c.connection(c.s, c.n.inputs[name]) }

// fit gives v as many numbers as wanted. One number fills them all.
func (d *mxDoc) fit(v []*mxExpr, n int) []*mxExpr {
	out := make([]*mxExpr, n)
	for i := range out {
		switch {
		case i < len(v):
			out[i] = v[i]
		case len(v) == 1:
			out[i] = v[0]
		case i == 3:
			out[i] = d.num(1)
		default:
			out[i] = d.num(0)
		}
	}
	return out
}

// vec gives an input of n numbers. One default fills them all.
func (c *mxCall) vec(name string, n int, def ...float64) []*mxExpr {
	if v := c.input(name); v != nil && len(v.c) > 0 {
		return c.fit(v.c, n)
	}
	return c.fit(c.constant(def...).c, n)
}

func (c *mxCall) one(name string, def float64) *mxExpr { return c.vec(name, 1, def)[0] }

// fixed gives an input that must be a constant.
func (c *mxCall) fixed(name string, def float64) float64 {
	e := c.one(name, def)
	if e.op != mxConst {
		c.warn(MaterialXInput, c.n, "Give the input a value of its own.", "%s must be a constant here; its average is used", name)
		return c.average(e)
	}
	return e.k
}

func (d *mxDoc) average(e *mxExpr) float64 { return d.settle(e).mean(1) }

func (c *mxCall) text(name, def string) string {
	if v := c.input(name); v != nil && v.text != "" {
		return v.text
	}
	return def
}

func (c *mxCall) has(name string) bool { return c.n.inputs[name] != nil }

func (c *mxCall) uv() []*mxExpr {
	for _, name := range []string{"texcoord", "st"} {
		if v := c.input(name); v != nil && len(v.c) > 0 {
			return c.fit(v.c, 2)
		}
	}
	return c.texcoord(0)
}

func (d *mxDoc) texcoord(set int) []*mxExpr {
	return []*mxExpr{d.intern(mxKey{op: mxU, k: float64(set)}), d.intern(mxKey{op: mxV, k: float64(set)})}
}

func (d *mxDoc) leaves(ops ...mxOp) []*mxExpr {
	var out []*mxExpr
	for _, op := range ops {
		out = append(out, d.intern(mxKey{op: op}))
	}
	return out
}

// geomprop gives the property of the mesh that an input takes by default.
func (d *mxDoc) geomprop(e *mxElem, name string) *mxValue {
	switch strings.TrimSuffix(name, "0") {
	case "UV", "st", "map", "uv":
		return &mxValue{c: d.texcoord(0)}
	case "UV1", "st1", "uv1":
		return &mxValue{c: d.texcoord(1)}
	case "Nworld", "Nobject":
		return &mxValue{c: d.leaves(mxFaceX, mxFaceY, mxFaceZ), world: true}
	case "Pworld", "Pobject":
		if name == "Pobject" {
			d.warn(MaterialXInput, e, "Move the pattern to world space or to the UVs.", "positions in the object's space are read as positions in the world")
		}
		return &mxValue{c: d.leaves(mxWorldX, mxWorldY, mxWorldZ)}
	case "displayColor", "Col", "color":
		return &mxValue{c: append(d.leaves(mxRed, mxGreen, mxBlue), d.num(1))}
	}
	return nil
}

func (c *mxCall) result(v ...*mxExpr) *mxValue { return &mxValue{c: v} }

// each applies f to every number of the node's inputs.
func (c *mxCall) each(f func(i int) *mxExpr) *mxValue {
	out := &mxValue{c: make([]*mxExpr, max(1, c.size))}
	for i := range out.c {
		out.c[i] = f(i)
	}
	return out
}

// pass gives the first of the inputs that the node has.
func (c *mxCall) pass(names ...string) *mxValue {
	for _, name := range names {
		if v := c.input(name); v != nil {
			if len(v.c) == 0 {
				return v
			}
			w := *v
			w.c = c.fit(v.c, max(1, c.size))
			return &w
		}
	}
	return nil
}

func (c *mxCall) eval() *mxValue {
	n := max(1, c.size)
	num, eval := c.num, c.op
	zero, unit := num(0), num(1)
	unary := func(f func(a *mxExpr) *mxExpr) *mxValue {
		a := c.vec("in", n, 0)
		return c.each(func(i int) *mxExpr { return f(a[i]) })
	}
	binary := func(def1, def2 float64, f func(a, b *mxExpr) *mxExpr) *mxValue {
		a, b := c.vec("in1", n, def1), c.vec("in2", n, def2)
		v := c.each(func(i int) *mxExpr { return f(a[i], b[i]) })
		if in := c.input("in1"); in != nil {
			v.tangent = in.tangent
		}
		return v
	}
	blend := func(f func(fg, bg *mxExpr) *mxExpr) *mxValue {
		fg, bg, t := c.vec("fg", n, 0), c.vec("bg", n, 0), c.one("mix", 1)
		return c.each(func(i int) *mxExpr { return c.mix(bg[i], f(fg[i], bg[i]), t) })
	}
	remap := func(v, inlow, inhigh, outlow, outhigh *mxExpr) *mxExpr {
		return c.add(outlow, c.mul(c.div(c.sub(v, inlow), c.sub(inhigh, inlow)), c.sub(outhigh, outlow)))
	}
	signed := func(a, b *mxExpr) *mxExpr { // a power that keeps the sign
		if b.is(1) {
			return a
		}
		sign := c.sub(eval(mxStep, zero, a), eval(mxStep, a, zero))
		return c.mul(sign, eval(mxPow, eval(mxAbs, a), b))
	}
	saturate := func(a, luma []*mxExpr, amount *mxExpr) []*mxExpr {
		grey := c.dot(a[:3], luma)
		out := append([]*mxExpr(nil), a...)
		for i := range 3 {
			out[i] = c.mix(grey, a[i], amount)
		}
		return out
	}
	// The weights of ACEScg are the nodes' default.
	luma := func() []*mxExpr { return c.vec("lumacoeffs", 3, .2722287, .6740818, .0536895) }

	switch c.n.tag {
	case "constant":
		return c.pass("value")
	case "dot", "convert":
		v := c.pass("in")
		if v != nil && c.n.tag == "convert" && len(v.c) == 4 && len(c.input("in").c) == 1 {
			v.c[3] = unit
		}
		return v
	case "image", "tiledimage", "gltf_image", "gltf_colorimage", "gltf_normalmap", "gltf_iridescence_thickness", "UsdUVTexture":
		return c.image()
	case "texcoord":
		return c.result(c.texcoord(int(c.fixed("index", 0)))...)
	case "geomcolor":
		return c.result(c.fit(c.geomprop(c.n, "displayColor").c, n)...)
	case "geompropvalue", "UsdPrimvarReader":
		prop := c.text("geomprop", c.text("varname", ""))
		if v := c.geomprop(c.n, prop); v != nil {
			v.c = c.fit(v.c, n)
			return v
		}
		c.warn(MaterialXNode, c.n, "Store the value in a texture or in the vertex colours.", "the mesh property %q is not available; its default is used", prop)
		return c.pass("default", "fallback")
	case "position":
		if c.text("space", "object") != "world" {
			return c.geomprop(c.n, "Pobject")
		}
		return c.geomprop(c.n, "Pworld")
	case "normal":
		return c.geomprop(c.n, "Nworld")

	case "add":
		return binary(0, 0, c.add)
	case "subtract":
		return binary(0, 0, c.sub)
	case "multiply":
		return binary(0, 1, c.mul)
	case "divide":
		return binary(0, 1, c.div)
	case "modulo":
		return binary(0, 1, func(a, b *mxExpr) *mxExpr { return c.sub(a, c.mul(b, c.floor(c.div(a, b)))) })
	case "power":
		return binary(0, 1, func(a, b *mxExpr) *mxExpr { return eval(mxPow, a, b) })
	case "safepower":
		return binary(0, 1, signed)
	case "min":
		return binary(0, 0, c.min)
	case "max":
		return binary(0, 0, c.max)
	case "absval":
		return unary(func(a *mxExpr) *mxExpr { return eval(mxAbs, a) })
	case "sign":
		return unary(func(a *mxExpr) *mxExpr { return c.sub(eval(mxStep, zero, a), eval(mxStep, a, zero)) })
	case "floor":
		return unary(c.floor)
	case "ceil":
		return unary(func(a *mxExpr) *mxExpr { return c.sub(zero, c.floor(c.sub(zero, a))) })
	case "round":
		return unary(func(a *mxExpr) *mxExpr { return c.floor(c.add(a, num(.5))) })
	case "fract":
		return unary(func(a *mxExpr) *mxExpr { return eval(mxFract, a) })
	case "sqrt":
		return unary(c.sqrt)
	case "sin":
		return unary(func(a *mxExpr) *mxExpr { return eval(mxSin, a) })
	case "cos":
		return unary(func(a *mxExpr) *mxExpr { return eval(mxSin, c.add(a, num(math.Pi/2))) })
	case "tan":
		return unary(func(a *mxExpr) *mxExpr { return c.div(eval(mxSin, a), eval(mxSin, c.add(a, num(math.Pi/2)))) })
	case "acos":
		return unary(func(a *mxExpr) *mxExpr { return eval(mxAcos, a) })
	case "asin":
		return unary(func(a *mxExpr) *mxExpr { return c.sub(num(math.Pi/2), eval(mxAcos, a)) })
	case "atan2":
		y, x := c.vec("iny", n, 0), c.vec("inx", n, 1)
		return c.each(func(i int) *mxExpr { return eval(mxAtan2, y[i], x[i]) })
	case "exp":
		return unary(func(a *mxExpr) *mxExpr { return eval(mxPow, num(math.E), a) })
	case "ln":
		return unary(func(a *mxExpr) *mxExpr { return eval(mxLn, a) })
	case "trianglewave":
		return unary(func(a *mxExpr) *mxExpr {
			return eval(mxAbs, c.sub(c.mul(num(2), eval(mxFract, c.sub(a, num(.5)))), unit))
		})
	case "and":
		return binary(0, 0, c.min)
	case "or":
		return binary(0, 0, c.max)
	case "not":
		return unary(func(a *mxExpr) *mxExpr { return c.sub(unit, a) })
	case "invert":
		a, amount := c.vec("in", n, 0), c.vec("amount", n, 1)
		return c.each(func(i int) *mxExpr { return c.sub(amount[i], a[i]) })
	case "clamp":
		a, lo, hi := c.vec("in", n, 0), c.vec("low", n, 0), c.vec("high", n, 1)
		return c.each(func(i int) *mxExpr { return c.clamp(a[i], lo[i], hi[i]) })
	case "remap", "range":
		a, il, ih := c.vec("in", n, 0), c.vec("inlow", n, 0), c.vec("inhigh", n, 1)
		ol, oh := c.vec("outlow", n, 0), c.vec("outhigh", n, 1)
		if c.n.tag == "remap" {
			return c.each(func(i int) *mxExpr { return remap(a[i], il[i], ih[i], ol[i], oh[i]) })
		}
		gamma, bound := c.vec("gamma", n, 1), c.fixed("doclamp", 0) != 0
		return c.each(func(i int) *mxExpr {
			v := remap(a[i], il[i], ih[i], zero, unit)
			v = remap(signed(v, c.div(unit, gamma[i])), zero, unit, ol[i], oh[i])
			if bound {
				v = c.clamp(v, ol[i], oh[i])
			}
			return v
		})
	case "smoothstep":
		a, lo, hi := c.vec("in", n, 0), c.vec("low", n, 0), c.vec("high", n, 1)
		return c.each(func(i int) *mxExpr {
			t := c.clamp(c.div(c.sub(a[i], lo[i]), c.sub(hi[i], lo[i])), zero, unit)
			return c.mul(c.mul(t, t), c.sub(num(3), c.mul(num(2), t)))
		})
	case "contrast":
		a, amount, pivot := c.vec("in", n, 0), c.vec("amount", n, 1), c.vec("pivot", n, .5)
		return c.each(func(i int) *mxExpr { return c.add(c.mul(c.sub(a[i], pivot[i]), amount[i]), pivot[i]) })
	case "luminance":
		a := c.vec("in", max(3, n), 0)
		grey := c.dot(a[:3], luma())
		return c.each(func(i int) *mxExpr {
			if i == 3 {
				return a[3]
			}
			return grey
		})
	case "saturate":
		return c.result(c.fit(saturate(c.vec("in", max(3, n), 0), luma(), c.one("amount", 1)), n)...)
	case "hsvadjust":
		return c.result(c.fit(c.hsv(c.vec("in", max(3, n), 0), c.vec("amount", 3, 0, 1, 1)), n)...)
	case "colorcorrect":
		a := c.hsv(c.vec("in", max(3, n), 0), []*mxExpr{c.one("hue", 0), unit, unit})
		a = saturate(a, luma(), c.one("saturation", 1))
		gamma, lift, gain := c.one("gamma", 1), c.one("lift", 0), c.one("gain", 1)
		amount, pivot, exposure := c.one("contrast", 1), c.one("contrastpivot", .5), c.one("exposure", 0)
		for i := range 3 {
			v := signed(a[i], c.div(unit, gamma))
			v = c.mul(c.add(c.mul(v, c.sub(unit, lift)), lift), gain)
			v = c.add(c.mul(c.sub(v, pivot), amount), pivot)
			a[i] = c.mul(v, eval(mxPow, num(2), exposure))
		}
		return c.result(c.fit(a, n)...)

	case "mix":
		fg, bg, t := c.vec("fg", n, 0), c.vec("bg", n, 0), c.vec("mix", n, 0)
		v := c.each(func(i int) *mxExpr { return c.mix(bg[i], fg[i], t[i]) })
		if a, b := c.input("fg"), c.input("bg"); a != nil && b != nil && (a.tangent || b.tangent) {
			// The unmapped surface is the direction 0, 0, 1.
			flat := c.constant(0, 0, 1).c
			f, g := a.c, b.c
			if a.world {
				f = flat
			}
			if b.world {
				g = flat
			}
			if len(f) == 3 && len(g) == 3 {
				v = c.each(func(i int) *mxExpr { return c.mix(g[i], f[i], t[i]) })
			}
			v.tangent = true
		}
		return v
	case "plus":
		return blend(c.add)
	case "minus":
		return blend(func(fg, bg *mxExpr) *mxExpr { return c.sub(bg, fg) })
	case "difference":
		return blend(func(fg, bg *mxExpr) *mxExpr { return eval(mxAbs, c.sub(bg, fg)) })
	case "screen":
		return blend(func(fg, bg *mxExpr) *mxExpr { return c.sub(unit, c.mul(c.sub(unit, fg), c.sub(unit, bg))) })
	case "overlay":
		return blend(func(fg, bg *mxExpr) *mxExpr {
			dark := c.mul(num(2), c.mul(fg, bg))
			light := c.sub(unit, c.mul(num(2), c.mul(c.sub(unit, fg), c.sub(unit, bg))))
			return c.mix(dark, light, eval(mxStep, num(.5), fg))
		})
	case "burn":
		// Black burns to black. A plain division by zero would leave white.
		return blend(func(fg, bg *mxExpr) *mxExpr {
			return c.max(zero, c.sub(unit, c.div(c.sub(unit, bg), c.max(fg, num(1e-6)))))
		})
	case "dodge":
		return blend(func(fg, bg *mxExpr) *mxExpr { return c.div(bg, c.sub(unit, fg)) })
	case "inside", "outside":
		a, m := c.vec("in", n, 0), c.one("mask", 1)
		if c.n.tag == "outside" {
			m = c.sub(unit, m)
		}
		return c.each(func(i int) *mxExpr { return c.mul(a[i], m) })
	case "over":
		fg, bg, t := c.vec("fg", 4, 0), c.vec("bg", 4, 0), c.one("mix", 1)
		return c.result(c.fit(c.each(func(i int) *mxExpr {
			return c.mix(bg[i], c.add(fg[i], c.mul(bg[i], c.sub(unit, fg[3]))), t)
		}).c, n)...)
	case "premult", "unpremult":
		a := c.vec("in", 4, 0)
		for i := range 3 {
			if c.n.tag == "premult" {
				a[i] = c.mul(a[i], a[3])
			} else {
				a[i] = c.div(a[i], a[3])
			}
		}
		return c.result(a...)

	case "ifgreater", "ifgreatereq", "ifequal":
		v1, v2 := c.one("value1", 1), c.one("value2", 0)
		yes := c.sub(unit, eval(mxStep, v1, v2)) // value1 > value2
		switch c.n.tag {
		case "ifgreatereq":
			yes = eval(mxStep, v2, v1)
		case "ifequal":
			yes = c.mul(eval(mxStep, v1, v2), eval(mxStep, v2, v1))
		}
		a, b := c.vec("in1", n, 0), c.vec("in2", n, 0)
		return c.each(func(i int) *mxExpr { return c.mix(b[i], a[i], yes) })
	case "switch":
		which := c.one("which", 0)
		v := c.vec("in1", n, 0)
		for k := 2; k <= 10; k++ {
			name := "in" + string(rune('0'+k%10))
			if k == 10 {
				name = "in10"
			}
			if !c.has(name) {
				continue
			}
			next, on := c.vec(name, n, 0), eval(mxStep, num(float64(k-1)), which)
			for i := range v {
				v[i] = c.mix(v[i], next[i], on)
			}
		}
		return c.result(v...)

	case "extract":
		v := c.input("in")
		if v == nil || len(v.c) == 0 {
			return nil
		}
		return c.result(v.c[min(len(v.c)-1, max(0, int(c.fixed("index", 0))))])
	case "swizzle":
		if v := c.input("in"); v != nil && len(v.c) > 0 {
			return c.swizzle(c.n, v, c.text("channels", ""))
		}
		return nil
	case "combine2", "combine3", "combine4":
		var out []*mxExpr
		for _, name := range []string{"in1", "in2", "in3", "in4"} {
			if v := c.input(name); v != nil {
				out = append(out, v.c...)
			} else if len(out) < n {
				out = append(out, zero)
			}
		}
		return c.result(c.fit(out, n)...)
	case "separate2", "separate3", "separate4":
		v := c.input("in")
		i := strings.IndexAny("rgba", strings.TrimPrefix(c.output, "out"))
		if j := strings.IndexAny("xyzw", strings.TrimPrefix(c.output, "out")); i < 0 {
			i = j
		}
		if v == nil || i < 0 || i >= len(v.c) {
			return nil
		}
		return c.result(v.c[i])
	case "dotproduct":
		return c.result(c.dot(c.vec("in1", 4, 0)[:c.width("in1")], c.vec("in2", 4, 0)[:c.width("in1")]))
	case "crossproduct":
		a, b := c.vec("in1", 3, 0), c.vec("in2", 3, 0)
		return c.each(func(i int) *mxExpr {
			j, k := (i+1)%3, (i+2)%3
			return c.sub(c.mul(a[j], b[k]), c.mul(a[k], b[j]))
		})
	case "magnitude", "distance":
		a := c.vec("in", 4, 0)[:c.width("in")]
		if c.n.tag == "distance" {
			b, w := c.vec("in2", 4, 0), c.width("in1")
			a = c.vec("in1", 4, 0)[:w]
			for i := range a {
				a[i] = c.sub(a[i], b[i])
			}
		}
		return c.result(c.sqrt(c.dot(a, a)))
	case "normalize":
		in := c.input("in")
		if in == nil || in.world || in.tangent {
			return in
		}
		l := c.sqrt(c.dot(in.c, in.c))
		return c.each(func(i int) *mxExpr { return c.div(c.fit(in.c, n)[i], l) })

	case "place2d", "UsdTransform2d":
		return c.place()
	case "rotate2d":
		return c.result(c.rotate(c.vec("in", 2, 0), c.one("amount", 0))...)
	case "ramplr", "ramptb", "ramp4", "splitlr", "splittb":
		uv := c.uv()
		s, t := c.clamp(uv[0], zero, unit), c.clamp(uv[1], zero, unit)
		center := c.one("center", .5)
		switch c.n.tag {
		case "ramp4":
			tl, tr := c.vec("valuetl", n, 0), c.vec("valuetr", n, 0)
			bl, br := c.vec("valuebl", n, 0), c.vec("valuebr", n, 0)
			return c.each(func(i int) *mxExpr { return c.mix(c.mix(tl[i], tr[i], s), c.mix(bl[i], br[i], s), t) })
		case "ramplr", "splitlr":
			if c.n.tag == "splitlr" {
				s = eval(mxStep, center, uv[0])
			}
			a, b := c.vec("valuel", n, 0), c.vec("valuer", n, 0)
			return c.each(func(i int) *mxExpr { return c.mix(a[i], b[i], s) })
		}
		if c.n.tag == "splittb" {
			t = eval(mxStep, center, uv[1])
		}
		a, b := c.vec("valuet", n, 0), c.vec("valueb", n, 0)
		return c.each(func(i int) *mxExpr { return c.mix(a[i], b[i], t) })
	case "checkerboard":
		uv, tiling, offset := c.uv(), c.vec("uvtiling", 2, 8), c.vec("uvoffset", 2, 0)
		sum := zero
		for i := range 2 {
			sum = c.add(sum, c.floor(c.sub(c.mul(uv[i], tiling[i]), offset[i])))
		}
		odd := c.mul(num(2), eval(mxFract, c.mul(sum, num(.5))))
		a, b := c.vec("color1", n, 1), c.vec("color2", n, 0)
		return c.each(func(i int) *mxExpr { return c.mix(b[i], a[i], odd) })
	case "noise2d", "noise3d", "fractal2d", "fractal3d":
		return c.noise()

	case "heighttonormal", "bump":
		return c.bump()
	case "normalmap":
		in := c.vec("in", 3, .5, .5, 1)
		if c.text("space", "tangent") == "object" {
			c.warn(MaterialXNode, c.n, "Convert the map to tangent space.", "normal maps in the object's space are ignored")
			return c.geomprop(c.n, "Nworld")
		}
		return c.normal(in, c.vec("scale", 2, 1))

	case "blur":
		c.warn(MaterialXNode, c.n, "Blur the image before the export.", "the blur is left out")
		return c.pass("in")
	case "triplanarprojection":
		c.warn(MaterialXNode, c.n, "Set surface.triplanar on a .material file for a projection from three sides.", "the projection from three sides is replaced by the image filez on the UVs")
		return c.picture("filez", "periodic", "periodic", c.texcoord(0), "default")
	}
	c.warn(MaterialXNode, c.n, "Bake the node to an image before the export.", "nodes of the kind %s are not supported; the default is used", c.n.tag)
	return c.pass("default", "in", "in1", "bg")
}

// width is how many numbers an input has.
func (c *mxCall) width(name string) int {
	if v := c.input(name); v != nil && len(v.c) > 0 {
		return min(4, len(v.c))
	}
	return 1
}

// hsv scales the saturation and the brightness. Turning the hue takes more
// than a surface graph has.
func (c *mxCall) hsv(a, amount []*mxExpr) []*mxExpr {
	if !amount[0].is(0) {
		c.warn(MaterialXInput, c.n, "Turn the hue in the image.", "the shift of the hue is left out")
	}
	top := c.max(a[0], c.max(a[1], a[2]))
	out := append([]*mxExpr(nil), a...)
	for i := range 3 {
		out[i] = c.mul(amount[2], c.mix(top, a[i], amount[1]))
	}
	return out
}

func (c *mxCall) rotate(v []*mxExpr, degrees *mxExpr) []*mxExpr {
	angle := c.mul(degrees, c.num(math.Pi/180))
	sin, cos := c.op(mxSin, angle), c.op(mxSin, c.add(angle, c.num(math.Pi/2)))
	if angle.op == mxConst { // exact at right angles
		s, k := math.Sincos(angle.k)
		sin, cos = c.num(math.Round(s*1e12)/1e12), c.num(math.Round(k*1e12)/1e12)
	}
	return []*mxExpr{c.add(c.mul(cos, v[0]), c.mul(sin, v[1])), c.sub(c.mul(cos, v[1]), c.mul(sin, v[0]))}
}

func (c *mxCall) transform(uv, pivot, scale, offset []*mxExpr, rotate *mxExpr, translateFirst bool) []*mxExpr {
	pair := func(f func(a, b *mxExpr) *mxExpr, a, b []*mxExpr) []*mxExpr {
		return []*mxExpr{f(a[0], b[0]), f(a[1], b[1])}
	}
	uv = pair(c.sub, uv, pivot)
	if translateFirst {
		uv = pair(c.div, c.rotate(pair(c.sub, uv, offset), rotate), scale)
	} else {
		uv = pair(c.sub, c.rotate(pair(c.div, uv, scale), rotate), offset)
	}
	return pair(c.add, uv, pivot)
}

func (c *mxCall) place() *mxValue {
	if c.n.tag == "UsdTransform2d" {
		return c.result(c.transform(c.vec("in", 2, 0), c.vec("pivot", 2, 0), c.vec("scale", 2, 1), c.vec("translation", 2, 0), c.one("rotation", 0), false)...)
	}
	return c.result(c.transform(c.uv(), c.vec("pivot", 2, 0), c.vec("scale", 2, 1), c.vec("offset", 2, 0), c.one("rotate", 0), c.fixed("operationorder", 0) != 0)...)
}

// image reads one of the image nodes.
func (c *mxCall) image() *mxValue {
	uv := c.uv()
	switch c.n.tag {
	case "tiledimage":
		tiling, offset := c.vec("uvtiling", 2, 1), c.vec("uvoffset", 2, 0)
		size, tile := c.vec("realworldimagesize", 2, 1), c.vec("realworldtilesize", 2, 1)
		for i := range uv {
			uv[i] = c.mul(c.div(c.sub(c.mul(uv[i], tiling[i]), offset[i]), size[i]), tile[i])
		}
		return c.picture("file", "periodic", "periodic", uv, "default")
	case "UsdUVTexture":
		v := c.picture("file", c.text("wrapS", "periodic"), c.text("wrapT", "periodic"), uv, "fallback")
		scale, bias := c.vec("scale", 4, 1), c.vec("bias", 4, 0)
		for i := range v.c {
			v.c[i] = c.add(c.mul(v.c[i], scale[i]), bias[i])
		}
		if i := strings.Index("rgba", c.output); i >= 0 && len(c.output) == 1 {
			return c.result(c.fit(v.c, 4)[i])
		}
		return c.result(c.fit(v.c, 3)...)
	case "image":
		return c.picture("file", c.text("uaddressmode", "periodic"), c.text("vaddressmode", "periodic"), uv, "default")
	}
	// The glTF nodes place an image as KHR_texture_transform does.
	pivot := []float64{0, 1}
	if c.n.tag == "gltf_iridescence_thickness" {
		pivot = []float64{0, 0}
	}
	scale, offset := c.vec("scale", 2, 1), c.vec("offset", 2, 0)
	for i := range scale {
		scale[i] = c.div(c.num(1), scale[i])
	}
	offset[0] = c.sub(c.num(0), offset[0])
	order := 0.0
	if c.n.tag != "gltf_colorimage" {
		order = c.fixed("operationorder", 0)
	}
	uv = c.transform(uv, c.vec("pivot", 2, pivot...), scale, offset, c.sub(c.num(0), c.one("rotate", 0)), order != 0)
	size := c.size
	if c.n.tag == "gltf_colorimage" {
		c.size = 4
	} else if c.n.tag != "gltf_image" {
		c.size = 3
	}
	v := c.picture("file", c.text("uaddressmode", "periodic"), c.text("vaddressmode", "periodic"), uv, "default")
	c.size = size
	switch c.n.tag {
	case "gltf_image":
		factor := c.vec("factor", len(v.c), 1)
		for i := range v.c {
			v.c[i] = c.mul(v.c[i], factor[i])
		}
	case "gltf_colorimage":
		color, vertex := c.vec("color", 4, 1), c.vec("geomcolor", 4, 1)
		for i := range v.c {
			v.c[i] = c.mul(c.mul(color[i], v.c[i]), vertex[i])
		}
		if c.output == "outa" {
			return c.result(v.c[3])
		}
		return c.result(v.c[:3]...)
	case "gltf_normalmap":
		return c.normal(v.c, c.constant(1, 1).c)
	case "gltf_iridescence_thickness":
		return c.result(c.mix(c.one("thicknessMin", 100), c.one("thicknessMax", 400), v.c[1]))
	}
	return v
}

// normal reads a colour as a direction relative to the surface.
func (c *mxCall) normal(in, scale []*mxExpr) *mxValue {
	v := &mxValue{c: make([]*mxExpr, 3), tangent: true}
	for i := range v.c {
		v.c[i] = c.sub(c.mul(in[i], c.num(2)), c.num(1))
		if i < 2 {
			v.c[i] = c.mul(v.c[i], scale[i])
		}
	}
	return v
}

// bump turns a height into a normal. The step is one texel of the largest
// image that the height reads.
func (c *mxCall) bump() *mxValue {
	name := "in"
	if c.n.tag == "bump" {
		name = "height"
	}
	h, scale := c.one(name, 0), c.one("scale", 1)
	if h.pixel {
		c.warn(MaterialXNode, c.n, "Bake the height to an image.", "a bump from noise, positions or vertex colours is left out")
		h = c.num(0)
	}
	step := 1.0 / 1024
	h.walk(map[*mxExpr]bool{}, func(e *mxExpr) {
		if e.op == mxImage {
			step = min(step, 1/float64(max(e.image.w, e.image.h)))
		}
	})
	slope := func(op mxOp) *mxExpr {
		at := func(by float64) *mxExpr {
			return c.rebuild(h, map[*mxExpr]*mxExpr{}, func(e *mxExpr) *mxExpr {
				if e.op == op {
					return c.add(e, c.num(by))
				}
				return nil
			})
		}
		// The sixteenth keeps the strength of the Sobel filter that the
		// specification started from.
		return c.mul(c.mul(c.sub(at(-step), at(step)), c.num(1/(2*step)/16)), scale)
	}
	x, y, z := slope(mxU), slope(mxV), c.num(1)
	if c.n.tag == "bump" {
		return &mxValue{c: []*mxExpr{x, y, z}, tangent: true}
	}
	length := c.sqrt(c.dot([]*mxExpr{x, y, z}, []*mxExpr{x, y, z}))
	half := func(e *mxExpr) *mxExpr { return c.add(c.mul(c.div(e, length), c.num(.5)), c.num(.5)) }
	return c.result(half(x), half(y), half(z))
}

// noise uses the renderer's own pattern: the size and the strength are
// those of the document, the exact bumps are not.
func (c *mxCall) noise() *mxValue {
	c.warn(MaterialXNode, c.n, "Bake the noise to an image to keep its exact pattern.", "the noise gets the engine's own pattern of the same size and strength")
	var p []*mxExpr
	if strings.HasSuffix(c.n.tag, "2d") {
		p = c.uv()
	} else {
		v := c.input("position")
		if v == nil {
			v = c.geomprop(c.n, "Pobject")
		}
		q := c.fit(v.c, 3)
		// A slanted cut through two dimensions has no side that is constant.
		p = []*mxExpr{c.add(q[0], c.mul(q[2], c.num(.618))), c.add(q[1], c.mul(q[2], c.num(.786)))}
	}
	octaves, gain, lacunarity := 1, 1.0, 1.0
	if strings.HasPrefix(c.n.tag, "fractal") {
		octaves = min(4, max(1, int(c.fixed("octaves", 3))))
		gain, lacunarity = c.fixed("diminish", .5), c.fixed("lacunarity", 2)
	}
	sum, size, strength := c.num(0), 1.0, 1.0
	for i := range octaves {
		at := func(k int) *mxExpr { return c.add(c.mul(p[k], c.num(size)), c.num(float64(i)*17.3)) }
		n := c.sub(c.mul(c.op(mxNoise, at(0), at(1)), c.num(2)), c.num(1))
		sum = c.add(sum, c.mul(n, c.num(strength)))
		size, strength = size*lacunarity, strength*gain
	}
	amplitude, pivot := c.vec("amplitude", max(1, c.size), 1), c.one("pivot", 0)
	return c.each(func(i int) *mxExpr { return c.add(c.mul(sum, amplitude[i]), pivot) })
}

// picture reads the image that an input names.
func (c *mxCall) picture(input, wrapU, wrapV string, uv []*mxExpr, def string) *mxValue {
	n := max(1, c.size)
	if c.n.tag == "UsdUVTexture" {
		n = 4
	}
	file := c.n.inputs[input]
	name := ""
	if v := c.input(input); v != nil {
		name = v.text
	}
	space, prefix := "", ""
	// A file name that comes from elsewhere keeps the settings of that place.
	if at := c.origin(c.s, file); at != nil {
		space, prefix = at.inherited("colorspace"), at.inherited("fileprefix")
	}
	if !strings.HasPrefix(c.n.attrs["type"], "color") && c.n.tag != "gltf_colorimage" && (file == nil || file.attrs["colorspace"] == "") {
		space = "" // data has no colour space
	}
	m, primaries := c.bitmap(name, prefix, space, wrapU, wrapV, c.text("filtertype", "linear") == "closest")
	if m == nil {
		return c.result(c.vec(def, n, 0)...)
	}
	v := &mxValue{c: make([]*mxExpr, n)}
	for i := range v.c {
		v.c[i] = c.intern(mxKey{op: mxImage, in: [3]*mxExpr{uv[0], uv[1]}, image: m, ch: i})
	}
	v.c = c.primaries(v.c, primaries)
	return v
}

// origin finds the element that holds an input's value.
func (d *mxDoc) origin(s *mxScope, e *mxElem) *mxElem {
	for range mxMaxDepth {
		if e == nil || e.attrs["interfacename"] == "" || s == nil || s.caller == nil {
			return e
		}
		next := s.caller.inputs[e.attrs["interfacename"]]
		if next == nil {
			return e
		}
		e, s = next, s.outer
	}
	return e
}

func (c *mxCall) bitmap(name, prefix, space, wrapU, wrapV string, nearest bool) (*mxBitmap, string) {
	if name == "" {
		c.warn(MaterialXFile, c.n, "Name the image.", "the image has no file; its default is used")
		return nil, ""
	}
	transfer, primaries, ok := mxColorSpace(space)
	if !ok {
		c.warn(MaterialXInput, c.n, "Use srgb_texture, lin_rec709 or acescg.", "the colour space %q is not known and is read as linear", space)
	}
	bad := func(format string, args ...any) (*mxBitmap, string) {
		c.warn(MaterialXFile, c.n, "Save the image as .png or .jpg beside the document.", format, args...)
		return nil, ""
	}
	if strings.Contains(name, "<") {
		return bad("the file name %s stands for several images, which is not supported; the default is used", name)
	}
	ref := prefix + name
	if strings.HasPrefix(name, "/") {
		ref = name
	}
	p, err := c.in.Resolve(ref)
	if err != nil {
		return bad("the image %s is outside the asset folder; the default is used", name)
	}
	wraps := [2]string{wrapU, wrapV}
	for i, w := range wraps {
		switch w {
		case "periodic", "mirror", "clamp":
		case "repeat":
			wraps[i] = "periodic"
		case "constant", "black":
			c.warn(MaterialXInput, c.n, "Use clamp or periodic.", "outside of its edge the image goes on with the colour of the edge")
			wraps[i] = "clamp"
		default:
			wraps[i] = "periodic"
		}
	}
	key := strings.Join([]string{p, wraps[0], wraps[1], string(rune('0' + transfer)), map[bool]string{true: "nearest"}[nearest]}, "\x00")
	if m, ok := c.bitmaps[key]; ok {
		return m, primaries
	}
	file, ok := c.files[p]
	if !ok {
		data, err := c.in.ReadFile(p)
		if err != nil {
			// Without its image the material would look wrong, not plain.
			if c.err == nil {
				c.err = fmt.Errorf("%s: %w", c.n.path(), err)
			}
			return nil, ""
		}
		rgba, w, h, err := c.load(data)
		if err != nil {
			c.bitmaps[key] = nil
			return bad("the image %s cannot be read (%v); the default is used", name, err)
		}
		file = &mxBitmap{name: p, w: w, h: h, pix: rgba}
		c.files[p] = file
	}
	m := *file
	m.wrapU, m.wrapV, m.nearest = wraps[0], wraps[1], nearest
	for i := range m.table {
		if transfer == mxSRGB {
			m.table[i] = float64(toLinear(byte(i))) / 65535
		} else {
			m.table[i] = mxDecode(transfer, float64(i)/255)
		}
	}
	c.bitmaps[key] = &m
	return &m, primaries
}

// settle replaces what only the renderer knows by a plain value, so that a
// texture or a factor can hold the rest.
func (d *mxDoc) settle(e *mxExpr) *mxExpr {
	return d.rebuild(e, map[*mxExpr]*mxExpr{}, func(e *mxExpr) *mxExpr {
		switch {
		case e.op == mxNoise:
			return d.num(.5)
		case e.op == mxFaceY || e.op == mxFacing || e.op >= mxRed && e.op <= mxBlue:
			return d.num(1)
		case e.op >= mxWorldX && e.op <= mxNoise:
			return d.num(0)
		}
		return nil
	})
}
