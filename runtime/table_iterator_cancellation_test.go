package runtime

import (
	"context"
	"errors"
	"testing"
)

type cancelAfterRowTableIterator struct {
	row Value
	cancel context.CancelFunc
	calls int
}

func (it *cancelAfterRowTableIterator) Next(_ *EvaluationContext) (Value, bool, error) {
	it.calls++
	if it.calls == 1 {
		it.cancel()
		return it.row, true, nil
	}
	return Value{}, false, nil
}

func (it *cancelAfterRowTableIterator) Close() error { return nil }

func TestTablePipelineChecksCancellationAfterSourceAcquisition(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(7)})

	tests := []struct {
		name string
		build func(TableRowIterator, *int) TableRowIterator
	}{
		{
			name: "transform",
			build: func(inner TableRowIterator, calls *int) TableRowIterator {
				return &transformTableIterator{inner: inner, label: "test transform", transform: func(row Value, _ *EvaluationContext) (Value, error) {
					*calls++
					return row, nil
				}}
			},
		},
		{
			name: "filter",
			build: func(inner TableRowIterator, calls *int) TableRowIterator {
				return &filterTableIterator{inner: inner, predicate: FunctionValue(&NativeFunction{
					Name: "predicate", Parameters: []NativeParameter{{Name: "row"}},
					Implementation: func([]Value) (Value, error) { *calls++; return LogicalValue(true), nil },
				})}
			},
		},
		{
			name: "fused filter",
			build: func(inner TableRowIterator, calls *int) TableRowIterator {
				predicate := FunctionValue(&NativeFunction{
					Name: "predicate", Parameters: []NativeParameter{{Name: "row"}},
					Implementation: func([]Value) (Value, error) { *calls++; return LogicalValue(true), nil },
				})
				return &fusedFilterTableIterator{inner: inner, predicates: []Value{predicate}, indexes: []int{0}}
			},
		},
		{
			name: "project then filter",
			build: func(inner TableRowIterator, calls *int) TableRowIterator {
				predicate := FunctionValue(&NativeFunction{
					Name: "predicate", Parameters: []NativeParameter{{Name: "row"}},
					Implementation: func([]Value) (Value, error) { *calls++; return LogicalValue(true), nil },
				})
				return &projectFilterTableIterator{inner: inner, names: []string{"id"}, predicates: []Value{predicate}, indexes: []int{0}}
			},
		},
		{
			name: "filter then project",
			build: func(inner TableRowIterator, calls *int) TableRowIterator {
				predicate := FunctionValue(&NativeFunction{
					Name: "predicate", Parameters: []NativeParameter{{Name: "row"}},
					Implementation: func([]Value) (Value, error) { *calls++; return LogicalValue(true), nil },
				})
				return &filterProjectTableIterator{inner: inner, predicates: []Value{predicate}, indexes: []int{0}, names: []string{"id"}}
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			host, cancel := context.WithCancel(context.Background())
			source := &cancelAfterRowTableIterator{row: row, cancel: cancel}
			callbackCalls := 0
			iterator := test.build(source, &callbackCalls)

			if got, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); !errors.Is(err, context.Canceled) || ok || got.IsValid() {
				t.Fatalf("canceled Next = (%v, %t, %v), want invalid, false, context.Canceled", got, ok, err)
			}
			if callbackCalls != 0 {
				t.Fatalf("callbacks after source cancellation = %d, want 0", callbackCalls)
			}
			if source.calls != 1 {
				t.Fatalf("source Next calls after cancellation = %d, want 1", source.calls)
			}

			got, ok, err := iterator.Next(NewEvaluationContext())
			if err != nil || !ok {
				t.Fatalf("healthy retry = (%v, %t, %v), want one row", got, ok, err)
			}
			if callbackCalls != 1 {
				t.Fatalf("callback calls after retry = %d, want exactly 1", callbackCalls)
			}
			if source.calls != 1 {
				t.Fatalf("retry advanced source again: calls=%d", source.calls)
			}
		})
	}
}
