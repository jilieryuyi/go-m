package runtime

import (
	"errors"
	"testing"
)

func TestGroupFilterProjectDistinctPropagatesTerminalCloseFailure(t *testing.T) {
	closeFailure := errors.New("pipeline source close failed")
	source := &p8203GroupCloseSource{
		row: mustRecord(t, RecordField{Name: "region", Value: TextValue("North")}),
		closeErr: closeFailure,
	}
	table, err := NewLazyTable([]TableColumn{{Name: "region", TypeName: "text"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	grouped, err := table.GroupLocalStreaming([]string{"region"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	predicate := FunctionValue(&NativeFunction{
		Name: "P8204KeepGroup",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func(args []Value) (Value, error) { return LogicalValue(true), nil },
	})
	filtered, err := grouped.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}
	projected, err := filtered.SelectColumnsLazy([]string{"region"})
	if err != nil {
		t.Fatal(err)
	}
	distinct, err := projected.DistinctLazy()
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := distinct.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("first Next=(ok=%t, err=%v), want pipeline row", ok, err)
	}
	region, found := row.Field("region")
	if !found || region.String() != `"North"` {
		t.Fatalf("region=%v found=%t, want North", region, found)
	}

	_, ok, terminalErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(terminalErr, closeFailure) {
		t.Fatalf("terminal Next=(ok=%t, err=%v), want propagated source close failure", ok, terminalErr)
	}
	_, ok, retryErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(retryErr, closeFailure) {
		t.Fatalf("retry Next=(ok=%t, err=%v), want cached terminal cause", ok, retryErr)
	}
	if err := iterator.Close(); !errors.Is(err, closeFailure) {
		t.Fatalf("Close()=%v, want propagated source close failure", err)
	}
	if source.nextCalls != 2 || source.closeCalls != 1 {
		t.Fatalf("source calls Next=%d Close=%d, want 2/1", source.nextCalls, source.closeCalls)
	}
}


type fusedDistinctPendingCloseSource struct {
	calls int
	pending bool
	firstErr error
}

func (it *fusedDistinctPendingCloseSource) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *fusedDistinctPendingCloseSource) Close() error {
	it.calls++
	if it.calls == 1 {
		return it.firstErr
	}
	it.pending = false
	return nil
}

func (it *fusedDistinctPendingCloseSource) tableIteratorCleanupPending() bool {
	return it.pending
}

func TestFusedDistinctWrappersRetainPendingChildCleanup(t *testing.T) {
	closeFailure := errors.New("fused distinct child cleanup pending")
	builders := []struct {
		name string
		build func(TableRowIterator) TableRowIterator
	}{
		{
			name: "project-filter-distinct",
			build: func(source TableRowIterator) TableRowIterator {
				return &filterProjectDistinctTableIterator{inner: source, distinct: distinctTableIterator{seen: make(map[string]struct{})}}
			},
		},
		{
			name: "filter-project-distinct",
			build: func(source TableRowIterator) TableRowIterator {
				return &filterThenProjectDistinctTableIterator{inner: source, distinct: distinctTableIterator{seen: make(map[string]struct{})}}
			},
		},
	}

	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			source := &fusedDistinctPendingCloseSource{pending: true, firstErr: closeFailure}
			iterator := builder.build(source)
			if err := iterator.Close(); !errors.Is(err, closeFailure) {
				t.Fatalf("first Close=%v, want child cleanup error", err)
			}
			if source.calls != 1 {
				t.Fatalf("child Close calls=%d after first attempt, want 1", source.calls)
			}
			var state tableIteratorCleanupState
			if !implementsCleanupState(iterator, &state) || !state.tableIteratorCleanupPending() {
				t.Fatal("fused wrapper did not expose pending child cleanup")
			}
			if err := iterator.Close(); !errors.Is(err, closeFailure) {
				t.Fatalf("retry Close=%v, want retained historical diagnostic", err)
			}
			if source.calls != 2 || source.pending {
				t.Fatalf("retry child calls=%d pending=%t, want 2/false", source.calls, source.pending)
			}
			if state.tableIteratorCleanupPending() {
				t.Fatal("fused wrapper still reports pending cleanup after child completed")
			}
		})
	}
}
