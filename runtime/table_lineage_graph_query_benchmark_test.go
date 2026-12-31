package runtime

import (
	"context"
	"fmt"
	"testing"
)

var lineageBFSBenchmarkSink int

func benchmarkLineageIndex(b *testing.B, nodeCount int, edges func(int) []int) *TableLineageGraphIndex {
	b.Helper()
	graph := TableLineageGraph{
		Nodes: make([]ColumnLineageGraphNode, nodeCount),
	}
	for position := range graph.Nodes {
		id := fmt.Sprintf("bench-%d", position)
		graph.Nodes[position] = ColumnLineageGraphNode{ID: id, PlanNodeID: id, Column: id}
	}
	for from := 0; from < nodeCount; from++ {
		for _, to := range edges(from) {
			graph.Edges = append(graph.Edges, ColumnLineageGraphEdge{
				From: graph.Nodes[from].ID,
				To:   graph.Nodes[to].ID,
			})
		}
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil {
		b.Fatalf("create benchmark lineage index: %v", err)
	}
	return index
}

func BenchmarkTableLineageGraphIndexBFS(b *testing.B) {
	const nodeCount = 4096
	benchmarks := []struct {
		name  string
		edges func(int) []int
	}{
		{
			name: "chain",
			edges: func(from int) []int {
				if from+1 < nodeCount {
					return []int{from + 1}
				}
				return nil
			},
		},
		{
			name: "sparse",
			edges: func(from int) []int {
				var result []int
				if from+1 < nodeCount {
					result = append(result, from+1)
				}
				if from+17 < nodeCount {
					result = append(result, from+17)
				}
				return result
			},
		},
		{
			name: "high_fan_out",
			edges: func(from int) []int {
				if from == 0 {
					result := make([]int, 0, nodeCount-1)
					for to := 1; to < nodeCount; to++ {
						result = append(result, to)
					}
					return result
				}
				return nil
			},
		},
	}
	for _, benchmark := range benchmarks {
		b.Run(benchmark.name, func(b *testing.B) {
			index := benchmarkLineageIndex(b, nodeCount, benchmark.edges)
			b.ReportAllocs()
			b.ResetTimer()
			for n := 0; n < b.N; n++ {
				result, err := index.breadthFirst(context.Background(), 0, false, LineageTraversalOptions{}, nil)
				if err != nil {
					b.Fatal(err)
				}
				lineageBFSBenchmarkSink = len(result.order)
			}
		})
	}
}


func BenchmarkLineageTraversalVisitedStrategy(b *testing.B) {
	const nodeCount = 4096
	adjacency := make([][]int, nodeCount)
	for position := 0; position+1 < nodeCount; position++ {
		adjacency[position] = []int{position + 1}
	}
	for _, dense := range []bool{false, true} {
		name := "map"
		if dense {
			name = "dense_positions"
		}
		b.Run(name, func(b *testing.B) {
			workspace := &lineageTraversalWorkspace[int, int]{}
			if dense {
				workspace.denseStateCount = nodeCount
			}
			b.ReportAllocs()
			b.ResetTimer()
			for n := 0; n < b.N; n++ {
				err := walkLineageStates(
					context.Background(),
					0,
					0,
					nodeCount,
					func(position, _ int) int { return position },
					nil,
					func(position, depth int, enqueue *lineageStateEnqueuer[int, int]) error {
						for _, next := range adjacency[position] {
							if err := enqueue.enqueue(next, depth+1); err != nil {
								return err
							}
						}
						return nil
					},
					workspace,
				)
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}


func BenchmarkTableLineageGraphIndexBFSBudgets(b *testing.B) {
	const nodeCount = 4096
	index := benchmarkLineageIndex(b, nodeCount, func(from int) []int {
		if from+1 < nodeCount {
			return []int{from + 1}
		}
		return nil
	})
	for _, benchmark := range []struct {
		name      string
		start     int
		maxStates int
	}{
		{name: "small_local_map", start: nodeCount - 32, maxStates: 32},
		{name: "full_graph_dense", start: 0, maxStates: nodeCount},
	} {
		b.Run(benchmark.name, func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for n := 0; n < b.N; n++ {
				result, err := index.breadthFirst(context.Background(), benchmark.start, false, LineageTraversalOptions{MaxStates: benchmark.maxStates}, nil)
				if err != nil {
					b.Fatal(err)
				}
				lineageBFSBenchmarkSink = len(result.order)
			}
		})
	}
}



func BenchmarkTableLineageGraphIndexBatchBFS(b *testing.B) {
	const nodeCount = 4096
	index := benchmarkLineageIndex(b, nodeCount, func(from int) []int {
		if from+1 < nodeCount {
			return []int{from + 1}
		}
		return nil
	})
	starts := make([]string, 0, 32)
	for position := 0; position < 32; position++ {
		starts = append(starts, index.graph.Nodes[position*64].ID)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for n := 0; n < b.N; n++ {
		result, err := index.UpstreamManyWithContext(context.Background(), starts, LineageTraversalOptions{MaxStates: 64})
		if err != nil {
			b.Fatal(err)
		}
		lineageBFSBenchmarkSink = len(result)
	}
}


func BenchmarkTableLineageGraphIndexMultiSourceBFS(b *testing.B) {
	const nodeCount = 4096
	index := benchmarkLineageIndex(b, nodeCount, func(from int) []int {
		if from+1 < nodeCount {
			return []int{from + 1}
		}
		return nil
	})
	starts := make([]string, 0, 32)
	for position := 0; position < 32; position++ {
		starts = append(starts, index.graph.Nodes[2048+position*64].ID)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for n := 0; n < b.N; n++ {
		result, err := index.UpstreamMultiSourceWithContext(context.Background(), starts, LineageTraversalOptions{MaxStates: 2048})
		if err != nil {
			b.Fatal(err)
		}
		lineageBFSBenchmarkSink = len(result.Nodes)
	}
}


var lineagePathBenchmarkSink []string

func BenchmarkTableLineageGraphIndexMultiSourcePathWitness(b *testing.B) {
	const nodeCount = 4096
	index := benchmarkLineageIndex(b, nodeCount, func(from int) []int {
		if from+1 < nodeCount {
			return []int{from + 1}
		}
		return nil
	})
	starts := make([]string, 0, 32)
	for position := 0; position < 32; position++ {
		starts = append(starts, index.graph.Nodes[2048+position*64].ID)
	}
	b.Run("traversal_with_predecessors", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for n := 0; n < b.N; n++ {
			result, err := index.UpstreamMultiSourceWithContext(context.Background(), starts, LineageTraversalOptions{MaxStates: 2048})
			if err != nil {
				b.Fatal(err)
			}
			lineageBFSBenchmarkSink = len(result.PreviousByNode)
		}
	})
	result, err := index.UpstreamMultiSourceWithContext(context.Background(), starts, LineageTraversalOptions{MaxStates: 2048})
	if err != nil {
		b.Fatal(err)
	}
	target := index.graph.Nodes[nodeCount-1].ID
	b.Run("reconstruct_one_path", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for n := 0; n < b.N; n++ {
			path, found := result.PathTo(target)
			if !found {
				b.Fatal("expected path witness")
			}
			lineagePathBenchmarkSink = path
		}
	})
}


func BenchmarkTableLineageGraphIndexMultiSourcePathBatch(b *testing.B) {
	const nodeCount = 4096
	index := benchmarkLineageIndex(b, nodeCount, func(from int) []int {
		if from+1 < nodeCount {
			return []int{from + 1}
		}
		return nil
	})
	starts := make([]string, 0, 32)
	for position := 0; position < 32; position++ {
		starts = append(starts, index.graph.Nodes[2048+position*32].ID)
	}
	result, err := index.UpstreamMultiSourceWithContext(context.Background(), starts, LineageTraversalOptions{MaxStates: 2048})
	if err != nil {
		b.Fatal(err)
	}
	targets := make([]string, 0, 64)
	for position := 0; position < 64; position++ {
		targets = append(targets, index.graph.Nodes[3000+position*16].ID)
	}
	b.Run("batch", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for n := 0; n < b.N; n++ {
			paths, err := result.PathToManyWithContext(context.Background(), targets, 65536)
			if err != nil {
				b.Fatal(err)
			}
			lineageBFSBenchmarkSink = len(paths)
		}
	})
	b.Run("repeated_single", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for n := 0; n < b.N; n++ {
			count := 0
			for _, target := range targets {
				if _, found := result.PathTo(target); found {
					count++
				}
			}
			lineageBFSBenchmarkSink = count
		}
	})
}


var lineageDiffBenchmarkSink TableLineageGraphDiff
var lineageIndexBenchmarkSink *TableLineageGraphIndex

func benchmarkTableLineageDiffGraphs(b *testing.B, nodeCount int) (TableLineageGraph, TableLineageGraph) {
	b.Helper()
	before := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "node-0"}},
		Nodes: make([]ColumnLineageGraphNode, nodeCount),
		Edges: make([]ColumnLineageGraphEdge, 0, nodeCount-1),
	}
	after := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "node-0"}},
		Nodes: make([]ColumnLineageGraphNode, nodeCount),
		Edges: make([]ColumnLineageGraphEdge, 0, nodeCount-1),
	}
	for position := 0; position < nodeCount; position++ {
		id := fmt.Sprintf("node-%d", position)
		column := fmt.Sprintf("column-%d", position)
		if position == 0 {
			column = "out"
		}
		node := ColumnLineageGraphNode{
			ID: id, PlanNodeID: id, Operation: "Project", Column: column,
			Terminal: position == nodeCount-1,
		}
		before.Nodes[position] = node
		after.Nodes[position] = node
		if position > 0 {
			edge := ColumnLineageGraphEdge{
				From: before.Nodes[position-1].ID,
				To: id,
				SourceInputIndex: 0,
			}
			before.Edges = append(before.Edges, edge)
			after.Edges = append(after.Edges, edge)
		}
	}
	// Change a stable subset without changing node or edge identity.
	for position := 1; position < nodeCount; position += 8 {
		after.Nodes[position].Operation = "Filter"
	}
	return before, after
}

