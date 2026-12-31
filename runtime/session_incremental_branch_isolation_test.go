package runtime

import "testing"

// TestIncrementalSessionBranchesRemainIsolated verifies that two descendants
// created from the same immutable parent cannot observe each other's edits or
// mutate the parent's completed values, including after one branch is reverted.
func TestIncrementalSessionBranchesRemainIsolated(t *testing.T) {
	environment := NewEnvironment(nil)
	baseProgram := parseSessionProgram(t, `section Main; shared A = 10; shared B = A + 1; shared C = 100;`)
	base, err := NewEvaluationSession(nil, baseProgram, environment, 1)
	if err != nil {
		t.Fatal(err)
	}
	baseValue, err := base.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	assertMembers := func(label string, value Value, want map[string]string) {
		t.Helper()
		for name, expected := range want {
			got, found, err := value.FieldWithContext(name, NewEvaluationContext())
			if err != nil || !found || got.String() != expected {
				t.Fatalf("%s %s = %v (found=%v, err=%v); want %s", label, name, got, found, err, expected)
			}
		}
	}
	assertMembers("base", baseValue, map[string]string{"A": "10", "B": "11", "C": "100"})

	leftProgram := parseSessionProgram(t, `section Main; shared A = 20; shared B = A + 1; shared C = 100;`)
	left, _, leftReport, err := NewIncrementalEvaluationSessionWithOptions(
		base, leftProgram, environment, 2, EvaluationSessionOptions{MaxCacheHistoryVersions: 4},
	)
	if err != nil {
		t.Fatal(err)
	}
	rightProgram := parseSessionProgram(t, `section Main; shared A = 10; shared B = A + 1; shared C = 200;`)
	right, _, rightReport, err := NewIncrementalEvaluationSessionWithOptions(
		base, rightProgram, environment, 2, EvaluationSessionOptions{MaxCacheHistoryVersions: 4},
	)
	if err != nil {
		t.Fatal(err)
	}
	if leftReport.Retained != 1 || rightReport.Retained != 2 {
		t.Fatalf("branch retained counts left=%d right=%d; want 1/2", leftReport.Retained, rightReport.Retained)
	}

	leftValue, err := left.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	assertMembers("left", leftValue, map[string]string{"A": "20", "B": "21", "C": "100"})
	rightValue, err := right.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	assertMembers("right", rightValue, map[string]string{"A": "10", "B": "11", "C": "200"})
	// Re-read the base after both children have executed; its snapshot must
	// remain unchanged and its completed thunks must remain valid.
	assertMembers("base after branches", baseValue, map[string]string{"A": "10", "B": "11", "C": "100"})

	// Revert the left branch to the original source. The result must agree
	// with a clean evaluation regardless of which ancestor cache is selected.
	reverted, _, _, err := NewIncrementalEvaluationSessionWithOptions(
		left, baseProgram, environment, 3, EvaluationSessionOptions{MaxCacheHistoryVersions: 4},
	)
	if err != nil {
		t.Fatal(err)
	}
	revertedValue, err := reverted.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	full, err := NewEvaluationSession(nil, baseProgram, environment, 3)
	if err != nil {
		t.Fatal(err)
	}
	fullValue, err := full.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	assertMembers("reverted", revertedValue, map[string]string{"A": "10", "B": "11", "C": "100"})
	assertMembers("full", fullValue, map[string]string{"A": "10", "B": "11", "C": "100"})
	for _, name := range []string{"A", "B", "C"} {
		got, _, _ := revertedValue.FieldWithContext(name, NewEvaluationContext())
		want, _, _ := fullValue.FieldWithContext(name, NewEvaluationContext())
		if got.String() != want.String() {
			t.Fatalf("reverted %s=%s; full=%s", name, got.String(), want.String())
		}
	}
}

// TestIncrementalSessionMemberStatusesAgreeWithStats checks that lifecycle
// snapshots and aggregate completion metrics describe the same current graph.
func TestIncrementalSessionMemberStatusesAgreeWithStats(t *testing.T) {
	environment := NewEnvironment(nil)
	parentProgram := parseSessionProgram(t, `section Main; shared A = 1; shared B = 2; shared C = 3;`)
	parent, err := NewEvaluationSession(nil, parentProgram, environment, 1)
	if err != nil {
		t.Fatal(err)
	}
	parentValue, err := parent.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := parentValue.FieldWithContext("A", NewEvaluationContext()); err != nil {
		t.Fatal(err)
	}
	if _, _, err := parentValue.FieldWithContext("B", NewEvaluationContext()); err != nil {
		t.Fatal(err)
	}

	childProgram := parseSessionProgram(t, `section Main; shared A = 1; shared B = 20; shared C = 3;`)
	child, _, _, err := NewIncrementalEvaluationSessionWithOptions(
		parent, childProgram, environment, 2, EvaluationSessionOptions{MaxCacheHistoryVersions: 2},
	)
	if err != nil {
		t.Fatal(err)
	}
	check := func(stage string, wantReused, wantCompleted int) {
		t.Helper()
		stats := child.Stats()
		statuses := child.MemberStatuses()
		reused, completed := 0, 0
		for _, status := range statuses {
			if status.Reused {
				reused++
			}
			if status.State == ThunkCompleted {
				completed++
			}
		}
		if len(statuses) != stats.TotalMembers || reused != stats.ReusedMembers ||
			completed != stats.CompletedMembers || reused != wantReused || completed != wantCompleted {
			t.Fatalf("%s statuses=%+v stats=%+v; want reused/completed %d/%d",
				stage, statuses, stats, wantReused, wantCompleted)
		}
	}
	check("before evaluation", 1, 1)
	value, err := child.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := value.FieldWithContext("B", NewEvaluationContext()); err != nil {
		t.Fatal(err)
	}
	check("after B", 1, 2)
	if _, _, err := value.FieldWithContext("C", NewEvaluationContext()); err != nil {
		t.Fatal(err)
	}
	check("after C", 1, 3)
}
