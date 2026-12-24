package core

// NewAppDoQueueForTest wires a thunk queue into a's frame the way Start
// will: drained at the safe point of every update half.
func NewAppDoQueueForTest(a *App) *DoQueue { return newAppDoQueue(a) }
