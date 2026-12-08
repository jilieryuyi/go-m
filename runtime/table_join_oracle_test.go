package runtime

import "testing"

// bruteForceUniqueKeyJoinRows is an independent reference evaluator for the
// deliberately restricted fixture below: every relation has unique integer
// keys [0, rowCount), and every edge is an equality on that key. The exact
// result cardinality of any connected prefix is therefore the size of the
// intersection of those key domains, i.e. their minimum row count.
func bruteForceUniqueKeyJoinRows(rowCounts []uint64, order []int) []uint64 {
	if len(order) < 2 { return nil }
	minimum := rowCounts[order[0]]
	rows := make([]uint64, 0, len(order)-1)
	for _, relation := range order[1:] {
		if rowCounts[relation] < minimum { minimum = rowCounts[relation] }
		rows = append(rows, minimum)
	}
	return rows
}

func TestOptimizeInnerJoinOrderMatchesExhaustiveUniqueKeyOracle(t *testing.T) {
	rowCounts := []uint64{17, 11, 7, 5, 3}
	relations := make([]JoinOrderRelation, len(rowCounts))
	predicates := make([]JoinOrderPredicate, 0, len(rowCounts)-1)
	for i, rows := range rowCounts {
		relations[i] = JoinOrderRelation{Name: "r" + string(rune('a'+i)), Rows: rows,
			DistinctKeys: map[string]uint64{"k": rows}}
		if i > 0 {
			predicates = append(predicates, JoinOrderPredicate{
				LeftRelation: i - 1, RightRelation: i, LeftKey: "k", RightKey: "k",
			})
		}
	}
	plan, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil { t.Fatal(err) }
	wantRows := bruteForceUniqueKeyJoinRows(rowCounts, plan.RelationOrder)
	if len(plan.EstimatedRowsAfterStep) != len(wantRows) {
		t.Fatalf("estimated steps=%d, oracle steps=%d; plan=%+v", len(plan.EstimatedRowsAfterStep), len(wantRows), plan)
	}
	for i := range wantRows {
		if plan.EstimatedRowsAfterStep[i] != wantRows[i] {
			t.Fatalf("step %d estimated rows=%d, exact oracle=%d; order=%v", i, plan.EstimatedRowsAfterStep[i], wantRows[i], plan.RelationOrder)
		}
		if plan.EstimatedJoinKeyDistinctAfterStep[i] != wantRows[i] {
			t.Fatalf("step %d propagated key NDV=%d, exact oracle=%d; order=%v", i, plan.EstimatedJoinKeyDistinctAfterStep[i], wantRows[i], plan.RelationOrder)
		}
	}
	var wantWork uint64
	currentRows := rowCounts[plan.RelationOrder[0]]
	for i, relation := range plan.RelationOrder[1:] {
		wantWork += currentRows * rowCounts[relation]
		wantWork += wantRows[i]
		currentRows = wantRows[i]
	}
	if plan.EstimatedWork != wantWork {
		t.Fatalf("estimated work=%d, oracle work=%d; order=%v", plan.EstimatedWork, wantWork, plan.RelationOrder)
	}
}

// exactJoinCardinalityFromFrequencies independently counts duplicate-key
// matches without consulting the runtime hash index or cardinality estimator.
func exactJoinCardinalityFromFrequencies(left, right map[int64]uint64) uint64 {
	var rows uint64
	for key, leftFrequency := range left { rows += leftFrequency * right[key] }
	return rows
}

func frequencyMapForJoinOracle(keys []int64) map[int64]uint64 {
	frequencies := make(map[int64]uint64)
	for _, key := range keys { frequencies[key]++ }
	return frequencies
}

func tableForJoinOracle(t *testing.T, column string, keys []int64) *Table {
	t.Helper()
	records := make([]Value, len(keys))
	for i, key := range keys {
		records[i] = mustRecord(t, RecordField{Name: column, Value: NumberFromInt64(key)})
	}
	table, err := TableFromRecords(records)
	if err != nil { t.Fatal(err) }
	return table
}

