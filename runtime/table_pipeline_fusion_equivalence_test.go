package runtime

import (
	"reflect"
	"testing"
)

func collectTableIteratorRows(t *testing.T, iterator TableRowIterator) []Value {
	t.Helper()
	defer iterator.Close()
	rows := make([]Value, 0)
	for {
		row, ok, err := iterator.Next(NewEvaluationContext())
		if err != nil {
			t.Fatalf("Next: %v", err)
		}
		if !ok {
			return rows
		}
		rows = append(rows, row)
	}
}

func tableRowIDs(t *testing.T, rows []Value) []string {
	t.Helper()
	ids := make([]string, len(rows))
	for i, row := range rows {
		value, found := row.Field("id")
		if !found {
			t.Fatalf("row %d has no id field", i)
		}
		ids[i] = value.String()
	}
	return ids
}

func TestProjectFilterDistinctFusionMatchesComposedIterators(t *testing.T) {
	input := []Value{
		retryTestRowWithKeep(1, true),
		retryTestRowWithKeep(1, true),
		retryTestRowWithKeep(2, false),
		retryTestRowWithKeep(3, true),
	}
	predicate := retryTestFunction("keep-projected-row", func(args []Value) (Value, error) {
		keep, found := args[0].Field("keep")
		if !found {
			return Value{}, ErrTypeMismatch
		}
		return keep, nil
	})

	fused := &filterProjectDistinctTableIterator{
		inner:      &sliceTableIterator{rows: append([]Value(nil), input...)},
		names:      []string{"id", "keep"},
		predicates: []Value{predicate},
		indexes:    []int{0},
		distinct:   distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{})},
	}
	fusedRows := collectTableIteratorRows(t, fused)

	project := &transformTableIterator{
		inner: &sliceTableIterator{rows: append([]Value(nil), input...)},
		label: "Table.SelectColumns",
		transform: func(row Value, context *EvaluationContext) (Value, error) {
			id, ok := row.Field("id")
			if !ok {
				return Value{}, ErrTypeMismatch
			}
			keep, ok := row.Field("keep")
			if !ok {
				return Value{}, ErrTypeMismatch
			}
			return RecordValue(RecordField{Name: "id", Value: id}, RecordField{Name: "keep", Value: keep})
		},
	}
	composed := &distinctTableIterator{
		inner: &filterTableIterator{inner: project, predicate: predicate},
		keyNames: []string{"id"},
		seen: make(map[string]struct{}),
	}
	composedRows := collectTableIteratorRows(t, composed)

	if got, want := tableRowIDs(t, fusedRows), []string{"1", "3"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("fused output ids=%v, want %v", got, want)
	}
	if got, want := tableRowIDs(t, composedRows), []string{"1", "3"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("composed output ids=%v, want %v", got, want)
	}
	if !reflect.DeepEqual(fusedRows, composedRows) {
		t.Fatalf("fused output differs from composed output: fused=%#v composed=%#v", fusedRows, composedRows)
	}
}

func TestFilterProjectDistinctFusionMatchesComposedIterators(t *testing.T) {
	input := []Value{
		retryTestRowWithKeep(1, true),
		retryTestRowWithKeep(1, true),
		retryTestRowWithKeep(2, false),
		retryTestRowWithKeep(3, true),
	}
	predicate := retryTestFunction("keep-source-row", func(args []Value) (Value, error) {
		keep, found := args[0].Field("keep")
		if !found {
			return Value{}, ErrTypeMismatch
		}
		return keep, nil
	})

	fused := &filterThenProjectDistinctTableIterator{
		inner:      &sliceTableIterator{rows: append([]Value(nil), input...)},
		predicates: []Value{predicate},
		indexes:    []int{0},
		names:      []string{"id"},
		distinct:   distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{})},
	}
	fusedRows := collectTableIteratorRows(t, fused)

	filtered := &filterTableIterator{
		inner: &sliceTableIterator{rows: append([]Value(nil), input...)},
		predicate: predicate,
	}
	projected := &transformTableIterator{
		inner: filtered,
		label: "Table.SelectColumns",
		transform: func(row Value, context *EvaluationContext) (Value, error) {
			id, ok := row.Field("id")
			if !ok {
				return Value{}, ErrTypeMismatch
			}
			return RecordValue(RecordField{Name: "id", Value: id})
		},
	}
	composed := &distinctTableIterator{inner: projected, keyNames: []string{"id"}, seen: make(map[string]struct{})}
	composedRows := collectTableIteratorRows(t, composed)

	if got, want := tableRowIDs(t, fusedRows), []string{"1", "3"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("fused output ids=%v, want %v", got, want)
	}
	if got, want := tableRowIDs(t, composedRows), []string{"1", "3"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("composed output ids=%v, want %v", got, want)
	}
	if !reflect.DeepEqual(fusedRows, composedRows) {
		t.Fatalf("fused output differs from composed output: fused=%#v composed=%#v", fusedRows, composedRows)
	}
}

func retryTestRowWithKeep(id int64, keep bool) Value {
	row, _ := RecordValue(
		RecordField{Name: "id", Value: NumberFromInt64(id)},
		RecordField{Name: "keep", Value: LogicalValue(keep)},
	)
	return row
}
