//go:build !trogonruntime

package allocs

const Enabled = false

type Snapshot struct{}

func Read() Snapshot                             { return Snapshot{} }
func (Snapshot) Since(Snapshot) (uint64, uint64) { return 0, 0 }
func (*Snapshot) AddSince(Snapshot)              {}