func TestTableJoinMatchesDuplicateKeyFrequencyOracle(t *testing.T) {
	tests := []struct { name string; left, right []int64 }{
		{name: "many-to-many duplicates", left: []int64{1, 1, 1, 2, 2, 4}, right: []int64{1, 1, 2, 2, 2, 3}},
		{name: "heavy hitter and long tail", left: []int64{7, 7, 7, 7, 7, 8, 9, 10}, right: []int64{7, 7, 7, 8, 8, 11}},
		{name: "disjoint key domains", left: []int64{1, 1, 2, 3}, right: []int64{4, 4, 5}},
		{name: "one-sided duplicates", left: []int64{1, 2, 3, 4}, right: []int64{2, 2, 2, 4, 4}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			leftFrequencies := frequencyMapForJoinOracle(test.left)
			rightFrequencies := frequencyMapForJoinOracle(test.right)
			want := exactJoinCardinalityFromFrequencies(leftFrequencies, rightFrequencies)
			left := tableForJoinOracle(t, "left_key", test.left)
			right := tableForJoinOracle(t, "right_key", test.right)
			joined, err := left.Join(NewEvaluationContext(), right, []string{"left_key"}, []string{"right_key"}, JoinKindInner)
			if err != nil { t.Fatal(err) }
			if got := uint64(joined.RowCount()); got != want {
				t.Fatalf("join rows=%d, frequency oracle=%d; left=%v right=%v", got, want, test.left, test.right)
			}
			gotFrequencies := make(map[int64]uint64)
			for _, row := range joined.rows {
				value, found := row.Field("left_key")
				if !found { t.Fatal("joined row lost its left join key") }
				number, ok := value.Number()
				if !ok { t.Fatalf("joined key has non-number type: %v", value) }
				floating, err := number.Float64()
				if err != nil { t.Fatal(err) }
				gotFrequencies[int64(floating)]++
			}
			for key, leftFrequency := range leftFrequencies {
				wantForKey := leftFrequency * rightFrequencies[key]
				if gotFrequencies[key] != wantForKey {
					t.Errorf("key %d output multiplicity=%d, oracle=%d", key, gotFrequencies[key], wantForKey)
				}
			}
		})
	}
}


type joinOracleCompositeKey struct {
	region int64
	product int64
}

func compositeJoinOracleFrequencies(keys []joinOracleCompositeKey) map[joinOracleCompositeKey]uint64 {
	frequencies := make(map[joinOracleCompositeKey]uint64)
	for _, key := range keys {
		frequencies[key]++
	}
	return frequencies
}

func exactCompositeJoinOracleRows(left, right []joinOracleCompositeKey) uint64 {
	leftFrequencies := compositeJoinOracleFrequencies(left)
	rightFrequencies := compositeJoinOracleFrequencies(right)
	var rows uint64
	for key, frequency := range leftFrequencies {
		rows += frequency * rightFrequencies[key]
	}
	return rows
}

func compositeJoinOracleTable(t *testing.T, regionColumn, productColumn string, keys []joinOracleCompositeKey) *Table {
	t.Helper()
	records := make([]Value, len(keys))
	for i, key := range keys {
		records[i] = mustRecord(t,
			RecordField{Name: regionColumn, Value: NumberFromInt64(key.region)},
			RecordField{Name: productColumn, Value: NumberFromInt64(key.product)},
		)
	}
	table, err := TableFromRecords(records)
	if err != nil {
		t.Fatal(err)
	}
	return table
}

func TestTableJoinMatchesCompositeKeyFrequencyOracle(t *testing.T) {
	tests := []struct {
		name string
		left, right []joinOracleCompositeKey
	}{
		{
			name: "correlated composite frequencies",
			left: []joinOracleCompositeKey{{1, 10}, {1, 10}, {1, 20}, {2, 10}, {2, 10}, {2, 10}},
			right: []joinOracleCompositeKey{{1, 10}, {1, 10}, {1, 20}, {2, 10}, {3, 30}},
		},
		{
			name: "same marginal counts different joint distribution",
			left: []joinOracleCompositeKey{{1, 10}, {1, 20}, {2, 10}, {2, 20}},
			right: []joinOracleCompositeKey{{1, 20}, {1, 20}, {2, 10}, {2, 10}},
		},
		{
			name: "hot composite key",
			left: []joinOracleCompositeKey{{7, 99}, {7, 99}, {7, 99}, {7, 99}, {8, 99}},
			right: []joinOracleCompositeKey{{7, 99}, {7, 99}, {9, 99}},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			want := exactCompositeJoinOracleRows(test.left, test.right)
			left := compositeJoinOracleTable(t, "left_region", "left_product", test.left)
			right := compositeJoinOracleTable(t, "right_region", "right_product", test.right)
			joined, err := left.Join(NewEvaluationContext(), right,
				[]string{"left_region", "left_product"},
				[]string{"right_region", "right_product"}, JoinKindInner)
			if err != nil {
				t.Fatal(err)
			}
			if got := uint64(joined.RowCount()); got != want {
				t.Fatalf("composite join rows=%d, frequency oracle=%d; left=%v right=%v",
					got, want, test.left, test.right)
			}
		})
	}
}


func joinOracleKeysFromTable(t *testing.T, table *Table, column string) []int64 {
	t.Helper()
	keys := make([]int64, 0, table.RowCount())
	for _, row := range table.rows {
		value, found := row.Field(column)
		if !found {
			t.Fatalf("joined table lost key column %q", column)
		}
		number, ok := value.Number()
		if !ok {
			t.Fatalf("join key %q is not numeric: %v", column, value)
		}
		floating, err := number.Float64()
		if err != nil {
			t.Fatal(err)
		}
		keys = append(keys, int64(floating))
	}
	return keys
}

