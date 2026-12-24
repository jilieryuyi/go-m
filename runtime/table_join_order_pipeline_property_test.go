package runtime

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// TestBuildInnerJoinPipelineGeneratedPermutationEquivalence executes every
// order of a three-relation cyclic equality graph. Duplicate keys deliberately
// create a many-to-many match so the comparison checks bag multiplicity, not
// merely set membership.
func TestBuildInnerJoinPipelineGeneratedPermutationEquivalence(t *testing.T) {
	makeTable := func(columns []string, rows [][]int64) *Table {
		t.Helper()
		schema := make([]TableColumn, len(columns))
		values := make([]Value, len(rows))
		for i, name := range columns {
			schema[i] = TableColumn{Name: name}
		}
		for rowIndex, row := range rows {
			if len(row) != len(columns) {
				t.Fatalf("row %d has %d values for %d columns", rowIndex, len(row), len(columns))
			}
			fields := make([]RecordField, len(columns))
			for columnIndex, name := range columns {
				fields[columnIndex] = RecordField{Name: name, Value: NumberFromInt64(row[columnIndex])}
			}
			value, err := RecordValue(fields...)
			if err != nil {
				t.Fatal(err)
			}
			values[rowIndex] = value
		}
		table, err := NewTable(schema, values)
		if err != nil {
			t.Fatal(err)
		}
		return table
	}

	tables := []*Table{
		makeTable([]string{"a_b", "a_c"}, [][]int64{{1, 10}, {1, 10}, {2, 20}, {3, 30}}),
		makeTable([]string{"b_a", "b_c"}, [][]int64{{1, 10}, {1, 10}, {2, 99}, {3, 30}, {4, 40}}),
		makeTable([]string{"c_a", "c_b"}, [][]int64{{10, 10}, {10, 10}, {20, 2}, {30, 30}, {40, 4}}),
	}
	relations := []JoinOrderRelation{{Name: "A"}, {Name: "B"}, {Name: "C"}}
	predicates := []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "a_b", RightKey: "b_a"},
		{LeftRelation: 0, RightRelation: 2, LeftKey: "a_c", RightKey: "c_a"},
		{LeftRelation: 1, RightRelation: 2, LeftKey: "b_c", RightKey: "c_b"},
	}

	order := []int{0, 1, 2}
	var expected [][]string
	var joinPipelineSnapshots []TableExecutionStatsSnapshot
	var orderMismatches []string
	permutations := 0
	var visit func(int)
	visit = func(position int) {
		if position == len(order) {
			permutations++
			selectedOrder := append([]int(nil), order...)
			pipeline, err := BuildInnerJoinPipeline(tables, relations, predicates,
				JoinOrderPlan{RelationOrder: selectedOrder})
			if err != nil {
				t.Fatalf("order %v: %v", selectedOrder, err)
			}
			iterator, stats, err := pipeline.IterateWithBuiltJoinPlanStats(JoinOrderPlan{RelationOrder: selectedOrder})
			if err != nil {
				t.Fatalf("order %v iterate: %v", selectedOrder, err)
			}
			var actual [][]string
			for {
				row, ok, nextErr := iterator.Next(NewEvaluationContext())
				if nextErr != nil {
					t.Fatalf("order %v next: %v", selectedOrder, nextErr)
				}
				if !ok {
					break
				}
				fields, fieldsErr := row.FieldsWithContext(NewEvaluationContext())
				if fieldsErr != nil {
					t.Fatalf("order %v fields: %v", selectedOrder, fieldsErr)
				}
				values := make([]string, len(fields))
				for i, field := range fields {
					values[i] = field.Name + "=" + field.Value.String()
				}
				sort.Strings(values)
				actual = append(actual, values)
			}
			if err := iterator.Close(); err != nil {
				t.Fatalf("order %v close: %v", selectedOrder, err)
			}
			joinPipelineSnapshots = append(joinPipelineSnapshots, stats.Snapshot())
			sort.Slice(actual, func(i, j int) bool {
				return strings.Join(actual[i], "|") < strings.Join(actual[j], "|")
			})
			if permutations == 1 {
				expected = actual
			} else if !reflect.DeepEqual(expected, actual) {
				orderMismatches = append(orderMismatches, fmt.Sprintf("order %v: want %v, got %v", selectedOrder, expected, actual))
			}
			return
		}
		for i := position; i < len(order); i++ {
			order[position], order[i] = order[i], order[position]
			visit(position + 1)
			order[position], order[i] = order[i], order[position]
		}
	}
	visit(0)

	if permutations != 6 {
		t.Fatalf("executed %d relation orders, want 6", permutations)
	}
	if len(orderMismatches) > 0 {
		t.Fatalf("Join bag results differed by relation order: %v; per-order execution snapshots = %+v", orderMismatches, joinPipelineSnapshots)
	}
	if len(expected) != 9 {
		t.Fatalf("result multiplicity = %d rows, want 9 (8 duplicate-key matches plus 1 distinct match); per-order execution snapshots = %+v", len(expected), joinPipelineSnapshots)
	}
}


