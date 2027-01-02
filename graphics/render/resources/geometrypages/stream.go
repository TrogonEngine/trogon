// Package geometrypages streams a hierarchy of mesh patches. A complete
// sibling group replaces one coarser patch in a single frame.
package geometrypages

import (
	"cmp"
	"container/heap"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
)

// Page describes one mesh in object coordinates. Center and Radius bound
// the entire subtree. Error is the maximum geometric deviation in metres
// from the full resolution mesh. Parent is -1 for each root. Every other
// page references an earlier entry. Children together cover their parent.
type Page struct {
	Parent        int
	Center        mgl32.Vec3
	Radius, Error float32
	Material      gfx.MaterialID
}

type Config struct {
	// TransitionFrames enables baked rigid edge collapses on refinement.
	// A zero duration swaps complete sibling groups immediately.
	TransitionFrames uint32
	smooth           func(int) (*gfx.MeshData, error)
	// WorkingSetBytes caps reserved page payloads, pending retirements,
	// staging and portable ray storage. Zero uses only slots and device limits.
	// AuxiliaryBytes adds a per-page allowance for driver build scratch.
	WorkingSetBytes, AuxiliaryBytes uint64
	// UploadTime is a soft deadline checked between staged writes. Zero
	// disables the deadline. One driver call may overrun it.
	UploadTime time.Duration
	// MotionRadius bounds local displacement across all poses of the mesh.
	// Instance material wind is added separately in world units.
	MotionRadius float32
	// GPURequests uses the previous rendered views and opaque depth on desktop GPUs.
	// The first frame draws pinned roots. Requires prewarmed builtins.
	GPURequests bool
	// DecodeAhead enables a background detail reader. Load must be safe to
	// call off the render thread. At most this many reads and decoded pages
	// are outstanding together. Zero loads details synchronously.
	DecodeAhead int
	// ParallelReads above one opts into simultaneous Load calls. Limited by DecodeAhead.
	ParallelReads int
	// RootProxy is a borrowed whole-object mesh displayed until every root
	// is ready. Requires DecodeAhead. The caller owns the proxy material.
	RootProxy     gfx.MeshID
	ProxyMaterial gfx.MaterialID
	Pages         []Page
	// Load obtains a single immutable mesh on demand. A proxy enables background root loads.
	// Mesh storage may still be referenced by the renderer after publication.
	Load func(index int) (*gfx.MeshData, error)
	// Slots bounds the number of live and uploading meshes including all roots.
	// PageBytes bounds each mesh's vertex, index and packed morph buffer payload.
	Slots, PageBytes int
	PixelError       float32
}

// Stats reports this frame. Pending counts requested pages not yet resident.
// Limited counts refinements that could not fit as complete groups.
type Stats struct {
	// PeakError is the largest projected deviation of an incomplete group.
	PeakError                                                 float32
	Transitioning                                             bool
	ReservedBytes, RetiredBytes, StagingBytes, AuxiliaryBytes uint64
	// Denied counts missing detail pages whose sibling group would exceed
	// available GPU memory. No upload is scheduled until space returns.
	Denied                                                    int
	Proxy                                                     bool
	ReadLanes, DiscardedReads                                 int
	FeedbackPending                                           bool
	UploadedBytes, Resident, Pending, Drawn, Evicted, Limited int
}

type node struct {
	visible, start uint64
	linked         bool
	page           Page
	children       []int
	mesh           gfx.MeshID
	used, split    uint64
	failed         uint64 // the last frame its mesh could not be made, 0 once it could
}

type candidate struct {
	index  int
	pixels float32
	resume bool
}

type queue []candidate

func (q queue) Len() int { return len(q) }
func (q queue) Less(i, j int) bool {
	if q[i].resume != q[j].resume {
		return q[i].resume
	}
	if q[i].pixels == q[j].pixels {
		return q[i].index < q[j].index
	}
	return q[i].pixels > q[j].pixels
}
func (q queue) Swap(i, j int) { q[i], q[j] = q[j], q[i] }
func (q *queue) Push(v any)   { *q = append(*q, v.(candidate)) }
func (q *queue) Pop() any {
	i := len(*q) - 1
	x := (*q)[i]
	*q = (*q)[:i]
	return x
}

