package semantic

import (
	"fmt"
	"math/rand"
	"reflect"
	"sort"
	"testing"
)

// referenceStronglyConnectedComponents uses transitive closure rather than
// the production iterative Kosaraju traversal. Keeping the oracle deliberately
// simple makes it useful for catching traversal/order regressions.
func referenceStronglyConnectedComponents(names []string, edges [][2]string) [][]string {
	reachable := make(map[string]map[string]bool, len(names))
	for _, name := range names {
		reachable[name] = map[string]bool{name: true}
	}
	for _, edge := range edges {
		reachable[edge[0]][edge[1]] = true
	}
	for _, pivot := range names {
		for _, from := range names {
			if !reachable[from][pivot] {
				continue
			}
			for _, to := range names {
				if reachable[pivot][to] {
					reachable[from][to] = true
				}
			}
		}
	}

	assigned := make(map[string]bool, len(names))
	components := make([][]string, 0, len(names))
	for _, name := range names {
		if assigned[name] {
			continue
		}
		component := make([]string, 0, 1)
		for _, candidate := range names {
			if !assigned[candidate] && reachable[name][candidate] && reachable[candidate][name] {
				assigned[candidate] = true
				component = append(component, candidate)
			}
		}
		sort.Strings(component)
		components = append(components, component)
	}
	sort.Slice(components, func(i, j int) bool {
		return components[i][0] < components[j][0]
	})
	return components
}

func TestGenericConstraintRelationComponentsMatchTransitiveClosureOracle(t *testing.T) {
	const vertexCount = 42
	names := make([]string, vertexCount)
	for index := range names {
		names[index] = fmt.Sprintf("G%02d", index)
	}

	for seed := int64(1); seed <= 64; seed++ {
		random := rand.New(rand.NewSource(seed))
		edges := make([][2]string, 0, vertexCount*2)
		for from := 0; from < vertexCount; from++ {
			for to := 0; to < vertexCount; to++ {
				if from == to || random.Intn(23) != 0 {
					continue
				}
				edges = append(edges, [2]string{names[from], names[to]})
				// A repeated logical edge must not change SCC membership.
				if random.Intn(7) == 0 {
					edges = append(edges, [2]string{names[from], names[to]})
				}
			}
		}

		build := func(order [][2]string) *GenericConstraintSet {
			constraints := NewGenericConstraintSet()
			for _, edge := range order {
				if err := constraints.AddSubtypeRelation(edge[0], edge[1]); err != nil {
					t.Fatalf("seed %d: AddSubtypeRelation(%q, %q): %v", seed, edge[0], edge[1], err)
				}
			}
			// Add evidence-only vertices, including isolated variables, so the
			// graph contract covers both relation and evidence declarations.
			for index := 0; index < vertexCount; index++ {
				if index%9 == 0 {
					if err := constraints.AddLowerBoundAt(names[index], primitive("number"), "oracle.seed"); err != nil {
						t.Fatalf("seed %d: AddLowerBoundAt(%q): %v", seed, names[index], err)
					}
				}
			}
			return constraints
		}

		// The vertex set is the union of relation endpoints and variables that
		// carry evidence, so the oracle is seeded the same way.
		present := make(map[string]bool, vertexCount)
		for index := 0; index < vertexCount; index++ {
			if index%9 == 0 {
				present[names[index]] = true
			}
		}
		for _, edge := range edges {
			present[edge[0]] = true
			present[edge[1]] = true
		}
		vertices := make([]string, 0, len(present))
		for name := range present {
			vertices = append(vertices, name)
		}
		sort.Strings(vertices)
		want := referenceStronglyConnectedComponents(vertices, edges)
		forward := build(edges)
		if got := forward.RelationComponents(); !reflect.DeepEqual(got, want) {
			t.Fatalf("seed %d: SCCs differ from transitive-closure oracle\ngot:  %#v\nwant: %#v", seed, got, want)
		}

		reversed := append([][2]string(nil), edges...)
		for left, right := 0, len(reversed)-1; left < right; left, right = left+1, right-1 {
			reversed[left], reversed[right] = reversed[right], reversed[left]
		}
		if got := build(reversed).RelationComponents(); !reflect.DeepEqual(got, want) {
			t.Fatalf("seed %d: SCCs depend on relation insertion order\ngot:  %#v\nwant: %#v", seed, got, want)
		}
	}
}
