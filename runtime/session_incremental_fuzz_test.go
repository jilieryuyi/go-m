package runtime

import (
	"fmt"
	"testing"
)

// FuzzIncrementalSessionsMatchFullEvaluation checks the semantic invariant
// across arbitrary edit/revert sequences: an incremental descendant must
// produce the same member values as a fresh session for the same source.
func FuzzIncrementalSessionsMatchFullEvaluation(f *testing.F) {
	f.Add([]byte{1, 2, 3, 2, 1})
	f.Add([]byte{9, 9, 0, 9, 4, 4})
	f.Add([]byte{0, 1, 0, 1, 0, 1})
	f.Fuzz(func(t *testing.T, edits []byte) {
		if len(edits) == 0 {
			t.Skip()
		}
		if len(edits) > 64 {
			edits = edits[:64]
		}

		environment := NewEnvironment(nil)
		var previous *EvaluationSession
		for revision, edit := range edits {
			a := int(edit % 31)
			b := int((edit/3 + byte(revision)) % 17)
			c := int((edit/7 + byte(revision*3)) % 13)
			source := fmt.Sprintf(
				"section Main; shared A = %d; shared B = A + %d; shared C = B + %d;",
				a, b, c,
			)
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
			incrementalValue, err := incremental.Evaluate()
			if err != nil {
				t.Fatalf("revision %d incremental evaluate: %v", revision, err)
			}
			fullValue, err := full.Evaluate()
			if err != nil {
				t.Fatalf("revision %d full evaluate: %v", revision, err)
			}

			for _, name := range []string{"A", "B", "C"} {
				got, found, err := incrementalValue.FieldWithContext(name, NewEvaluationContext())
				if err != nil || !found {
					t.Fatalf("revision %d incremental field %s: found=%v err=%v", revision, name, found, err)
				}
				want, found, err := fullValue.FieldWithContext(name, NewEvaluationContext())
				if err != nil || !found {
					t.Fatalf("revision %d full field %s: found=%v err=%v", revision, name, found, err)
				}
				if got.String() != want.String() {
					t.Fatalf("revision %d field %s = %s; full evaluation = %s (source %q)",
						revision, name, got.String(), want.String(), source)
				}
			}

			// Complete every member before making it an ancestor, so later
			// revisions exercise both immediate-parent and historical reuse.
			for _, name := range []string{"A", "B", "C"} {
				if _, _, err := incrementalValue.FieldWithContext(name, NewEvaluationContext()); err != nil {
					t.Fatalf("revision %d complete field %s: %v", revision, name, err)
				}
			}
			previous = incremental
		}
	})
}
