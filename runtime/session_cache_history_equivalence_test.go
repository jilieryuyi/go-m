package runtime

import (
	"fmt"
	"testing"
)

// TestIncrementalCacheHistoryLimitsPreserveEvaluationSemantics verifies that
// ancestor-history retention is an optimization only: disabling history and
// keeping a bounded history must produce the same values as full evaluation
// through edits, dependency rewrites, and source reversions.
func TestIncrementalCacheHistoryLimitsPreserveEvaluationSemantics(t *testing.T) {
	environment := NewEnvironment(nil)
	var noHistory, boundedHistory *EvaluationSession

	programs := []string{
		`section Main; shared A = 1; shared B = A + 2; shared C = B + 3;`,
		`section Main; shared A = 2; shared B = A + 2; shared C = A + B;`,
		`section Main; shared A = 3; shared B = A + 4; shared C = B + A;`,
		`section Main; shared A = 1; shared B = A + 2; shared C = B + 3;`, // revert
		`section Main; shared A = 4; shared B = A + 1; shared C = B + A;`,
		`section Main; shared A = 2; shared B = A + 2; shared C = A + B;`, // revert
	}

	for revision, source := range programs {
		program := parseSessionProgram(t, source)
		var err error
		if revision == 0 {
			noHistory, err = NewEvaluationSession(nil, program, environment, uint64(revision+1))
			if err != nil { t.Fatal(err) }
			boundedHistory, err = NewEvaluationSession(nil, program, environment, uint64(revision+1))
			if err != nil { t.Fatal(err) }
		} else {
			noHistory, _, _, err = NewIncrementalEvaluationSessionWithOptions(
				noHistory, program, environment, uint64(revision+1),
				EvaluationSessionOptions{MaxCacheHistoryVersions: 0},
			)
			if err != nil { t.Fatalf("revision %d no-history session: %v", revision, err) }
			boundedHistory, _, _, err = NewIncrementalEvaluationSessionWithOptions(
				boundedHistory, program, environment, uint64(revision+1),
				EvaluationSessionOptions{MaxCacheHistoryVersions: 5},
			)
			if err != nil { t.Fatalf("revision %d bounded-history session: %v", revision, err) }
		}

		full, err := NewEvaluationSession(nil, program, environment, uint64(revision+1))
		if err != nil { t.Fatal(err) }
		noHistoryValue, err := noHistory.Evaluate()
		if err != nil { t.Fatalf("revision %d no-history evaluate: %v", revision, err) }
		boundedValue, err := boundedHistory.Evaluate()
		if err != nil { t.Fatalf("revision %d bounded-history evaluate: %v", revision, err) }
		fullValue, err := full.Evaluate()
		if err != nil { t.Fatalf("revision %d full evaluate: %v", revision, err) }

		for _, name := range []string{"A", "B", "C"} {
			noHistoryField, found, err := noHistoryValue.FieldWithContext(name, NewEvaluationContext())
			if err != nil || !found { t.Fatalf("revision %d no-history %s: found=%v err=%v", revision, name, found, err) }
			boundedField, found, err := boundedValue.FieldWithContext(name, NewEvaluationContext())
			if err != nil || !found { t.Fatalf("revision %d bounded-history %s: found=%v err=%v", revision, name, found, err) }
			fullField, found, err := fullValue.FieldWithContext(name, NewEvaluationContext())
			if err != nil || !found { t.Fatalf("revision %d full %s: found=%v err=%v", revision, name, found, err) }

			want := fullField.String()
			if got := noHistoryField.String(); got != want {
				t.Fatalf("revision %d no-history %s=%s; full=%s; source=%q", revision, name, got, want, source)
			}
			if got := boundedField.String(); got != want {
				t.Fatalf("revision %d bounded-history %s=%s; full=%s; source=%q", revision, name, got, want, source)
			}
		}

		if got := len(noHistory.cacheHistory); got != 0 {
			t.Fatalf("revision %d no-history ancestor snapshots=%d; want 0", revision, got)
		}
		if got := len(boundedHistory.cacheHistory); got > 5 {
			t.Fatalf("revision %d bounded history snapshots=%d; maximum 5", revision, got)
		}
		_ = fmt.Sprintf("revision-%d", revision) // keep revision diagnostics explicit in generated test output
	}
}