func BenchmarkDiffTableLineageGraphs(b *testing.B) {
	for _, nodeCount := range []int{1000, 10000, 100000} {
		b.Run(fmt.Sprintf("nodes_%d", nodeCount), func(b *testing.B) {
			before, after := benchmarkTableLineageDiffGraphs(b, nodeCount)
			b.ReportAllocs()
			b.ResetTimer()
			for n := 0; n < b.N; n++ {
				diff, err := DiffTableLineageGraphs(before, after)
				if err != nil {
					b.Fatal(err)
				}
				lineageDiffBenchmarkSink = diff
			}
		})
	}
}


func BenchmarkDiffTableLineageGraphIndexes(b *testing.B) {
	for _, nodeCount := range []int{1000, 10000, 100000} {
		b.Run(fmt.Sprintf("nodes_%d", nodeCount), func(b *testing.B) {
			before, after := benchmarkTableLineageDiffGraphs(b, nodeCount)
			beforeIndex, err := NewTableLineageGraphIndex(before)
			if err != nil {
				b.Fatal(err)
			}
			afterIndex, err := NewTableLineageGraphIndex(after)
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for n := 0; n < b.N; n++ {
				diff, err := DiffTableLineageGraphIndexes(beforeIndex, afterIndex)
				if err != nil {
					b.Fatal(err)
				}
				lineageDiffBenchmarkSink = diff
			}
		})
	}
}


