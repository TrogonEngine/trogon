package virtualtexture

import (
	"errors"
	"image"
	"image/color"
	"testing"
)

func fixture(t *testing.T) *Cache {
	t.Helper()
	c, err := New(Config{Pages: 8, Side: 2, Tile: 4, Read: func(p Page, d *image.NRGBA) error {
		if d.Rect != image.Rect(-1, -1, 5, 5) {
			t.Fatal(d.Rect)
		}
		for y := -1; y <= 4; y++ {
			for x := -1; x <= 4; x++ {
				d.SetNRGBA(x, y, color.NRGBA{byte(p.X), byte(p.Y), byte(p.Mip), 255})
			}
		}
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func lookup(c *Cache, x, y int) Page {
	i := 4 * (y*c.cfg.Pages + x)
	entry := c.table.Mips[0][i : i+4]
	px := 4 * (int(entry[1])*int(c.atlas.Width) + int(entry[0])) * (c.cfg.Tile + 2)
	rgb := c.atlas.Mips[0][px : px+3]
	if rgb[2] != entry[2] {
		panic("atlas and table disagree")
	}
	return Page{int(rgb[0]), int(rgb[1]), int(rgb[2])}
}

func TestBudgetAndAncestorFallback(t *testing.T) {
	c := fixture(t)
	if p := lookup(c, 1, 3); p != (Page{Mip: 3}) {
		t.Fatal(p)
	}
	region := image.Rect(0, 8, 8, 16)
	if s, err := c.Update(region, 1, 1); err != nil || s.Loaded != 1 {
		t.Fatal(s, err)
	}
	// Finer pages replace only their part of the parent table.
	area := image.Rect(0, 12, 8, 16)
	if s, err := c.Update(area, 0, 1); err != nil || s.Pending != 1 || s.Loaded != 1 {
		t.Fatal(s, err)
	}
	if p := lookup(c, 0, 3); p != (Page{0, 3, 0}) {
		t.Fatal(p)
	}
	if p := lookup(c, 1, 3); p != (Page{0, 1, 1}) {
		t.Fatal(p)
	}
	if s, err := c.Update(area, 0, 1); err != nil || s.Pending != 0 || s.Resident != 4 {
		t.Fatal(s, err)
	}
	rev := c.revision
	if s, err := c.Update(area, 0, 1); err != nil || s.Loaded != 0 || rev != c.revision {
		t.Fatal(s, err)
	}
}

func TestProtectVisiblePagesAndEvictLRU(t *testing.T) {
	c := fixture(t)
	load := func(start, end int) Stats {
		s, err := c.Update(image.Rect(start*4, 0, end*4, 4), 0, 3)
		if err != nil || s.Pending > 0 {
			t.Fatal(s, err)
		}
		return s
	}
	load(1, 4)
	load(2, 3)
	// Page 1 would be the first victim but is part of the new request.
	if s := load(0, 2); s.Loaded != 1 || s.Evicted != 1 {
		t.Fatal(s)
	}
	for x := 0; x < 3; x++ {
		if p := lookup(c, x, 0); p != (Page{x, 0, 0}) {
			t.Fatal(p)
		}
	}
	if p := lookup(c, 3, 0); p.Mip != 3 {
		t.Fatal(p)
	}
	s, err := c.Update(image.Rect(0, 0, 32, 32), 0, 5)
	if err != nil || s.Mip != 3 || s.Loaded != 0 || s.Pending != 0 {
		t.Fatal(s, err)
	}
}

func TestReadFailureKeepsVictim(t *testing.T) {
	c := fixture(t)
	if _, err := c.Update(image.Rect(0, 0, 12, 4), 0, 3); err != nil {
		t.Fatal(err)
	}
	sentinel := errors.New("tile unavailable")
	c.cfg.Read = func(p Page, d *image.NRGBA) error { clear(d.Pix); return sentinel }
	if _, err := c.Update(image.Rect(12, 0, 16, 4), 0, 1); !errors.Is(err, sentinel) {
		t.Fatal(err)
	}
	if p := lookup(c, 0, 0); p != (Page{}) || len(c.live) != 3 || c.atlas.Mips[0][6*4+3] != 255 {
		t.Fatal(p)
	}
}

// Tiles that cannot be read keep their coarse stand-in, but hold no other
// tile back, even when there are more of them than one update may read.
func TestFailedReadsHoldNothingBack(t *testing.T) {
	reads := map[Page]int{}
	damaged := errors.New("damaged tile")
	broken := true
	c, err := New(Config{Tile: 4, Pages: 8, Side: 9, Read: func(p Page, _ *image.NRGBA) error {
		reads[p]++
		if broken && p.Mip == 0 && p.Y == 0 {
			return damaged
		}
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	all := image.Rect(0, 0, 32, 32)
	var st Stats
	for range 40 {
		before := 0
		for _, n := range reads {
			before += n
		}
		st, err = c.Update(all, 0, 3)
		for _, n := range reads {
			before -= n
		}
		if before < -3 {
			t.Fatalf("%d reads in one update", -before)
		}
	}
	if !errors.Is(err, damaged) || st.Resident != 1+56 || st.Pending != 8 {
		t.Fatal(st, err)
	}
	for x := range 8 {
		if reads[Page{X: x}] < 2 {
			t.Errorf("tile %d was not tried again", x)
		}
	}
	broken = false
	for range 3 {
		st, err = c.Update(all, 0, 3)
	}
	if err != nil || st.Pending != 0 || len(c.failed) != 0 {
		t.Fatal(st, err)
	}
}

func TestValidation(t *testing.T) {
	c := fixture(t)
	cfg := c.cfg
	cfg.Pages = 7
	if _, err := New(cfg); err == nil {
		t.Fatal("non-power-of-two grid accepted")
	}
	if _, err := c.Update(image.Rect(-1, 0, 4, 4), 0, 1); err == nil {
		t.Fatal("negative offset accepted")
	}
	if _, err := c.Update(image.Rect(0, 0, 4, 4), 4, 1); err == nil {
		t.Fatal("bad mip accepted")
	}
	if _, err := c.Update(image.Rect(0, 0, 4, 4), 0, -1); err == nil {
		t.Fatal("negative budget accepted")
	}
}

func TestMipSwitchReusesDetail(t *testing.T) {
	c := fixture(t)
	region := image.Rect(0, 0, 4, 4)
	if _, err := c.Update(region, 0, 1); err != nil {
		t.Fatal(err)
	}
	before := c.atlasRevision
	for _, mip := range []int{3, 0} {
		if _, err := c.Update(region, mip, 0); err != nil {
			t.Fatal(err)
		}
		if p := lookup(c, 0, 0); p.Mip != mip || before != c.atlasRevision {
			t.Fatal(p)
		}
	}
}

func TestSteadyEvictionAllocations(t *testing.T) {
	c, err := New(Config{Tile: 4, Side: 2, Pages: 4, Read: func(Page, *image.NRGBA) error { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	x := 0
	cycle := func() {
		_, err := c.Update(image.Rect(x*4, 0, x*4+4, 4), 0, 1)
		if err != nil {
			t.Fatal(err)
		}
		x = (x + 1) % 4
	}
	for range 16 {
		cycle()
	}
	miss := testing.AllocsPerRun(100, cycle)
	hit := testing.AllocsPerRun(100, func() { cycle(); x = (x + 3) % 4 })
	t.Logf("allocations hit=%.1f eviction=%.1f", hit, miss)
	if miss > hit {
		t.Errorf("steady replacement adds %.1f allocations", miss-hit)
	}
}
