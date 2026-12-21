package semantic

import (
	"testing"

	"github.com/jilieryuyi/go-m/ast"
)

func TestDependencyGraphSnapshotDetachesNestedIndexesAndEdges(t *testing.T) {
	program := parseProgramForResolution(t, "section Main; A = 1; B = A; C = A;")
	graph := BuildDependencyGraph(program, Resolve(program))
	if graph == nil || len(graph.Nodes) != 3 {
		t.Fatalf("dependency graph nodes = %d, want 3", len(graph.Nodes))
	}
	var a, b, cMember *ast.SectionMember
	for _, node := range graph.Nodes {
		switch node.Member.Name.Name {
		case "A":
			a = node.Member
		case "B":
			b = node.Member
		case "C":
			cMember = node.Member
		}
	}
	if a == nil || b == nil || cMember == nil {
		t.Fatal("test graph is missing expected members")
	}
	originalNode := graph.Nodes[b]
	if originalNode == nil || len(originalNode.Edges) == 0 {
		t.Fatal("expected a source edge from B to A")
	}
	originalEdge := originalNode.Edges[0]
	originalDependents := append([]*ast.SectionMember(nil), graph.reverseDependencies[a]...)
	originalIdentityMembers := append([]*ast.SectionMember(nil), graph.identityMembers[graph.memberIdentities[a]]...)
	originalComponent := cloneDependencyOrder(graph.Components)
	originalOrder := cloneDependencyOrder(graph.dependencyOrder)

	snapshot := graph.CloneSnapshot()
	if snapshot == graph || snapshot.Nodes[b] == originalNode {
		t.Fatal("snapshot aliases graph or dependency node record")
	}
	if snapshot.Nodes[b].Edges[0].From != originalEdge.From ||
		snapshot.Nodes[b].Edges[0].To != originalEdge.To {
		t.Fatal("snapshot did not preserve canonical edge AST/member references")
	}
	if &snapshot.Nodes[b].Edges[0] == &originalNode.Edges[0] {
		t.Fatal("snapshot edge slice aliases original")
	}
	if snapshot.reverseDependencies[a][0] != originalDependents[0] {
		t.Fatal("snapshot reverse index changed logical contents")
	}
	if &snapshot.reverseDependencies[a][0] == &graph.reverseDependencies[a][0] {
		t.Fatal("snapshot reverse index slice aliases original")
	}

	snapshot.Nodes[b].Edges[0].Explicit = !originalEdge.Explicit
	snapshot.Nodes[b].Edges[0].From = nil
	snapshot.Nodes[b].Edges[0].To = cMember
	snapshot.reverseDependencies[a][0] = b
	snapshot.identityMembers[graph.memberIdentities[a]][0] = b
	snapshot.Components[0][0] = cMember
	snapshot.dependencyOrder[0][0] = cMember

	if originalNode.Edges[0] != originalEdge {
		t.Fatal("mutating snapshot edge changed original edge")
	}
	for index, member := range originalDependents {
		if graph.reverseDependencies[a][index] != member {
			t.Fatal("mutating snapshot reverse index changed original")
		}
	}
	for index, member := range originalIdentityMembers {
		if graph.identityMembers[graph.memberIdentities[a]][index] != member {
			t.Fatal("mutating snapshot identity index changed original")
		}
	}
	for i := range originalComponent {
		for j, member := range originalComponent[i] {
			if graph.Components[i][j] != member {
				t.Fatal("mutating snapshot SCC partition changed original")
			}
		}
	}
	for i := range originalOrder {
		for j, member := range originalOrder[i] {
			if graph.dependencyOrder[i][j] != member {
				t.Fatal("mutating snapshot dependency order changed original")
			}
		}
	}
	if err := graph.Validate(); err != nil {
		t.Fatalf("original graph invalid after snapshot mutation: %v", err)
	}
}
