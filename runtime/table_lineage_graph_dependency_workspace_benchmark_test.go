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
	adj["shared"] = []ColumnLineageGraphEdge{{From:"shared",To:"source"}}
	for position := 0; position < rootCount; position++ {
		id := fmt.Sprintf("out-%d",position)
		roots[position] = TableLineageRoot{OutputName:id,NodeID:id}
		byID[id] = ColumnLineageGraphNode{ID:id,PlanNodeID:id,Operation:"Project",Column:id}
		adj[id] = []ColumnLineageGraphEdge{{From:id,To:"shared"}}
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