type Stream struct {
	debug         Debug
	drawn         []selection
	upcoming      []gfx.View
	moving        bool
	memory        residency
	wind          float32
	models        []render.PageModel
	instances     []gfx.Instance
	feedback      *render.PageFeedback
	feedbackReady bool
	pixels        []float32
	decode        *decodeQueue
	r             *render.Renderer
	cfg           Config
	nodes         []node
	roots         []int
	frame         uint64
	// These lists scale with the working set, not the number of source meshes.
	live, want, victims []int
	resume              []int
	frontier            queue
	upload              *render.MeshUpload
	loading, remaining  int
	faulty              bool // a wanted page may have failed
}

func finite(x float32) bool { return x >= -math.MaxFloat32 && x <= math.MaxFloat32 }

// New validates the hierarchy and pins roots unless a proxy is supplied. Fine pages
// are fetched only when the projected error warrants a complete refinement.
func New(r *render.Renderer, c Config) (*Stream, error) {
	if c.ParallelReads < 0 || c.ParallelReads > c.DecodeAhead || (c.RootProxy != 0 && c.DecodeAhead == 0) || c.UploadTime < 0 || c.MotionRadius < 0 || !finite(c.MotionRadius) || c.DecodeAhead < 0 || c.DecodeAhead > c.Slots || r == nil || len(c.Pages) == 0 || c.Load == nil || c.Slots < 1 || c.PageBytes < 4 || !finite(c.PixelError) || c.PixelError <= 0 {
		return nil, errors.New("geometrypages: invalid config")
	}
	if c.TransitionFrames != 0 {
		if c.smooth == nil || c.PageBytes > maxPageBytes {
			return nil, errors.New("geometrypages: transitions require a baked rigid hierarchy")
		}
		c.Load = c.smooth
		c.PageBytes += 4 * 7 * (c.PageBytes / (4 * gfx.MeshFullVertexFloats))
	}
	s := &Stream{r: r, cfg: c, nodes: make([]node, len(c.Pages))}
	s.cfg.Pages = nil
	for i, p := range c.Pages {
		if !finite(p.Error) || p.Error < 0 || !finite(p.Radius) || p.Radius < 0 || !finite(p.Center.Len()) || p.Parent >= i || i == 0 && p.Parent != -1 || p.Parent < -1 {
			return nil, fmt.Errorf("geometrypages: invalid page %d", i)
		}
		s.nodes[i].page = p
		if p.Material != 0 {
			s.wind = max(s.wind, r.PageModel(gfx.Instance{Material: p.Material}, 0).MotionRadius)
		}
		if p.Parent == -1 {
			s.roots = append(s.roots, i)
		} else {
			parent := &s.nodes[p.Parent]
			parent.children = append(parent.children, i)
		}
	}
	if c.Slots < len(s.roots) {
		return nil, fmt.Errorf("geometrypages: need at least %d slots to pin all roots", len(s.roots))
	}
	if err := s.initBudget(); err != nil {
		return nil, err
	}
	initial := s.roots
	if c.RootProxy != 0 {
		initial = nil
	}
	for _, i := range initial {
		mesh, _, err := s.load(i)
		if err != nil {
			return nil, errors.Join(err, s.Close())
		}
		s.nodes[i].mesh, err = r.CreateMesh(mesh)
		if err != nil {
			return nil, errors.Join(err, s.Close())
		}
		s.live = append(s.live, i)
	}
	if c.GPURequests {
		bounds := make([]render.PageBound, len(c.Pages))
		for i, p := range c.Pages {
			if len(s.nodes[i].children) > 0 {
				bounds[i] = render.PageBound{Center: p.Center, Radius: p.Radius, Error: p.Error}
			}
		}
		var err error
		s.feedback, err = r.NewPageFeedback(bounds)
		if err != nil {
			return nil, errors.Join(err, s.Close())
		}
		s.pixels = make([]float32, len(bounds))
	}
	if c.DecodeAhead > 0 && len(initial) < len(s.nodes) {
		s.decode = newDecodeQueue(min(c.DecodeAhead, len(s.nodes)-len(initial)), c.ParallelReads, c.Load)
	}
	return s, nil
}

