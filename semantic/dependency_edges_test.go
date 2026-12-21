package semantic

import (
	"testing"

	"github.com/jilieryuyi/go-m/ast"
)

func TestDependencyEdgesPreserveEachReferenceOccurrence(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = B + B; B = 1;")
	resolution := Resolve(program)
	graph := BuildDependencyGraph(program, resolution)
	a, b := memberByName(t, program, "A"), memberByName(t, program, "B")
	node := graph.Nodes[a]
	if len(node.Dependencies) != 1 || node.Dependencies[0] != b {
		t.Fatalf("deduplicated dependencies = %#v; want one B edge", node.Dependencies)
	}
	if len(node.Edges) != 2 {
		t.Fatalf("reference edges = %#v; want two occurrences", node.Edges)
	}
	for _, edge := range node.Edges {
		id, ok := edge.From.(*ast.Identifier)
		if !ok || id.Name != "B" || edge.To != b || edge.Explicit {
			t.Fatalf("edge = %#v; want unqualified B reference with source identifier", edge)
		}
		if edge.From.GetSpan().Start.Offset == 0 {
			t.Fatalf("edge source span = %#v; want precise source location", edge.From.GetSpan())
		}
	}
}

func TestDependencyEdgesMarkExplicitSectionAccess(t *testing.T) {
	program := parseDependencyProgram(t, "section Source; Value = 1; section Consumer; Result = Source!Value;")
	graph := BuildDependencyGraph(program, Resolve(program))
	result, value := memberByName(t, program, "Result"), memberByName(t, program, "Value")
	edges := graph.Nodes[result].Edges
	if len(edges) != 1 || !edges[0].Explicit || edges[0].To != value {
		t.Fatalf("edges = %#v; want explicit edge to Source!Value", edges)
	}
	if _, ok := edges[0].From.(*ast.SectionAccessExpr); !ok {
		t.Fatalf("edge source = %T; want *ast.SectionAccessExpr", edges[0].From)
	}
}

func TestDependencyGraphCloneSnapshotSharesASTNodesButDetachesEdgeRecords(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = B; B = 1;")
	graph := BuildDependencyGraph(program, Resolve(program))
	a, b := memberByName(t, program, "A"), memberByName(t, program, "B")
	originalNode := graph.Nodes[a]
	if len(originalNode.Edges) != 1 {
		t.Fatalf("fixture edges = %#v; want one edge", originalNode.Edges)
	}

	clone := graph.CloneSnapshot()
	clonedNode := clone.Nodes[a]
	if clonedNode == originalNode {
		t.Fatal("snapshot clone reused mutable dependency node record")
	}
	if clonedNode.Member != originalNode.Member || clonedNode.Member != a {
		t.Fatal("snapshot clone should retain the original AST declaration pointer")
	}
	if len(clonedNode.Edges) != 1 || clonedNode.Edges[0].From != originalNode.Edges[0].From ||
		clonedNode.Edges[0].To != b {
		t.Fatal("snapshot clone should retain AST source and target references")
	}
	clonedNode.Edges[0].Explicit = true
	if originalNode.Edges[0].Explicit {
		t.Fatal("mutating cloned edge record changed original graph")
	}
	clonedNode.Dependencies[0] = a
	if originalNode.Dependencies[0] != b {
		t.Fatal("mutating cloned adjacency changed original graph")
	}
}
