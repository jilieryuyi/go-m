package runtime

import (
	"context"
	"fmt"
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

// FuzzIncrementalSessionsMatchFullEvaluationAcrossGraphs generates bounded
// acyclic dependency graphs with both shared and independent ancestors. Each
// input byte controls one graph revision and therefore changes literals,
// parent edges, or both.
func FuzzIncrementalSessionsMatchFullEvaluationAcrossGraphs(f *testing.F) {
	f.Add([]byte{3, 7, 11, 2, 19, 5, 23, 1})
	f.Add([]byte{31, 0, 4, 8, 12, 16, 20, 24, 28})
	f.Add([]byte{1, 1, 1, 1, 1, 1, 1, 1})
	f.Fuzz(func(t *testing.T, input []byte) {
		if len(input) == 0 {
			t.Skip()
		}
		if len(input) > 48 {
			input = input[:48]
		}
		environment := NewEnvironment(nil)
		var previous *EvaluationSession

		for revision, seed := range input {
			count := 4 + int(seed%7) // 4..10 members
			source := "section Graph; "
			for i := 0; i < count; i++ {
				name := fmt.Sprintf("M%d", i)
				if i == 0 || (input[(revision+i)%len(input)]%5 == 0) {
					literal := int((seed + byte(i*13) + byte(revision*7)) % 37)
					source += fmt.Sprintf("shared %s = %d; ", name, literal)
					continue
				}

				// Select one or two strictly earlier nodes. This guarantees a
				// DAG while still generating fan-out and fan-in patterns.
				selector := input[(revision+i*3)%len(input)]
				left := int(selector) % i
				right := int(input[(revision+i*5+1)%len(input)]) % i
				if right == left || input[(revision+i*7+2)%len(input)]%2 == 0 {
					offset := int(input[(revision+i*11+3)%len(input)] % 19)
					source += fmt.Sprintf("shared %s = M%d + %d; ", name, left, offset)
				} else {
					source += fmt.Sprintf("shared %s = M%d + M%d; ", name, left, right)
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
					EvaluationSessionOptions{MaxCacheHistoryVersions: 5},
				)
			}
			if err != nil {
				t.Fatalf("revision %d create incremental session: %v", revision, err)
			}
			full, err := NewEvaluationSession(nil, program, environment, uint64(revision+1))
			if err != nil {
				t.Fatalf("revision %d create full session: %v", revision, err)
			}
			if previous != nil {
				plan := incremental.IncrementalExecutionPlanFrom(previous)
				if err := ValidateIncrementalExecutionPlanForSession(plan, incremental); err != nil {
					t.Fatalf("revision %d validate incremental plan: %v (source %q)", revision, err, source)
				}
				workers := int(seed%4) + 1
				report, executeErr := incremental.ExecuteIncrementalPlan(context.Background(), plan, workers)
				if executeErr != nil {
					t.Fatalf("revision %d execute incremental plan with %d workers: %v (report %+v)", revision, workers, executeErr, report)
				}
				if report.Completed != len(plan.Steps) {
					t.Fatalf("revision %d completed %d of %d planned steps (report %+v)", revision, report.Completed, len(plan.Steps), report)
				}
			}
			incrementalValue, err := incremental.Evaluate()
			if err != nil {
				t.Fatalf("revision %d incremental evaluate: %v (source %q)", revision, err, source)
			}
			fullValue, err := full.Evaluate()
			if err != nil {
				t.Fatalf("revision %d full evaluate: %v (source %q)", revision, err, source)
			}

			for i := 0; i < count; i++ {
				name := fmt.Sprintf("M%d", i)
				got, found, err := incrementalValue.FieldWithContext(name, NewEvaluationContext())
				if err != nil || !found {
					t.Fatalf("revision %d incremental %s: found=%v err=%v", revision, name, found, err)
				}
				want, found, err := fullValue.FieldWithContext(name, NewEvaluationContext())
				if err != nil || !found {
					t.Fatalf("revision %d full %s: found=%v err=%v", revision, name, found, err)
				}
				if got.String() != want.String() {
					t.Fatalf("revision %d %s incremental=%s full=%s source=%q",
						revision, name, got.String(), want.String(), source)
				}
			}
			previous = incremental
		}
	})
}

 
// TestIncrementalPlanExcludesAllMembersBeforeConcurrentExecution guards the
// cache invalidation phase that must finish before the executor launches any
// worker. Otherwise the first worker can initialize the shared section thunk
// while another scheduled member is still present in the inherited cache.
func TestIncrementalPlanExcludesAllMembersBeforeConcurrentExecution(t *testing.T) {
	first := semantic.MemberIdentity{Section: "Graph", Member: "M0"}
	second := semantic.MemberIdentity{Section: "Graph", Member: "M1"}
	session := &EvaluationSession{
		memberValues: map[semantic.MemberIdentity]Value{
			first:  NullValue(),
			second: NullValue(),
		},
		memberCacheExcluded: make(map[semantic.MemberIdentity]struct{}),
	}
	plan := IncrementalExecutionPlan{
		Steps: []IncrementalExecutionStep{
			{Members: []EvaluationPlanMember{{Identity: first}}},
			{Members: []EvaluationPlanMember{{Identity: second}}},
		},
	}

	session.excludeIncrementalPlanMembers(plan)
	for _, identity := range []semantic.MemberIdentity{first, second} {
		if _, exists := session.memberValues[identity]; exists {
			t.Fatalf("scheduled member %s retained its inherited cache value", identity)
		}
		if _, excluded := session.memberCacheExcluded[identity]; !excluded {
			t.Fatalf("scheduled member %s was not marked cache-excluded", identity)
		}
	}
}
