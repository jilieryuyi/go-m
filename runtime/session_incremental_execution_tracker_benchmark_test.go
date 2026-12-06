package runtime

import (
	"fmt"
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func benchmarkIncrementalTrackerPlan(steps int, chain bool) IncrementalExecutionPlan {
	plan := IncrementalExecutionPlan{Steps: make([]IncrementalExecutionStep, steps)}
	for index := 0; index < steps; index++ {
		identity := semantic.MemberIdentity{Section: "Bench", Member: fmt.Sprintf("M%d", index)}
		member := EvaluationPlanMember{Identity: identity}
		if chain && index > 0 {
			member.Dependencies = []semantic.MemberIdentity{{Section: "Bench", Member: fmt.Sprintf("M%d", index-1)}}
		}
		plan.Steps[index] = IncrementalExecutionStep{Index: index, Members: []EvaluationPlanMember{member}}
	}
	return plan
}

// BenchmarkIncrementalExecutionTrackerScheduling isolates dependency tracking
// from expression evaluation and compares a serial chain with a wide frontier.
func BenchmarkIncrementalExecutionTrackerScheduling(b *testing.B) {
	for _, steps := range []int{256, 2048, 8192} {
		for _, shape := range []struct {
			name string
			chain bool
		}{{"chain", true}, {"wide", false}} {
			b.Run(fmt.Sprintf("%s/%d-steps", shape.name, steps), func(b *testing.B) {
				plan := benchmarkIncrementalTrackerPlan(steps, shape.chain)
				b.ReportAllocs()
				b.ResetTimer()
				for iteration := 0; iteration < b.N; iteration++ {
					tracker := NewIncrementalExecutionTracker(plan)
					completed := 0
					for {
						index, ok := tracker.StartNext()
						if !ok {
							break
						}
						if err := tracker.Complete(index); err != nil {
							b.Fatal(err)
						}
						completed++
					}
					if completed != steps {
						b.Fatalf("completed %d steps; want %d", completed, steps)
					}
				}
			})
		}
	}
}


// BenchmarkIncrementalExecutionTrackerFailurePropagation measures the cost of
// blocking a large dependent closure without evaluating expressions.
func BenchmarkIncrementalExecutionTrackerFailurePropagation(b *testing.B) {
	for _, steps := range []int{256, 2048, 8192} {
		b.Run(fmt.Sprintf("fanout/%d-steps", steps), func(b *testing.B) {
			plan := IncrementalExecutionPlan{Steps: make([]IncrementalExecutionStep, steps)}
			root := semantic.MemberIdentity{Section:"FailureBench", Member:"Root"}
			plan.Steps[0] = IncrementalExecutionStep{
				Index:0,
				Members: []EvaluationPlanMember{{Identity:root}},
			}
			for index := 1; index < steps; index++ {
				identity := semantic.MemberIdentity{Section:"FailureBench", Member:fmt.Sprintf("M%d", index)}
				plan.Steps[index] = IncrementalExecutionStep{
					Index:index,
					Members: []EvaluationPlanMember{{Identity:identity, Dependencies: []semantic.MemberIdentity{root}}},
				}
			}
			b.ReportAllocs()
			b.ResetTimer()
			for iteration := 0; iteration < b.N; iteration++ {
				tracker := NewIncrementalExecutionTracker(plan)
				if err := tracker.Start(0); err != nil { b.Fatal(err) }
				if err := tracker.Fail(0, fmt.Errorf("benchmark failure")); err != nil { b.Fatal(err) }
			}
		})
	}
}
