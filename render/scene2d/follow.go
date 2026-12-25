package scene2d

// Follow is a 2D camera that keeps a moving point in view. The zero value
// has the point always in the centre.
type Follow struct {
	// FreeW and FreeH are the size, in world units, of the area around the
	// centre in which the point moves without moving the camera.
	FreeW, FreeH float32
	// Lag is about how many seconds the camera trails the point.
	Lag float32
	// Bounds is the part of the world that the camera shows and never leaves.
	// Without a size there is no limit. A view that is larger than Bounds is
	// centred on it.
	Bounds Rect

	x, y   float32
	placed bool
}

// Cut makes the next [Follow.Update] go straight to the point.
func (f *Follow) Cut() { f.placed = false }

// Update follows the point (x, y), in world units, for dt seconds. It returns
// the camera of a view of width by height pixels at scale pixels per unit.
func (f *Follow) Update(x, y, dt float32, width, height uint32, scale float32) Camera {
	if !f.placed {
		f.x, f.y, f.placed = x, y, true
	}
	k := float32(1)
	if f.Lag > 0 {
		k = dt / (f.Lag + dt)
	}
	w, h := float32(width)/scale, float32(height)/scale
	f.x = follow(f.x, x, f.FreeW/2, k, w/2, f.Bounds.X, f.Bounds.W)
	f.y = follow(f.y, y, f.FreeH/2, k, h/2, f.Bounds.Y, f.Bounds.H)
	return Camera{Scale: scale, OffsetX: float32(width)/2 - float32(f.x*scale), OffsetY: float32(height)/2 - float32(f.y*scale)}
}

// follow moves the centre at of a view that shows half to both sides.
func follow(at, to, free, k, half, start, size float32) float32 {
	want := min(max(at, to-free), to+free)
	at += float32((want - at) * k)
	switch {
	case size <= 0:
		return at
	case 2*half >= size:
		return start + size/2
	}
	return min(max(at, start+half), start+size-half)
}
