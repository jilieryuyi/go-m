package runtime

import (
	"reflect"
	"testing"
)

func TestBuildJoinOrderFrontierDecisionGraphConnectsSelectedAndRejectedPaths(t *testing.T) {
	frontier := JoinOrderFrontierExplainReport{
		SelectedLineage: []JoinOrderFrontierLineageStep{
			{Signature: "S0", RelationIndex: 0, RelationName: "A", EstimatedRows: 100},
			{Signature: "S1", RelationIndex: 1, RelationName: "B", EstimatedRows: 80, EstimatedWork: 100},
			{Signature: "S2", RelationIndex: 2, RelationName: "C", EstimatedRows: 60, EstimatedWork: 180},
		},
		CandidateDecisions: []JoinOrderFrontierCandidateDecision{
			{
				Signature: "R1", RelationOrder: []int{0, 3}, AddedRelationIndex: 3,
				Reason: "pareto-dominated", DominatedBySignature: "D1",
				ParentSignature: "P1", ParentRelationOrder: []int{0},
				ParentEstimatedRows: 100, ParentEstimatedWork: 0,
				ParentAncestry: []JoinOrderFrontierCandidateAncestryStep{
					{Signature: "P1", RelationIndex: 0, RelationName: "A", EstimatedRows: 100},
				},
				DominatorAncestry: []JoinOrderFrontierCandidateAncestryStep{
					{Signature: "D0", RelationIndex: 1, RelationName: "B", EstimatedRows: 90},
					{Signature: "D1", RelationIndex: 2, RelationName: "C", EstimatedRows: 70, EstimatedWork: 90},
				},
			},
			{
				Signature: "R2", RelationOrder: []int{1, 3}, AddedRelationIndex: 3,
				Reason: "top-k-rank-cutoff", ParentSignature: "P2",
				ParentRelationOrder: []int{1},
			},
		},
	}
	first := BuildJoinOrderFrontierDecisionGraph(frontier)
	second := BuildJoinOrderFrontierDecisionGraph(frontier)
	if !reflect.DeepEqual(first, second) {
		t.Fatal("decision graph is not deterministic")
	}
	nodes := make(map[string]JoinOrderFrontierDecisionGraphNode)
	for _, node := range first.Nodes { nodes[node.Signature] = node }
	for _, signature := range []string{"S0", "S1", "S2", "P1", "D0", "D1", "R1", "P2", "R2"} {
		if _, ok := nodes[signature]; !ok { t.Fatalf("missing graph node %q: %+v", signature, first.Nodes) }
	}
	edges := make(map[JoinOrderFrontierDecisionGraphEdge]bool)
	for _, edge := range first.Edges { edges[edge] = true }
	for _, edge := range []JoinOrderFrontierDecisionGraphEdge{
		{FromSignature: "S0", ToSignature: "S1", Kind: "selected-path"},
		{FromSignature: "S1", ToSignature: "S2", Kind: "selected-path"},
		{FromSignature: "P1", ToSignature: "R1", Kind: "candidate-parent"},
		{FromSignature: "D0", ToSignature: "D1", Kind: "dominator-ancestry"},
		{FromSignature: "D1", ToSignature: "R1", Kind: "pareto-dominates"},
		{FromSignature: "P2", ToSignature: "R2", Kind: "candidate-parent"},
	} {
		if !edges[edge] { t.Fatalf("missing graph edge %+v: %+v", edge, first.Edges) }
	}
	if len(first.Nodes) > first.NodeLimit || len(first.Edges) > first.EdgeLimit {
		t.Fatalf("graph exceeded bounds: %+v", first)
	}
	if first.OmittedAncestrySteps != 0 {
		t.Fatalf("unexpected omitted ancestry count: %+v", first)
	}
	frontier.CandidateDecisions[0].OmittedParentAncestrySteps = 3
	frontier.CandidateDecisions[0].OmittedDominatorAncestrySteps = 2
	truncated := BuildJoinOrderFrontierDecisionGraph(frontier)
	if truncated.OmittedAncestrySteps != 5 {
		t.Fatalf("omitted ancestry count mismatch: %+v", truncated)
	}
}

