package runtime

import "fmt"

// Validate checks the internal accounting invariants of a cache-retention
// report. Candidate counts describe each ancestor independently and may repeat
// the same logical member across candidates. Aggregate Retained is the number
// actually merged, not the sum of candidate structural eligibility.
func (report MemberValueCacheRetentionReport) Validate() error {
	if report.CandidatesExamined < 0 || report.PreviousValues < 0 ||
		report.Retained < 0 || report.Invalidated < 0 || report.MissingCurrent < 0 ||
		report.Ambiguous < 0 || report.MissingPrevious < 0 ||
		report.EnvironmentRejected < 0 || report.InheritanceDepth < 0 {
		return fmt.Errorf("cache report contains a negative counter")
	}
	if len(report.CandidateReports) == 0 {
		observed := report.Retained + report.Invalidated + report.MissingCurrent +
			report.Ambiguous + report.MissingPrevious
		if observed != report.PreviousValues {
			return fmt.Errorf("direct cache report categories total %d; previous values %d", observed, report.PreviousValues)
		}
		if report.CandidatesExamined != 0 {
			return fmt.Errorf("report examined %d candidates but contains no candidate details", report.CandidatesExamined)
		}
		if report.EnvironmentRejected > 0 {
			return fmt.Errorf("cache report without candidates has %d environment rejections", report.EnvironmentRejected)
		}
		return nil
	}

	if report.CandidatesExamined != len(report.CandidateReports) {
		return fmt.Errorf("candidate details count %d; candidates examined %d", len(report.CandidateReports), report.CandidatesExamined)
	}
	var previous, invalidated, missingCurrent, ambiguous, missingPrevious int
	var merged, environmentRejected int
	var environmentMatched bool
	for index, candidate := range report.CandidateReports {
		if candidate.PreviousValues < 0 || candidate.Retained < 0 ||
			candidate.Merged < 0 || candidate.Invalidated < 0 ||
			candidate.MissingCurrent < 0 || candidate.Ambiguous < 0 ||
			candidate.MissingPrevious < 0 || candidate.EnvironmentRejected < 0 {
			return fmt.Errorf("candidate %d contains a negative counter", index)
		}
		if candidate.Depth != index {
			return fmt.Errorf("candidate %d has depth %d", index, candidate.Depth)
		}
		categories := candidate.Retained + candidate.Invalidated + candidate.MissingCurrent +
			candidate.Ambiguous + candidate.MissingPrevious
		if categories != candidate.PreviousValues {
			return fmt.Errorf("candidate %d categories total %d; previous values %d", index, categories, candidate.PreviousValues)
		}
		if candidate.Merged > candidate.Retained {
			return fmt.Errorf("candidate %d merged %d values but only %d are structurally eligible", index, candidate.Merged, candidate.Retained)
		}
		if candidate.EnvironmentRejected > candidate.Retained {
			return fmt.Errorf("candidate %d rejected %d values but only %d are structurally eligible", index, candidate.EnvironmentRejected, candidate.Retained)
		}
		if candidate.PreviousValues > 0 && !candidate.EnvironmentMatched &&
			candidate.EnvironmentRejected != candidate.Retained {
			return fmt.Errorf("candidate %d rejected %d values but has %d structurally eligible", index, candidate.EnvironmentRejected, candidate.Retained)
		}
		if candidate.Merged > 0 && !candidate.EnvironmentMatched {
			return fmt.Errorf("candidate %d merged values without a matching environment", index)
		}
		if candidate.EnvironmentRejected > 0 && candidate.EnvironmentMatched {
			return fmt.Errorf("candidate %d both matched and rejected its environment", index)
		}
		if candidate.Merged > 0 && candidate.EnvironmentRejected > 0 {
			return fmt.Errorf("candidate %d both merged and environment-rejected values", index)
		}
		if candidate.PreviousValues > 0 && candidate.EnvironmentMatched {
			environmentMatched = true
		}
		previous += candidate.PreviousValues
		invalidated += candidate.Invalidated
		missingCurrent += candidate.MissingCurrent
		ambiguous += candidate.Ambiguous
		missingPrevious += candidate.MissingPrevious
		merged += candidate.Merged
		environmentRejected += candidate.EnvironmentRejected
	}
	if report.PreviousValues != previous {
		return fmt.Errorf("aggregate previous values %d; candidate total %d", report.PreviousValues, previous)
	}
	if report.Invalidated != invalidated || report.MissingCurrent != missingCurrent ||
		report.Ambiguous != ambiguous || report.MissingPrevious != missingPrevious {
		return fmt.Errorf("aggregate invalidation/missing categories disagree with candidate totals")
	}
	if report.Retained != merged {
		return fmt.Errorf("aggregate retained/merged values %d; candidate merged total %d", report.Retained, merged)
	}
	if report.EnvironmentRejected != environmentRejected {
		return fmt.Errorf("aggregate environment rejections %d; candidate total %d", report.EnvironmentRejected, environmentRejected)
	}
	if report.EnvironmentMatched != environmentMatched {
		return fmt.Errorf("aggregate environment-matched flag %t; candidate-derived value %t", report.EnvironmentMatched, environmentMatched)
	}
	return nil
}
