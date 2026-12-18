package person

import (
	"math"
)

// The shapes that a mouth takes, the lids, and what a face does besides. A
// script names them.
const (
	VisemeOpen  = "viseme.aa" // father
	VisemeWide  = "viseme.ee" // see
	VisemeRound = "viseme.oh" // go
	VisemeSmall = "viseme.oo" // you
	VisemeShut  = "viseme.mm" // m, b, p
	VisemeTeeth = "viseme.ff" // f, v
	VisemeRest  = "viseme.dd" // t, d, n, l, s
	Blink       = "blink"
	Smile       = "smile"
	Brows       = "brows"
)

// Morphs are all of them, in the order of the meshes.
func Morphs() []string {
	return []string{VisemeOpen, VisemeWide, VisemeRound, VisemeSmall, VisemeShut, VisemeTeeth, VisemeRest, Blink, Smile, Brows}
}

// The face is measured from the pivot of the head.
const (
	eyeSide, eyeUp, eyeAhead = 0.0320, 0.118, 0.0700
	eyeRadius                = 0.0142
	mouthUp, mouthAhead      = 0.046, 0.094
	mouthHalf                = 0.0245 // width
)

// feature is how one head differs from the others.
type feature struct {
	name        string
	wide, jaw   float64 // relative
	nose, cheek float64
}

func features() []feature {
	return []feature{
		{"oval", .97, .93, .94, 1},
		{"square", 1.03, 1.12, 1.12, .96},
		{"round", 1.06, 1.04, .98, 1.16},
	}
}

// skull is the head without lips, eyes, ears and hair.
func skull(f feature) solid {
	cranium := ball(vec{0, .138, -.006}, vec{.0755 * f.wide, .090, .095})
	face := ball(vec{0, .078, .026}, vec{.0600 * f.wide, .084, .0665})
	jaw := both(bone(vec{.016 * f.jaw, .014, .058}, vec{.042 * f.jaw, .052, .010}, .018, .021))
	chin := ball(vec{0, .010, .072}, vec{.020 * f.jaw, .016, .017})
	cheek := both(ball(vec{.034 * f.wide, .080, .055}, vec{.026 * f.cheek, .024 * f.cheek, .0245}))
	muzzle := ball(vec{0, mouthUp, .064}, vec{.034, .030, .030})
	s := blend(.032, cranium, face)
	s = blend(.028, s, jaw, chin, cheek, muzzle)
	s = blend(.016, s, both(bone(vec{.012, .1395, .0800}, vec{.044, .1385, .0660}, .0075, .0080)))
	s = carve(.012, s, both(ball(vec{eyeSide, eyeUp - .001, eyeAhead + .0150}, vec{.0185, .0115, .0130})))
	// Skin closes around the lids and leaves the eyes free.
	s = blend(.010, s, both(ball(vec{eyeSide, eyeUp, eyeAhead}, vec{eyeRadius + .0012, eyeRadius + .0012, eyeRadius + .0012})))
	s = carve(.003, s, both(ball(vec{eyeSide, eyeUp - .0006, eyeAhead + .0130}, vec{.0130, .0078, .0130})))
	return blend(.012, s,
		bone(vec{0, .124, .0845}, vec{0, .084, .1010 + .004*f.nose}, .0062, .0095*f.nose),
		both(ball(vec{.0100 * f.nose, .0775, .0930}, vec{.0070, .0062, .0080})))
}

// centre is what the head is drawn around: from here every point of the skull
// is in sight.
func centre() vec { return vec{0, .098, .008} }

// cast is the distance from the centre to the surface in a direction.
func cast(s solid, dir vec) float64 {
	in, out := .02, .20
	for out > in { // the outermost surface
		d := s(centre().add(dir.mul(out)))
		if d <= 0 {
			break
		}
		out -= max(d*.5, .002)
	}
	in, out = out, out+.004
	for range 9 {
		if mid := (in + out) / 2; s(centre().add(dir.mul(mid))) < 0 {
			in = mid
		} else {
			out = mid
		}
	}
	return (in + out) / 2
}