func (s *Stream) load(i int) (*gfx.MeshData, int, error) {
	load := s.cfg.Load
	if s.decode != nil {
		load = s.decode.take
	}
	m, err := load(i)
	if err != nil {
		return nil, 0, fmt.Errorf("geometrypages: page %d: %w", i, err)
	}
	if m == nil || m.Format > gfx.MeshPosNormalUVTangentUV1Color || len(m.LODs)+len(m.Submeshes) > 0 {
		return nil, 0, fmt.Errorf("geometrypages: page %d needs one mesh without LODs or submeshes", i)
	}
	n := len(m.Vertices) / m.Format.Floats()
	if len(m.Skin) > 0 && len(m.Skin) != n {
		return nil, 0, fmt.Errorf("geometrypages: inconsistent skin on page %d", i)
	}
	stride := uploadStride(m)
	if n > s.cfg.PageBytes/(4*stride) || len(m.Indices) > s.cfg.PageBytes/4-n*stride {
		return nil, 0, fmt.Errorf("geometrypages: page %d exceeds %d bytes", i, s.cfg.PageBytes)
	}
	return m, 4 * (n*stride + len(m.Indices)), nil
}

// Use the nearest extent of the bounding sphere to estimate the error.
// The side-plane tests include the radius projected onto each plane normal.
func projected(p Page, v *gfx.View) float32 {
	c := v.View.Mul4x1(p.Center.Vec4(1))
	z, x, y := -c[2], v.Proj[0], v.Proj[5]
	if z+p.Radius < v.Proj[14] || math.Abs(float64(c[0]*x)) > float64(z)+float64(p.Radius)*math.Hypot(1, float64(x)) ||
		math.Abs(float64(c[1]*y)) > float64(z)+float64(p.Radius)*math.Hypot(1, float64(y)) {
		return 0
	}
	return p.Error * .5 * max(float32(v.Width)*x, float32(v.Height)*y) / max(v.Proj[14], z-p.Radius)
}

func (s *Stream) request(i int, views []gfx.View) {
	n := &s.nodes[i]
	n.used = s.frame
	s.want = append(s.want, i)
	if len(n.children) == 0 {
		return
	}
	var pixels float32
	if len(views) == 0 {
		pixels = math.MaxFloat32
	} else {
		if s.feedback != nil {
			pixels = s.pixels[i]
		}
		if s.feedback == nil || len(s.upcoming) > 0 {
			for _, m := range s.models {
				page := n.page
				page.Center = m.Transform.Mul4x1(page.Center.Vec4(1)).Vec3()
				scale := max(m.Transform.Col(0).Vec3().Len(), m.Transform.Col(1).Vec3().Len(), m.Transform.Col(2).Vec3().Len())
				page.Radius = page.Radius*scale + m.MotionRadius
				page.Error = page.Error*scale + 2*m.MotionRadius
				if s.feedback == nil {
					for j := range views {
						pixels = max(pixels, projected(page, &views[j]))
					}
				}
				for j := range s.upcoming {
					pixels = max(pixels, projected(page, &s.upcoming[j]))
				}
			}
		}
	}
	if pixels > s.cfg.PixelError {
		last := len(s.resume) - 1
		resume := last >= 0 && s.resume[last] == i
		if resume {
			s.resume = s.resume[:last]
		}
		heap.Push(&s.frontier, candidate{index: i, pixels: pixels, resume: resume})
	}
}

