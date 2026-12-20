package rollback

import "slices"

type effect struct {
	tick  uint64
	apply func()
}

// OnConfirmed schedules a presentation or persistence operation from a
// simulation tick. Register on replay too. The session discards the old
// prediction when rewinding and publishes only the corrected version.
// Calls run on the driver thread in tick and registration order. Capture
// immutable values. Do not modify simulation state or reenter the driver.
// Returns false outside a simulated tick or for an already published tick.
func (s *Session) OnConfirmed(apply func()) bool {
	if !s.running || apply == nil || s.Tick() <= s.published {
		return false
	}
	s.effects = append(s.effects, effect{s.Tick(), apply})
	return true
}

func (s *Session) rewindEffects(tick uint64) {
	n := len(s.effects)
	for n > 0 && s.effects[n-1].tick > tick {
		n--
	}
	s.effects = slices.Delete(s.effects, n, len(s.effects))
}

func (s *Session) publishEffects(through uint64) {
	if through <= s.published {
		return
	}
	s.published = through
	n := 0
	for n < len(s.effects) && s.effects[n].tick <= through {
		s.effects[n].apply()
		n++
	}
	s.effects = slices.Delete(s.effects, 0, n)
}