func BenchmarkNewTableLineageGraphIndex(b *testing.B) {
	for _, nodeCount := range []int{1000, 10000, 100000} {
		b.Run(fmt.Sprintf("nodes_%d", nodeCount), func(b *testing.B) {
			before, _ := benchmarkTableLineageDiffGraphs(b, nodeCount)
			b.ReportAllocs()
			b.ResetTimer()
			for n := 0; n < b.N; n++ {
				index, err := NewTableLineageGraphIndex(before)
				if err != nil {
					b.Fatal(err)
				}
				lineageIndexBenchmarkSink = index
			}
		})
	}
}


func BenchmarkTableLineageGraphApplyChangesVsRebuild(b *testing.B) {
	for _, nodeCount := range []int{1000, 10000, 100000} {
		b.Run(fmt.Sprintf("apply/nodes_%d", nodeCount), func(b *testing.B) {
			graph, _ := benchmarkTableLineageDiffGraphs(b, nodeCount)
			index, err := NewTableLineageGraphIndex(graph)
			if err != nil { b.Fatal(err) }
			node := cloneColumnLineageGraphNode(graph.Nodes[nodeCount/2])
			node.Operation = "Filter"
			changes := TableLineageGraphChangeSet{UpdatedNodes: []ColumnLineageGraphNode{node}}
			b.ReportAllocs()
			b.ResetTimer()
			for n := 0; n < b.N; n++ {
				next, err := index.ApplyChanges(changes)
				if err != nil { b.Fatal(err) }
				lineageIndexBenchmarkSink = next
			}
		})
		b.Run(fmt.Sprintf("rebuild/nodes_%d", nodeCount), func(b *testing.B) {
			graph, _ := benchmarkTableLineageDiffGraphs(b, nodeCount)
			graph.Nodes[nodeCount/2].Operation = "Filter"
			b.ReportAllocs()
			b.ResetTimer()
			for n := 0; n < b.N; n++ {
				index, err := NewTableLineageGraphIndex(graph)
				if err != nil { b.Fatal(err) }
				lineageIndexBenchmarkSink = index
			}
		})
	}
}


