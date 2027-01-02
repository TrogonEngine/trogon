package render

import "github.com/trogonengine/trogon/foundation/core/contracts/gfx"

var _ gfx.ViewCapturer = (*Renderer)(nil)

// KeepViews implements [gfx.ViewCapturer].
func (r *Renderer) KeepViews(on bool) {
	if on != r.keepViews {
		r.keepViews = on
		r.invalidate()
	}
}

// HideUI implements [gfx.ViewCapturer].
func (r *Renderer) HideUI(on bool) {
	if on != r.hideUI {
		r.hideUI = on
		r.invalidate()
	}
}

// ViewSize implements [gfx.ViewCapturer].
func (r *Renderer) ViewSize(i int) (w, h uint32) {
	if i < 0 || i >= len(r.views) {
		return 0, 0
	}
	return r.views[i].nativeW, r.views[i].nativeH
}
