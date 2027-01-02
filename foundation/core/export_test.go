package core

// ArenaPageSize exposes the page size to tests.
const ArenaPageSize = arenaPageSize

// SetGenerationForTest moves the live item h refers to onto generation gen,
// which must be odd, and returns its new handle. Tests use it to reach the
// generation wrap without 2^31 insert and remove cycles.
func (a *Arena[T]) SetGenerationForTest(h Handle[T], gen uint32) Handle[T] {
	if _, ok := a.Get(h); !ok || gen&1 == 0 {
		panic("core: SetGenerationForTest needs a live handle and an odd generation")
	}
	slot := h.Slot()
	a.pages[slot>>arenaPageBits].gens[slot&arenaPageMask] = gen
	return makeHandle[T](slot, gen)
}
