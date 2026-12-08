package runtime

import (
	"reflect"
	"testing"
)

func TestOptimizeInnerJoinOrderIsDeterministicAcrossRepeatedRuns(t *testing.T) {
	relations, predicates := makeJoinOrderBenchmarkInput(8, true)
	var first JoinOrderPlan
	for iteration := 0; iteration < 40; iteration++ {
		plan, err := OptimizeInnerJoinOrder(relations, predicates)
		if err != nil {
			t.Fatalf("iteration %d: optimize: %v", iteration, err)
		}
		if iteration == 0 {
			first = plan
			continue
		}
		if !reflect.DeepEqual(plan, first) {
			t.Fatalf("iteration %d produced a different plan:
 got: %#v
want: %#v", iteration, plan, first)
		}
	}
}