func TestBuildJoinOrderFrontierDecisionGraphEnforcesNodeLimit(t *testing.T) {
	frontier := JoinOrderFrontierExplainReport{
		SelectedLineage: make([]JoinOrderFrontierLineageStep, joinOrderDecisionGraphNodeLimit+2),
	}
	for i := 0; i < joinOrderDecisionGraphNodeLimit+1; i++ {
		frontier.SelectedLineage[i] = JoinOrderFrontierLineageStep{
			Signature: string(rune(0x1000+i)), RelationIndex: i,
		}
	}
	frontier.SelectedLineage[joinOrderDecisionGraphNodeLimit+1] = JoinOrderFrontierLineageStep{
		Signature: string(rune(0x1000+joinOrderDecisionGraphNodeLimit)), RelationIndex: joinOrderDecisionGraphNodeLimit+1,
	}
	graph := BuildJoinOrderFrontierDecisionGraph(frontier)
	if len(graph.Nodes) != joinOrderDecisionGraphNodeLimit ||
		graph.OmittedNodes != 1 || len(graph.Edges) > graph.EdgeLimit {
		t.Fatalf("node limit not enforced: nodes=%d omitted=%d edges=%d", len(graph.Nodes), graph.OmittedNodes, len(graph.Edges))
	}
}


func TestValidateJoinOrderFrontierDecisionGraphAcceptsBuilderOutput(t *testing.T) {
	graph := BuildJoinOrderFrontierDecisionGraph(JoinOrderFrontierExplainReport{
		SelectedLineage: []JoinOrderFrontierLineageStep{
			{Signature: "A", RelationIndex: 0},
			{Signature: "B", RelationIndex: 1},
		},
	})
	if err := ValidateJoinOrderFrontierDecisionGraph(graph); err != nil {
		t.Fatalf("builder produced an invalid graph: %v", err)
	}
}

func TestValidateJoinOrderFrontierDecisionGraphRejectsMalformedGraphs(t *testing.T) {
	valid := BuildJoinOrderFrontierDecisionGraph(JoinOrderFrontierExplainReport{
		SelectedLineage: []JoinOrderFrontierLineageStep{
			{Signature: "A", RelationIndex: 0},
			{Signature: "B", RelationIndex: 1},
			{Signature: "C", RelationIndex: 2},
		},
	})
	tests := []struct {
		name string
		mutate func(*JoinOrderFrontierDecisionGraph)
	}{
		{name: "schema", mutate: func(g *JoinOrderFrontierDecisionGraph) { g.SchemaVersion++ }},
		{name: "limits", mutate: func(g *JoinOrderFrontierDecisionGraph) { g.NodeLimit++ }},
		{name: "negative omitted count", mutate: func(g *JoinOrderFrontierDecisionGraph) { g.OmittedEdges = -1 }},
		{name: "empty node signature", mutate: func(g *JoinOrderFrontierDecisionGraph) { g.Nodes[0].Signature = "" }},
		{name: "unsorted nodes", mutate: func(g *JoinOrderFrontierDecisionGraph) { g.Nodes[0], g.Nodes[1] = g.Nodes[1], g.Nodes[0] }},
		{name: "invalid relation index", mutate: func(g *JoinOrderFrontierDecisionGraph) { g.Nodes[0].RelationIndex = -2 }},
		{name: "dangling edge", mutate: func(g *JoinOrderFrontierDecisionGraph) { g.Edges[0].ToSignature = "missing" }},
		{name: "self-referential edge", mutate: func(g *JoinOrderFrontierDecisionGraph) { g.Edges[0].ToSignature = g.Edges[0].FromSignature }},
		{name: "unknown edge kind", mutate: func(g *JoinOrderFrontierDecisionGraph) { g.Edges[0].Kind = "unknown" }},
		{name: "duplicate edge", mutate: func(g *JoinOrderFrontierDecisionGraph) { g.Edges = append(g.Edges, g.Edges[0]) }},
		{name: "unsorted edges", mutate: func(g *JoinOrderFrontierDecisionGraph) { g.Edges[0], g.Edges[1] = g.Edges[1], g.Edges[0] }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			graph := valid
			graph.Nodes = append([]JoinOrderFrontierDecisionGraphNode(nil), valid.Nodes...)
			graph.Edges = append([]JoinOrderFrontierDecisionGraphEdge(nil), valid.Edges...)
			tt.mutate(&graph)
			if err := ValidateJoinOrderFrontierDecisionGraph(graph); err == nil {
				t.Fatal("expected malformed graph to be rejected")
			}
		})
	}
}


