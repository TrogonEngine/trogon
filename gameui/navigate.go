package gameui

import "math"

// nearly is a distance in pixels that counts as none: the edges of controls
// with different anchors round differently.
const nearly = .01

// Navigate moves focus from current toward the first direction in dir.
// It picks the enabled control whose clip center lies ahead with the
// smallest distance plus twice its sideways offset, ties going to document
// order. With nothing ahead, it wraps to the farthest control behind in the
// same row or column, or stays put. An unknown or disabled current starts
// at the first control (last for Up and Left).
func (f *Frame) Navigate(current ID, dir Button) ID {
	d := dir.direction()
	if d == 0 {
		return current
	}
	cur, ok := f.Lookup(current)
	if !ok || !cur.interactive() {
		return f.Focus("", d == Up || d == Left)
	}
	// along gives the signed distance ahead and the sideways offset.
	along := func(r Rect) (ahead, side float64) {
		dx := math.Round(((r.Left+r.Right)/2-(cur.Clip.Left+cur.Clip.Right)/2)/nearly) * nearly
		dy := math.Round(((r.Top+r.Bottom)/2-(cur.Clip.Top+cur.Clip.Bottom)/2)/nearly) * nearly
		switch d {
		case Up:
			return -dy, math.Abs(dx)
		case Down:
			return dy, math.Abs(dx)
		case Left:
			return -dx, math.Abs(dy)
		}
		return dx, math.Abs(dy)
	}
	// inLine reports overlap with the current control across the motion.
	inLine := func(r Rect) bool {
		if d == Up || d == Down {
			return r.Left+nearly < cur.Clip.Right && cur.Clip.Left+nearly < r.Right
		}
		return r.Top+nearly < cur.Clip.Bottom && cur.Clip.Top+nearly < r.Bottom
	}
	best, bestScore := ID(""), math.Inf(1)
	wrap, wrapAhead, wrapSide := ID(""), 0.0, 0.0
	for _, item := range f.items {
		if item.ID == current || !item.interactive() {
			continue
		}
		ahead, side := along(item.Clip)
		if ahead > 0 {
			if score := ahead + 2*side; score < bestScore {
				best, bestScore = item.ID, score
			}
		} else if ahead < 0 && inLine(item.Clip) &&
			(wrap == "" || ahead < wrapAhead || ahead == wrapAhead && side < wrapSide) {
			wrap, wrapAhead, wrapSide = item.ID, ahead, side
		}
	}
	switch {
	case best != "":
		return best
	case wrap != "":
		return wrap
	}
	return current
}
