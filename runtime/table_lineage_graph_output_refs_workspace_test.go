package runtime

import (
	"reflect"
	"testing"
)

func referenceBuildTableLineageOutputReferences(
	roots []TableLineageRoot,
	forward map[string][]ColumnLineageGraphEdge,
) map[string][]string {
	refs := make(map[string][]string)
	for _, root := range roots {
		seen := make(map[string]struct{})
		queue := []string{root.NodeID}
		seen[root.NodeID] = struct{}{}
		for len(queue) > 0 {
			id := queue[0]
			queue = queue[1:]
			refs[id] = append(refs[id], root.OutputName)
			for _, edge := range forward[id] {
				if _, exists := seen[edge.To]; exists {
					continue
				}
				seen[edge.To] = struct{}{}
				queue = append(queue, edge.To)
			}
		}
	}
	return refs
}

func TestBuildTableLineageOutputReferencesWorkspaceMatchesReference(t *testing.T) {
	roots := []TableLineageRoot{
		{OutputName: "outA", NodeID: "a"},
		{OutputName: "outB", NodeID: "b"},
		{OutputName: "outC", NodeID: "c"},
	}
	forward := map[string][]ColumnLineageGraphEdge{
		"a": {{From: "a", To: "shared"}, {From: "a", To: "left"}},
		"b": {{From: "b", To: "shared"}},
		"c": {{From: "c", To: "unrelated"}},
		"left": {{From: "left", To: "shared"}},
		"shared": {{From: "shared", To: "source"}},
	}
	got := buildTableLineageOutputReferences(roots, forward)
	want := referenceBuildTableLineageOutputReferences(roots, forward)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("workspace index differs from reference:\ngot: %#v\nwant: %#v", got, want)
	}
	if want := []string{"outA", "outB"}; !reflect.DeepEqual(got["shared"], want) {
		t.Fatalf("shared-node output order = %#v, want %#v", got["shared"], want)
	}
	if want := []string{"outA", "outB"}; !reflect.DeepEqual(got["source"], want) {
		t.Fatalf("shared-source output order = %#v, want %#v", got["source"], want)
	}
	if want := []string{"outC"}; !reflect.DeepEqual(got["unrelated"], want) {
		t.Fatalf("unrelated branch outputs = %#v, want %#v", got["unrelated"], want)
	}
}


func TestTableLineageOutputReferenceWorkspaceGenerationRollover(t *testing.T) {
	workspace := tableLineageOutputReferenceWorkspace{
		queue: []string{"stale"},
		visited: map[string]uint64{"stale": 9},
		generation: ^uint64(0),
	}
	workspace.nextGeneration()
	if workspace.generation != 1 {
		t.Fatalf("generation after rollover = %d, want 1", workspace.generation)
	}
	if len(workspace.visited) != 0 {
		t.Fatalf("stale visit stamps survived generation rollover: %#v", workspace.visited)
	}
}