// The net over the head is rings around the mouth, out from the line where
// the lips meet to the back of the neck, and in from there to the throat.
const (
	around    = 72 // vertices in a ring, and one more to close the texture
	inside    = 5  // rings within the mouth
	lipRings  = 5  // from the line of the lips to their edge
	faceRings = 40
	rings     = inside + lipRings + faceRings
)

// The face uses the upper part of its texture, and flat colours the rest.
const faceShare = .9

const (
	flatSkin = iota
	flatTeeth
	flatTongue
	flatLash
	flatEar
	flatLid
)

func flatUV(c int) [2]float32 { return [2]float32{(float32(c) + .5) / 8, .96} }

// mark is what a vertex of the head belongs to, for the targets.
type mark struct {
	ring  int     // -1 for what is not on the net
	angle float64 // around the mouth, 0 to the left, a quarter turn up
	x, y  float64 // on the chart, from the middle of the mouth
	jaw   float64 // how much it goes with the jaw
	lid   int     // 1 upper, 2 lower
	open  vec     // of a lid: where it goes to close
}

// chart is the place of a ring on a sheet laid over the face, in metres from
// the middle of the mouth.
func chart(ring int, angle float64) (x, y float64) {
	sin, cos := math.Sincos(angle)
	k := ring - inside // 0 is the line of the lips
	up := sin >= 0
	switch {
	case k < 0: // within
		return mouthHalf * cos, 0
	case k <= lipRings:
		t := float64(k) / lipRings
		h := .0098
		if up {
			h = .0078 * (1 - .16*math.Exp(-sq(cos/.16))) // the bow of the upper lip
		}
		// The line itself dips in the middle of the upper lip.
		return (mouthHalf + .0030*t) * cos, h*t*math.Pow(math.Abs(sin), .85)*sign(sin) + .0010*(1-t)*(sq(cos)-.35)
	}
	t := float64(k-lipRings) / faceRings
	r := .0130 + .0025*float64(k-lipRings) + (math.Pi*chartSize-.0130-.0025*faceRings)*math.Pow(t, 2.6)
	round := step(0, .030, r-.0130)
	w, h := mix(mouthHalf+.0030+(r-.0130)*.75, r, round), mix(.0090+(r-.0130)*.85, r, round)
	return w * cos, h * sin
}

// chartSize is the radius that the sheet is wrapped around.
const chartSize = .1

func sq(x float64) float64 { return x * x }
func sign(x float64) float64 {
	if x < 0 {
		return -1
	}
	return 1
}

// wrap is the direction from the centre to a point of the chart.
func wrap(x, y float64) vec {
	m := vec{0, mouthUp, mouthAhead}.sub(centre()).unit()
	right, up := vec{1, 0, 0}, m.cross(vec{1, 0, 0})
	r := math.Hypot(x, y)
	if r < 1e-9 {
		return m
	}
	sin, cos := math.Sincos(r / chartSize)
	return m.mul(cos).add(right.mul(x / r * sin)).add(up.mul(y / r * sin))
}

