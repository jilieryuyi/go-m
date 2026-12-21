package runtime

import "testing"

func TestEvaluationSessionCacheInheritanceStatsDistinguishesParentAndAncestor(t *testing.T) {
	environment := NewEnvironment(nil)
	programA := parseSessionProgram(t, `section Main; shared A = 10;`)
	parent, err := NewEvaluationSession(nil, programA, environment, 1)
	if err != nil { t.Fatal(err) }
	parentValue, err := parent.Evaluate()
	if err != nil { t.Fatal(err) }
	if _, _, err := parentValue.FieldWithContext("A", NewEvaluationContext()); err != nil {
		t.Fatal(err)
	}

	programB := parseSessionProgram(t, `section Main; shared A = 20;`)
	child, _, _, err := NewIncrementalEvaluationSessionWithOptions(
		parent, programB, environment, 2, EvaluationSessionOptions{MaxCacheHistoryVersions: 4},
	)
	if err != nil { t.Fatal(err) }
	childValue, err := child.Evaluate()
	if err != nil { t.Fatal(err) }
	if _, _, err := childValue.FieldWithContext("A", NewEvaluationContext()); err != nil {
		t.Fatal(err)
	}

	// Reverting to revision 1 cannot reuse the immediate parent's value,
	// but can recover the matching scalar from the retained ancestor snapshot.
	grandchild, _, _, err := NewIncrementalEvaluationSessionWithOptions(
		child, programA, environment, 3, EvaluationSessionOptions{MaxCacheHistoryVersions: 4},
	)
	if err != nil { t.Fatal(err) }

	stats := grandchild.CacheInheritanceStats()
	if stats.CandidatesExamined != 2 {
		t.Fatalf("candidates examined = %d; want 2", stats.CandidatesExamined)
	}
	if stats.DirectParentValues != 0 || stats.AncestorValues != 1 || stats.MergedValues != 1 {
		t.Fatalf("unexpected inheritance source counts: %+v", stats)
	}
	if stats.CandidateInvalidatedValues != 1 {
		t.Fatalf("candidate invalidated values = %d; want 1", stats.CandidateInvalidatedValues)
	}
	if got := grandchild.EvaluationStatus(); got != ThunkPending {
		t.Fatalf("CacheInheritanceStats forced evaluation: status = %v; want pending", got)
	}
}

func TestEvaluationSessionCacheInheritanceStatsNilReceiver(t *testing.T) {
	var session *EvaluationSession
	if got := session.CacheInheritanceStats(); got != (EvaluationSessionCacheInheritanceStats{}) {
		t.Fatalf("nil receiver stats = %+v; want zero value", got)
	}
}
