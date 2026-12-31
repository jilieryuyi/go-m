package runtime

import (
	"errors"
	"sort"
)

const (
	joinOrderDecisionGraphNodeLimit = 4096
	joinOrderDecisionGraphEdgeLimit = 8192
)

// JoinOrderFrontierDecisionGraphNode is a deduplicated DP state referenced by
// its stable optimizer signature.
type JoinOrderFrontierDecisionGraphNode struct {
	Signature string `json:"signature"`
	RelationIndex int `json:"relationIndex"`
	RelationName string `json:"relationName,omitempty"`
	EstimatedRows uint64 `json:"estimatedRows"`
	EstimatedWork uint64 `json:"estimatedWork"`
}

// JoinOrderFrontierDecisionGraphEdge points from a source state to the state
// it generated, selected, or dominated.
type JoinOrderFrontierDecisionGraphEdge struct {
	FromSignature string `json:"fromSignature"`
	ToSignature string `json:"toSignature"`
	Kind string `json:"kind"`
}

// JoinOrderFrontierDecisionGraph is a bounded, deterministic projection of
// selected and rejected DP paths.
type JoinOrderFrontierDecisionGraph struct {
	SchemaVersion int `json:"schemaVersion"`
	Nodes []JoinOrderFrontierDecisionGraphNode `json:"nodes"`
	Edges []JoinOrderFrontierDecisionGraphEdge `json:"edges"`
	NodeLimit int `json:"nodeLimit"`
	EdgeLimit int `json:"edgeLimit"`
	OmittedNodes int `json:"omittedNodes"`
	OmittedEdges int `json:"omittedEdges"`
	OmittedAncestrySteps int `json:"omittedAncestrySteps"`
}

