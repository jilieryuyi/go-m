package runtime

import (
	"reflect"
	"testing"
)

// P10-878 compares both fused operator orders with their unfused iterator
// compositions when multiple predicates reject rows at different stages.
func TestFusedDistinctMultiPredicateDifferentialMatrix(t *testing.T) {
	input := make([]Value, 0, 48)
	for i := int64(1); i <= 48; i++ {
		input = append(input, retryTestRowWithKeep(i%13+1, i%5 != 0))
	}

	newPredicates := func() []Value {
		keep := retryTestFunction("multi-predicate-keep", func(args []Value) (Value, error) {
			value, found := args[0].Field("keep")
			if !found { return Value{}, ErrTypeMismatch }
			return value, nil
		})
		skipSelectedIDs := retryTestFunction("multi-predicate-skip-selected-ids", func(args []Value) (Value, error) {
			id, found := args[0].Field("id")
			if !found { return Value{}, ErrTypeMismatch }
			value := id.String()
			return LogicalValue(value != "3" && value != "7" && value != "11"), nil
		})
		return []Value{keep, skipSelectedIDs}
	}

	for _, order := range []string{"project-filter-distinct", "filter-project-distinct"} {
		t.Run(order, func(t *testing.T) {
			fusedPredicates := newPredicates()
			composedPredicates := newPredicates()
			var fused, composed TableRowIterator

			if order == "project-filter-distinct" {
				fused = &filterProjectDistinctTableIterator{
					inner: &sliceTableIterator{rows: append([]Value(nil), input...)},
					names: []string{"id", "keep"},
					predicates: fusedPredicates,
					indexes: []int{0, 0},
					distinct: distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{})},
				}
				projected := &transformTableIterator{
					inner: &sliceTableIterator{rows: append([]Value(nil), input...)},
					label: "Table.SelectColumns",
					transform: func(row Value, _ *EvaluationContext) (Value, error) {
						id, ok := row.Field("id")
						if !ok { return Value{}, ErrTypeMismatch }
						keep, ok := row.Field("keep")
						if !ok { return Value{}, ErrTypeMismatch }
						return RecordValue(RecordField{Name: "id", Value: id}, RecordField{Name: "keep", Value: keep})
					},
				}
				first := &filterTableIterator{inner: projected, predicate: composedPredicates[0]}
				second := &filterTableIterator{inner: first, predicate: composedPredicates[1]}
				composed = &distinctTableIterator{inner: second, keyNames: []string{"id"}, seen: make(map[string]struct{})}
			} else {
				fused = &filterThenProjectDistinctTableIterator{
					inner: &sliceTableIterator{rows: append([]Value(nil), input...)},
					predicates: fusedPredicates,
					indexes: []int{0, 0},
					names: []string{"id"},
					distinct: distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{})},
				}
				first := &filterTableIterator{inner: &sliceTableIterator{rows: append([]Value(nil), input...)}, predicate: composedPredicates[0]}
				second := &filterTableIterator{inner: first, predicate: composedPredicates[1]}
				projected := &transformTableIterator{
					inner: second,
					label: "Table.SelectColumns",
					transform: func(row Value, _ *EvaluationContext) (Value, error) {
						id, ok := row.Field("id")
						if !ok { return Value{}, ErrTypeMismatch }
						return RecordValue(RecordField{Name: "id", Value: id})
					},
				}
				composed = &distinctTableIterator{inner: projected, keyNames: []string{"id"}, seen: make(map[string]struct{})}
			}

			fusedRows := collectTableIteratorRows(t, fused)
			composedRows := collectTableIteratorRows(t, composed)
			if !reflect.DeepEqual(fusedRows, composedRows) {
				t.Fatalf("fused rows differ from composed rows: fused=%#v composed=%#v", fusedRows, composedRows)
			}
			if got, want := tableRowIDs(t, fusedRows), []string{"2", "4", "5", "8", "9", "10", "12", "13", "1", "6"}; !reflect.DeepEqual(got, want) {
				t.Fatalf("output ids=%v, want %v", got, want)
			}
		})
	}
}