func benchmarkSparseLineageRootGraph(b *testing.B, rootCount int) TableLineageGraph {
	b.Helper()
	graph := TableLineageGraph{
		Roots: make([]TableLineageRoot, 0, rootCount),
		Nodes: make([]ColumnLineageGraphNode, 0, rootCount*2),
		Edges: make([]ColumnLineageGraphEdge, 0, rootCount),
	}
	for position := 0; position < rootCount; position++ {
		rootID := fmt.Sprintf("root-%d", position)
		sourceID := fmt.Sprintf("source-%d", position)
		graph.Roots = append(graph.Roots, TableLineageRoot{OutputName: fmt.Sprintf("output-%d", position), NodeID: rootID})
		graph.Nodes = append(graph.Nodes,
			ColumnLineageGraphNode{ID: rootID, PlanNodeID: rootID, Operation: "Project", Column: fmt.Sprintf("output_col_%d", position)},
			ColumnLineageGraphNode{ID: sourceID, PlanNodeID: sourceID, Operation: "Scan", Column: fmt.Sprintf("source_col_%d", position), Terminal: true},
		)
		graph.Edges = append(graph.Edges, ColumnLineageGraphEdge{From: rootID, To: sourceID, SourceInputIndex: 0})
	}
	return graph
}

// BenchmarkTableLineageGraphSparseMetadataUpdate measures a one-source update
// when only one output among many independent roots is affected.
func BenchmarkTableLineageGraphSparseMetadataUpdate(b *testing.B) {
	for _, rootCount := range []int{100, 1000, 10000} {
		b.Run(fmt.Sprintf("incremental/roots_%d", rootCount), func(b *testing.B) {
			graph := benchmarkSparseLineageRootGraph(b, rootCount)
			index, err := NewTableLineageGraphIndex(graph)
			if err != nil { b.Fatal(err) }
			updated := cloneColumnLineageGraphNode(graph.Nodes[1])
			updated.Operation = "ExternalScan"
			changes := TableLineageGraphChangeSet{UpdatedNodes: []ColumnLineageGraphNode{updated}}
			b.ReportAllocs()
			b.ResetTimer()
			for n := 0; n < b.N; n++ {
				next, err := index.ApplyChanges(changes)
				if err != nil { b.Fatal(err) }
				lineageIndexBenchmarkSink = next
			}
		})
		b.Run(fmt.Sprintf("full_rebuild/roots_%d", rootCount), func(b *testing.B) {
			graph := benchmarkSparseLineageRootGraph(b, rootCount)
			graph.Nodes[1].Operation = "ExternalScan"
			b.ReportAllocs()
			b.ResetTimer()
			for n := 0; n < b.N; n++ {
				index, err := NewTableLineageGraphIndex(graph)
				if err != nil { b.Fatal(err) }
				lineageIndexBenchmarkSink = index
			}
		})
	}
}