// Composite equality keys must keep their component order when the newly
// joined relation is the predicate's left endpoint. Exercise every relation
// order so both key-side orientations are used at each accumulated join.
func TestBuildInnerJoinPipelineCompositeKeysAcrossAllOrders(t *testing.T) {
	makeTable := func(columns []string, rows [][]int64) *Table {
		t.Helper()
		schema := make([]TableColumn, len(columns))
		values := make([]Value, len(rows))
		for i, name := range columns {
			schema[i] = TableColumn{Name: name}
		}
		for rowIndex, row := range rows {
			if len(row) != len(columns) {
				t.Fatalf("row %d has %d values for %d columns", rowIndex, len(row), len(columns))
			}
			fields := make([]RecordField, len(columns))
			for columnIndex, name := range columns {
				fields[columnIndex] = RecordField{Name: name, Value: NumberFromInt64(row[columnIndex])}
			}
			value, err := RecordValue(fields...)
			if err != nil {
				t.Fatal(err)
			}
			values[rowIndex] = value
		}
		table, err := NewTable(schema, values)
		if err != nil {
			t.Fatal(err)
		}
		return table
	}

	tables := []*Table{
		makeTable([]string{"a_b1", "a_b2", "a_c1", "a_c2"}, [][]int64{
			{1, 10, 5, 50},
			{1, 20, 5, 60},
			{2, 10, 6, 50},
		}),
		makeTable([]string{"b_a1", "b_a2", "b_c1", "b_c2"}, [][]int64{
			{1, 10, 7, 70},
			{1, 20, 7, 80},
			{2, 10, 8, 70},
		}),
		makeTable([]string{"c_a1", "c_a2", "c_b1", "c_b2"}, [][]int64{
			{5, 50, 7, 70},
			{5, 60, 7, 80},
			{6, 50, 8, 70},
		}),
	}
	relations := []JoinOrderRelation{{Name: "A"}, {Name: "B"}, {Name: "C"}}
	predicates := []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKeys: []string{"a_b1", "a_b2"}, RightKeys: []string{"b_a1", "b_a2"}},
		{LeftRelation: 0, RightRelation: 2, LeftKeys: []string{"a_c1", "a_c2"}, RightKeys: []string{"c_a1", "c_a2"}},
		{LeftRelation: 1, RightRelation: 2, LeftKeys: []string{"b_c1", "b_c2"}, RightKeys: []string{"c_b1", "c_b2"}},
	}
	orders := [][]int{
		{0, 1, 2}, {0, 2, 1}, {1, 0, 2},
		{1, 2, 0}, {2, 0, 1}, {2, 1, 0},
	}

	var expected [][]string
	for orderIndex, order := range orders {
		pipeline, err := BuildInnerJoinPipeline(tables, relations, predicates,
			JoinOrderPlan{RelationOrder: order})
		if err != nil {
			t.Fatalf("order %v: %v", order, err)
		}
		iterator, err := pipeline.Iterate()
		if err != nil {
			t.Fatalf("order %v iterate: %v", order, err)
		}
		var actual [][]string
		for {
			row, ok, nextErr := iterator.Next(NewEvaluationContext())
			if nextErr != nil {
				t.Fatalf("order %v next: %v", order, nextErr)
			}
			if !ok {
				break
			}
			fields, fieldsErr := row.FieldsWithContext(NewEvaluationContext())
			if fieldsErr != nil {
				t.Fatalf("order %v fields: %v", order, fieldsErr)
			}
			values := make([]string, len(fields))
			for i, field := range fields {
				values[i] = field.Name + "=" + field.Value.String()
			}
			sort.Strings(values)
			actual = append(actual, values)
		}
		if err := iterator.Close(); err != nil {
			t.Fatalf("order %v close: %v", order, err)
		}
		sort.Slice(actual, func(i, j int) bool {
			return strings.Join(actual[i], "|") < strings.Join(actual[j], "|")
		})
		if orderIndex == 0 {
			expected = actual
		} else if !reflect.DeepEqual(expected, actual) {
			t.Fatalf("order %v changed composite-key Join result:\nwant %v\ngot  %v", order, expected, actual)
		}
	}
	if len(expected) != 3 {
		t.Fatalf("composite-key result rows = %d, want 3: %v", len(expected), expected)
	}
}
