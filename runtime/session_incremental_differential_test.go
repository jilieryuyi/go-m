package runtime

import "testing"

func TestIncrementalSessionMatchesFullEvaluationAcrossEditAndRollbackSequence(t *testing.T) {
	type revisionCase struct {
		name    string
		source  string
		members map[string]string
	}
	revisions := []revisionCase{
		{
			name: "initial",
			source: `section Main; shared A = 1; shared B = A + 2; shared C = B + 3; shared D = 100;`,
			members: map[string]string{"A": "1", "B": "3", "C": "6", "D": "100"},
		},
		{
			name: "modify ancestor literal",
			source: `section Main; shared A = 10; shared B = A + 2; shared C = B + 3; shared D = 100;`,
			members: map[string]string{"A": "10", "B": "12", "C": "15", "D": "100"},
		},
		{
			name: "rename member and add dependent",
			source: `section Main; shared A = 10; shared X = A + 2; shared C = X + 3; shared D = 100; shared E = X + D;`,
			members: map[string]string{"A": "10", "X": "12", "C": "15", "D": "100", "E": "112"},
		},
		{
			name: "remove independent member and rewire dependency",
			source: `section Main; shared A = 10; shared X = A + 7; shared C = X + 3; shared E = X + 5;`,
			members: map[string]string{"A": "10", "X": "17", "C": "20", "E": "22"},
		},
		{
			name: "rollback to initial source",
			source: `section Main; shared A = 1; shared B = A + 2; shared C = B + 3; shared D = 100;`,
			members: map[string]string{"A": "1", "B": "3", "C": "6", "D": "100"},
		},
		{
			name: "re-add renamed member with changed dependency",
			source: `section Main; shared A = 1; shared B = A + 4; shared C = B + 3; shared D = 100; shared F = C + D;`,
			members: map[string]string{"A": "1", "B": "5", "C": "8", "D": "100", "F": "108"},
		},
	}

	for _, historyLimit := range []int{0, 1, 4} {
		t.Run(map[int]string{0: "no-ancestor-history", 1: "one-ancestor", 4: "four-ancestors"}[historyLimit], func(t *testing.T) {
			environment := NewEnvironment(nil)
			var previous *EvaluationSession
			for revision, tc := range revisions {
				program := parseSessionProgram(t, tc.source)
				var incremental *EvaluationSession
				var err error
				if previous == nil {
					incremental, err = NewEvaluationSession(nil, program, environment, uint64(revision+1))
				} else {
					incremental, _, _, err = NewIncrementalEvaluationSessionWithOptions(
						previous, program, environment, uint64(revision+1),
						EvaluationSessionOptions{MaxCacheHistoryVersions: historyLimit},
					)
				}
				if err != nil {
					t.Fatalf("%s: create incremental session: %v", tc.name, err)
				}
				full, err := NewEvaluationSession(nil, program, environment, uint64(revision+1))
				if err != nil {
					t.Fatalf("%s: create full session: %v", tc.name, err)
				}
				incrementalValue, err := incremental.Evaluate()
				if err != nil {
					t.Fatalf("%s: incremental evaluation: %v", tc.name, err)
				}
				fullValue, err := full.Evaluate()
				if err != nil {
					t.Fatalf("%s: full evaluation: %v", tc.name, err)
				}

				for name, expected := range tc.members {
					got, found, err := incrementalValue.FieldWithContext(name, NewEvaluationContext())
					if err != nil || !found {
						t.Fatalf("%s: incremental %s found=%v err=%v", tc.name, name, found, err)
					}
					if got.String() != expected {
						t.Fatalf("%s: incremental %s=%s; expected %s", tc.name, name, got.String(), expected)
					}
					want, found, err := fullValue.FieldWithContext(name, NewEvaluationContext())
					if err != nil || !found {
						t.Fatalf("%s: full %s found=%v err=%v", tc.name, name, found, err)
					}
					if got.String() != want.String() {
						t.Fatalf("%s: %s incremental=%s full=%s", tc.name, name, got.String(), want.String())
					}
				}
				previous = incremental
			}
		})
	}
}
