package runtime

import (
	"fmt"
	"testing"
)

// FuzzIncrementalDemandOrderMatchesFullEvaluation verifies that incremental
// cache reuse is independent of the order in which lazy section members are
// first forced. Generated graphs are acyclic and include shared dependencies.
func FuzzIncrementalDemandOrderMatchesFullEvaluation(f *testing.F) {
	f.Add([]byte{5, 11, 2, 19, 7, 23, 3, 29, 13, 31, 17, 37})
	f.Add([]byte{1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1})
	f.Add([]byte{255, 0, 128, 64, 32, 16, 8, 4, 2, 1, 99, 77})

	f.Fuzz(func(t *testing.T, input []byte) {
		if len(input) < 2 {
			t.Skip()
		}
		if len(input) > 64 {
			input = input[:64]
		}

		environment := NewEnvironment(nil)
		var previous *EvaluationSession
		for revision := 0; revision < len(input); revision++ {
			seed := input[revision]
			count := 6 + int(seed%7)
			source := "section DemandOrder; "
			for i := 0; i < count; i++ {
				name := fmt.Sprintf("N%d", i)
				if i == 0 || input[(revision+i*3)%len(input)]%4 == 0 {
					literal := int(input[(revision+i*5)%len(input)]) + revision + i
					source += fmt.Sprintf("shared %s = %d; ", name, literal)
					continue
				}

				left := int(input[(revision+i*7)%len(input)]) % i
				right := int(input[(revision+i*11+1)%len(input)]) % i
				if right == left || input[(revision+i*13+2)%len(input)]%2 == 0 {
					offset := int(input[(revision+i*17+3)%len(input)] % 23)
					source += fmt.Sprintf("shared %s = N%d + %d; ", name, left, offset)
				} else {
					source += fmt.Sprintf("shared %s = N%d + N%d; ", name, left, right)
				}
			}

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
				t.Fatalf("revision %d create incremental record: %v", revision, err)
			}
			fullValue, err := full.Evaluate()
			if err != nil {
				t.Fatalf("revision %d create full record: %v", revision, err)
			}

			// The byte stream defines a repeatable permutation. Visit every
			// member exactly once, but in an order unrelated to dependency order.
			order := make([]int, count)
			for i := range order {
				order[i] = i
			}
			for i := count - 1; i > 0; i-- {
				j := int(input[(revision+i*19+5)%len(input)]) % (i + 1)
				order[i], order[j] = order[j], order[i]
			}

			incrementalResults := make(map[string]string, count)
			for _, index := range order {
				name := fmt.Sprintf("N%d", index)
				got, found, err := incrementalValue.FieldWithContext(name, NewEvaluationContext())
				if err != nil || !found {
					t.Fatalf("revision %d incremental %s found=%v err=%v source=%q", revision, name, found, err, source)
				}
				incrementalResults[name] = got.String()
			}

			// Force the fresh session in the reverse order so the two
			// evaluation paths cannot accidentally share the same demand order.
			for position := len(order) - 1; position >= 0; position-- {
				name := fmt.Sprintf("N%d", order[position])
				want, found, err := fullValue.FieldWithContext(name, NewEvaluationContext())
				if err != nil || !found {
					t.Fatalf("revision %d full %s found=%v err=%v source=%q", revision, name, found, err, source)
				}
				if got := incrementalResults[name]; got != want.String() {
					t.Fatalf("revision %d %s incremental=%s full=%s source=%q incremental-order=%v",
						revision, name, got, want.String(), source, order)
				}
			}

			stats := incremental.Stats()
			if stats.CompletedMembers != count {
				t.Fatalf("revision %d completed members=%d; want %d (order=%v)",
					revision, stats.CompletedMembers, count, order)
			}
			previous = incremental
		}
	})
}
