package gfx

// AsyncDevice is a [Device] with [FeatureAsyncCompute]. Its second queue runs
// compute work beside the drawing, where the hardware has room for both.
//
// The device orders the two queues by itself: a submission to one waits on
// the GPU for the last submission of the other that used one of its buffers.
// So work overlaps only as long as the queues use different buffers. A
// simulation therefore writes one buffer while the frame draws from another,
// and the two change places every frame.
type AsyncDevice interface {
	Device
	// WriteAsync copies data into b at offset, ordered before the next
	// SubmitAsync. The buffer needs [BufferDesc].Async.
	WriteAsync(b BufferID, offset uint64, data []byte) error
	// SubmitAsync records l and submits it to the second queue. It does not
	// keep l. The list holds compute passes with direct dispatches only, and
	// every binding is a buffer with [BufferDesc].Async. Wait and Completed
	// do not cover the submission; Release may free what it uses at once.
	SubmitAsync(l *CommandList) error
}
