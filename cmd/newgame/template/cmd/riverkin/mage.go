package main

// The folded peak and its lantern curl against the lean of the hood. Keep
// the opening tilted up toward the camera even when the mage bows.
func (s *sculpt) hood() {
	h, f := rigid(head), rigid(tip)
	s.cloth(20,
		ring{vec{0, .46, 0}, 0, 0, 0, h, indigo},
		ring{vec{0, .50, 0}, .54, .48, 0, h, indigo},
		ring{vec{0, .68, 0}, .71, .59, 0, h, tide},
		ring{vec{0, 1.02, 0}, .786, .69, 0, h, tide},
		ring{vec{0, 1.33, -.055}, .763, .65, 0, h, tide},
		ring{vec{0, 1.5, -.091}, .664, .56, 0, h, tide},
		ring{vec{.024, 1.59, -.11}, .59, .51, 0, blend(head, tip, .13), foam},
		ring{vec{.05, 1.68, -.15}, .533, .46, 0, blend(head, tip, .26), tide},
		ring{vec{.04, 1.83, -.19}, .46, .41, 8, blend(head, tip, .53), tide},
		ring{vec{-.03, 2.02, -.23}, .385, .336, 24, blend(head, tip, .75), tide},
		ring{vec{-.18, 2.183, -.25}, .28, .262, 48, f, tide},
		ring{vec{-.39, 2.256, -.23}, .21, .205, 78, f, tide},
		ring{vec{-.62, 2.236, -.19}, .155, .151, 103, f, tide},
		ring{vec{-.81, 2.13, -.14}, .108, .1, 127, f, tide},
		ring{vec{-.86, 2.065, -.116}, .097, .092, 143, f, gold},
		ring{vec{-.94, 1.916, -.08}, .028, .03, 161, f, indigo},
		ring{vec{-.94, 1.89, -.08}, 0, 0, 160, f, indigo})
	s.oval(gold, f, vec{-.946, 1.848, -.08}, vec{.112, .119, .112}, Y, 10)
	s.cloth(6,
		ring{vec{-.946, 1.47, -.08}, 0, 0, 0, f, light},
		ring{vec{-.946, 1.65, -.08}, .09, .09, 0, f, light},
		ring{vec{-.946, 1.77, -.08}, 0, 0, 0, f, light})

	// Nested welts of cloth frame a recessed night-dark oval. The axis
	// here is the outward face normal, with up tangent to the opening.
	front := vec{0, .536, .844}.Normalize()
	up := front.Cross(X)
	c := vec{0, 1.03, 0}.Add(front.Mul(.49))
	s.sweep(24, X, front, up.Mul(-1),
		ring{c, .654, .566, 0, h, tide},
		ring{c.Add(front.Mul(.13)), .66, .555, 0, h, foam},
		ring{c.Add(front.Mul(.206)), .606, .511, 0, h, foam},
		ring{c.Add(front.Mul(.225)), .553, .46, 0, h, gold},
		ring{c.Add(front.Mul(.188)), .517, .425, 0, h, indigo},
		ring{c.Add(front.Mul(.166)), .454, .366, 0, h, ink},
		ring{c.Add(front.Mul(.218)), 0, 0, 0, h, ink})
	// A rounded shadow sits inside the hood, above the original cloth.
	s.oval(ink, h, c.Add(front.Mul(.122)), vec{.521, .122, .427}, front, 24)
	for _, sign := range []float32{-1, 1} {
		p := c.Add(front.Mul(.237)).Add(X.Mul(sign * .194))
		s.oval(light, h, p.Add(up.Mul(.032)), vec{.073, .038, .142}, front, 12)
		s.oval(coral, h, p.Add(X.Mul(sign*.123)).Sub(up.Mul(.119)).Sub(front.Mul(.021)), vec{.075, .023, .041}, front, 10)
	}
	// A little four-sided star pinned to the hood.
	s.oval(gold, h, vec{.612, 1.426, .316}, vec{.123, .073, .139}, front, 6)
	s.oval(light, h, vec{.618, 1.47, .38}, vec{.067, .055, .075}, front, 6)
}

