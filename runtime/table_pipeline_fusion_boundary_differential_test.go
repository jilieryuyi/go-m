package runtime

import (
	"reflect"
	"testing"
)

type closeCountingTableIterator struct {
	inner      TableRowIterator
	closeCalls int
}

func (it *closeCountingTableIterator) Next(context *EvaluationContext) (Value, bool, error) {
	return it.inner.Next(context)
}

func (it *closeCountingTableIterator) Close() error {
	it.closeCalls++
	return it.inner.Close()
}

func (it *closeCountingTableIterator) tableIteratorCleanupPending() bool { return false }

func TestFusedDistinctBoundaryCardinalityMatchesComposedExecution(t *testing.T) {
	cases := []struct {
		name string
		rows []Value
		want []string
	}{
		{name: "empty"},
		{name: "single-accepted", rows: []Value{retryTestRowWithKeep(7, true)}, want: []string{"7"}},
		{name: "single-rejected", rows: []Value{retryTestRowWithKeep(8, false)}},
		{name: "all-duplicates", rows: []Value{
			retryTestRowWithKeep(9, true),
			retryTestRowWithKeep(9, true),
			retryTestRowWithKeep(9, true),
		}, want: []string{"9"}},
		{name: "rejected-first-then-accepted-duplicate", rows: []Value{
			retryTestRowWithKeep(10, false),
			retryTestRowWithKeep(10, true),
			retryTestRowWithKeep(10, true),
		}, want: []string{"10"}},
		{name: "multiple-keys-preserve-first-seen-order", rows: []Value{
			retryTestRowWithKeep(12, true),
			retryTestRowWithKeep(11, true),
			retryTestRowWithKeep(12, true),
			retryTestRowWithKeep(13, false),
			retryTestRowWithKeep(13, true),
		}, want: []string{"12", "11", "13"}},
	}

	for _, order := range []string{"project-filter-distinct", "filter-project-distinct"} {
		t.Run(order, func(t *testing.T) {
			for _, test := range cases {
				t.Run(test.name, func(t *testing.T) {
					newPredicate := func() Value {
						return retryTestFunction("boundary-keep", func(args []Value) (Value, error) {
							keep, found := args[0].Field("keep")
							if !found {
								return Value{}, ErrTypeMismatch
							}
							return keep, nil
						})
					}
					fusedSource := &closeCountingTableIterator{inner: &sliceTableIterator{rows: append([]Value(nil), test.rows...)}}
					composedSource := &closeCountingTableIterator{inner: &sliceTableIterator{rows: append([]Value(nil), test.rows...)}}
					predicateCalls := 0
					fusedPredicate := retryTestFunction("boundary-fused", func(args []Value) (Value, error) {
						predicateCalls++
						keep, found := args[0].Field("keep")
						if !found {
							return Value{}, ErrTypeMismatch
						}
						return keep, nil
					})
					composedPredicate := newPredicate()

					var fused, composed TableRowIterator
					if order == "project-filter-distinct" {
						fused = &filterProjectDistinctTableIterator{
							inner: fusedSource,
							names: []string{"id", "keep"},
							predicates: []Value{fusedPredicate},
							indexes: []int{0},
							distinct: distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{})},
						}
						projected := &transformTableIterator{
							inner: composedSource,
							label: "Table.SelectColumns",
							transform: func(row Value, _ *EvaluationContext) (Value, error) {
								id, idOK := row.Field("id")
								keep, keepOK := row.Field("keep")
								if !idOK || !keepOK {
									return Value{}, ErrTypeMismatch
								}
								return RecordValue(RecordField{Name: "id", Value: id}, RecordField{Name: "keep", Value: keep})
							},
						}
						filtered := &filterTableIterator{inner: projected, predicate: composedPredicate}
						composed = &distinctTableIterator{inner: filtered, keyNames: []string{"id"}, seen: make(map[string]struct{})}
					} else {
						fused = &filterThenProjectDistinctTableIterator{
							inner: fusedSource,
							predicates: []Value{fusedPredicate},
							indexes: []int{0},
							names: []string{"id"},
							distinct: distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{})},
						}
						filtered := &filterTableIterator{inner: composedSource, predicate: composedPredicate}
						projected := &transformTableIterator{
							inner: filtered,
							label: "Table.SelectColumns",
							transform: func(row Value, _ *EvaluationContext) (Value, error) {
								id, found := row.Field("id")
								if !found {
									return Value{}, ErrTypeMismatch
								}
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
					gotIDs := tableRowIDs(t, fusedRows)
					if len(gotIDs) != len(test.want) {
						t.Fatalf("output id count=%d, want %d (ids=%v)", len(gotIDs), len(test.want), gotIDs)
					}
					for index, wantID := range test.want {
						if gotIDs[index] != wantID {
							t.Fatalf("output id %d=%q, want %q (all ids=%v)", index, gotIDs[index], wantID, gotIDs)
						}
					}
					if predicateCalls != len(test.rows) {
						t.Fatalf("fused predicate calls=%d, want %d", predicateCalls, len(test.rows))
					}
					if fusedSource.closeCalls != 1 || composedSource.closeCalls != 1 {
						t.Fatalf("source close calls fused=%d composed=%d, want 1 each", fusedSource.closeCalls, composedSource.closeCalls)
					}
				})
			}
		})
	}
}


func TestDistinctNullAndCompositeKeysUseConsistentEquality(t *testing.T) {
	makeRow := func(id Value, keep bool) Value {
		row, err := RecordValue(
			RecordField{Name: "id", Value: id},
			RecordField{Name: "keep", Value: LogicalValue(keep)},
		)
		if err != nil {
			t.Fatalf("create row: %v", err)
		}
		return row
	}

	compositeA := ListValue(NumberFromInt64(1), TextValue("x"))
	compositeAEqual := ListValue(NumberFromInt64(1), TextValue("x"))
	compositeB := ListValue(NumberFromInt64(1), TextValue("y"))
	rows := []Value{
		makeRow(NullValue(), true),
		makeRow(NullValue(), true),
		makeRow(compositeA, true),
		makeRow(compositeAEqual, true),
		makeRow(compositeB, true),
	}

	iterator := &distinctTableIterator{
		inner:    &sliceTableIterator{rows: rows},
		keyNames: []string{"id"},
		seen:     make(map[string]struct{}),
	}
	got := collectTableIteratorRows(t, iterator)
	if len(got) != 3 {
		t.Fatalf("distinct rows=%d, want 3", len(got))
	}

	wantIDs := []Value{NullValue(), compositeA, compositeB}
	context := NewEvaluationContext()
	for index, want := range wantIDs {
		actual, found, err := got[index].FieldWithContext("id", context)
		if err != nil {
			t.Fatalf("read output id %d: %v", index, err)
		}
		if !found {
			t.Fatalf("output row %d is missing id", index)
		}
		equal, err := valuesEqualWithContext(actual, want, context)
		if err != nil {
			t.Fatalf("compare output id %d: %v", index, err)
		}
		if !equal {
			t.Fatalf("output id %d differs from first accepted value", index)
		}
	}
}
