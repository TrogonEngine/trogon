package core

// TickUnit is the number of accumulator units in one tick.
const TickUnit = tickUnit

// AccumulatorForTest returns the clock's accumulator in its own units: the
// time not yet simulated, where TickUnit units are one tick.
func (c *Clock) AccumulatorForTest() int64 { return c.acc }

// AddSafePointForTest registers f at the frame's safe point, the way the
// app.Do queue will.
func (a *App) AddSafePointForTest(f func()) { a.addSafePoint(f) }
