package runtime

import (
	"fmt"
	"reflect"
	"testing"
)

// makeJoinOrderParetoPlannerWorkload builds optimizer inputs with heterogeneous
// cardinalities and skew metadata. Unlike direct DP-state fixtures, the
// benchmark sends these inputs through the real subset-DP planner.
func makeJoinOrderParetoPlannerWorkload(relationCount int, dense bool) ([]JoinOrderRelation, []JoinOrderPredicate) {
	relations := make([]JoinOrderRelation, relationCount)
	predicates := make([]JoinOrderPredicate, 0, relationCount*3)
	for i := range relations {
		rows := uint64(5000 + i*1873)
		relations[i] = JoinOrderRelation{
			Name: fmt.Sprintf("fact_%02d", i),
			Rows: rows,
			DistinctKeys: map[string]uint64{
				"id":      uint64(400 + i*37),
				"tenant":  uint64(30 + i*3),
				"region":  uint64(8 + i%4),
			},
			MaxKeyFrequency: map[string]uint64{
				"id":     uint64(25 + i*2),
				"tenant": uint64(300 + i*19),
				"region": uint64(1100 + i*71),
			},
			KeyFrequencyHistogram: map[string][]uint64{
				"tenant": {uint64(300 + i*19), uint64(170 + i*11), uint64(90 + i*7)},
				"region": {uint64(1100 + i*71), uint64(700 + i*43), uint64(400 + i*23)},
			},
		}
	}
	add := func(left, right int, key string) {
		predicates = append(predicates, JoinOrderPredicate{
			LeftRelation: left, RightRelation: right,
			LeftKey: key, RightKey: key,
		})
	}
	for i := 1; i < relationCount; i++ {
		add(i-1, i, "id")
		if i%2 == 0 { add(i-1, i, "tenant") }
	}
	if dense {
		for i := 0; i < relationCount; i++ {
			for j := i + 2; j < relationCount; j++ {
				key := "id"
				if (i+j)%3 == 0 { key = "tenant" }
				add(i, j, key)
			}
		}
	}
	return relations, predicates
}

func TestJoinOrderParetoPlannerWorkloadIsDeterministic(t *testing.T) {
	relations, predicates := makeJoinOrderParetoPlannerWorkload(8, true)
	var first JoinOrderPlan
	for iteration := 0; iteration < 8; iteration++ {
		diagnostics := new(joinOrderFrontierDiagnostics)
		plan, err := optimizeInnerJoinOrderWithFrontierDiagnostics(relations, predicates, nil, 0, diagnostics)
		if err != nil { t.Fatalf("iteration %d: optimize: %v", iteration, err) }
		if len(plan.RelationOrder) != len(relations) {
			t.Fatalf("iteration %d: plan has %d relations, want %d", iteration, len(plan.RelationOrder), len(relations))
		}
		if iteration == 0 {
			first = plan
			continue
		}
		if !reflect.DeepEqual(plan, first) {
			t.Fatalf("iteration %d produced a different plan: got %#v, want %#v", iteration, plan, first)
		}
	}
}

func BenchmarkJoinOrderParetoRealPlannerWorkloads(b *testing.B) {
	for _, relationCount := range []int{6, 8, 10, 12} {
		for _, dense := range []bool{false, true} {
			name := fmt.Sprintf("relations_%02d/dense_%t", relationCount, dense)
			b.Run(name, func(b *testing.B) {
				relations, predicates := makeJoinOrderParetoPlannerWorkload(relationCount, dense)
				b.ReportAllocs()
				var totalPruned, totalPeak int
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					diagnostics := new(joinOrderFrontierDiagnostics)
					plan, err := optimizeInnerJoinOrderWithFrontierDiagnostics(relations, predicates, nil, 0, diagnostics)
					if err != nil { b.Fatal(err) }
					if len(plan.RelationOrder) != relationCount {
						b.Fatalf("plan has %d relations, want %d", len(plan.RelationOrder), relationCount)
					}
					totalPruned += diagnostics.ParetoPrunedCandidates
					totalPeak += diagnostics.PeakCandidates
				}
				if b.N > 0 {
					b.ReportMetric(float64(totalPruned)/float64(b.N), "pareto-pruned/op")
					b.ReportMetric(float64(totalPeak)/float64(b.N), "peak-candidates/op")
				}
			})
		}
	}
}

// TestJoinOrderParetoPlannerDiagnosticsDoNotChangePlan verifies that enabling
// frontier diagnostics is observational: it must not alter the chosen plan.
func TestJoinOrderParetoPlannerDiagnosticsDoNotChangePlan(t *testing.T) {
	for _, fixture := range []struct {
		name string
		count int
		dense bool
	}{
		{name: "small_sparse", count: 6},
		{name: "medium_dense", count: 8, dense: true},
		{name: "large_sparse", count: 10},
		{name: "large_dense", count: 12, dense: true},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			relations, predicates := makeJoinOrderParetoPlannerWorkload(fixture.count, fixture.dense)
			plain, err := OptimizeInnerJoinOrder(relations, predicates)
			if err != nil {
				t.Fatalf("optimize without diagnostics: %v", err)
			}
			diagnostics := new(joinOrderFrontierDiagnostics)
			observed, err := optimizeInnerJoinOrderWithFrontierDiagnostics(relations, predicates, nil, 0, diagnostics)
			if err != nil {
				t.Fatalf("optimize with diagnostics: %v", err)
			}
			if !reflect.DeepEqual(observed, plain) {
				t.Fatalf("diagnostics changed the plan: with=%#v without=%#v", observed, plain)
			}
			if diagnostics.ParetoPrunedCandidates < 0 || diagnostics.PeakCandidates < 0 {
				t.Fatalf("diagnostics contain negative counters: %+v", diagnostics)
			}
		})
	}
}

// BenchmarkJoinOrderParetoDiagnosticsOverhead compares the public optimizer
// path with the same real planner path instrumented for frontier diagnostics.
// Workload construction is outside the timed region.
func BenchmarkJoinOrderParetoDiagnosticsOverhead(b *testing.B) {
	for _, relationCount := range []int{6, 8, 10, 12} {
		for _, dense := range []bool{false, true} {
			name := fmt.Sprintf("relations_%02d/dense_%t", relationCount, dense)
			relations, predicates := makeJoinOrderParetoPlannerWorkload(relationCount, dense)
			b.Run(name+"/without_diagnostics", func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					plan, err := OptimizeInnerJoinOrder(relations, predicates)
					if err != nil {
						b.Fatal(err)
					}
					if len(plan.RelationOrder) != relationCount {
						b.Fatalf("plan has %d relations, want %d", len(plan.RelationOrder), relationCount)
					}
				}
			})
			b.Run(name+"/with_diagnostics", func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					diagnostics := new(joinOrderFrontierDiagnostics)
					plan, err := optimizeInnerJoinOrderWithFrontierDiagnostics(relations, predicates, nil, 0, diagnostics)
					if err != nil {
						b.Fatal(err)
					}
					if len(plan.RelationOrder) != relationCount {
						b.Fatalf("plan has %d relations, want %d", len(plan.RelationOrder), relationCount)
					}
				}
			})
		}
	}
}

