package geometrypages

import (
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
)

func TestRetirementBudget(t *testing.T) {
	r := device(t, null.New(null.Config{}))
	c := fixture()
	c.AuxiliaryBytes = 64
	c.WorkingSetBytes = 5*patchBytes + 5*(patchBytes+64)
	s := start(t, r, c)
	step := func(x float32) Stats {
		p := camera(x, 0)
		st, err := s.Append(p, 6*patchBytes)
		if err != nil || st.ReservedBytes > c.WorkingSetBytes || st.Drawn < 2 || st.StagingBytes != 5*patchBytes || st.AuxiliaryBytes == 0 {
			t.Fatal(st, err)
		}
		if err = r.Render(p); err != nil {
			t.Fatal(err)
		}
		return st
	}
	if st := step(-3); st.Drawn != 3 || st.ReservedBytes != c.WorkingSetBytes {
		t.Fatal(st)
	}
	for i := range 6 {
		x := float32(3 - 6*(i%2))
		st := step(x)
		if st.RetiredBytes != patchBytes+64 || st.Denied == 0 || st.Drawn != 2 {
			t.Fatal("missing retirement", st)
		}
		for j := 0; j < 6 && st.Drawn != 3; j++ {
			st = step(x)
		}
		if st.Drawn != 3 {
			t.Fatal("stalled", st)
		}
		t.Log("recovered after cut", i, "reserved", st.ReservedBytes)
	}
	c.WorkingSetBytes = 6 * patchBytes
	if s, err := New(r, c); err == nil {
		s.Close()
		t.Fatal("accepted overcommit")
	}
}

func TestRootProxyAndParallel(t *testing.T) {
	r := device(t, null.New(null.Config{}))
	proxy, err := r.CreateMesh(patch(-2, 2))
	if err != nil {
		t.Fatal(err)
	}
	defer r.DestroyMesh(proxy)
	c := fixture()
	c.RootProxy = proxy
	c.ParallelReads, c.DecodeAhead = 3, 3
	c.Pages = c.Pages[:3]
	for i := range c.Pages {
		c.Pages[i].Parent = -1
	}
	started := make(chan int, 4)
	resume := make(chan struct{}, 3)
	load := c.Load
	c.Load = func(i int) (*gfx.MeshData, error) { started <- i; <-resume; return load(i) }
	s := start(t, r, c)
	defer close(resume)
	tick := func() Stats {
		p := camera(0, 0)
		st, err := s.Append(p, patchBytes)
		if err != nil || st.Proxy != (st.Resident != 3) || st.Proxy && (st.Drawn != 1 || p.Instances[0].Mesh != proxy) || !st.Proxy && st.Drawn != 3 {
			t.Fatal("incomplete group", st, err)
		}
		return st
	}
	if len(started) > 0 || !tick().Proxy {
		t.Fatal("eager roots")
	}
	read := func() int {
		select {
		case id := <-started:
			return id
		case <-time.After(time.Second):
			t.Fatal("expected active read")
			return -1
		}
	}
	if read() != 0 {
		t.Fatal("first root")
	}
	resume <- struct{}{}
	var st Stats
	for range 500 {
		st = tick()
		if st.Resident != 0 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	// A loaded machine can make a fast fixture cross the slow threshold.
	if st.ReadLanes == 1 {
		s.decode.adapt(time.Millisecond)
		tick()
	}
	if read()+read() != 3 {
		t.Fatal("wrong priority")
	}
	resume <- struct{}{}
	resume <- struct{}{}
	for range 500 {
		st = tick()
		if !st.Proxy {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if st.Proxy {
		t.Fatal("no handoff", st)
	}
	s.decode.adapt(50 * time.Millisecond)
	if s.decode.width != 1 {
		t.Fatal("no backoff")
	}
	t.Log("published", st.Drawn, "roots, lanes", st.ReadLanes)
}

func TestReprioritizeReads(t *testing.T) {
	s := &Stream{frame: 1, nodes: make([]node, 4), want: []int{0, 1}}
	q := newDecodeQueue(3, 1, func(i int) (*gfx.MeshData, error) { return patch(0, 1), nil })
	defer q.close()
	var st Stats
	q.plan(s, &st)
	q.workers.Wait()
	s.frame++
	s.want = []int{3, 2}
	s.nodes[3].used = s.frame
	q.plan(s, &st)
	if !q.active[3] || q.active[1] || q.active[0] || st.DiscardedReads != 1 {
		t.Fatal(st, q.active)
	}
}