// BuildJoinOrderFrontierDecisionGraph deduplicates state nodes by signature
// and connects selected paths, candidate ancestry, and Pareto dominance.
func BuildJoinOrderFrontierDecisionGraph(frontier JoinOrderFrontierExplainReport) JoinOrderFrontierDecisionGraph {
	graph := JoinOrderFrontierDecisionGraph{
		SchemaVersion: 1,
		Nodes: make([]JoinOrderFrontierDecisionGraphNode, 0),
		Edges: make([]JoinOrderFrontierDecisionGraphEdge, 0),
		NodeLimit: joinOrderDecisionGraphNodeLimit,
		EdgeLimit: joinOrderDecisionGraphEdgeLimit,
	}
	nodeIndexes := make(map[string]int)
	omittedNodeSignatures := make(map[string]struct{})
	edgeSet := make(map[JoinOrderFrontierDecisionGraphEdge]struct{})
	omittedEdgeSet := make(map[JoinOrderFrontierDecisionGraphEdge]struct{})
	addNode := func(node JoinOrderFrontierDecisionGraphNode) bool {
		if node.Signature == "" { return false }
		if index, exists := nodeIndexes[node.Signature]; exists {
			existing := &graph.Nodes[index]
			if existing.RelationIndex < 0 && node.RelationIndex >= 0 {
				existing.RelationIndex = node.RelationIndex
				existing.RelationName = node.RelationName
			}
			if existing.EstimatedRows == 0 { existing.EstimatedRows = node.EstimatedRows }
			if existing.EstimatedWork == 0 { existing.EstimatedWork = node.EstimatedWork }
			return true
		}
		if _, omitted := omittedNodeSignatures[node.Signature]; omitted {
			return false
		}
		if len(graph.Nodes) >= joinOrderDecisionGraphNodeLimit {
			omittedNodeSignatures[node.Signature] = struct{}{}
			graph.OmittedNodes++
			return false
		}
		nodeIndexes[node.Signature] = len(graph.Nodes)
		graph.Nodes = append(graph.Nodes, node)
		return true
	}
	addEdge := func(from, to, kind string) {
		if from == "" || to == "" { return }
		edge := JoinOrderFrontierDecisionGraphEdge{FromSignature: from, ToSignature: to, Kind: kind}
		if from == to {
			if _, omitted := omittedEdgeSet[edge]; !omitted {
				omittedEdgeSet[edge] = struct{}{}
				graph.OmittedEdges++
			}
			return
		}
		if _, exists := edgeSet[edge]; exists { return }
		if _, omitted := omittedEdgeSet[edge]; omitted { return }
		if _, ok := nodeIndexes[from]; !ok {
			omittedEdgeSet[edge] = struct{}{}
			graph.OmittedEdges++
			return
		}
		if _, ok := nodeIndexes[to]; !ok {
			omittedEdgeSet[edge] = struct{}{}
			graph.OmittedEdges++
			return
		}
		if len(graph.Edges) >= joinOrderDecisionGraphEdgeLimit {
			omittedEdgeSet[edge] = struct{}{}
			graph.OmittedEdges++
			return
		}
		edgeSet[edge] = struct{}{}
		graph.Edges = append(graph.Edges, edge)
	}
	addAncestry := func(steps []JoinOrderFrontierCandidateAncestryStep, kind string) string {
		previous := ""
		for _, step := range steps {
			addNode(JoinOrderFrontierDecisionGraphNode{
				Signature: step.Signature, RelationIndex: step.RelationIndex,
				RelationName: step.RelationName, EstimatedRows: step.EstimatedRows,
				EstimatedWork: step.EstimatedWork,
			})
			if previous != "" { addEdge(previous, step.Signature, kind) }
			previous = step.Signature
		}
		return previous
	}

	previousSelected := ""
	for _, step := range frontier.SelectedLineage {
		addNode(JoinOrderFrontierDecisionGraphNode{
			Signature: step.Signature, RelationIndex: step.RelationIndex,
			RelationName: step.RelationName, EstimatedRows: step.EstimatedRows,
			EstimatedWork: step.EstimatedWork,
		})
		if previousSelected != "" { addEdge(previousSelected, step.Signature, "selected-path") }
		previousSelected = step.Signature
	}

	for _, decision := range frontier.CandidateDecisions {
		graph.OmittedAncestrySteps += decision.OmittedParentAncestrySteps + decision.OmittedDominatorAncestrySteps
		parentTail := addAncestry(decision.ParentAncestry, "candidate-ancestry")
		if decision.ParentSignature != "" && parentTail != decision.ParentSignature {
			parentRelation := -1
			if len(decision.ParentRelationOrder) > 0 {
				parentRelation = decision.ParentRelationOrder[len(decision.ParentRelationOrder)-1]
			}
			addNode(JoinOrderFrontierDecisionGraphNode{
				Signature: decision.ParentSignature, RelationIndex: parentRelation,
				EstimatedRows: decision.ParentEstimatedRows,
				EstimatedWork: decision.ParentEstimatedWork,
			})
			if parentTail != "" { addEdge(parentTail, decision.ParentSignature, "candidate-ancestry") }
			parentTail = decision.ParentSignature
		}
		addNode(JoinOrderFrontierDecisionGraphNode{
			Signature: decision.Signature, RelationIndex: decision.AddedRelationIndex,
			EstimatedRows: decision.EstimatedRows, EstimatedWork: decision.EstimatedWork,
		})
		if parentTail == "" { parentTail = decision.ParentSignature }
		addEdge(parentTail, decision.Signature, "candidate-parent")

		dominatorTail := addAncestry(decision.DominatorAncestry, "dominator-ancestry")
		if decision.DominatedBySignature != "" && dominatorTail != decision.DominatedBySignature {
			addNode(JoinOrderFrontierDecisionGraphNode{
				Signature: decision.DominatedBySignature, RelationIndex: -1,
			})
			if dominatorTail != "" { addEdge(dominatorTail, decision.DominatedBySignature, "dominator-ancestry") }
			dominatorTail = decision.DominatedBySignature
		}
		if decision.Reason == "pareto-dominated" {
			addEdge(dominatorTail, decision.Signature, "pareto-dominates")
		}
	}

	sort.Slice(graph.Nodes, func(i, j int) bool {
		return graph.Nodes[i].Signature < graph.Nodes[j].Signature
	})
	sort.Slice(graph.Edges, func(i, j int) bool {
		return joinOrderDecisionGraphEdgeLess(graph.Edges[i], graph.Edges[j])
	})
	return graph
}

