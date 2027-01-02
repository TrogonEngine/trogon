//go:build !linux || !trogon_meshshader

package meshshader

import "github.com/trogonengine/trogon/foundation/core/contracts/gfx"

const available = false

type nativeScene struct{}

func (*nativeScene) open(int, int, []uint32, uint32) error { return gfx.ErrUnsupported }
func (*nativeScene) submit([]command, []byte) error        { return gfx.ErrUnsupported }
func (*nativeScene) close()                                {}