// Keep the path to the last unfinished sibling group ahead of competing
// refinements. Each ancestor must still pass the normal visibility, error,
// slot and memory tests. This also covers a budget ending between siblings.
func (s *Stream) resumeGroup() {
	s.resume = s.resume[:0]
	last := &s.nodes[s.loading]
	parent := last.page.Parent
	if parent < 0 || last.used != s.frame || (s.upload == nil && last.mesh == 0) {
		return
	}
	for _, i := range s.nodes[parent].children {
		if s.nodes[i].mesh == 0 {
			for j := parent; j >= 0; j = s.nodes[j].page.Parent {
				s.resume = append(s.resume, j)
			}
			return
		}
	}
}

func (s *Stream) plan(views []gfx.View, st *Stats) {
	s.resumeGroup()
	s.frame++
	s.want = s.want[:0]
	for _, i := range s.roots {
		s.request(i, views)
	}
	free := s.r.StreamingHeadroom() / max(uint64(s.cfg.PageBytes), s.memory.page)
	for len(s.frontier) > 0 {
		next := heap.Pop(&s.frontier).(candidate)
		i := next.index
		n := &s.nodes[i]
		if len(n.children) > s.cfg.Slots-len(s.want) {
			st.Limited++
			continue
		}
		var missing int
		for _, j := range n.children {
			if s.nodes[j].mesh == 0 && (s.upload == nil || s.loading != j) {
				missing++
			}
		}
		if uint64(missing) > free {
			st.Denied += missing
			st.Limited++
			continue
		}
		if missing > 0 || s.upload != nil && s.nodes[s.loading].page.Parent == i {
			st.PeakError = max(st.PeakError, next.pixels)
		}
		free -= uint64(missing)
		n.split = s.frame
		for _, j := range n.children {
			s.request(j, views)
		}
	}
	if s.upload != nil && s.nodes[s.loading].used != s.frame {
		s.upload.Cancel()
		s.upload = nil
	}
	if s.faulty {
		// Failed pages wait behind the others, the latest failure last.
		slices.SortStableFunc(s.want, func(i, j int) int { return cmp.Compare(s.nodes[i].failed, s.nodes[j].failed) })
		s.faulty = s.nodes[s.want[len(s.want)-1]].failed != 0
	}
}

// Retain unrequested meshes until another upload needs a slot.
func (s *Stream) reserve(st *Stats) error {
	if len(s.live) < s.cfg.Slots {
		return nil
	}
	if len(s.victims) == 0 {
		for _, i := range s.live {
			if s.nodes[i].used != s.frame {
				s.victims = append(s.victims, i)
			}
		}
		slices.SortFunc(s.victims, func(i, j int) int {
			if s.nodes[i].used < s.nodes[j].used {
				return 1
			}
			if s.nodes[i].used > s.nodes[j].used {
				return -1
			}
			return j - i
		})
	}
	last := len(s.victims) - 1
	i := s.victims[last]
	if err := s.releasePage(i); err != nil {
		return err
	}
	s.nodes[i].mesh = 0
	s.victims = s.victims[:last]
	k := slices.Index(s.live, i)
	s.live[k] = s.live[len(s.live)-1]
	s.live = s.live[:len(s.live)-1]
	st.Evicted++
	return nil
}