func TestAnalyzeJoinOrderFrontierDecisionGraphCountsStructure(t *testing.T) {
	graph := BuildJoinOrderFrontierDecisionGraph(JoinOrderFrontierExplainReport{
		SelectedLineage: []JoinOrderFrontierLineageStep{
			{Signature: "A", RelationIndex: 0},
			{Signature: "B", RelationIndex: 1},
			{Signature: "C", RelationIndex: 2},
		},
		CandidateDecisions: []JoinOrderFrontierCandidateDecision{
			{
				Signature: "R", AddedRelationIndex: 3,
				ParentSignature: "B", Reason: "pareto-dominated",
				DominatedBySignature: "C",
			},
		},
	})
	stats, err := AnalyzeJoinOrderFrontierDecisionGraph(graph)
	if err != nil {
		t.Fatalf("analyze builder graph: %v", err)
	}
	if stats.NodeCount != 4 || stats.EdgeCount != 4 {
		t.Fatalf("unexpected graph size: %+v", stats)
	}
	if stats.RootNodeCount != 1 || stats.LeafNodeCount != 1 || stats.IsolatedNodeCount != 0 {
		t.Fatalf("unexpected topology counts: %+v", stats)
	}
	if stats.EdgeKindCounts["selected-path"] != 2 ||
		stats.EdgeKindCounts["candidate-parent"] != 1 ||
		stats.EdgeKindCounts["pareto-dominates"] != 1 {
		t.Fatalf("unexpected edge-kind counts: %+v", stats.EdgeKindCounts)
	}
	if stats.OmittedNodes != graph.OmittedNodes ||
		stats.OmittedEdges != graph.OmittedEdges ||
		stats.OmittedAncestrySteps != graph.OmittedAncestrySteps {
		t.Fatalf("omission counters not propagated: %+v", stats)
	}
}

func TestAnalyzeJoinOrderFrontierDecisionGraphCountsIsolatedNodes(t *testing.T) {
	graph := BuildJoinOrderFrontierDecisionGraph(JoinOrderFrontierExplainReport{
		SelectedLineage: []JoinOrderFrontierLineageStep{
			{Signature: "only", RelationIndex: 0},
		},
	})
	stats, err := AnalyzeJoinOrderFrontierDecisionGraph(graph)
	if err != nil {
		t.Fatalf("analyze single-node graph: %v", err)
	}
	if stats.RootNodeCount != 1 || stats.LeafNodeCount != 1 || stats.IsolatedNodeCount != 1 {
		t.Fatalf("single node must be root, leaf, and isolated: %+v", stats)
	}
}

func TestAnalyzeJoinOrderFrontierDecisionGraphRejectsInvalidInput(t *testing.T) {
	graph := JoinOrderFrontierDecisionGraph{SchemaVersion: 99}
	if _, err := AnalyzeJoinOrderFrontierDecisionGraph(graph); err == nil {
		t.Fatal("expected invalid graph to be rejected")
	}
}


