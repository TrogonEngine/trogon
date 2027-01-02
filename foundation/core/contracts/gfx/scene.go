package gfx

import "github.com/trogonengine/trogon/foundation/core"

// SceneExtractor fills a frame packet from any world on demand: what a
// capture of that world draws, when the frame loop draws another (or
// none). The scene renderer plugin installs one as a resource.
type SceneExtractor interface {
	// ExtractWorld appends w's instances and lights to dst and sets its
	// sun. It adds no view and leaves Revision alone. Call it between
	// frames, on the App goroutine.
	//
	// pending counts the instances left out because an asset they use is
	// still loading: a capture with pending > 0 is not the world yet, and
	// should be taken again after a few frames.
	ExtractWorld(w *core.World, dst *FramePacket) (pending int, err error)
}