// ValidateJoinOrderFrontierDecisionGraph checks the public graph invariants.
// It is intended for consumers that deserialize or persist Explain reports.
func ValidateJoinOrderFrontierDecisionGraph(graph JoinOrderFrontierDecisionGraph) error {
	if graph.SchemaVersion != 1 {
		return errors.New("unsupported Join decision graph schema version")
	}
	if graph.NodeLimit != joinOrderDecisionGraphNodeLimit || graph.EdgeLimit != joinOrderDecisionGraphEdgeLimit {
		return errors.New("Join decision graph limits do not match schema")
	}
	if len(graph.Nodes) > graph.NodeLimit || len(graph.Edges) > graph.EdgeLimit {
		return errors.New("Join decision graph exceeds declared limits")
	}
	if graph.OmittedNodes < 0 || graph.OmittedEdges < 0 || graph.OmittedAncestrySteps < 0 {
		return errors.New("Join decision graph omitted counters must be non-negative")
	}

	nodes := make(map[string]struct{}, len(graph.Nodes))
	for i, node := range graph.Nodes {
		if node.Signature == "" {
			return errors.New("Join decision graph contains an empty node signature")
		}
		if node.RelationIndex < -1 {
			return errors.New("Join decision graph contains an invalid relation index")
		}
		if i > 0 && graph.Nodes[i-1].Signature >= node.Signature {
			return errors.New("Join decision graph nodes are not uniquely sorted")
		}
		nodes[node.Signature] = struct{}{}
	}

	knownKinds := map[string]struct{}{
		"selected-path": {}, "candidate-ancestry": {}, "candidate-parent": {},
		"dominator-ancestry": {}, "pareto-dominates": {},
	}
	for i, edge := range graph.Edges {
		if edge.FromSignature == "" || edge.ToSignature == "" {
			return errors.New("Join decision graph contains an empty edge endpoint")
		}
		if edge.FromSignature == edge.ToSignature {
			return errors.New("Join decision graph contains a self-referential edge")
		}
		if _, ok := knownKinds[edge.Kind]; !ok {
			return errors.New("Join decision graph contains an unknown edge kind")
		}
		if _, ok := nodes[edge.FromSignature]; !ok {
			return errors.New("Join decision graph edge has a missing source node")
		}
		if _, ok := nodes[edge.ToSignature]; !ok {
			return errors.New("Join decision graph edge has a missing target node")
		}
		if i > 0 && !joinOrderDecisionGraphEdgeLess(graph.Edges[i-1], edge) {
			return errors.New("Join decision graph edges are not uniquely sorted")
		}
	}
	return nil
}

func joinOrderDecisionGraphEdgeLess(left, right JoinOrderFrontierDecisionGraphEdge) bool {
	if left.FromSignature != right.FromSignature {
		return left.FromSignature < right.FromSignature
	}
	if left.ToSignature != right.ToSignature {
		return left.ToSignature < right.ToSignature
	}
	return left.Kind < right.Kind
}


// JoinOrderFrontierDecisionGraphStats contains structural counts derived from
// a validated decision graph. Edge-kind counts are keyed by the stable schema
// edge kind strings.
type JoinOrderFrontierDecisionGraphStats struct {
	NodeCount int `json:"nodeCount"`
	EdgeCount int `json:"edgeCount"`
	RootNodeCount int `json:"rootNodeCount"`
	LeafNodeCount int `json:"leafNodeCount"`
	IsolatedNodeCount int `json:"isolatedNodeCount"`
	ConnectedComponentCount int `json:"connectedComponentCount"`
	LargestComponentNodeCount int `json:"largestComponentNodeCount"`
	MaxInDegree int `json:"maxInDegree"`
	MaxOutDegree int `json:"maxOutDegree"`
	DirectedBackEdgeCount int `json:"directedBackEdgeCount"`
	EdgeKindCounts map[string]int `json:"edgeKindCounts"`
	OmittedNodes int `json:"omittedNodes"`
	OmittedEdges int `json:"omittedEdges"`
	OmittedAncestrySteps int `json:"omittedAncestrySteps"`
}