// headOf makes the head: the face, the mouth, the lids and the ears.
func headOf(f feature) *shape {
	s := &shape{name: "head " + f.name}
	bone := skull(f)
	var marks []mark
	inward := vec{0, .12, -1}.unit()
	put := func(p vec, uv [2]float32, m mark) uint32 {
		s.at, s.uv, s.bind, marks = append(s.at, p), append(s.uv, uv), append(s.bind, only(head)(p)), append(marks, m)
		return uint32(len(s.at) - 1)
	}
	for r := range rings {
		for a := range around + 1 {
			angle := 2 * math.Pi * float64(a%around) / around
			x, y := chart(r, angle)
			dir := wrap(x, y)
			p := centre().add(dir.mul(cast(bone, dir)))
			m := mark{ring: r, angle: angle, x: x, y: y}
			if k := r - inside; k >= 0 && k <= lipRings+1 {
				t := min(float64(k)/lipRings, 1) // lips stand out, most in the middle
				full := .0040
				if y < 0 {
					full = .0050
				}
				out := full * math.Sin(math.Pi*math.Pow(t, .62)) * math.Pow(math.Abs(math.Sin(angle)), .5)
				p = p.add(inward.mul(-out + .0012*(1-t)))
			} else if k < 0 { // back into the mouth, and wider there
				t := float64(-k) / inside
				p = p.add(inward.mul(.0012 + .040*math.Pow(t, 1.3))).add(vec{-.35 * x * t, .014 * math.Sin(angle) * math.Sin(math.Pi*min(t, .93)), 0})
			}
			low := clamp01(-math.Sin(angle) * 1.25)
			if r > inside+lipRings {
				low = mix(low, step(.002, -.020, y), step(0, 12, float64(r-inside-lipRings)))
			}
			m.jaw = low * step(-.045, .035, p[2])
			put(p, [2]float32{float32(a) / around, faceShare * (float32(r) + .5) / rings}, m)
		}
	}
	for r := range rings - 1 {
		for a := range around {
			i := uint32(r*(around+1) + a)
			j := i + around + 1
			s.faces = append(s.faces, [3]uint32{i, j, i + 1}, [3]uint32{i + 1, j, j + 1})
		}
	}
	// The throat and the nape are closed by a point each.
	for _, r := range []int{0, rings - 1} {
		var mid vec
		for a := range around {
			mid = mid.add(s.at[r*(around+1)+a].mul(1. / around))
		}
		c := put(mid, [2]float32{.5, faceShare * (float32(r) + .5) / rings}, mark{ring: r, jaw: .5 * float64(1-min(r, 1))})
		for a := range around {
			i := uint32(r*(around+1) + a)
			if r == 0 {
				s.faces = append(s.faces, [3]uint32{c, i, i + 1})
			} else {
				s.faces = append(s.faces, [3]uint32{c, i + 1, i})
			}
		}
	}

	// sheet adds a patch of n by m vertices. Its front is where u cross v
	// points.
	sheet := func(n, m, colour int, at func(u, v float64) (vec, mark)) {
		base := uint32(len(s.at))
		for j := range m + 1 {
			for i := range n + 1 {
				p, k := at(float64(i)/float64(n), float64(j)/float64(m))
				k.ring = -1
				put(p, flatUV(colour), k)
			}
		}
		for j := range m {
			for i := range n {
				a := base + uint32(j*(n+1)+i)
				b := a + uint32(n) + 1
				s.faces = append(s.faces, [3]uint32{a, a + 1, b}, [3]uint32{a + 1, b + 1, b})
			}
		}
	}
	lips := centre().add(wrap(0, 0).mul(cast(bone, wrap(0, 0))))
	for _, upper := range []bool{true, false} { // teeth, in an arch
		sheet(16, 3, flatTeeth, func(u, v float64) (vec, mark) {
			a := (u - .5) * 2.1
			edge, size, jaw := -.0040, .0135, 0.
			if !upper {
				edge, size, jaw = -.0112, .0088, 1.
			}
			y := edge + v*size
			return lips.add(vec{.0190 * math.Sin(a), y, -.0080 - .026*(1-math.Cos(a)) - .0012*sq(2*v-1)}), mark{jaw: jaw}
		})
	}
	sheet(10, 6, flatTongue, func(u, v float64) (vec, mark) {
		a := (u - .5) * 2
		a = -a // up is the front
		return lips.add(vec{.0155 * a, -.0090 - .0040*a*a - .0030*sq(v*1.1), -.012 - .026*(1-v) - .004*a*a*v}), mark{jaw: .95}
	})

	// The lids are shells a little larger than the eyes.
	for _, side := range []float64{1, -1} {
		e := vec{side * eyeSide, eyeUp, eyeAhead}
		for lid := 1; lid <= 2; lid++ {
			// The edge of a lid over the eye, in radians up, by how far the
			// corner of the eye is.
			edge := func(a float64, shut bool) float64 {
				c := math.Pow(math.Cos(a/corner*math.Pi/2), .8)
				switch {
				case shut:
					return -.05 - .20*c
				case lid == 1:
					return -.05 + .40*c
				}
				return -.05 - .31*c
			}
			point := func(a, up, r float64) vec {
				return e.add(vec{math.Sin(a) * math.Cos(up), math.Sin(up), math.Cos(a) * math.Cos(up)}.mul(r))
			}
			far := 1.35
			if lid == 2 {
				far = -1.25
			}
			place := func(u, v float64, r float64) (vec, mark) {
				a := (u - .5) * 2 * corner
				at := func(shut bool) vec { return point(a, mix(edge(a, shut), far, v), r) }
				return at(false), mark{lid: lid, open: at(true)}
			}
			flip := func(u, v float64) (float64, float64) {
				if lid == 2 {
					return 1 - u, v
				}
				return u, v
			}
			sheet(20, 9, flatLid, func(u, v float64) (vec, mark) {
				u, v = flip(u, v)
				// It dives under the skin at its far end and at the corners.
				v = v*v*.6 + v*.4
				return place(u, v, eyeRadius+max(.0024-.0062*v*v-.0010*math.Pow(math.Abs(2*u-1), 4), .0003))
			})
			colour := flatLid
			if lid == 1 {
				colour = flatLash
			}
			sheet(20, 1, colour, func(u, v float64) (vec, mark) { // the rim
				u, v = flip(u, v)
				return place(u, 0, mix(eyeRadius+.0002, eyeRadius+.0025, v))
			})
			if lid == 1 {
				sheet(20, 1, flatLash, func(u, v float64) (vec, mark) { // lashes
					return place(u, -.018*(1-v), mix(eyeRadius+.0046, eyeRadius+.0024, v))
				})
			}
		}
		// An ear.
		ear := blend(.006, ball(vec{side * .0790 * f.wide, .112, -.014}, vec{.0085, .0300, .0185}), ball(vec{side * .0770 * f.wide, .088, -.008}, vec{.0065, .0110, .0095}))
		ear = carve(.006, ear, ball(vec{side * .0900 * f.wide, .115, -.009}, vec{.0090, .0190, .0105}))
		lo, hi := vec{.064, .06, -.05}, vec{.098, .16, .02}
		if side < 0 {
			lo[0], hi[0] = -.098, -.064
		}
		net := skinOf(ear, lo, hi, .0042)
		s.normal = make([]vec, len(s.at))
		s.add(net, flatUV(flatEar), only(head))
		for range net.at {
			marks = append(marks, mark{ring: -1})
		}
	}
	s.normal = normals(s.at, s.faces, welds(s.at))
	s.morph(marks, lips)
	up := vec{0, headUp, 0}
	for i := range s.at {
		s.at[i] = s.at[i].add(up)
	}
	return s
}

