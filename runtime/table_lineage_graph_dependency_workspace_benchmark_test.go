package runtime

import (
	"fmt"
	"testing"
)

var dependencyWorkspaceBenchmarkSink int

func benchmarkDependencyWorkspaceFixture(b *testing.B, rootCount int) ([]TableLineageRoot,map[string]ColumnLineageGraphNode,map[string][]ColumnLineageGraphEdge) {
	b.Helper()
	roots := make([]TableLineageRoot,rootCount)
	byID := make(map[string]ColumnLineageGraphNode,rootCount+2)
	adj := make(map[string][]ColumnLineageGraphEdge,rootCount+1)
	byID["shared"] = ColumnLineageGraphNode{ID:"shared",PlanNodeID:"shared-plan",Operation:"Project",Column:"shared"}
	byID["source"] = ColumnLineageGraphNode{ID:"source",PlanNodeID:"source-plan",Operation:"Source",Column:"id",Terminal:true}
	adj["shared"] = []ColumnLineageGraphEdge{{From:"shared",To:"source",SourcePath:[]string{"nested","field"}}}
	for position := 0; position < rootCount; position++ {
		id := fmt.Sprintf("out-%d",position)
		roots[position] = TableLineageRoot{OutputName:id,NodeID:id}
		byID[id] = ColumnLineageGraphNode{ID:id,PlanNodeID:id,Operation:"Project",Column:id}
		adj[id] = []ColumnLineageGraphEdge{{From:id,To:"shared",SourcePath:[]string{fmt.Sprintf("input-%d",position)}}}
	}
	return roots,byID,adj
}

func BenchmarkTableColumnDependencyWorkspaceReuse(b *testing.B) {
	for _, rootCount := range []int{16,64,256} {
		b.Run(fmt.Sprintf("roots_%d",rootCount),func(b *testing.B) {
			roots,byID,adj := benchmarkDependencyWorkspaceFixture(b,rootCount)
			b.Run("shared_workspace",func(b *testing.B) {
				workspace := &tableColumnDependencyWorkspace{}
				b.ReportAllocs()
				b.ResetTimer()
				for n:=0;n<b.N;n++ {
					rows := buildTableColumnDependencyRowsWithWorkspace(roots,byID,adj,workspace)
					dependencyWorkspaceBenchmarkSink = len(rows)
				}
			})
			b.Run("shared_workspace_clear_maps",func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for n:=0;n<b.N;n++ {
					rows := buildDependencyRowsWithClearedWorkspace(roots,byID,adj)
					dependencyWorkspaceBenchmarkSink = len(rows)
				}
			})
			b.Run("fresh_workspace_per_root",func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for n:=0;n<b.N;n++ {
					count:=0
					for _,root:=range roots {
						rows:=buildTableColumnDependencyRowsWithWorkspace([]TableLineageRoot{root},byID,adj,&tableColumnDependencyWorkspace{})
						count+=len(rows)
					}
					dependencyWorkspaceBenchmarkSink=count
				}
			})
		})
	}
}


