package runtime

import "testing"

// bruteForceUniqueKeyJoinRows is an independent reference evaluator for the
// deliberately restricted fixture below: every relation has unique integer
// keys [0, rowCount), and every edge is an equality on that key. The exact
// result cardinality of any connected prefix is therefore the size of the
// intersection of those key domains, i.e. their minimum row count.
func bruteForceUniqueKeyJoinRows(rowCounts []uint64, order []int) []uint64 {
	if len(order) < 2 {
		return nil
	}
	minimum := rowCounts[order[0]]
	rows := make([]uint64, 0, len(order)-1)
	for _, relation := range order[1:] {
		if rowCounts[relation] < minimum {
			minimum = rowCounts[relation]
		}
		rows = append(rows, minimum)
	}
	return rows
}

func TestOptimizeInnerJoinOrderMatchesExhaustiveUniqueKeyOracle(t *testing.T) {
	rowCounts := []uint64{17, 11, 7, 5, 3}
	relations := make([]JoinOrderRelation, len(rowCounts))
	predicates := make([]JoinOrderPredicate, 0, len(rowCounts)-1)
	for i, rows := range rowCounts {
		relations[i] = JoinOrderRelation{
			Name: "r" + string(rune('a'+i)),
			Rows: rows,
			DistinctKeys: map[string]uint64{"k": rows},
		}
		if i > 0 {
			predicates = append(predicates, JoinOrderPredicate{
				LeftRelation: i - 1, RightRelation: i, LeftKey: "k", RightKey: "k",
			})
		}
	}

	plan, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil {
		t.Fatal(err)
	}
	wantRows := bruteForceUniqueKeyJoinRows(rowCounts, plan.RelationOrder)
	if len(plan.EstimatedRowsAfterStep) != len(wantRows) {
		t.Fatalf("estimated steps=%d, oracle steps=%d; plan=%+v",
			len(plan.EstimatedRowsAfterStep), len(wantRows), plan)
	}
	for i := range wantRows {
		if plan.EstimatedRowsAfterStep[i] != wantRows[i] {
			t.Fatalf("step %d estimated rows=%d, exact oracle=%d; order=%v",
				i, plan.EstimatedRowsAfterStep[i], wantRows[i], plan.RelationOrder)
		}
		if plan.EstimatedJoinKeyDistinctAfterStep[i] != wantRows[i] {
			t.Fatalf("step %d propagated key NDV=%d, exact oracle=%d; order=%v",
				i, plan.EstimatedJoinKeyDistinctAfterStep[i], wantRows[i], plan.RelationOrder)
		}
	}

	// Independently recompute the optimizer's documented work objective from
	// the chosen order and exact intermediate cardinalities.
	var wantWork uint64
	currentRows := rowCounts[plan.RelationOrder[0]]
	for i, relation := range plan.RelationOrder[1:] {
		wantWork += currentRows * rowCounts[relation]
		wantWork += wantRows[i]
		currentRows = wantRows[i]
	}
	if plan.EstimatedWork != wantWork {
		t.Fatalf("estimated work=%d, oracle work=%d; order=%v",
			plan.EstimatedWork, wantWork, plan.RelationOrder)
	}
}