// corner is how far around the eye its corners are, in radians.
const corner = 1.12

// mouth is how the jaw and the lips stand.
type mouth struct {
	open       float64 // the jaw, in radians
	wide       float64 // the corners, relative
	ahead      float64 // the lips, in metres
	lift, curl float64 // the upper lip up, the lower one up and in
	press      float64 // the lips together
	corners    float64 // up
	cheeks     float64
}

func mouths() map[string]mouth {
	return map[string]mouth{
		VisemeOpen:  {open: .255, wide: .95, lift: .0022},
		VisemeWide:  {open: .085, wide: 1.16, lift: .0030, corners: .0010},
		VisemeRound: {open: .165, wide: .74, ahead: .0050, lift: .0010},
		VisemeSmall: {open: .060, wide: .56, ahead: .0085, lift: .0016},
		VisemeShut:  {wide: .97, press: 1},
		VisemeTeeth: {open: .028, lift: .0040, curl: .0030},
		VisemeRest:  {open: .070, wide: 1.03, lift: .0014},
		Smile:       {wide: 1.17, corners: .0062, lift: .0006, cheeks: 1},
	}
}

// morph makes the targets.
func (s *shape) morph(marks []mark, lips vec) {
	hinge := vec{0, .078, -.004}
	all := mouths()
	for _, name := range Morphs() {
		t := target{name: name, move: make([]vec, len(s.at))}
		m, speaks := all[name]
		if m.wide == 0 {
			m.wide = 1
		}
		for i, k := range marks {
			p := s.at[i]
			var d vec
			if speaks && k.lid == 0 && (k.ring >= 0 || k.jaw > 0) {
				if k.jaw > 0 && m.open > 0 { // about the hinge
					q := p.sub(hinge)
					sin, cos := math.Sincos(m.open * k.jaw)
					d = vec{0, q[1]*cos - q[2]*sin - q[1], q[1]*sin + q[2]*cos - q[2]}
				}
				if k.ring >= 0 {
					near := 1.0 // how much of the lips it is
					if out := k.ring - inside - lipRings; out > 0 {
						near = math.Exp(-sq(float64(out) / 5.5))
					} else if k.ring < inside {
						near = math.Pow(float64(k.ring)/inside, 1.5)
					}
					sin := math.Sin(k.angle)
					up, down := clamp01(sin*1.5), clamp01(-sin*1.5)
					d[0] += k.x * (m.wide - 1) * near
					d[2] += m.ahead*near - math.Abs(m.wide-1)*.018*sq(k.x/mouthHalf)*near*step(.9, 1.1, m.wide)
					d[1] += m.lift * near * up
					d = d.add(vec{0, m.curl, -m.curl * .9}.mul(near * down))
					side := math.Exp(-sq((math.Abs(k.x)-.026)/.013)) * math.Exp(-sq(k.y/.020))
					d[1] += m.corners * side
					if m.press > 0 && k.ring <= inside+lipRings {
						d = d.add(vec{0, -k.y * .42, -.0022 * math.Abs(sin)}.mul(m.press * near))
					}
					if m.cheeks > 0 {
						c := math.Exp(-sq((math.Abs(p[0])-.040)/.014) - sq((p[1]-.074)/.016))
						d = d.add(vec{sign(p[0]) * .0015, .0034, .0020}.mul(c * m.cheeks * step(0, .04, p[2])))
					}
				}
			}
			switch {
			case name == Blink && k.lid > 0:
				d = k.open.sub(p)
			case name == Smile && k.lid == 2:
				d = k.open.sub(p).mul(.28)
			case name == Brows && k.ring >= 0:
				d = vec{0, .0052, 0}.mul(math.Exp(-sq((p[1]-.146)/.013)) * step(.02, .06, p[2]) * step(.066, .040, math.Abs(p[0])))
			}
			t.move[i] = d
		}
		s.targets = append(s.targets, t)
	}
}

