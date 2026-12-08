package runtime

import (
	"reflect"
	"testing"
)

func TestFusedFilterProjectDistinctPreservesPredicateStageOrder(t *testing.T) {
	input := []Value{
		retryTestRowWithKeep(1, false),
		retryTestRowWithKeep(2, true),
		retryTestRowWithKeep(3, false),
		retryTestRowWithKeep(4, true),
	}
	var firstSeen, secondSeen []string
	first := retryTestFunction("first-stage", func(args []Value) (Value, error) {
		id, _ := args[0].Field("id")
		firstSeen = append(firstSeen, id.String())
		keep, _ := args[0].Field("keep")
		return keep, nil
	})
	second := retryTestFunction("second-stage", func(args []Value) (Value, error) {
		id, _ := args[0].Field("id")
		secondSeen = append(secondSeen, id.String())
		return LogicalValue(true), nil
	})
	iterator := &filterProjectDistinctTableIterator{
		inner: &sliceTableIterator{rows: input},
		names: []string{"id", "keep"},
		predicates: []Value{first, second},
		indexes: []int{0, 0},
		distinct: distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{})},
	}
	rows := collectTableIteratorRows(t, iterator)
	if got, want := tableRowIDs(t, rows), []string{"2", "4"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("output ids = %v, want %v", got, want)
	}
	if !reflect.DeepEqual(firstSeen, []string{"1", "2", "3", "4"}) {
		t.Fatalf("first predicate saw %v", firstSeen)
	}
	if !reflect.DeepEqual(secondSeen, []string{"2", "4"}) {
		t.Fatalf("second predicate saw %v; it must only see rows accepted by the first predicate", secondSeen)
	}
	if iterator.indexes[0] != 4 || iterator.indexes[1] != 2 {
		t.Fatalf("predicate stage row indexes = %v, want [4 2]", iterator.indexes)
	}
}

func TestFusedFilterProjectDistinctPredicateErrorUsesStageLocalRowIndex(t *testing.T) {
	input := []Value{
		retryTestRowWithKeep(1, false),
		retryTestRowWithKeep(2, true),
		retryTestRowWithKeep(3, true),
	}
	first := retryTestFunction("first-stage", func(args []Value) (Value, error) {
		keep, ok := args[0].Field("keep")
					if !ok {
						return Value{}, ErrTypeMismatch
					}
					return keep, nil
	})
	second := retryTestFunction("second-stage", func(args []Value) (Value, error) {
		id, _ := args[0].Field("id")
		if id.String() == "3" {
			return Value{}, ErrTypeMismatch
		}
		return LogicalValue(true), nil
	})
	iterator := &filterProjectDistinctTableIterator{
		inner: &sliceTableIterator{rows: input},
		names: []string{"id", "keep"},
		predicates: []Value{first, second},
		indexes: []int{0, 0},
		distinct: distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{})},
	}
	_, _, err := iterator.Next(NewEvaluationContext())
	if err == nil {
		t.Fatal("expected second predicate error")
	}
	// The second predicate sees only rows accepted by the first stage:
	// source row 2 is its first input, and source row 3 is its second.
	if got := iterator.indexes[1]; got != 1 {
		t.Fatalf("second predicate successful row index = %d, want 1 before failing row", got)
	}
}


func TestFusedFilterMatchesNestedFilterPredicateErrors(t *testing.T) {
	tests := []struct {
		name string
		second func([]Value) (Value, error)
	}{
		{
			name: "callback-error",
			second: func(args []Value) (Value, error) {
				id, _ := args[0].Field("id")
				if id.String() == "3" {
					return Value{}, ErrTypeMismatch
				}
				return LogicalValue(true), nil
			},
		},
		{
			name: "non-logical-result",
			second: func(args []Value) (Value, error) {
				id, _ := args[0].Field("id")
				if id.String() == "3" {
					return TextValue("not logical"), nil
				}
				return LogicalValue(true), nil
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			makeIterators := func() (TableRowIterator, TableRowIterator) {
				rows := []Value{
					retryTestRowWithKeep(1, false),
					retryTestRowWithKeep(2, true),
					retryTestRowWithKeep(3, true),
				}
				first := retryTestFunction("first-stage", func(args []Value) (Value, error) {
					keep, ok := args[0].Field("keep")
					if !ok {
						return Value{}, ErrTypeMismatch
					}
					return keep, nil
				})
				second := retryTestFunction("second-stage", test.second)
				fused := &fusedFilterTableIterator{
					inner: &sliceTableIterator{rows: rows},
					predicates: []Value{first, second},
					indexes: []int{0, 0},
				}
				nested := &filterTableIterator{
					inner: &filterTableIterator{
						inner: &sliceTableIterator{rows: rows},
						predicate: first,
					},
					predicate: second,
				}
				return fused, nested
			}
			fused, nested := makeIterators()
			defer fused.Close()
			defer nested.Close()

			_, _, fusedErr := fused.Next(NewEvaluationContext())
			_, _, nestedErr := nested.Next(NewEvaluationContext())
			if fusedErr == nil || nestedErr == nil {
				t.Fatalf("expected both pipelines to fail, fused=%v nested=%v", fusedErr, nestedErr)
			}
			if fusedErr.Error() != nestedErr.Error() {
				t.Fatalf("fused error = %q, nested error = %q", fusedErr, nestedErr)
			}
		})
	}
}
