package person

import "math"

// build is how somebody is made, relative to the middle.
type build struct {
	name            string
	shoulder, chest float64 // width, depth
	waist, seat     float64
	limb            float64 // thickness
	bust, long      float64 // of the coat below the hips, in metres
}

func builds() []build {
	return []build{
		{name: "slim", shoulder: .97, chest: .95, waist: .92, seat: .95, limb: .92},
		{name: "broad", shoulder: 1.08, chest: 1.1, waist: 1.08, seat: 1, limb: 1.08},
		{name: "round", shoulder: 1.02, chest: 1.16, waist: 1.36, seat: 1.14, limb: 1.07},
		{name: "soft", shoulder: .9, chest: .92, waist: .88, seat: 1.06, limb: .88, bust: 1, long: .1},
	}
}

// The cells of a clothes texture.
const (
	cellTop = iota
	cellLegs
	cellShoes
	cellSkin
	cellTrim
	cellSole
	numCells
)

func cellUV(c int) [2]float32 { return [2]float32{(float32(c) + .5) / 8, .5} }

// bodyOf makes the body below the head: clothes, neck and hands.
func bodyOf(b build) *shape {
	s := &shape{name: "body " + b.name}
	j := skeleton()
	at := func(i int) vec { return from32(j[i].at) }
	shoulder, elbow, wrist := at(armL), at(foreL), at(handL)
	hip, knee, foot := at(thighL), at(shinL), at(footL)
	along := wrist.sub(elbow).unit()

	// The coat, closed, with a fillet into the sleeves.
	hem := .90 - b.long
	top := blend(.05,
		ball(vec{0, 1.30, -.004}, vec{.155 * b.shoulder, .20, .104 * b.chest}),
		ball(vec{0, 1.10, .004 + .02*(b.waist-1)}, vec{.136 * b.waist, .19, .100 * b.waist}),
		ball(vec{0, .95, 0}, vec{.166 * b.seat, .15, .120 * b.seat}),
		both(bone(vec{0, 1.425, -.012}, vec{.150 * b.shoulder, 1.418, -.012}, .055, .052)),
		both(bone(vec{.13, 1.43, -.016}, vec{.02, 1.464, -.024}, .030, .034)),
		both(blend(.012, bone(shoulder, elbow, .052*b.limb, .041*b.limb), bone(elbow, wrist.sub(along.mul(.004)), .041*b.limb, .034*b.limb))))
	if b.bust > 0 {
		top = blend(.05, top, both(ball(vec{.052, 1.285, .046}, vec{.064, .072, .041})))
	}
	if b.long > 0 {
		top = blend(.05, top, ball(vec{0, .86, 0}, vec{.168 * b.seat, .16, .128 * b.seat}))
	}
	top = above(hem, .035, top)
	// The sleeve ends at the wrist.
	top = carve(.006, top, both(func(p vec) float64 { return max(wrist.sub(p).dot(along)+.006, p.sub(wrist).len()-.09) }))
	coat := among(.05,
		limb{hips, vec{0, .86, 0}, vec{0, 1.0, 0}, .13}, limb{spine, vec{0, 1.09, 0}, vec{0, 1.20, 0}, .12},
		limb{chest, vec{0, 1.28, 0}, vec{.09, 1.40, 0}, .10}, limb{chest, vec{0, 1.28, 0}, vec{-.09, 1.40, 0}, .10},
		limb{armL, shoulder.add(vec{.012, -.01, 0}), elbow, .046}, limb{foreL, elbow, wrist, .04},
		limb{armR, shoulder.add(vec{.012, -.01, 0}).mirrored(), elbow.mirrored(), .046}, limb{foreR, elbow.mirrored(), wrist.mirrored(), .04},
		limb{thighL, vec{.1, .80, 0}, vec{.1, .60, 0}, .05}, limb{thighR, vec{-.1, .80, 0}, vec{-.1, .60, 0}, .05})
	s.add(skinOf(top, vec{-.60, hem - .04, -.20}, vec{.60, 1.58, .24}, .0175), cellUV(cellTop), coat)

	// A collar.
	tilt := vec{0, 1, .28}.unit()
	s.add(skinOf(ring(vec{0, 1.500, -.016}, tilt, .057, .0140), vec{-.09, 1.44, -.1}, vec{.09, 1.56, .08}, .0075), cellUV(cellTrim),
		among(.05, limb{chest, vec{0, 1.40, -.01}, vec{0, 1.46, -.01}, .05}, limb{neck, vec{0, 1.50, -.02}, vec{0, 1.56, 0}, .05}))

	// Trousers.
	leg := blend(.03,
		ball(vec{0, .955, 0}, vec{.150 * b.seat, .115, .106 * b.seat}),
		both(bone(hip.add(vec{-.004, -.03, 0}), knee, .080*b.limb, .058*b.limb)))
	leg = blend(.012, leg, both(bone(knee, foot.add(vec{0, -.02, -.006}), .056*b.limb, .050*b.limb)))
	// A gap between the legs below the crotch.
	leg = above(.052, .008, leg)
	left := among(.05, limb{hips, vec{0, .97, 0}, vec{0, 1.02, 0}, .13}, limb{thighL, hip.add(vec{0, -.06, 0}), knee, .065}, limb{shinL, knee, foot, .055})
	right := among(.05, limb{hips, vec{0, .97, 0}, vec{0, 1.02, 0}, .13}, limb{thighR, hip.add(vec{0, -.06, 0}).mirrored(), knee.mirrored(), .065}, limb{shinR, knee.mirrored(), foot.mirrored(), .055})
	mid := among(.06, limb{hips, vec{0, .95, 0}, vec{0, 1.02, 0}, .13},
		limb{thighL, hip.add(vec{0, -.06, 0}), knee, .065}, limb{thighR, hip.add(vec{0, -.06, 0}).mirrored(), knee.mirrored(), .065})
	s.add(skinOf(leg, vec{-.22, .03, -.18}, vec{.22, 1.1, .18}, .0165), cellUV(cellLegs), func(p vec) (in influence) {
		switch {
		case p[1] > .80:
			return mid(p)
		case p[0] > 0:
			return left(p)
		}
		return right(p)
	})

	// Shoes: the upper, and a sole under it.
	shoe := func(side float64) {
		x := side * hipSide
		out := side * .006
		last := func(grow float64) solid {
			return blend(.03,
				bone(vec{x, .040, -.030}, vec{x, .036, .04}, .036+grow, .036+grow),
				bone(vec{x, .034, .04}, vec{x + out, .028, .115}, .038+grow, .042+grow),
				bone(vec{x + out, .026, .115}, vec{x + out*.6, .020, .165}, .041+grow, .031+grow))
		}
		upper := blend(.02, last(0), bone(vec{x, .06, -.012}, vec{x, .108, -.012}, .044, .040))
		f, t := footL, toeL
		if side < 0 {
			f, t = footR, toeR
		}
		bind := func(p vec) influence {
			w := step(ballAhead-.03, ballAhead+.03, p[2])
			return two(f, t, w)
		}
		s.add(skinOf(above(.014, .003, upper), vec{x - .08, -.01, -.11}, vec{x + .08, .18, .24}, .0105), cellUV(cellShoes), bind)
		sole := func(p vec) float64 { return math.Max(last(.003)(vec{p[0], .03, p[2]}), math.Abs(p[1]-.0095)-.0095) }
		s.add(skinOf(sole, vec{x - .08, -.012, -.11}, vec{x + .08, .04, .24}, .0085), cellUV(cellSole), bind)
	}
	shoe(1)
	shoe(-1)

	// Hands, a little curled, thumbs ahead.
	hand := func(side float64) {
		in := vec{-.766, -.643, 0} // towards the body
		p := func(a, z, n float64) vec { return wrist.add(along.mul(a)).add(vec{0, 0, z}).add(in.mul(n)) }
		palm := blend(.02, bone(p(-.012, 0, 0), p(.03, .002, 0), .024, .026),
			bone(p(.035, .020, .001), p(.082, .023, .002), .0155, .0125), bone(p(.035, .002, 0), p(.086, .004, 0), .0165, .0130),
			bone(p(.035, -.017, .001), p(.080, -.018, .002), .0155, .0120))
		for _, f := range [][4]float64{{.084, .0285, .066, .0082}, {.088, .0100, .076, .0086}, {.086, -.0090, .070, .0084}, {.080, -.0265, .054, .0076}} {
			a, b, c := p(f[0], f[1], .003), p(f[0]+f[2]*.55, f[1]*1.04, .010), p(f[0]+f[2]*.95, f[1]*1.05, .026)
			palm = blend(.004, palm, bone(a, b, f[3]*1.08, f[3]), bone(b, c, f[3], f[3]*.88))
		}
		palm = blend(.010, palm, bone(p(.022, .022, .004), p(.056, .043, .012), .0130, .0100), bone(p(.056, .043, .012), p(.084, .046, .020), .0098, .0084))
		bound := handL
		fore := foreL
		hi, lo := vec{.69, 1.06, .09}, vec{.46, .80, -.09}
		shape := palm
		if side < 0 {
			shape = func(q vec) float64 { return palm(q.mirrored()) }
			hi[0], lo[0] = -.46, -.69
			bound, fore = handR, foreR
		}
		s.add(skinOf(shape, lo, hi, .0052), cellUV(cellSkin), func(q vec) influence {
			if side < 0 {
				q = q.mirrored()
			}
			return two(fore, bound, step(-.02, .02, q.sub(wrist).dot(along)))
		})
	}
	hand(1)
	hand(-1)

	// The neck, up into the head.
	throat := blend(.03, bone(vec{0, 1.42, -.020}, vec{0, 1.61, -.010}, .050*b.limb, .046*b.limb),
		both(bone(vec{.018, 1.46, .022}, vec{.034, 1.585, -.012}, .013, .017)))
	s.add(skinOf(throat, vec{-.09, 1.34, -.1}, vec{.09, 1.67, .09}, .0105), cellUV(cellSkin),
		among(.06, limb{chest, vec{0, 1.36, 0}, vec{0, 1.44, 0}, .05}, limb{neck, vec{0, 1.48, -.01}, vec{0, 1.54, 0}, .05}, limb{head, vec{0, 1.59, 0}, vec{0, 1.65, 0}, .05}))
	return s
}
