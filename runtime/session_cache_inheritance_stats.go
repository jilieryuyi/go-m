package runtime

// EvaluationSessionCacheInheritanceStats summarizes how cached member values
// were selected while constructing this session. Candidate counts are
// diagnostic counts: one identity may be examined in more than one candidate.
// DirectParentValues and AncestorValues count values actually merged into the
// destination cache, so they are mutually exclusive and sum to MergedValues.
type EvaluationSessionCacheInheritanceStats struct {
	CandidatesExamined             int
	DirectParentValues             int
	AncestorValues                 int
	MergedValues                   int
	CandidateEligibleValues        int
	CandidateInvalidatedValues     int
	CandidateMissingCurrentValues  int
	CandidateAmbiguousValues       int
	CandidateMissingPreviousValues int
	EnvironmentRejectedValues      int
	EnvironmentMatchedCandidates   int
	EnvironmentRejectedCandidates  int
}

// CacheInheritanceStats returns detached cache-inheritance diagnostics.
// It does not evaluate members, inspect mutable values, or change cache state.
// Candidate-level rejection counts may include the same logical member more
// than once when it appears in multiple ancestor snapshots.
func (s *EvaluationSession) CacheInheritanceStats() EvaluationSessionCacheInheritanceStats {
	if s == nil {
		return EvaluationSessionCacheInheritanceStats{}
	}
	report := s.cacheInheritanceReport
	stats := EvaluationSessionCacheInheritanceStats{
		CandidatesExamined: report.CandidatesExamined,
		MergedValues: report.Retained,
		EnvironmentRejectedValues: report.EnvironmentRejected,
	}
	for _, candidate := range report.CandidateReports {
		stats.CandidateEligibleValues += candidate.Retained
		stats.CandidateInvalidatedValues += candidate.Invalidated
		stats.CandidateMissingCurrentValues += candidate.MissingCurrent
		stats.CandidateAmbiguousValues += candidate.Ambiguous
		stats.CandidateMissingPreviousValues += candidate.MissingPrevious
		if candidate.EnvironmentMatched {
			stats.EnvironmentMatchedCandidates++
		}
		if candidate.EnvironmentRejected > 0 {
			stats.EnvironmentRejectedCandidates++
		}
		if candidate.Depth == 0 {
			stats.DirectParentValues += candidate.Merged
		} else {
			stats.AncestorValues += candidate.Merged
		}
	}
	return stats
}