func TestMultiStageTableJoinMatchesFrequencyOracleAtEveryStage(t *testing.T) {
	// Each stage is checked independently. The oracle carries the exact
	// multiplicity produced by the preceding stage into the next stage.
	fixtures := []struct {
		name string
		relations [][]int64
	}{
		{
			name: "three relations with a hot key",
			relations: [][]int64{
				{1, 1, 1, 2, 3, 4},
				{1, 1, 2, 2, 2, 5},
				{1, 1, 1, 2, 6},
			},
		},
		{
			name: "four relations with sparse overlap",
			relations: [][]int64{
				{1, 1, 2, 3, 4, 4},
				{1, 2, 2, 4, 5},
				{1, 1, 2, 4, 4},
				{1, 2, 2, 2, 4, 7},
			},
		},
	}
	for _, fixture := range fixtures {
		t.Run(fixture.name, func(t *testing.T) {
			tables := make([]*Table, len(fixture.relations))
			frequencies := make([]map[int64]uint64, len(fixture.relations))
			for i, keys := range fixture.relations {
				tables[i] = tableForJoinOracle(t, string(rune('a'+i))+"_key", keys)
				frequencies[i] = frequencyMapForJoinOracle(keys)
			}
			current := tables[0]
			currentFrequencies := frequencies[0]
			currentKeyColumn := "a_key"
			for stage := 1; stage < len(tables); stage++ {
				nextKeyColumn := string(rune('a'+stage)) + "_key"
				wantRows := exactJoinCardinalityFromFrequencies(currentFrequencies, frequencies[stage])
				joined, err := current.Join(NewEvaluationContext(), tables[stage],
					[]string{currentKeyColumn}, []string{nextKeyColumn}, JoinKindInner)
				if err != nil {
					t.Fatalf("stage %d join: %v", stage, err)
				}
				if got := uint64(joined.RowCount()); got != wantRows {
					t.Fatalf("stage %d rows=%d, oracle=%d", stage, got, wantRows)
				}
				outputKeys := joinOracleKeysFromTable(t, joined, currentKeyColumn)
				outputFrequencies := frequencyMapForJoinOracle(outputKeys)
				for key, leftFrequency := range currentFrequencies {
					wantForKey := leftFrequency * frequencies[stage][key]
					if outputFrequencies[key] != wantForKey {
						t.Fatalf("stage %d key %d frequency=%d, oracle=%d",
							stage, key, outputFrequencies[key], wantForKey)
					}
				}
				current, currentFrequencies = joined, outputFrequencies
			}
		})
	}
}


func TestMultiStageJoinFinalCardinalityIsInvariantAcrossAllOrders(t *testing.T) {
	relations := [][]int64{
		{1, 1, 1, 2, 3, 4},
		{1, 1, 2, 2, 2, 5},
		{1, 1, 1, 2, 6},
		{1, 2, 2, 2, 4, 7},
	}
	tables := make([]*Table, len(relations))
	frequencies := make([]map[int64]uint64, len(relations))
	for i, keys := range relations {
		column := string(rune('a'+i)) + "_key"
		tables[i] = tableForJoinOracle(t, column, keys)
		frequencies[i] = frequencyMapForJoinOracle(keys)
	}

	var orders [][]int
	var generate func([]int, []bool)
	generate = func(prefix []int, used []bool) {
		if len(prefix) == len(relations) {
			orders = append(orders, append([]int(nil), prefix...))
			return
		}
		for relation := range relations {
			if used[relation] {
				continue
			}
			used[relation] = true
			generate(append(prefix, relation), used)
			used[relation] = false
		}
	}
	generate(nil, make([]bool, len(relations)))

	var expectedFinal uint64
	for orderIndex, order := range orders {
		current := tables[order[0]]
		currentFrequencies := frequencies[order[0]]
		currentKeyColumn := string(rune('a'+order[0])) + "_key"
		for stage, relation := range order[1:] {
			nextKeyColumn := string(rune('a'+relation)) + "_key"
			wantRows := exactJoinCardinalityFromFrequencies(currentFrequencies, frequencies[relation])
			joined, err := current.Join(NewEvaluationContext(), tables[relation],
				[]string{currentKeyColumn}, []string{nextKeyColumn}, JoinKindInner)
			if err != nil {
				t.Fatalf("order %v stage %d: %v", order, stage, err)
			}
			if got := uint64(joined.RowCount()); got != wantRows {
				t.Fatalf("order %v stage %d rows=%d, oracle=%d", order, stage, got, wantRows)
			}
			outputKeys := joinOracleKeysFromTable(t, joined, currentKeyColumn)
			currentFrequencies = frequencyMapForJoinOracle(outputKeys)
			current = joined
		}
		finalRows := uint64(current.RowCount())
		if orderIndex == 0 {
			expectedFinal = finalRows
		} else if finalRows != expectedFinal {
			t.Fatalf("order %v final rows=%d, first order final rows=%d", order, finalRows, expectedFinal)
		}
	}
	if len(orders) != 24 {
		t.Fatalf("generated %d relation orders, want 24", len(orders))
	}
}