// buildDependencyRowsWithClearedWorkspace is the pre-generation-stamp
// implementation retained as a benchmark baseline.
func buildDependencyRowsWithClearedWorkspace(
	roots []TableLineageRoot,
	byID map[string]ColumnLineageGraphNode,
	adj map[string][]ColumnLineageGraphEdge,
) []TableColumnDependency {
	type state struct {
		nodeID string
		path []string
	}
	result := make([]TableColumnDependency, 0, len(roots))
	queue := make([]state, 0)
	type legacyVisitKey struct { nodeID string; path string }
	visited := make(map[legacyVisitKey]struct{})
	seenSources := make(map[string]struct{})
	seenReferences := make(map[string]struct{})
	for _, root := range roots {
		queue = queue[:0]
		clear(visited)
		clear(seenSources)
		clear(seenReferences)
		row := TableColumnDependency{OutputName: root.OutputName}
		queue = append(queue, state{nodeID: root.NodeID})
		for head := 0; head < len(queue); head++ {
			current := queue[head]
			key := legacyVisitKey{nodeID: current.nodeID, path: fmt.Sprintf("%q", current.path)}
			if _, ok := visited[key]; ok {
				continue
			}
			visited[key] = struct{}{}
			node, ok := byID[current.nodeID]
			if !ok {
				continue
			}
			if node.Unresolved {
				row.Unresolved = true
			}
			if node.Terminal {
				if _, ok := seenSources[node.Column]; !ok {
					seenSources[node.Column] = struct{}{}
					row.SourceColumns = append(row.SourceColumns, node.Column)
				}
				path := current.path
				if len(path) == 0 && len(node.SourcePath) > 0 {
					path = node.SourcePath
				}
				source := TableColumnDependencySource{
					NodeID: node.ID, PlanNodeID: node.PlanNodeID,
					Operation: node.Operation, ColumnName: node.Column,
					Path: append([]string(nil), path...),
				}
				identity := lineageDependencyIdentity(source)
				if _, ok := seenReferences[identity]; !ok {
					seenReferences[identity] = struct{}{}
					row.SourceReferences = append(row.SourceReferences, source)
				}
			}
			for _, edge := range adj[current.nodeID] {
				nextPath := current.path
				if len(edge.SourcePath) > 0 {
					nextPath = append(append([]string(nil), current.path...), edge.SourcePath...)
				}
				queue = append(queue, state{nodeID: edge.To, path: nextPath})
			}
		}
		result = append(result, row)
	}
	return result
}


func BenchmarkTableColumnDependencyStructuredPathInterning(b *testing.B) {
	for _, rootCount := range []int{16, 64, 256} {
		b.Run(fmt.Sprintf("roots_%d", rootCount), func(b *testing.B) {
			roots, byID, adj := benchmarkDependencyWorkspaceFixture(b, rootCount)
			b.Run("interned_path_ids", func(b *testing.B) {
				workspace := &tableColumnDependencyWorkspace{}
				b.ReportAllocs()
				b.ResetTimer()
				for n := 0; n < b.N; n++ {
					rows := buildTableColumnDependencyRowsWithWorkspace(roots, byID, adj, workspace)
					dependencyWorkspaceBenchmarkSink = len(rows)
				}
			})
			b.Run("formatted_path_keys_reference", func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for n := 0; n < b.N; n++ {
					rows := referenceTableColumnDependencyRows(roots, byID, adj)
					dependencyWorkspaceBenchmarkSink = len(rows)
				}
			})
		})
	}
}


func benchmarkDependencyPathDepthFixture(b *testing.B, rootCount, depth int) ([]TableLineageRoot, map[string]ColumnLineageGraphNode, map[string][]ColumnLineageGraphEdge) {
	b.Helper()
	roots := make([]TableLineageRoot, rootCount)
	byID := make(map[string]ColumnLineageGraphNode, rootCount+depth+1)
	adj := make(map[string][]ColumnLineageGraphEdge, rootCount+depth)
	for i := 0; i < rootCount; i++ {
		id := fmt.Sprintf("root-%d", i)
		roots[i] = TableLineageRoot{OutputName: id, NodeID: id}
		byID[id] = ColumnLineageGraphNode{ID: id, PlanNodeID: id, Operation: "Project", Column: id}
		next := "depth-0"
		adj[id] = []ColumnLineageGraphEdge{{From: id, To: next, SourcePath: []string{fmt.Sprintf("input-%d", i)}}}
	}
	for level := 0; level < depth; level++ {
		id := fmt.Sprintf("depth-%d", level)
		next := fmt.Sprintf("depth-%d", level+1)
		if level == depth-1 {
			next = "terminal"
		}
		byID[id] = ColumnLineageGraphNode{ID: id, PlanNodeID: id, Operation: "Transform", Column: id}
		adj[id] = []ColumnLineageGraphEdge{{From: id, To: next, SourcePath: []string{fmt.Sprintf("nested-%d", level)}}}
	}
	byID["terminal"] = ColumnLineageGraphNode{ID: "terminal", PlanNodeID: "source", Operation: "Source", Column: "value", Terminal: true}
	return roots, byID, adj
}

