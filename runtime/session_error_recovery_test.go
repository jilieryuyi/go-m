package runtime

import "testing"

// TestIncrementalSessionRecoversAfterMemberEvaluationFailure verifies that a
// failed member and its transitive consumers are not reused as successful
// values, and that a later source revision can recover normally.
func TestIncrementalSessionRecoversAfterMemberEvaluationFailure(t *testing.T) {
	environment := NewEnvironment(nil)
	sources := []string{
		`section Main; shared A = 10; shared B = A + 1; shared C = B + 1;`,
		`section Main; shared A = 10; shared B = 1 / 0; shared C = B + 1;`,
		`section Main; shared A = 10; shared B = A + 5; shared C = B + 1;`,
		`section Main; shared A = 20; shared B = A + 5; shared C = B + 1;`,
	}

	var previous *EvaluationSession
	for revision, source := range sources {
		program := parseSessionProgram(t, source)
		var incremental *EvaluationSession
		var err error
		if previous == nil {
			incremental, err = NewEvaluationSession(nil, program, environment, uint64(revision+1))
		} else {
			incremental, _, _, err = NewIncrementalEvaluationSessionWithOptions(
				previous, program, environment, uint64(revision+1),
				EvaluationSessionOptions{MaxCacheHistoryVersions: 4},
			)
		}
		if err != nil {
			t.Fatalf("revision %d create incremental session: %v", revision, err)
		}
		full, err := NewEvaluationSession(nil, program, environment, uint64(revision+1))
		if err != nil {
			t.Fatalf("revision %d create full session: %v", revision, err)
		}

		incrementalRoot, err := incremental.Evaluate()
		if err != nil { t.Fatalf("revision %d incremental root: %v", revision, err) }
		fullRoot, err := full.Evaluate()
		if err != nil { t.Fatalf("revision %d full root: %v", revision, err) }

		for _, name := range []string{"A", "B", "C"} {
			got, gotFound, gotErr := incrementalRoot.FieldWithContext(name, NewEvaluationContext())
			want, wantFound, wantErr := fullRoot.FieldWithContext(name, NewEvaluationContext())
			if gotFound != wantFound {
				t.Fatalf("revision %d %s found mismatch: incremental=%v full=%v", revision, name, gotFound, wantFound)
			}
			if (gotErr != nil) != (wantErr != nil) {
				t.Fatalf("revision %d %s error mismatch: incremental=%v full=%v", revision, name, gotErr, wantErr)
			}
			if gotErr == nil && got.String() != want.String() {
				t.Fatalf("revision %d %s incremental=%s full=%s", revision, name, got.String(), want.String())
			}
			if revision == 1 && name != "A" && gotErr == nil {
				t.Fatalf("revision %d %s: expected division-by-zero failure", revision, name)
			}
			if revision >= 2 && gotErr != nil {
				t.Fatalf("revision %d %s: expected recovery, got %v", revision, name, gotErr)
			}
		}

		if revision == 1 {
			if got := incremental.Stats().ReusedMembers; got != 1 {
				t.Fatalf("failed revision reused members=%d; want only independent A", got)
			}
		}
		previous = incremental
	}
}