func (s *Stream) transfer(budget int, st *Stats) error {
	s.victims = s.victims[:0]
	var deadline time.Time
	if s.cfg.UploadTime > 0 {
		deadline = time.Now().Add(s.cfg.UploadTime)
	}
	var failed []error
	// Finish a still-wanted partial transfer first. Its priority may have
	// changed since last frame, so start the new queue at the beginning.
	for k := 0; (s.upload != nil || k < len(s.want)) && budget >= 4; {
		if st.UploadedBytes > 0 && !deadline.IsZero() && !time.Now().Before(deadline) {
			break
		}
		if s.upload == nil {
			i := s.want[k]
			k++
			if s.nodes[i].mesh != 0 {
				continue
			}
			if s.decode != nil {
				if _, ok := s.decode.ready[i]; !ok {
					continue
				}
			}
			if err := s.reserve(st); err != nil {
				return errors.Join(append(failed, err)...)
			}
			if s.memory.page != 0 && (len(s.live)+len(s.memory.retired) >= s.memory.capacity || s.r.StreamingHeadroom() < s.memory.page) {
				st.Denied++
				break
			}
			m, _, err := s.load(i)
			if err != nil {
				// Only this page's group stays coarse. The others go on.
				s.nodes[i].failed, s.faulty = s.frame, true
				failed = append(failed, err)
				continue
			}
			s.nodes[i].linked = s.cfg.TransitionFrames > 0 && len(m.Morphs) != 0
			s.upload, err = s.r.BeginMeshUpload(m)
			if err != nil {
				s.nodes[i].failed, s.faulty = s.frame, true
				return errors.Join(append(failed, err)...)
			}
			s.loading, s.remaining = i, s.upload.Size()
		}
		n := min(budget, s.remaining)
		if !deadline.IsZero() {
			n = min(n, 64<<10)
		}
		id, err := s.upload.Step(n)
		if err != nil {
			s.upload.Cancel()
			s.upload = nil
			return errors.Join(append(failed, err)...)
		}
		st.UploadedBytes += n
		s.remaining -= n
		budget -= n
		if id == 0 {
			continue
		}
		s.upload = nil
		s.nodes[s.loading].mesh, s.nodes[s.loading].failed = id, 0
		s.live = append(s.live, s.loading)
	}
	return errors.Join(failed...)
}

func (s *Stream) draw(p *gfx.FramePacket, i int, weight float32) {
	n := &s.nodes[i]
	if weight == 0 && n.split == s.frame {
		ready := true
		for _, j := range n.children {
			if s.nodes[j].mesh == 0 {
				ready = false
				break
			}
		}
		smooth := false
		if ready && s.cfg.TransitionFrames != 0 && (n.visible == 0 || n.visible+1 != s.frame || s.frame-n.start < uint64(s.cfg.TransitionFrames)) {
			supported := true
			for _, j := range n.children {
				child := &s.nodes[j]
				if !child.linked {
					continue
				}
				smooth = true
				for _, in := range s.instances {
					in.Mesh = child.mesh
					if in.Material == 0 {
						in.Material = child.page.Material
					}
					available, ok := s.r.PageTransitionReady(in)
					ready = ready && available
					supported = supported && ok
				}
			}
			smooth = smooth && supported
			if !ready {
				s.moving = true
			}
		}
		if ready {
			var w float32
			if smooth {
				w = s.transition(n)
			} else {
				n.visible = s.frame
				n.start = 0
			}
			for _, j := range n.children {
				s.draw(p, j, w)
			}
			return
		}
	}
	s.drawn = append(s.drawn, selection{i, weight})
	s.emit(p, i, weight)
}

func (s *Stream) emit(p *gfx.FramePacket, i int, weight float32) {
	n := &s.nodes[i]
	var shape gfx.MorphRange
	if weight > 0 && n.linked {
		shape = p.AddMorphs([]float32{weight})
	}
	for _, in := range s.instances {
		if shape.Count > 0 {
			in.Morphs = shape
		}
		in.Mesh = n.mesh
		in.Submesh = 0
		if s.debug.Colour != Natural {
			in.Color = s.colour(i, in.Color[3])
		}
		if in.Material == 0 {
			in.Material = n.page.Material
		}
		if in.MotionID != 0 {
			// The odd multiplier gives distinct values for all page indices.
			in.MotionID ^= uint64(i+1) * 0x9e3779b97f4a7c15
			if in.MotionID == 0 {
				in.MotionID = uint64(i+1) * 0x9e3779b97f4a7c15
			}
		}
		p.Instances = append(p.Instances, in)
	}
}