func (s *sculpt) dress() {
	chest := rigid(body)
	hem := blend(root, body, .19)
	s.cloth(16,
		ring{vec{0, -.56, 0}, 0, 0, 0, hem, ink},
		ring{vec{0, -.56, 0}, .652, .485, 0, hem, ink},
		ring{vec{0, -.504, 0}, .659, .488, 0, hem, indigo},
		ring{vec{0, -.445, 0}, .637, .473, 0, hem, gold},
		ring{vec{0, -.2, 0}, .503, .411, 0, blend(root, body, .62), indigo},
		ring{vec{0, -.096, 0}, .444, .363, 0, chest, indigo},
		ring{vec{0, .02, 0}, .431, .36, 0, chest, leather},
		ring{vec{0, .28, 0}, .497, .391, 0, chest, tide},
		ring{vec{0, .459, 0}, .35, .31, 0, chest, tide},
		ring{vec{0, .495, 0}, 0, 0, 0, chest, tide})
	s.oval(gold, chest, vec{0, -.038, .363}, vec{.112, .091, .048}, Y, 8)
	// Overlapping rolls of a saffron scarf with an enamel clasp.
	s.oval(coral, chest, vec{0, .419, .058}, vec{.707, .198, .564}, Y, 18)
	s.oval(coral, chest, vec{-.108, .334, .28}, vec{.566, .155, .389}, Y, 16)
	s.oval(gold, chest, vec{-.105, .326, .658}, vec{.118, .13, .06}, Y, 10)
	s.oval(foam, chest, vec{-.105, .333, .709}, vec{.07, .08, .031}, Y, 8)
	for side, sign := range []float32{-1, 1} {
		arm, elbow, boot := leftArm+side*2, leftElbow+side*2, leftBoot+side
		a, b, c := rigid(arm), rigid(elbow), rigid(boot)
		// Flared sleeves continuously blend from cuff to shoulder.
		s.cloth(12,
			ring{vec{sign * .781, -.224, .213}, 0, 0, 0, b, ink},
			ring{vec{sign * .733, -.169, .19}, .223, .212, -sign * 30, b, indigo},
			ring{vec{sign * .699, -.119, .171}, .229, .21, -sign * 30, b, gold},
			ring{vec{sign * .655, -.046, .126}, .207, .202, -sign * 30, blend(arm, elbow, .8), foam},
			ring{vec{sign * .585, .04, .079}, .18, .183, -sign * 30, blend(arm, elbow, .35), tide},
			ring{vec{sign * .495, .211, .02}, .198, .206, -sign * 25, a, tide},
			ring{vec{sign * .419, .303, 0}, .158, .162, -sign * 24, blend(arm, body, .3), tide},
			ring{vec{sign * .373, .343, 0}, 0, 0, 0, chest, tide})
		s.oval(mitten, b, vec{sign * .792, -.255, .262}, vec{.151, .16, .152}, Y, 10)
		s.oval(mitten, b, vec{sign * .699, -.201, .369}, vec{.072, .088, .075}, Y, 8)
		x := sign * .262
		s.cloth(12,
			ring{vec{x, -1, .105}, 0, 0, 0, c, ink},
			ring{vec{x, -1, .105}, .196, .296, 0, c, ink},
			ring{vec{x, -.917, .12}, .226, .323, 0, c, leather},
			ring{vec{x, -.81, .1}, .216, .282, 0, c, leather},
			ring{vec{x, -.726, .014}, .179, .174, 0, c, leather},
			ring{vec{x, -.671, 0}, .202, .191, 0, c, gold},
			ring{vec{x, -.447, 0}, .182, .173, 0, c, indigo},
			ring{vec{x, -.354, 0}, 0, 0, 0, blend(root, boot, .55), indigo})
	}
}
