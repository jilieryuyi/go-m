package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

// A dependency edit can merge acyclic components into one SCC and a later
// edit can split that SCC again. Plans must follow the current graph snapshot.
func TestIncrementalPlanTracksSCCMergeAndSplitAcrossRevisions(t *testing.T) {
	environment := NewEnvironment(nil)
	sources := []struct {
		name string
		text string
		wantCyclicMembers int
		wantCyclicSteps int
	}{
		{name: "acyclic baseline", text: `section Main; A = 1; B = A + 1; C = B + 1; D = 100;`},
		{name: "merge A and B into a cycle", text: `section Main; A = B; B = A; C = B + 1; D = 100;`, wantCyclicMembers: 2, wantCyclicSteps: 1},
		{name: "split cycle back into a DAG", text: `section Main; A = 10; B = A + 1; C = B + 1; D = 100;`},
	}

	var previous *EvaluationSession
	for revision, tc := range sources {
		program := parseSessionProgram(t, tc.text)
		var current *EvaluationSession
		var err error
		if previous == nil {
			current, err = NewEvaluationSession(nil, program, environment, uint64(700+revision))
		} else {
			current, _, err = NewIncrementalEvaluationSession(previous, program, environment, uint64(700+revision))
		}
		if err != nil {
			t.Fatalf("%s: create session: %v", tc.name, err)
		}

		plan := current.IncrementalExecutionPlanFrom(previous)
		if previous != nil {
			if err := ValidateIncrementalExecutionPlanBetweenSessions(plan, previous, current); err != nil {
				t.Fatalf("%s: validate plan against both snapshots: %v", tc.name, err)
			}
		} else {
			plan = fullPlanFromSnapshot(t, current)
			if err := ValidateIncrementalExecutionPlanForSession(plan, current); err != nil {
				t.Fatalf("%s: validate initial plan: %v", tc.name, err)
			}
		}
		cyclicMembers, cyclicSteps := 0, 0
		for _, step := range plan.Steps {
			if step.Cyclic {
				cyclicSteps++
				cyclicMembers += len(step.Members)
			}
		}
		if cyclicMembers != tc.wantCyclicMembers || cyclicSteps != tc.wantCyclicSteps {
			t.Fatalf("%s: cyclic members/steps = %d/%d, want %d/%d; plan=%+v",
				tc.name, cyclicMembers, cyclicSteps, tc.wantCyclicMembers, tc.wantCyclicSteps, plan.Steps)
		}

		if revision > 0 {
			scheduled := make(map[semantic.MemberIdentity]struct{})
			for _, step := range plan.Steps {
				for _, member := range step.Members {
					scheduled[member.Identity] = struct{}{}
				}
			}
			independent := semantic.MemberIdentity{Section: "Main", Member: "D"}
			if _, exists := scheduled[independent]; exists {
				t.Fatalf("%s: independent D was unnecessarily scheduled", tc.name)
			}
			retained := false
			for _, identity := range plan.Unaffected {
				if identity == independent {
					retained = true
					break
				}
			}
			if !retained {
				t.Fatalf("%s: independent D missing from unaffected set: %+v", tc.name, plan.Unaffected)
			}
		}

		if revision == 0 {
			if _, err := current.Evaluate(); err != nil {
				t.Fatalf("%s: evaluate baseline: %v", tc.name, err)
			}
		}
		previous = current
	}
}