// SetUpcomingViews adds planned cameras to residency selection, including
// streams that use previous-frame GPU feedback. No extra view is drawn.
// Pass no views to clear the forecast after the cut.
func (s *Stream) SetUpcomingViews(views ...gfx.View) error {
	if s.r == nil {
		return gfx.ErrClosed
	}
	for _, v := range views {
		if v.Width == 0 || v.Height == 0 || v.Proj[11] != -1 || v.Proj[10] != 0 || v.Proj[0] <= 0 || v.Proj[5] <= 0 || v.Proj[14] <= 0 || !finite(v.Proj[0]+v.Proj[5]+v.Proj[14]) {
			return errors.New("geometrypages: invalid upcoming perspective view")
		}
		for _, x := range v.View {
			if !finite(x) {
				return errors.New("geometrypages: invalid upcoming transform")
			}
		}
	}
	s.upcoming = append(s.upcoming[:0], views...)
	return nil
}

// Append selects the highest-error patches across all views and streams
// at most budget bytes (rounded down to four). Call once before Render on
// each fresh packet. A transfer error still appends a complete fallback, and
// pages that fail to load do not hold others back. Retry on the next frame.
// A zero budget freezes transfers.
func (s *Stream) Append(p *gfx.FramePacket, budget int) (Stats, error) {
	return s.AppendInstances(p, nil, budget)
}

// AppendInstances draws the same hierarchy at several placements. All
// placements share residency and select the finest required detail. The
// templates retain picking, palette, color, fade and material overrides.
// Pass nil for a single identity transform with per-page materials.
func (s *Stream) AppendInstances(p *gfx.FramePacket, instances []gfx.Instance, budget int) (Stats, error) {
	return s.AppendBoundedInstances(p, instances, nil, budget)
}

// SupportsView reports whether the stream can estimate projected errors
// for this camera. Use AppendFullInstances for other projections.
func SupportsView(v *gfx.View) bool {
	return v.Width != 0 && v.Height != 0 && v.Proj[11] == -1 && v.Proj[10] == 0 &&
		v.Proj[0] > 0 && v.Proj[5] > 0 && v.Proj[14] > 0 &&
		finite(v.Proj[0]+v.Proj[5]+v.Proj[14])
}

// AppendBoundedInstances is like AppendInstances with local animation
// displacement in metres per placement. A non-nil slice replaces the
// configured MotionRadius for this call. Material wind is added separately.
func (s *Stream) AppendBoundedInstances(p *gfx.FramePacket, instances []gfx.Instance, radii []float32, budget int) (Stats, error) {
	var st Stats
	if s.r == nil {
		return st, gfx.ErrClosed
	}
	if p == nil || len(p.Views) == 0 || budget < 0 {
		return st, errors.New("geometrypages: need a view and a nonnegative budget")
	}
	for i := range p.Views {
		if !SupportsView(&p.Views[i]) {
			return st, errors.New("geometrypages: expected a reverse-Z perspective view")
		}
	}
	if radii != nil && (len(radii) == 0 || len(radii) != len(instances)) {
		return st, errors.New("geometrypages: expected a motion radius per placement")
	}
	for _, radius := range radii {
		if !finite(radius) || radius < 0 {
			return st, errors.New("geometrypages: expected a finite nonnegative motion radius")
		}
	}
	return s.appendPages(p, p.Views, instances, radii, budget)
}

// AppendFullDetail requests all refinements when a capture supplies its
// camera after extraction. Uploads still obey the byte and slot budgets.
func (s *Stream) AppendFullDetail(p *gfx.FramePacket, budget int) (Stats, error) {
	return s.AppendFullInstances(p, nil, budget)
}

// AppendFullInstances appends repeated meshes before the capture has a camera.
func (s *Stream) AppendFullInstances(p *gfx.FramePacket, instances []gfx.Instance, budget int) (Stats, error) {
	if s.r == nil {
		return Stats{}, gfx.ErrClosed
	}
	if p == nil || budget < 0 {
		return Stats{}, errors.New("geometrypages: expected packet and nonnegative budget")
	}
	return s.appendPages(p, nil, instances, nil, budget)
}

