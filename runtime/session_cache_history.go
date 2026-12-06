package runtime

// EvaluationSessionCacheHistoryEntry describes one detached ancestor-cache
// footprint. Entries are returned newest-first, matching inheritance search
// order. EstimatedBytes is a deterministic payload estimate, not heap usage.
type EvaluationSessionCacheHistoryEntry struct {
	Revision       uint64
	Entries        int
	EstimatedBytes uint64
}

// CacheHistory returns a point-in-time summary of the bounded ancestor cache
// chain. It never evaluates members and does not expose mutable cache contents.
func (s *EvaluationSession) CacheHistory() []EvaluationSessionCacheHistoryEntry {
	if s == nil {
		return nil
	}
	// The summary is built before the session is published and never mutated.
	// Return a detached slice so callers cannot alter the session's snapshot.
	return append([]EvaluationSessionCacheHistoryEntry(nil), s.cacheHistorySummary...)
}