func BenchmarkTableColumnDependencyStructuredPathDepth(b *testing.B) {
	for _, depth := range []int{2, 8, 32} {
		b.Run(fmt.Sprintf("depth_%d", depth), func(b *testing.B) {
			roots, byID, adj := benchmarkDependencyPathDepthFixture(b, 64, depth)
			b.Run("interned_path_ids", func(b *testing.B) {
				workspace := &tableColumnDependencyWorkspace{}
				b.ReportAllocs()
				b.ResetTimer()
				for n := 0; n < b.N; n++ {
					rows := buildTableColumnDependencyRowsWithWorkspace(roots, byID, adj, workspace)
					dependencyWorkspaceBenchmarkSink = len(rows)
				}
			})
			b.Run("formatted_path_reference", func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for n := 0; n < b.N; n++ {
					rows := referenceTableColumnDependencyRows(roots, byID, adj)
					dependencyWorkspaceBenchmarkSink = len(rows)
				}
			})
		})
	}
}


func benchmarkDependencyHighFanoutFixture(b *testing.B, rootCount, fanout int) ([]TableLineageRoot, map[string]ColumnLineageGraphNode, map[string][]ColumnLineageGraphEdge) {
	b.Helper()
	roots := make([]TableLineageRoot, rootCount)
	byID := make(map[string]ColumnLineageGraphNode, rootCount+fanout+1)
	adj := make(map[string][]ColumnLineageGraphEdge, rootCount+fanout)
	for i := 0; i < fanout; i++ {
		id := fmt.Sprintf("branch-%d", i)
		byID[id] = ColumnLineageGraphNode{ID: id, PlanNodeID: id, Operation: "Transform", Column: id}
		adj[id] = []ColumnLineageGraphEdge{{From: id, To: "shared-source", SourcePath: []string{"branch", fmt.Sprintf("field-%d", i)}}}
	}
	byID["shared-source"] = ColumnLineageGraphNode{ID: "shared-source", PlanNodeID: "source", Operation: "Source", Column: "value", Terminal: true}
	for i := 0; i < rootCount; i++ {
		id := fmt.Sprintf("root-%d", i)
		roots[i] = TableLineageRoot{OutputName: id, NodeID: id}
		byID[id] = ColumnLineageGraphNode{ID: id, PlanNodeID: id, Operation: "Project", Column: id}
		edges := make([]ColumnLineageGraphEdge, fanout)
		for branch := 0; branch < fanout; branch++ {
			edges[branch] = ColumnLineageGraphEdge{From: id, To: fmt.Sprintf("branch-%d", branch), SourcePath: []string{fmt.Sprintf("input-%d", i)}}
		}
		adj[id] = edges
	}
	return roots, byID, adj
}

func BenchmarkTableColumnDependencyDenseIndexHighFanout(b *testing.B) {
	for _, fanout := range []int{8, 32, 128} {
		b.Run(fmt.Sprintf("fanout_%d", fanout), func(b *testing.B) {
			roots, byID, adj := benchmarkDependencyHighFanoutFixture(b, 16, fanout)
			b.Run("dense_index_path_ids", func(b *testing.B) {
				workspace := &tableColumnDependencyWorkspace{}
				b.ReportAllocs()
				b.ResetTimer()
				for n := 0; n < b.N; n++ {
					rows := buildTableColumnDependencyRowsWithWorkspace(roots, byID, adj, workspace)
					dependencyWorkspaceBenchmarkSink = len(rows)
				}
			})
			b.Run("formatted_reference", func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for n := 0; n < b.N; n++ {
					rows := referenceTableColumnDependencyRows(roots, byID, adj)
					dependencyWorkspaceBenchmarkSink = len(rows)
				}
			})
		})
	}
}