func (s *Stream) appendPages(p *gfx.FramePacket, views []gfx.View, instances []gfx.Instance, radii []float32, budget int) (Stats, error) {
	var st Stats
	s.instances = append(s.instances[:0], instances...)
	if len(s.instances) == 0 {
		s.instances = append(s.instances, gfx.Instance{Transform: mgl32.Ident4(), Color: mgl32.Vec4{1, 1, 1, 1}})
	}
	if s.debug.Freeze && len(s.drawn) > 0 {
		s.collect()
		for _, d := range s.drawn {
			s.emit(p, d.page, d.weight)
		}
		st.Drawn, st.Resident = len(s.drawn)*len(s.instances), len(s.live)
		s.report(&st)
		return st, nil
	}
	s.drawn = s.drawn[:0]
	s.models = s.models[:0]
	for i, in := range s.instances {
		radius := s.cfg.MotionRadius
		if radii != nil {
			radius = radii[i]
		}
		m := s.r.PageModel(in, radius)
		if in.Material == 0 {
			m.MotionRadius += s.wind
		}
		s.models = append(s.models, m)
	}
	var feedbackErr error
	if len(views) > 0 && s.feedback != nil {
		var fresh bool
		fresh, feedbackErr = s.feedback.Poll(s.pixels, s.models)
		if errors.Is(feedbackErr, gfx.ErrUnsupported) {
			// A resize or a larger placement list can exceed device limits
			// after creation. Refine by CPU projection from this frame on.
			feedbackErr = s.feedback.Close()
			s.feedback, s.pixels = nil, nil
		} else {
			s.feedbackReady = s.feedbackReady || fresh
			st.FeedbackPending = !s.feedbackReady || s.feedback.Pending()
		}
	}
	s.collect()
	s.plan(views, &st)
	if s.decode != nil {
		s.decode.plan(s, &st)
	}
	err := s.transfer(budget&^3, &st)
	for _, i := range s.want {
		if s.nodes[i].mesh == 0 {
			st.Pending++
		}
	}
	s.report(&st)
	st.Resident = len(s.live)
	start := len(p.Instances)
	s.moving = false
	st.Proxy = s.cfg.RootProxy != 0 && slices.ContainsFunc(s.roots, func(i int) bool { return s.nodes[i].mesh == 0 })
	if st.Proxy {
		for _, in := range s.instances {
			in.Mesh, in.Submesh = s.cfg.RootProxy, 0
			if in.Material == 0 {
				in.Material = s.cfg.ProxyMaterial
			}
			p.Instances = append(p.Instances, in)
		}
	} else {
		for _, i := range s.roots {
			s.draw(p, i, 0)
		}
	}
	st.Transitioning = s.moving
	st.Drawn = len(p.Instances) - start
	return st, errors.Join(feedbackErr, err)
}

// TrimUnused releases detail meshes not requested for idle consecutive
// Append calls. The last packet's complete selection, all fallback parents
// and pinned roots stay valid. Older packets must no longer be borrowed.
// Use idle=1 under pressure. Zero disables trimming.
func (s *Stream) TrimUnused(idle uint64) (int, error) {
	if s.r == nil {
		return 0, gfx.ErrClosed
	}
	if idle == 0 || s.frame < idle || len(s.live) == len(s.roots) {
		return 0, nil
	}
	var err error
	kept := s.live[:0]
	for _, i := range s.live {
		n := &s.nodes[i]
		if n.page.Parent >= 0 && s.frame-n.used >= idle {
			if e := s.releasePage(i); e == nil {
				n.mesh = 0
				continue
			} else {
				err = errors.Join(err, e)
			}
		}
		kept = append(kept, i)
	}
	evicted := len(s.live) - len(kept)
	s.live = kept
	return evicted, err
}

// Close cancels an outstanding transfer and retires every mesh. Call before
// closing the renderer.
func (s *Stream) Close() error {
	if s.r == nil {
		return nil
	}
	if s.upload != nil {
		s.upload.Cancel()
	}
	if s.decode != nil {
		s.decode.close()
	}
	var err error
	if s.feedback != nil {
		err = s.feedback.Close()
	}
	for _, i := range s.live {
		err = errors.Join(err, s.r.DestroyMesh(s.nodes[i].mesh))
	}
	*s = Stream{}
	return err
}