// eyesOf makes both eyeballs, whose fronts are the poles of their texture.
func eyesOf() *shape {
	s := &shape{name: "eyes"}
	const round, deep = 32, 20
	for _, j := range []int{eyeL, eyeR} {
		e := from32(skeleton()[j].at)
		base := uint32(len(s.at))
		for r := range deep + 1 {
			a := math.Pi * float64(r) / deep
			a = a * (.45 + .55*a/math.Pi) // finer ahead
			for c := range round + 1 {
				sin, cos := math.Sincos(2 * math.Pi * float64(c%round) / round)
				n := vec{math.Sin(a) * cos, math.Sin(a) * sin, math.Cos(a)}
				s.at, s.normal = append(s.at, e.add(n.mul(eyeRadius))), append(s.normal, n)
				s.uv, s.bind = append(s.uv, [2]float32{float32(c) / round, float32(a / math.Pi)}), append(s.bind, only(j)(n))
			}
		}
		for r := range uint32(deep) {
			for c := range uint32(round) {
				i := base + r*(round+1) + c
				k := i + round + 1
				s.faces = append(s.faces, [3]uint32{i, k, i + 1}, [3]uint32{i + 1, k, k + 1})
			}
		}
	}
	return s
}

// style is a way to wear hair.
type style struct {
	name string
	// The hairline: how far up it is over the face, beside the ear and at the
	// nape, in radians from the centre of the head.
	front, side, nape float64
	thick, crown      float64 // in metres, at the sides and on top
	bun               bool
}

