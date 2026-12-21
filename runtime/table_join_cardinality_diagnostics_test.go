package runtime

import (
	"math"
	"testing"
)

func TestCompareJoinCardinality(t *testing.T) {
	tests := []struct {
		name string
		estimated, actual uint64
		absolute uint64
		relative, qerror float64
		under, over bool
	}{
		{name: "exact", estimated: 100, actual: 100, absolute: 0, relative: 0, qerror: 1},
		{name: "underestimated", estimated: 50, actual: 100, absolute: 50, relative: 0.5, qerror: 2, under: true},
		{name: "overestimated", estimated: 200, actual: 100, absolute: 100, relative: 1, qerror: 2, over: true},
		{name: "both zero", estimated: 0, actual: 0, qerror: 1},
		{name: "estimate zero", estimated: 0, actual: 10, absolute: 10, relative: 1, qerror: math.Inf(1), under: true},
		{name: "actual zero", estimated: 10, actual: 0, absolute: 10, relative: math.Inf(1), qerror: math.Inf(1), over: true},
		{name: "uint64 boundary", estimated: math.MaxUint64, actual: 0, absolute: math.MaxUint64, relative: math.Inf(1), qerror: math.Inf(1), over: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := CompareJoinCardinality(tc.estimated, tc.actual)
			if got.EstimatedRows != tc.estimated || got.ActualRows != tc.actual ||
				got.AbsoluteError != tc.absolute || got.Underestimated != tc.under ||
				got.Overestimated != tc.over {
				t.Fatalf("comparison = %+v", got)
			}
			if !sameDiagnosticFloat(got.RelativeError, tc.relative) || !sameDiagnosticFloat(got.QError, tc.qerror) {
				t.Fatalf("relative/q error = %v/%v, want %v/%v", got.RelativeError, got.QError, tc.relative, tc.qerror)
			}
		})
	}
}

func sameDiagnosticFloat(a, b float64) bool {
	return a == b || (math.IsInf(a, 1) && math.IsInf(b, 1))
}

func TestCompareJoinOrderActualRows(t *testing.T) {
	plan := JoinOrderPlan{EstimatedRowsAfterStep: []uint64{100, 40, 10}}
	got, err := CompareJoinOrderActualRows(plan, []uint64{80, 80, 0})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].Overestimated != true || got[1].Underestimated != true || !math.IsInf(got[2].QError, 1) {
		t.Fatalf("step diagnostics = %+v", got)
	}
}

func TestCompareJoinOrderActualRowsRejectsMisalignedSteps(t *testing.T) {
	plan := JoinOrderPlan{EstimatedRowsAfterStep: []uint64{100, 40}}
	if _, err := CompareJoinOrderActualRows(plan, []uint64{80}); err == nil {
		t.Fatal("expected a step-count mismatch error")
	}
}
