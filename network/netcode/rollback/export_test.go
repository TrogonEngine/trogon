package rollback

// CheckpointCount includes the storage held for reuse.
func (s *Session) CheckpointCount() int { return len(s.saved) + len(s.spare) }