// AnalyzeJoinOrderFrontierDecisionGraph validates graph invariants and returns
// deterministic structural statistics without modifying the input graph.
func AnalyzeJoinOrderFrontierDecisionGraph(graph JoinOrderFrontierDecisionGraph) (JoinOrderFrontierDecisionGraphStats, error) {
	stats := JoinOrderFrontierDecisionGraphStats{
		NodeCount: len(graph.Nodes),
		EdgeCount: len(graph.Edges),
		EdgeKindCounts: make(map[string]int),
		OmittedNodes: graph.OmittedNodes,
		OmittedEdges: graph.OmittedEdges,
		OmittedAncestrySteps: graph.OmittedAncestrySteps,
	}
	if err := ValidateJoinOrderFrontierDecisionGraph(graph); err != nil {
		return stats, err
	}

	inDegree := make(map[string]int, len(graph.Nodes))
	outDegree := make(map[string]int, len(graph.Nodes))
	for _, edge := range graph.Edges {
		outDegree[edge.FromSignature]++
		inDegree[edge.ToSignature]++
		stats.EdgeKindCounts[edge.Kind]++
	}
	for _, node := range graph.Nodes {
		in, out := inDegree[node.Signature], outDegree[node.Signature]
		if in == 0 { stats.RootNodeCount++ }
		if out == 0 { stats.LeafNodeCount++ }
		if in == 0 && out == 0 { stats.IsolatedNodeCount++ }
		if in > stats.MaxInDegree { stats.MaxInDegree = in }
		if out > stats.MaxOutDegree { stats.MaxOutDegree = out }
	}

	// Count weakly connected components, treating every edge as undirected.
	undirected := make(map[string][]string, len(graph.Nodes))
	directed := make(map[string][]string, len(graph.Nodes))
	for _, node := range graph.Nodes {
		undirected[node.Signature] = nil
		directed[node.Signature] = nil
	}
	for _, edge := range graph.Edges {
		undirected[edge.FromSignature] = append(undirected[edge.FromSignature], edge.ToSignature)
		undirected[edge.ToSignature] = append(undirected[edge.ToSignature], edge.FromSignature)
		directed[edge.FromSignature] = append(directed[edge.FromSignature], edge.ToSignature)
	}
	visited := make(map[string]bool, len(graph.Nodes))
	for _, node := range graph.Nodes {
		if visited[node.Signature] { continue }
		stats.ConnectedComponentCount++
		componentSize := 0
		queue := []string{node.Signature}
		visited[node.Signature] = true
		for len(queue) > 0 {
			current := queue[0]
			queue = queue[1:]
			componentSize++
			for _, next := range undirected[current] {
				if !visited[next] {
					visited[next] = true
					queue = append(queue, next)
				}
			}
		}
		if componentSize > stats.LargestComponentNodeCount {
			stats.LargestComponentNodeCount = componentSize
		}
	}

	// Three-color DFS counts directed back edges (including self-loops).
	const (
		visitUnseen uint8 = iota
		visitActive
		visitComplete
	)
	colors := make(map[string]uint8, len(graph.Nodes))
	var visit func(string)
	visit = func(current string) {
		colors[current] = visitActive
		for _, next := range directed[current] {
			switch colors[next] {
			case visitUnseen:
				visit(next)
			case visitActive:
				stats.DirectedBackEdgeCount++
			}
		}
		colors[current] = visitComplete
	}
	for _, node := range graph.Nodes {
		if colors[node.Signature] == visitUnseen {
			visit(node.Signature)
		}
	}
	return stats, nil
}
