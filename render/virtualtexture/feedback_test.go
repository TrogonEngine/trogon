package virtualtexture

import (
	"image"
	"testing"
)

func TestMipFeedback(t *testing.T) {
	c, err := New(Config{Tile: 16, Pages: 8, Side: 3, Read: func(Page, *image.NRGBA) error { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	c.SetFiltering(true, 3)
	pages := []Page{{2, 1, 1}, {0, 0, 0}, {2, 1, 1}}
	forecast := []image.Rectangle{image.Rect(112, 112, 128, 128)}
	benefit, missing := c.FeedbackDemand(pages, forecast)
	if benefit <= 0 || missing != 3 {
		t.Fatal("incorrect demand", missing, benefit)
	}
	for i := range 6 {
		st, err := c.UpdateFeedback(pages, forecast, 3)
		if err != nil || st.Resident > 9 {
			t.Fatal(st, err)
		}
		if i == 5 && (st.Pending != 0 || st.Fading != 0) {
			t.Fatal("no convergence", st)
		}
	}
	if c.live[Page{4, 2, 0}] != nil || c.live[pages[0]] == nil || c.live[Page{7, 7, 0}] == nil {
		t.Fatal("incorrect residency")
	}
	if _, err = c.UpdateFeedback([]Page{{4, 0, 1}}, nil, 5); err == nil {
		t.Fatal("invalid tile")
	}
	for i := range 64 {
		pages = append(pages, Page{i % 8, i / 8, 0})
	}
	st, err := c.UpdateFeedback(pages, nil, 10)
	if err != nil || st.Mip != 2 || st.Pending != 0 || st.Resident > 9 {
		t.Fatal("capacity", st, err)
	}
}