func TestAnalyzeJoinOrderFrontierDecisionGraphReportsComponentsAndCycles(t *testing.T) {
	graph := JoinOrderFrontierDecisionGraph{
		SchemaVersion: 1,
		NodeLimit: joinOrderDecisionGraphNodeLimit,
		EdgeLimit: joinOrderDecisionGraphEdgeLimit,
		Nodes: []JoinOrderFrontierDecisionGraphNode{
			{Signature: "A", RelationIndex: 0},
			{Signature: "B", RelationIndex: 1},
			{Signature: "C", RelationIndex: 2},
		},
		Edges: []JoinOrderFrontierDecisionGraphEdge{
			{FromSignature: "A", ToSignature: "B", Kind: "selected-path"},
			{FromSignature: "B", ToSignature: "A", Kind: "candidate-parent"},
		},
	}
	stats, err := AnalyzeJoinOrderFrontierDecisionGraph(graph)
	if err != nil {
		t.Fatalf("analyze cyclic graph: %v", err)
	}
	if stats.ConnectedComponentCount != 2 {
		t.Fatalf("expected two weakly connected components, got %+v", stats)
	}
	if stats.LargestComponentNodeCount != 2 {
		t.Fatalf("expected largest component size two, got %+v", stats)
	}
	if stats.MaxInDegree != 1 || stats.MaxOutDegree != 1 {
		t.Fatalf("unexpected maximum degrees: %+v", stats)
	}
	if stats.DirectedBackEdgeCount != 1 {
		t.Fatalf("expected one directed back edge, got %+v", stats)
	}
	if stats.IsolatedNodeCount != 1 {
		t.Fatalf("expected one isolated node, got %+v", stats)
	}
}

func TestAnalyzeJoinOrderFrontierDecisionGraphRejectsSelfLoop(t *testing.T) {
	graph := JoinOrderFrontierDecisionGraph{
		SchemaVersion: 1,
		NodeLimit: joinOrderDecisionGraphNodeLimit,
		EdgeLimit: joinOrderDecisionGraphEdgeLimit,
		Nodes: []JoinOrderFrontierDecisionGraphNode{
			{Signature: "A", RelationIndex: 0},
		},
		Edges: []JoinOrderFrontierDecisionGraphEdge{
			{FromSignature: "A", ToSignature: "A", Kind: "candidate-parent"},
		},
	}
	if _, err := AnalyzeJoinOrderFrontierDecisionGraph(graph); err == nil {
		t.Fatal("expected analyzer to reject self-referential edge")
	}
}

func TestBuildJoinOrderFrontierDecisionGraphOmitsSelfReferentialEdges(t *testing.T) {
	ancestry := []JoinOrderFrontierCandidateAncestryStep{
		{Signature: "A", RelationIndex: 0},
		{Signature: "A", RelationIndex: 0},
	}
	tests := []struct {
		name string
		frontier JoinOrderFrontierExplainReport
	}{
		{
			name: "selected path",
			frontier: JoinOrderFrontierExplainReport{SelectedLineage: []JoinOrderFrontierLineageStep{
				{Signature: "A", RelationIndex: 0}, {Signature: "A", RelationIndex: 0},
			}},
		},
		{
			name: "candidate ancestry",
			frontier: JoinOrderFrontierExplainReport{CandidateDecisions: []JoinOrderFrontierCandidateDecision{{
				Signature: "C", ParentSignature: "B", ParentAncestry: ancestry,
			}}},
		},
		{
			name: "candidate parent",
			frontier: JoinOrderFrontierExplainReport{CandidateDecisions: []JoinOrderFrontierCandidateDecision{{
				Signature: "C", ParentSignature: "C",
			}}},
		},
		{
			name: "dominator ancestry",
			frontier: JoinOrderFrontierExplainReport{CandidateDecisions: []JoinOrderFrontierCandidateDecision{{
				Signature: "C", ParentSignature: "P", DominatedBySignature: "D",
				DominatorAncestry: ancestry,
			}}},
		},
		{
			name: "pareto dominance",
			frontier: JoinOrderFrontierExplainReport{CandidateDecisions: []JoinOrderFrontierCandidateDecision{{
				Signature: "C", ParentSignature: "P", Reason: "pareto-dominated",
				DominatedBySignature: "C",
			}}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			graph := BuildJoinOrderFrontierDecisionGraph(tt.frontier)
			if err := ValidateJoinOrderFrontierDecisionGraph(graph); err != nil {
				t.Fatalf("builder must produce a valid graph: %v", err)
			}
			if graph.OmittedEdges != 1 {
				t.Fatalf("expected one self-referential edge to be omitted, got %+v", graph)
			}
			for _, edge := range graph.Edges {
				if edge.FromSignature == edge.ToSignature {
					t.Fatalf("builder emitted self-referential edge: %+v", edge)
				}
			}
		})
	}
}
