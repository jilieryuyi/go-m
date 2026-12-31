package runtime

import (
	"fmt"
	"math"
)

// JoinCardinalityError compares an optimizer estimate with an observed row
// count. RelativeError is measured against ActualRows; QError is the symmetric
// max(estimate, actual)/min(estimate, actual) ratio commonly used to evaluate
// cardinality estimators. A zero/non-zero pair has infinite QError.
type JoinCardinalityError struct {
	EstimatedRows uint64
	ActualRows    uint64
	AbsoluteError uint64
	RelativeError float64
	QError        float64
	Underestimated bool
	Overestimated  bool
}

// CompareJoinCardinality compares one estimated cardinality with its observed
// result. The calculation is read-only and does not alter the plan or runtime.
func CompareJoinCardinality(estimatedRows, actualRows uint64) JoinCardinalityError {
	out := JoinCardinalityError{
		EstimatedRows: estimatedRows,
		ActualRows: actualRows,
		Underestimated: estimatedRows < actualRows,
		Overestimated: estimatedRows > actualRows,
	}
	if estimatedRows >= actualRows {
		out.AbsoluteError = estimatedRows - actualRows
	} else {
		out.AbsoluteError = actualRows - estimatedRows
	}
	if actualRows == 0 {
		if estimatedRows == 0 {
			out.QError = 1
		} else {
			out.RelativeError = math.Inf(1)
			out.QError = math.Inf(1)
		}
		return out
	}
	out.RelativeError = float64(out.AbsoluteError) / float64(actualRows)
	if estimatedRows == 0 {
		out.QError = math.Inf(1)
		return out
	}
	larger, smaller := estimatedRows, actualRows
	if actualRows > estimatedRows {
		larger, smaller = actualRows, estimatedRows
	}
	out.QError = float64(larger) / float64(smaller)
	return out
}

// CompareJoinOrderActualRows aligns observed intermediate row counts with the
// optimizer's per-step estimates. A length mismatch is rejected rather than
// silently truncating diagnostics or assigning observations to the wrong step.
func CompareJoinOrderActualRows(plan JoinOrderPlan, actualRows []uint64) ([]JoinCardinalityError, error) {
	if len(plan.EstimatedRowsAfterStep) != len(actualRows) {
		return nil, fmt.Errorf("join cardinality diagnostics require %d actual step counts, got %d", len(plan.EstimatedRowsAfterStep), len(actualRows))
	}
	out := make([]JoinCardinalityError, len(actualRows))
	for i, actual := range actualRows {
		out[i] = CompareJoinCardinality(plan.EstimatedRowsAfterStep[i], actual)
	}
	return out, nil
}
