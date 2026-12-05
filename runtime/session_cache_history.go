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
	s.mu.RLock()
	defer s.mu.RUnlock()

	result := make([]EvaluationSessionCacheHistoryEntry, 0, len(s.cacheHistory))
	for _, version := range s.cacheHistory {
		entry := EvaluationSessionCacheHistoryEntry{Revision: version.revision}
		if version.cache != nil {
			stats := version.cache.Stats()
			entry.Entries = stats.Entries
			entry.EstimatedBytes = stats.EstimatedBytes
		}
		result = append(result, entry)
	}
	return result
}
