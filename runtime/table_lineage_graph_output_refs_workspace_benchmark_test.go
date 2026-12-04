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
