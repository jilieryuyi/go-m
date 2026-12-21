package runtime

import (
	"context"
	"errors"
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
	// The iterator closes itself at EOF and Close nils the per-stage counters,
	// so they must be sampled after each returned row rather than at the end.
	rows := make([]Value, 0, len(input))
	var stageIndexes []int
	for {
		row, ok, err := iterator.Next(NewEvaluationContext())
		if err != nil {
			t.Fatalf("Next: %v", err)
		}
		if !ok {
			break
		}
		rows = append(rows, row)
		stageIndexes = append(stageIndexes[:0], iterator.indexes...)
	}
	if got, want := tableRowIDs(t, rows), []string{"2", "4"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("output ids = %v, want %v", got, want)
	}
	if !reflect.DeepEqual(firstSeen, []string{"1", "2", "3", "4"}) {
		t.Fatalf("first predicate saw %v", firstSeen)
	}
	if !reflect.DeepEqual(secondSeen, []string{"2", "4"}) {
		t.Fatalf("second predicate saw %v; it must only see rows accepted by the first predicate", secondSeen)
	}
	if !reflect.DeepEqual(stageIndexes, []int{4, 2}) {
		t.Fatalf("predicate stage row indexes = %v, want [4 2]", stageIndexes)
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
	// The failure path closes the iterator, which clears the per-stage
	// counters, so sample them as the second predicate is entered.
	var iterator *filterProjectDistinctTableIterator
	var stageIndexes []int
	second := retryTestFunction("second-stage", func(args []Value) (Value, error) {
		id, _ := args[0].Field("id")
		if iterator != nil {
			stageIndexes = append(stageIndexes[:0], iterator.indexes...)
		}
		if id.String() == "3" {
			return Value{}, ErrTypeMismatch
		}
		return LogicalValue(true), nil
	})
	iterator = &filterProjectDistinctTableIterator{
		inner: &sliceTableIterator{rows: input},
		names: []string{"id", "keep"},
		predicates: []Value{first, second},
		indexes: []int{0, 0},
		distinct: distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{})},
	}
	// Source row 2 is accepted and returned; source row 3 then fails inside the
	// second predicate, which is the failure this test asserts on.
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || !ok {
		t.Fatalf("first Next: ok=%t err=%v, want accepted row 2", ok, err)
	}
	_, _, err := iterator.Next(NewEvaluationContext())
	if err == nil {
		t.Fatal("expected second predicate error")
	}
	// The second predicate sees only rows accepted by the first stage:
	// source row 2 is its first input, and source row 3 is its second.
	if len(stageIndexes) != 2 || stageIndexes[1] != 1 {
		t.Fatalf("second predicate successful row index = %v, want 1 before failing row", stageIndexes)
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

			// Both pipelines must first yield row 2: row 1 is rejected by the
			// first predicate, and row 2 is accepted by both stages. The error
			// on row 3 is therefore observed on the subsequent Next call.
			for name, iterator := range map[string]TableRowIterator{
				"fused": fused,
				"nested": nested,
			} {
				row, ok, err := iterator.Next(NewEvaluationContext())
				if err != nil || !ok {
					t.Fatalf("%s first Next = (ok=%t, err=%v), want accepted row 2", name, ok, err)
				}
				id, found := row.Field("id")
				if !found || id.String() != "2" {
					t.Fatalf("%s first row id=%v found=%t, want 2", name, id, found)
				}
			}
			_, _, fusedErr := fused.Next(NewEvaluationContext())
			_, _, nestedErr := nested.Next(NewEvaluationContext())
			if fusedErr == nil || nestedErr == nil {
				t.Fatalf("expected both pipelines to fail on row 3, fused=%v nested=%v", fusedErr, nestedErr)
			}
			if fusedErr.Error() != nestedErr.Error() {
				t.Fatalf("fused error = %q, nested error = %q", fusedErr, nestedErr)
			}
		})
	}
}


func TestFusedFilterCommitsSuccessfulPredicateBeforeCancellation(t *testing.T) {
	builders := []struct {
		name string
		build func(TableRowIterator, []Value, []int) TableRowIterator
	}{
		{
			name: "fused",
			build: func(inner TableRowIterator, predicates []Value, indexes []int) TableRowIterator {
				return &fusedFilterTableIterator{inner: inner, predicates: predicates, indexes: indexes}
			},
		},
		{
			name: "nested-unfused",
			build: func(inner TableRowIterator, predicates []Value, _ []int) TableRowIterator {
				return &filterTableIterator{
					inner: &filterTableIterator{inner: inner, predicate: predicates[0]},
					predicate: predicates[1],
				}
			},
		},
	}
	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			host, cancel := context.WithCancel(context.Background())
			defer cancel()
			firstCalls, secondCalls := 0, 0
			first := retryTestFunction("cancel-after-success", func([]Value) (Value, error) {
				firstCalls++
				cancel()
				return LogicalValue(true), nil
			})
			second := retryTestFunction("must-wait-for-retry", func([]Value) (Value, error) {
				secondCalls++
				return LogicalValue(true), nil
			})
			source := &scriptedFusionSource{rows: []Value{retryTestRow(974)}}
			iterator := builder.build(source, []Value{first, second}, []int{0, 0})
			defer iterator.Close()

			if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
				t.Fatalf("canceled Next: ok=%t err=%v, want context.Canceled", ok, err)
			}
			if firstCalls != 1 || secondCalls != 0 {
				t.Fatalf("callbacks after cancellation: first=%d second=%d, want 1/0", firstCalls, secondCalls)
			}
			got, ok, err := iterator.Next(NewEvaluationContext())
			if err != nil || !ok {
				t.Fatalf("retry Next: ok=%t err=%v, want retained row", ok, err)
			}
			id, found := got.Field("id")
			if !found || id.String() != "974" {
				t.Fatalf("retry row id=%v found=%t, want 974", id, found)
			}
			if firstCalls != 1 || secondCalls != 1 {
				t.Fatalf("callbacks after retry: first=%d second=%d, want 1/1", firstCalls, secondCalls)
			}
			if source.nextCalls != 1 {
				t.Fatalf("source Next calls=%d, want exactly 1", source.nextCalls)
			}
		})
	}
}
