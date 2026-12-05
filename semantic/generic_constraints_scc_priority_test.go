package semantic

import (
	"container/heap"
	"fmt"
	"testing"
)

func TestGenericConstraintSolvePrioritizesLongSCCChains(t *testing.T) {
	const componentCount = 32
	constraints := NewGenericConstraintSet()
	// Insert relations in reverse component order to ensure scheduling is
	// derived from the condensation DAG rather than source insertion order.
	for index := componentCount - 1; index >= 0; index-- {
		left := fmt.Sprintf("V%02dA", index)
		right := fmt.Sprintf("V%02dB", index)
		if err := constraints.AddSubtypeRelation(left, right); err != nil { t.Fatal(err) }
		if err := constraints.AddSubtypeRelation(right, left); err != nil { t.Fatal(err) }
		if index+1 < componentCount {
			next := fmt.Sprintf("V%02dA", index+1)
			if err := constraints.AddSubtypeRelation(right, next); err != nil { t.Fatal(err) }
		}
	}
	if err := constraints.AddLowerBoundAt("V00A", primitive("number"), "input.value"); err != nil { t.Fatal(err) }
	last := fmt.Sprintf("V%02dB", componentCount-1)
	if err := constraints.AddUpperBoundAt(last, primitive("number"), "output.value"); err != nil { t.Fatal(err) }

	result, err := constraints.Solve()
	if err != nil { t.Fatalf("Solve() error = %v", err) }
	for index := 0; index < componentCount; index++ {
		for _, suffix := range []string{"A", "B"} {
			name := fmt.Sprintf("V%02d%s", index, suffix)
			if typ, ok := result[name]; !ok || typ.String() != "number" {
				t.Fatalf("substitution[%s] = %v, present=%v; want number", name, typ, ok)
			}
		}
	}
}

func TestGenericPropagationArcHeapUsesStableArcPriority(t *testing.T) {
	queue := &genericPropagationArcHeap{}
	heap.Push(queue, 7)
	heap.Push(queue, 2)
	heap.Push(queue, 5)
	heap.Push(queue, 2)
	want := []int{2, 2, 5, 7}
	for index, expected := range want {
		if got := heap.Pop(queue).(int); got != expected {
			t.Fatalf("pop %d = %d, want %d", index, got, expected)
		}
	}
}