func styles() []style {
	return []style{
		{name: "short", front: .86, side: .02, nape: -.42, thick: .0065, crown: .015},
		{name: "cropped", front: .92, side: .12, nape: -.35, thick: .0035, crown: .0055},
		{name: "bob", front: .84, side: -.62, nape: -.80, thick: .018, crown: .017},
		{name: "bun", front: .90, side: -.02, nape: -.46, thick: .0060, crown: .0085, bun: true},
	}
}

// hairOf is a shell over the skull that dips under the skin where the hair
// ends, and stops there: an open mouth shows what is behind the face.
func hairOf(h style, f feature) *shape {
	s := &shape{name: "hair " + h.name + " " + f.name}
	bone := skull(f)
	const round, high = 96, 60
	var under []bool
	for r := range high + 1 {
		up := math.Pi/2 - math.Pi*.86*float64(r)/high
		for c := range round + 1 {
			az := 2 * math.Pi * float64(c%round) / round // 0 is ahead
			dir := vec{math.Sin(az) * math.Cos(up), math.Sin(up), math.Cos(az) * math.Cos(up)}
			away := math.Abs(math.Remainder(az, 2*math.Pi))
			var line float64
			if away < 1.45 { // over the face, then down before the ear
				line = mix(h.front, h.side, step(.62, 1.42, away))
			} else {
				line = mix(h.side, h.nape, step(1.75, 2.5, away))
			}
			line += (.020*math.Sin(7*az+.6) + .012*math.Sin(13*az)) * step(.2, .9, away)
			in := up - line
			locks := 1 + .13*math.Sin(26*az+3*math.Sin(3*up)+2*up) + .06*math.Sin(57*az+5*up)
			thick := mix(h.thick, h.crown, step(.2, 1.2, up)) * locks * step(0, .30, in)
			if h.side < -.3 { // over the ears
				thick += .013 * math.Exp(-sq((away-1.68)/.30)-sq((up-.08)/.34))
			}
			d := cast(bone, dir) + thick - .006*step(.05, -.10, in)
			p := centre().add(dir.mul(d)).add(vec{0, headUp, 0})
			s.at, s.uv, s.bind = append(s.at, p), append(s.uv, [2]float32{.5, .5}), append(s.bind, only(head)(p))
			under = append(under, in < -.12)
		}
	}
	for r := range uint32(high) {
		for c := range uint32(round) {
			i := r*(round+1) + c
			k := i + round + 1
			if !under[i] || !under[i+1] {
				s.faces = append(s.faces, [3]uint32{i, k, i + 1}, [3]uint32{i + 1, k, k + 1})
			}
		}
	}
	s.normal = normals(s.at, s.faces, welds(s.at))
	s.drop()
	if h.bun {
		s.add(skinOf(ball(vec{0, headUp + .195, -.092}, vec{.034, .031, .031}), vec{-.05, headUp + .14, -.14}, vec{.05, headUp + .25, -.04}, .007), [2]float32{.5, .5}, only(head))
	}
	return s
}
