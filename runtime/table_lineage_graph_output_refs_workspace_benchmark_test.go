package runtime

import (
	"fmt"
	"testing"
)

var outputReferenceBenchmarkSink map[string][]string

func benchmarkTableLineageOutputReferences(b *testing.B, rootCount int) ([]TableLineageRoot, map[string][]ColumnLineageGraphEdge) {
	b.Helper()
	roots := make([]TableLineageRoot, rootCount)
	forward := make(map[string][]ColumnLineageGraphEdge, rootCount+3)
	forward["shared"] = []ColumnLineageGraphEdge{{From: "shared", To: "source"}}
	forward["source"] = nil
	for position := 0; position < rootCount; position++ {
		id := fmt.Sprintf("out-%d", position)
		roots[position] = TableLineageRoot{OutputName: id, NodeID: id}
		forward[id] = []ColumnLineageGraphEdge{
			{From: id, To: "shared"},
			{From: id, To: "branch"},
		}
	}
	forward["branch"] = []ColumnLineageGraphEdge{{From: "branch", To: "shared"}}
	return roots, forward
}

func BenchmarkTableLineageOutputReferenceWorkspace(b *testing.B) {
	for _, rootCount := range []int{16, 64, 256} {
		b.Run(fmt.Sprintf("roots_%d", rootCount), func(b *testing.B) {
			roots, forward := benchmarkTableLineageOutputReferences(b, rootCount)
			b.Run("reused_workspace", func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for n := 0; n < b.N; n++ {
					outputReferenceBenchmarkSink = buildTableLineageOutputReferences(roots, forward)
				}
			})
			b.Run("clear_reused_workspace", func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for n := 0; n < b.N; n++ {
					outputReferenceBenchmarkSink = buildTableLineageOutputReferencesWithClearWorkspace(roots, forward)
				}
			})
			b.Run("fresh_state_per_root", func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for n := 0; n < b.N; n++ {
					outputReferenceBenchmarkSink = referenceBuildTableLineageOutputReferences(roots, forward)
				}
			})
		})
	}
}


func buildTableLineageOutputReferencesWithClearWorkspace(
	roots []TableLineageRoot,
	forward map[string][]ColumnLineageGraphEdge,
) map[string][]string {
	refs := make(map[string][]string)
	queue := make([]string, 0)
	visited := make(map[string]struct{})
	for _, root := range roots {
		queue = queue[:0]
		clear(visited)
		queue = append(queue, root.NodeID)
		visited[root.NodeID] = struct{}{}
		for head := 0; head < len(queue); head++ {
			id := queue[head]
			refs[id] = append(refs[id], root.OutputName)
			for _, edge := range forward[id] {
				if _, exists := visited[edge.To]; exists {
					continue
				}
				visited[edge.To] = struct{}{}
				queue = append(queue, edge.To)
			}
		}
	}
	return refs
}
