package runtime

import (
	"fmt"
	"testing"
)

func TestIncrementalEditBatchCacheAccountingSeparatesInvalidatedAndReusableChains(t *testing.T) {
	const groups, chainLength, changedGroups = 4, 5, 2
	environment := NewEnvironment(nil)
	parentProgram := parseSessionProgram(t, editBatchSourceForTest(t, groups, chainLength, 0))
	parent, err := NewEvaluationSession(nil, parentProgram, environment, 1)
	if err != nil {
		t.Fatal(err)
	}
	parentValue, err := parent.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	for group := 0; group < groups; group++ {
		for node := 0; node < chainLength; node++ {
			name := fmt.Sprintf("G%02dN%02d", group, node)
			if _, found, err := parentValue.FieldWithContext(name, NewEvaluationContext()); err != nil || !found {
				t.Fatalf("prime parent %s: found=%v err=%v", name, found, err)
			}
		}
	}

	childProgram := parseSessionProgram(t, editBatchSourceForTest(t, groups, chainLength, changedGroups))
	child, _, report, err := NewIncrementalEvaluationSessionWithReport(parent, childProgram, environment, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.CandidateReports) != 1 {
		t.Fatalf("candidate reports = %d; want one direct-parent candidate: %+v", len(report.CandidateReports), report)
	}
	candidate := report.CandidateReports[0]
	wantInvalidated := changedGroups * chainLength
	wantRetained := (groups - changedGroups) * chainLength
	if candidate.PreviousValues != groups*chainLength {
		t.Fatalf("previous values = %d; want %d", candidate.PreviousValues, groups*chainLength)
	}
	if candidate.Invalidated != wantInvalidated {
		t.Fatalf("invalidated = %d; want %d", candidate.Invalidated, wantInvalidated)
	}
	if candidate.Retained != wantRetained || candidate.Merged != wantRetained {
		t.Fatalf("retained/merged = %d/%d; want %d/%d", candidate.Retained, candidate.Merged, wantRetained, wantRetained)
	}
	if candidate.MissingCurrent != 0 || candidate.Ambiguous != 0 || candidate.MissingPrevious != 0 ||
		candidate.EnvironmentRejected != 0 || !candidate.EnvironmentMatched {
		t.Fatalf("unexpected cache rejection categories: %+v", candidate)
	}
	stats := child.CacheInheritanceStats()
	if stats.DirectParentValues != wantRetained || stats.AncestorValues != 0 || stats.MergedValues != wantRetained {
		t.Fatalf("aggregate inheritance stats = %+v; want %d direct-parent merges", stats, wantRetained)
	}
	if stats.CandidateInvalidatedValues != wantInvalidated {
		t.Fatalf("aggregate invalidated values = %d; want %d", stats.CandidateInvalidatedValues, wantInvalidated)
	}
}
