package semantic

import (
	"fmt"
	"math/rand"
	"reflect"
	"testing"
)

func TestGenericConstraintSolveIsInvariantUnderGeneratedEvidenceAndRelationPermutations(t *testing.T) {
	const vertexCount = 36
	names := make([]string, vertexCount)
	for index := range names {
		names[index] = fmt.Sprintf("P%02d", index)
	}

	record := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "Amount", Type: primitive("number")},
		{Name: "Label", Type: NullableType(primitive("text"))},
	}}
	lowerSeeds := []int{0, 4, 9, 17, 28}
	upperLimits := []int{12, 22, 35}

	// Keep the generated permutation matrix bounded for the package's
	// 10-second test budget while retaining a broad set of deterministic
	// cyclic and acyclic relation graphs. Each graph is still solved in both
	// insertion orders, so every seed checks the same invariance contract.
	for seed := int64(1); seed <= 16; seed++ {
		random := rand.New(rand.NewSource(seed))
		relations := make([][2]string, 0, vertexCount*2)
		for from := 0; from < vertexCount; from++ {
			for to := 0; to < vertexCount; to++ {
				if from == to || random.Intn(19) != 0 {
					continue
				}
				relations = append(relations, [2]string{names[from], names[to]})
			}
		}
		// Add a stable backbone so every seed reaches at least one checked
		// upper-bound node, while random edges add cycles and alternate paths.
		for index := 0; index < vertexCount-1; index++ {
			relations = append(relations, [2]string{names[index], names[index+1]})
		}

		build := func(reverse bool) *GenericConstraintSet {
			constraints := NewGenericConstraintSet()
			seeds := append([]int(nil), lowerSeeds...)
			limits := append([]int(nil), upperLimits...)
			edges := append([][2]string(nil), relations...)
			if reverse {
				reverseInts(seeds)
				reverseInts(limits)
				for left, right := 0, len(edges)-1; left < right; left, right = left+1, right-1 {
					edges[left], edges[right] = edges[right], edges[left]
				}
			}
			for _, index := range seeds {
				if err := constraints.AddLowerBoundAt(names[index], record, fmt.Sprintf("seed.%s", names[index])); err != nil {
					t.Fatalf("seed %d: add lower bound: %v", seed, err)
				}
			}
			for _, index := range limits {
				if err := constraints.AddUpperBoundAt(names[index], AnyType(), fmt.Sprintf("limit.%s", names[index])); err != nil {
					t.Fatalf("seed %d: add upper bound: %v", seed, err)
				}
			}
			for _, edge := range edges {
				if err := constraints.AddSubtypeRelation(edge[0], edge[1]); err != nil {
					t.Fatalf("seed %d: add relation: %v", seed, err)
				}
			}
			return constraints
		}

		forward, err := build(false).Solve()
		if err != nil {
			t.Fatalf("seed %d forward solve: %v", seed, err)
		}
		reversed, err := build(true).Solve()
		if err != nil {
			t.Fatalf("seed %d reversed solve: %v", seed, err)
		}
		if !reflect.DeepEqual(forward, reversed) {
			t.Fatalf("seed %d: solve depends on evidence/relation insertion order\nforward: %#v\nreversed: %#v", seed, forward, reversed)
		}
		for name, inferred := range forward {
			if !IsAssignable(inferred, AnyType()) {
				t.Fatalf("seed %d: inferred %s for %s violates universal upper bound", seed, inferred, name)
			}
			if inferred.String() != record.String() {
				t.Fatalf("seed %d: inferred %s for %s, want %s", seed, inferred, name, record)
			}
		}
	}
}

func reverseInts(values []int) {
	for left, right := 0, len(values)-1; left < right; left, right = left+1, right-1 {
		values[left], values[right] = values[right], values[left]
	}
}
