package runtime

import (
	"fmt"
	"testing"
)

// BenchmarkRepairTableLineageTopologicalOrder measures batched backward-edge
// repair independently from graph-index cloning and dependency recomputation.
func BenchmarkRepairTableLineageTopologicalOrder(b *testing.B) {
	for _, nodeCount := range []int{128, 512, 2048} {
		for _, batchSize := range []int{2, 4, 8} {
			if batchSize >= nodeCount/2 {
				continue
			}
			b.Run(fmt.Sprintf("nodes=%d/batch=%d", nodeCount, batchSize), func(b *testing.B) {
				nodes := make([]ColumnLineageGraphNode, nodeCount)
				positions := make(map[string]int, nodeCount)
				order := make([]int, nodeCount)
				ranks := make([]int, nodeCount)
				for n := range nodes {
					id := fmt.Sprintf("n%d", n)
					nodes[n] = ColumnLineageGraphNode{ID: id}
					positions[id] = n
					order[n], ranks[n] = n, n
				}

				added := make([]ColumnLineageGraphEdge, 0, batchSize)
				for offset := 0; offset < batchSize; offset++ {
					added = append(added, ColumnLineageGraphEdge{
						From: fmt.Sprintf("n%d", nodeCount-1),
						To: fmt.Sprintf("n%d", nodeCount/2-offset),
						SourceInputIndex: offset,
					})
				}
				forward := make(map[string][]ColumnLineageGraphEdge)
				reverse := make(map[string][]ColumnLineageGraphEdge)
				for _, edge := range added {
					forward[edge.From] = append(forward[edge.From], edge)
					reverse[edge.To] = append(reverse[edge.To], edge)
				}

				b.ReportAllocs()
				b.ResetTimer()
				for n := 0; n < b.N; n++ {
					_, _, ok := repairTableLineageTopologicalOrder(
						order, ranks, added, nodes, forward, reverse, positions,
					)
					if !ok {
						b.Fatal("expected acyclic batch repair")
					}
				}
			})
		}
	}
}
