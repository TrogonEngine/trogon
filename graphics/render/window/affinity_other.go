//go:build !linux

package window

type frameAffinity struct{}

func newFrameAffinity() frameAffinity { return frameAffinity{} }

func (frameAffinity) run(work func() error) error { return work() }
