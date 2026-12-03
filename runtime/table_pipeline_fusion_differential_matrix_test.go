package runtime

import (
	"reflect"
	"testing"
)

// P7-188 expands the fused/composed differential fixture beyond a single
// duplicate pair. It protects first-occurrence order, rejected-row handling,
// and the fact that Distinct keys are evaluated against the projected shape.
func TestFusedFilterProjectDistinctDifferentialMatrix(t *testing.T) {
	input := []Value{
		retryTestRowWithKeep(3, true),
		retryTestRowWithKeep(1, false),
		retryTestRowWithKeep(3, true),
		retryTestRowWithKeep(2, true),
		retryTestRowWithKeep(1, true),
		retryTestRowWithKeep(2, true),
		retryTestRowWithKeep(4, false),
		retryTestRowWithKeep(5, true),
		retryTestRowWithKeep(3, true),
	}
	newPredicate := func(name string) Value {
		return retryTestFunction(name, func(args []Value) (Value, error) {
			keep, found := args[0].Field("keep")
			if !found {
				return Value{}, ErrTypeMismatch
			}
			return keep, nil
		})
	}

	t.Run("project-filter-distinct", func(t *testing.T) {
		predicate := newPredicate("matrix-projected-keep")
		fused := &filterProjectDistinctTableIterator{
			inner: &sliceTableIterator{rows: append([]Value(nil), input...)},
			names: []string{"id", "keep"},
			predicates: []Value{predicate},
			indexes: []int{0},
			distinct: distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{})},
		}
		fusedRows := collectTableIteratorRows(t, fused)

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
		composed := &distinctTableIterator{
			inner: &filterTableIterator{inner: projected, predicate: predicate},
			keyNames: []string{"id"},
			seen: make(map[string]struct{}),
		}
		composedRows := collectTableIteratorRows(t, composed)
		if !reflect.DeepEqual(fusedRows, composedRows) {
			t.Fatalf("fused rows differ from composed rows: fused=%#v composed=%#v", fusedRows, composedRows)
		}
		if got, want := tableRowIDs(t, fusedRows), []string{"3", "2", "1", "5"}; !reflect.DeepEqual(got, want) {
			t.Fatalf("first-occurrence ids=%v, want %v", got, want)
		}
	})

	t.Run("filter-project-distinct", func(t *testing.T) {
		predicate := newPredicate("matrix-source-keep")
		fused := &filterThenProjectDistinctTableIterator{
			inner: &sliceTableIterator{rows: append([]Value(nil), input...)},
			predicates: []Value{predicate},
			indexes: []int{0},
			names: []string{"id"},
			distinct: distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{})},
		}
		fusedRows := collectTableIteratorRows(t, fused)

		filtered := &filterTableIterator{
			inner: &sliceTableIterator{rows: append([]Value(nil), input...)},
			predicate: predicate,
		}
		projected := &transformTableIterator{
			inner: filtered,
			label: "Table.SelectColumns",
			transform: func(row Value, _ *EvaluationContext) (Value, error) {
				id, ok := row.Field("id")
				if !ok { return Value{}, ErrTypeMismatch }
				return RecordValue(RecordField{Name: "id", Value: id})
			},
		}
		composed := &distinctTableIterator{inner: projected, keyNames: []string{"id"}, seen: make(map[string]struct{})}
		composedRows := collectTableIteratorRows(t, composed)
		if !reflect.DeepEqual(fusedRows, composedRows) {
			t.Fatalf("fused rows differ from composed rows: fused=%#v composed=%#v", fusedRows, composedRows)
		}
		if got, want := tableRowIDs(t, fusedRows), []string{"3", "2", "1", "5"}; !reflect.DeepEqual(got, want) {
			t.Fatalf("first-occurrence ids=%v, want %v", got, want)
		}
	})
}