// BenchmarkTableLineageGraphSparseEdgePatch measures a single-root edge
// replacement while the graph contains many otherwise independent outputs.
func BenchmarkTableLineageGraphSparseEdgePatch(b *testing.B) {
	for _, rootCount := range []int{100, 1000, 10000} {
		graph := benchmarkSparseLineageRootGraph(b, rootCount)
		removed := graph.Edges[0]
		added := ColumnLineageGraphEdge{From: removed.From, To: "source-1", SourceInputIndex: 0}
		changes := TableLineageGraphChangeSet{
			RemovedEdges: []ColumnLineageGraphEdge{removed},
			AddedEdges: []ColumnLineageGraphEdge{added},
		}
		b.Run(fmt.Sprintf("incremental/roots_%d", rootCount), func(b *testing.B) {
			index, err := NewTableLineageGraphIndex(graph)
			if err != nil { b.Fatal(err) }
			b.ReportAllocs()
			b.ResetTimer()
			for n := 0; n < b.N; n++ {
				next, err := index.ApplyChanges(changes)
				if err != nil { b.Fatal(err) }
				lineageIndexBenchmarkSink = next
			}
		})
		b.Run(fmt.Sprintf("full_rebuild/roots_%d", rootCount), func(b *testing.B) {
			candidate := cloneTableLineageGraph(graph)
			candidate.Edges[0] = added
			b.ReportAllocs()
			b.ResetTimer()
			for n := 0; n < b.N; n++ {
				index, err := NewTableLineageGraphIndex(candidate)
				if err != nil { b.Fatal(err) }
				lineageIndexBenchmarkSink = index
			}
		})
	}
}


// BenchmarkTableLineageGraphInteriorDeletion compares the copy-on-write
// deletion path with rebuilding the same candidate graph from scratch. Each
// graph contains many independent output roots so only one dependency row is
// affected by deleting source-0.
func BenchmarkTableLineageGraphInteriorDeletion(b *testing.B) {
	for _, rootCount := range []int{100, 1000, 10000} {
		graph := benchmarkSparseLineageRootGraph(b, rootCount)
		candidate := cloneTableLineageGraph(graph)
		candidate.Nodes = append(candidate.Nodes[:1], candidate.Nodes[2:]...)
		candidate.Edges = append(candidate.Edges[:0], candidate.Edges[1:]...)
		changes := TableLineageGraphChangeSet{RemovedNodeIDs: []string{"source-0"}}

		b.Run(fmt.Sprintf("incremental/roots_%d", rootCount), func(b *testing.B) {
			index, err := NewTableLineageGraphIndex(graph)
			if err != nil { b.Fatal(err) }
			b.ReportAllocs()
			b.ResetTimer()
			for n := 0; n < b.N; n++ {
				next, err := index.ApplyChanges(changes)
				if err != nil { b.Fatal(err) }
				lineageIndexBenchmarkSink = next
			}
		})
		b.Run(fmt.Sprintf("full_rebuild/roots_%d", rootCount), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for n := 0; n < b.N; n++ {
				index, err := NewTableLineageGraphIndex(candidate)
				if err != nil { b.Fatal(err) }
				lineageIndexBenchmarkSink = index
			}
		})
	}
}
