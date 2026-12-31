package runtime

import "math"

// JoinCardinalitySummary aggregates per-step estimate errors for one join
// order. WorstQErrorStep is -1 when no steps are present; otherwise it is the
// zero-based index into the diagnostics slice.
type JoinCardinalitySummary struct {
	Steps               int
	ExactSteps          int
	UnderestimatedSteps int
	OverestimatedSteps  int
	WorstQErrorStep     int
	WorstQError          float64
	MaxAbsoluteError    uint64
	MeanAbsoluteError   float64
}

// SummarizeJoinCardinalityErrors produces deterministic aggregate diagnostics.
// Ties for the worst Q-error retain the earliest step. Infinite Q-errors are
// preserved, and an empty input returns a zero-valued summary with step -1.
func SummarizeJoinCardinalityErrors(errors []JoinCardinalityError) JoinCardinalitySummary {
	out := JoinCardinalitySummary{Steps: len(errors), WorstQErrorStep: -1}
	if len(errors) == 0 {
		return out
	}
	var absoluteTotal float64
	for i, item := range errors {
		switch {
		case item.Underestimated:
			out.UnderestimatedSteps++
		case item.Overestimated:
			out.OverestimatedSteps++
		default:
			out.ExactSteps++
		}
		if item.AbsoluteError > out.MaxAbsoluteError {
			out.MaxAbsoluteError = item.AbsoluteError
		}
		absoluteTotal += float64(item.AbsoluteError)
		if out.WorstQErrorStep == -1 || item.QError > out.WorstQError {
			out.WorstQErrorStep = i
			out.WorstQError = item.QError
		}
	}
	out.MeanAbsoluteError = absoluteTotal / float64(len(errors))
	// Defensive normalization: diagnostics should never expose NaN as a
	// meaningful quality signal, even if a caller constructs them manually.
	if math.IsNaN(out.WorstQError) {
		out.WorstQError = math.Inf(1)
	}
	return out
}

// AnalyzeJoinOrderCardinality compares every estimated intermediate result
// with its observed row count and returns both step-level and aggregate
// diagnostics. A mismatch is an error; no partial report is returned.
func AnalyzeJoinOrderCardinality(plan JoinOrderPlan, actualRows []uint64) ([]JoinCardinalityError, JoinCardinalitySummary, error) {
	steps, err := CompareJoinOrderActualRows(plan, actualRows)
	if err != nil {
		return nil, JoinCardinalitySummary{}, err
	}
	return steps, SummarizeJoinCardinalityErrors(steps), nil
}