func BenchmarkTableColumnDependencyGraphIndexReuse(b *testing.B) {
	roots, byID, adj := benchmarkDependencyHighFanoutFixture(b, 16, 64)
	b.Run("index_build_only", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for n := 0; n < b.N; n++ {
			index := indexTableColumnDependencies(byID, adj)
			dependencyWorkspaceBenchmarkSink = len(index.nodes)
		}
	})
	graph := indexTableColumnDependencies(byID, adj)
	b.Run("preindexed_traversal", func(b *testing.B) {
		workspace := &tableColumnDependencyWorkspace{}
		b.ReportAllocs()
		b.ResetTimer()
		for n := 0; n < b.N; n++ {
			rows := buildTableColumnDependencyRowsWithGraphIndex(roots, graph, workspace)
			dependencyWorkspaceBenchmarkSink = len(rows)
		}
	})
	b.Run("index_plus_traversal", func(b *testing.B) {
		workspace := &tableColumnDependencyWorkspace{}
		b.ReportAllocs()
		b.ResetTimer()
		for n := 0; n < b.N; n++ {
			rows := buildTableColumnDependencyRowsWithWorkspace(roots, byID, adj, workspace)
			dependencyWorkspaceBenchmarkSink = len(rows)
		}
	})
}


func BenchmarkTableColumnDependencyStructuredSourceIdentity(b *testing.B) {
	const rootCount = 24
	const sourceCount = 96
	roots := make([]TableLineageRoot, rootCount)
	byID := make(map[string]ColumnLineageGraphNode, rootCount+sourceCount)
	adj := make(map[string][]ColumnLineageGraphEdge, rootCount)
	for source := 0; source < sourceCount; source++ {
		id := fmt.Sprintf("source-%03d", source)
		byID[id] = ColumnLineageGraphNode{ID: id, PlanNodeID: id, Operation: "Source", Column: fmt.Sprintf("column-%03d", source), Terminal: true}
	}
	for root := 0; root < rootCount; root++ {
		id := fmt.Sprintf("root-%03d", root)
		roots[root] = TableLineageRoot{OutputName: id, NodeID: id}
		byID[id] = ColumnLineageGraphNode{ID: id, PlanNodeID: id, Operation: "Project", Column: id}
		edges := make([]ColumnLineageGraphEdge, sourceCount)
		for source := 0; source < sourceCount; source++ {
			target := fmt.Sprintf("source-%03d", source)
			edges[source] = ColumnLineageGraphEdge{From: id, To: target, SourcePath: []string{"input", fmt.Sprintf("field-%03d", source)}}
		}
		adj[id] = edges
	}
	graph := indexTableColumnDependencies(byID, adj)
	b.Run("dense_column_ids_and_structured_reference_keys", func(b *testing.B) {
		workspace := &tableColumnDependencyWorkspace{}
		b.ReportAllocs()
		b.ResetTimer()
		for n := 0; n < b.N; n++ {
			rows := buildTableColumnDependencyRowsWithGraphIndex(roots, graph, workspace)
			dependencyWorkspaceBenchmarkSink = len(rows)
		}
	})
	b.Run("legacy_reference_identity", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for n := 0; n < b.N; n++ {
			rows := referenceTableColumnDependencyRows(roots, byID, adj)
			dependencyWorkspaceBenchmarkSink = len(rows)
		}
	})
}


func BenchmarkTableColumnDependencyReusableResultBuffer(b *testing.B) {
	roots, byID, adj := benchmarkDependencyHighFanoutFixture(b, 32, 64)
	graph := indexTableColumnDependencies(byID, adj)
	workspace := &tableColumnDependencyWorkspace{}
	b.Run("allocate_each_batch", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for n := 0; n < b.N; n++ {
			rows := buildTableColumnDependencyRowsWithGraphIndex(roots, graph, workspace)
			dependencyWorkspaceBenchmarkSink = len(rows)
		}
	})
	b.Run("reuse_result_backing_array", func(b *testing.B) {
		dst := make([]TableColumnDependency, 0, len(roots))
		b.ReportAllocs()
		b.ResetTimer()
		for n := 0; n < b.N; n++ {
			dst = appendTableColumnDependencyRowsWithGraphIndex(dst[:0], roots, graph, workspace)
			dependencyWorkspaceBenchmarkSink = len(dst)
		}
	})
}
