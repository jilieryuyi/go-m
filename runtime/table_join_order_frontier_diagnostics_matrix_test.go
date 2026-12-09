package runtime

import (
	"fmt"
	"reflect"
	"testing"
)

// TestJoinOrderFrontierCapacityDiagnosticsMatrix checks that changing the
// search budget changes only the bounded search process, not report integrity:
// every run must return a complete deterministic plan, remain consistent with
// the exhaustive cost lower bound, and expose internally consistent counters.
func TestJoinOrderFrontierCapacityDiagnosticsMatrix(t *testing.T) {
	const relationCount = 6
	relations := make([]JoinOrderRelation, relationCount)
	for i := range relations {
		relations[i] = JoinOrderRelation{
			Name: fmt.Sprintf("budget_r%d", i),
			Rows: uint64(500 + i*173),
			DistinctKeys: make(map[string]uint64),
			MaxKeyFrequency: make(map[string]uint64),
		}
	}
	edges := [][2]int{{0, 1}, {1, 2}, {2, 3}, {3, 4}, {4, 5}, {0, 2}, {1, 4}, {0, 5}, {2, 5}}
	predicates := make([]JoinOrderPredicate, 0, len(edges))
	for edgeIndex, edge := range edges {
		key := fmt.Sprintf("budget_edge_%d", edgeIndex)
		relations[edge[0]].DistinctKeys[key] = uint64(13 + edgeIndex*3)
		relations[edge[1]].DistinctKeys[key] = uint64(17 + edgeIndex*2)
		relations[edge[0]].MaxKeyFrequency[key] = uint64(2 + edgeIndex)
		relations[edge[1]].MaxKeyFrequency[key] = uint64(3 + edgeIndex)
		predicates = append(predicates, JoinOrderPredicate{
			LeftRelation: edge[0], RightRelation: edge[1], LeftKey: key, RightKey: key,
		})
	}

	oracle, completeOrders, _, _ := exhaustiveJoinOrderOracle(relations, predicates)
	if len(oracle.order) != relationCount || completeOrders == 0 {
		t.Fatalf("incomplete exhaustive oracle: order=%v complete=%d", oracle.order, completeOrders)
	}

	for _, capacity := range []int{1, 2, 4, 8, 16, 32, 64} {
		t.Run(fmt.Sprintf("capacity_%03d", capacity), func(t *testing.T) {
			var diagnostics joinOrderFrontierDiagnostics
			plan, err := optimizeInnerJoinOrderWithFrontierDiagnostics(
				relations, predicates, nil, capacity, &diagnostics,
			)
			if err != nil {
				t.Fatalf("optimize at capacity %d: %v", capacity, err)
			}
			if len(plan.RelationOrder) != relationCount {
				t.Fatalf("capacity %d returned incomplete plan: %v", capacity, plan.RelationOrder)
			}
			if plan.EstimatedWork < oracle.work {
				t.Fatalf("capacity %d work %d is below oracle lower bound %d",
					capacity, plan.EstimatedWork, oracle.work)
			}
			if diagnostics.PeakCandidates < 0 ||
				diagnostics.CandidatesBeforeRetention < diagnostics.CandidatesAfterRetention ||
				diagnostics.CapacityLimitedEvents < 0 ||
				diagnostics.CapacityLimitedEvents > len(diagnostics.RetentionEvents) {
				t.Fatalf("capacity %d has inconsistent diagnostics: %+v", capacity, diagnostics)
			}
			for eventIndex, event := range diagnostics.RetentionEvents {
				if event.CandidateCount < event.FinalBudget ||
					event.CapacityTruncatedCandidates != event.CandidateCount-event.FinalBudget {
					t.Fatalf("capacity %d retention event %d has inconsistent truncation accounting: %+v",
						capacity, eventIndex, event)
				}
			}

			repeated, err := optimizeInnerJoinOrderWithFrontierDiagnostics(
				relations, predicates, nil, capacity, new(joinOrderFrontierDiagnostics),
			)
			if err != nil {
				t.Fatalf("repeat optimize at capacity %d: %v", capacity, err)
			}
			if !reflect.DeepEqual(plan, repeated) {
				t.Fatalf("capacity %d changed plan on repeat: first=%+v repeat=%+v", capacity, plan, repeated)
			}

			// The public explain surface must describe the same bounded plan and
			// preserve the optimizer's exact accounting for this capacity.
			explainedPlan, report, err := OptimizeInnerJoinOrderWithFrontierExplain(
				relations, predicates, nil, capacity,
			)
			if err != nil {
				t.Fatalf("explain at capacity %d: %v", capacity, err)
			}
			if !reflect.DeepEqual(plan, explainedPlan) {
				t.Fatalf("capacity %d explain changed selected plan", capacity)
			}
			if report.RetentionEvents != len(report.Decisions) ||
				report.CapacityLimitedEvents != diagnostics.CapacityLimitedEvents ||
				report.PeakCandidates != diagnostics.PeakCandidates ||
				report.CandidatesBeforeRetention != diagnostics.CandidatesBeforeRetention ||
				report.CandidatesAfterRetention != diagnostics.CandidatesAfterRetention {
				t.Fatalf("capacity %d explain counters diverge: diagnostics=%+v report=%+v",
					capacity, diagnostics, report)
			}
			if err := ValidateJoinOrderFrontierExplainReport(report, relations, predicates); err != nil {
				t.Fatalf("capacity %d produced invalid explain report: %v", capacity, err)
			}
			t.Logf("capacity=%d oracle_work=%d optimizer_work=%d regret=%d peak=%d retention_events=%d truncated_events=%d before=%d after=%d",
				capacity, oracle.work, plan.EstimatedWork, plan.EstimatedWork-oracle.work,
				diagnostics.PeakCandidates, len(diagnostics.RetentionEvents),
				diagnostics.CapacityLimitedEvents, diagnostics.CandidatesBeforeRetention,
				diagnostics.CandidatesAfterRetention)
		})
	}
}
