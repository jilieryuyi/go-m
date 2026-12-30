package semantic

import (
	"fmt"
	"testing"
)

func TestGenericConstraintWorklistMatchesDirectedReachability(t *testing.T) {
	const size = 128
	constraints := NewGenericConstraintSet()
	adjacency := make([][]int, size)
	for index := 0; index < 79; index++ {
		next := index + 1
		adjacency[index] = append(adjacency[index], next)
		if err := constraints.AddSubtypeRelation(fmt.Sprintf("T%03d", index), fmt.Sprintf("T%03d", next)); err != nil {
			t.Fatal(err)
		}
	}
	// Add deterministic cross edges and one recursive region. The remaining
	// vertices form a disconnected component and must not receive the bound.
	for index := 0; index < 70; index += 7 {
		next := index + 9
		adjacency[index] = append(adjacency[index], next)
		if err := constraints.AddSubtypeRelation(fmt.Sprintf("T%03d", index), fmt.Sprintf("T%03d", next)); err != nil {
			t.Fatal(err)
		}
	}
	for index := 40; index < 60; index++ {
		next := index + 1
		adjacency[index] = append(adjacency[index], next)
		if err := constraints.AddSubtypeRelation(fmt.Sprintf("T%03d", index), fmt.Sprintf("T%03d", next)); err != nil {
			t.Fatal(err)
		}
	}
	if err := constraints.AddSubtypeRelation("T060", "T040"); err != nil {
		t.Fatal(err)
	}
	adjacency[60] = append(adjacency[60], 40)
	if err := constraints.AddLowerBoundAt("T000", primitive("number"), "generated.seed"); err != nil {
		t.Fatal(err)
	}

	reachable := make([]bool, size)
	queue := []int{0}
	reachable[0] = true
	for cursor := 0; cursor < len(queue); cursor++ {
		for _, next := range adjacency[queue[cursor]] {
			if !reachable[next] {
				reachable[next] = true
				queue = append(queue, next)
			}
		}
	}
	got, err := constraints.Solve()
	if err != nil {
		t.Fatalf("Solve() error = %v", err)
	}
	for index := 0; index < size; index++ {
		name := fmt.Sprintf("T%03d", index)
		typ, exists := got[name]
		if exists != reachable[index] {
			t.Fatalf("substitution for %s exists=%v, want reachable=%v", name, exists, reachable[index])
		}
		if exists && typ.String() != "number" {
			t.Fatalf("substitution for %s = %s, want number", name, typ)
		}
	}
}
