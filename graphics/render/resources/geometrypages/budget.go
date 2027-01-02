package geometrypages

import (
	"errors"
	"math"
	"slices"

	"github.com/trogonengine/trogon/graphics/render"
)

// A slot is charged in full from the first write until release. Reserve a
// widened upload plus the raw and decoded buffers of each outstanding read.
// Include one separate decoded page retained by a partially written upload.
type residency struct {
	staging, page, auxiliary uint64
	capacity                 int
	retired                  []render.MeshRetirement
}

func (s *Stream) initBudget() error {
	c := &s.cfg
	if c.WorkingSetBytes == 0 {
		return nil
	}
	if c.PageBytes > maxPageBytes || c.DecodeAhead > maxPages || c.AuxiliaryBytes > math.MaxUint64/2 {
		return errors.New("geometrypages: invalid working set")
	}
	b := &s.memory
	b.staging = uint64(c.PageBytes) * (2 + 3*uint64(max(1, c.DecodeAhead)))
	b.auxiliary = s.r.PageRayBytes(uint64(c.PageBytes)/12) + c.AuxiliaryBytes
	b.page = uint64(c.PageBytes) + b.auxiliary
	available := c.WorkingSetBytes - min(c.WorkingSetBytes, b.staging)
	b.capacity = int(min(uint64(c.Slots), available/b.page))
	if b.capacity < len(s.roots) {
		return errors.New("geometrypages: working set cannot cover pinned roots and staging")
	}
	c.Slots = b.capacity
	return nil
}

func (s *Stream) releasePage(i int) error {
	token, err := s.r.RetireMesh(s.nodes[i].mesh)
	if err == nil && s.memory.page != 0 && token.Pending() {
		s.memory.retired = append(s.memory.retired, token)
	}
	return err
}

func (s *Stream) report(st *Stats) {
	b := &s.memory
	if b.page == 0 {
		return
	}
	count := len(s.live) + len(b.retired)
	if s.upload != nil {
		count++
	}
	st.StagingBytes = b.staging
	st.RetiredBytes = b.page * uint64(len(b.retired))
	st.AuxiliaryBytes = b.auxiliary * uint64(count)
	st.ReservedBytes = b.staging + b.page*uint64(count)
}

func (s *Stream) collect() {
	b := &s.memory
	b.retired = slices.DeleteFunc(b.retired, func(t render.MeshRetirement) bool { return !t.Pending() })
}
