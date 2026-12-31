package runtime

import (
	"errors"
	"testing"
)

func TestGroupFilterProjectDistinctPropagatesTerminalCloseFailure(t *testing.T) {
	closeFailure := errors.New("pipeline source close failed")
	source := &p8203GroupCloseSource{
		row:      mustRecord(t, RecordField{Name: "region", Value: TextValue("North")}),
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
		Name:           "P8204KeepGroup",
		Parameters:     []NativeParameter{{Name: "row"}},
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
	validator, ok := iterator.(*validatingTableIterator)
	if !ok {
		t.Fatalf("iterator type=%T, want validatingTableIterator", iterator)
	}
	if errors.Is(validator.terminalErr, closeFailure) {
		t.Fatalf("source Close failure was misclassified as terminal read error: %v", validator.terminalErr)
	}
	if err := iterator.Close(); !errors.Is(err, closeFailure) {
		t.Fatalf("Close()=%v, want propagated source close failure", err)
	}
	if source.nextCalls != 2 || source.closeCalls != 1 {
		t.Fatalf("source calls Next=%d Close=%d, want 2/1", source.nextCalls, source.closeCalls)
	}
}

type fusedDistinctPendingCloseSource struct {
	calls    int
	pending  bool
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


func TestFusedDistinctRetainsCompletedLocalGroupCloseDiagnostic(t *testing.T) {
	closeFailure := errors.New("completed LocalGroup source close failure")
	builders := []struct {
		name  string
		build func(TableRowIterator) TableRowIterator
	}{
		{
			name: "project-filter-distinct",
			build: func(inner TableRowIterator) TableRowIterator {
				return &filterProjectDistinctTableIterator{inner: inner, distinct: distinctTableIterator{seen: make(map[string]struct{})}}
			},
		},
		{
			name: "filter-project-distinct",
			build: func(inner TableRowIterator) TableRowIterator {
				return &filterThenProjectDistinctTableIterator{inner: inner, distinct: distinctTableIterator{seen: make(map[string]struct{})}}
			},
		},
	}

	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			localGroup := &localGroupStreamingIterator{
				closeAttemptedFromNext: true,
				closeErr:               closeFailure,
			}
			iterator := builder.build(localGroup)
			switch fused := iterator.(type) {
			case *filterProjectDistinctTableIterator:
				fused.closeCallFromNext = true
			case *filterThenProjectDistinctTableIterator:
				fused.closeCallFromNext = true
			}

			// Model the fused owner's Close invoked while its Next call is
			// unwinding after LocalGroup completed its source Close with an
			// error. The handoff is diagnostic-only: no cleanup remains pending.
			if err := iterator.Close(); !errors.Is(err, closeFailure) {
				t.Fatalf("Next-owned Close=%v, want completed child diagnostic", err)
			}
			if err := iterator.Close(); !errors.Is(err, closeFailure) {
				t.Fatalf("first explicit Close=%v, want completed child diagnostic", err)
			}
		})
	}
}

func TestPendingCloseDiagnosticTraversesIteratorAdapters(t *testing.T) {
	closeFailure := errors.New("nested source close failure")
	builders := []struct {
		name string
		wrap func(TableRowIterator) TableRowIterator
	}{
		{name: "last-n", wrap: func(inner TableRowIterator) TableRowIterator { return &lastNTableIterator{inner: inner} }},
		{name: "transform", wrap: func(inner TableRowIterator) TableRowIterator { return &transformTableIterator{inner: inner} }},
		{name: "deferred", wrap: func(inner TableRowIterator) TableRowIterator { return &deferredTableIterator{inner: inner} }},
		{name: "transform-columns", wrap: func(inner TableRowIterator) TableRowIterator { return &transformColumnsTableIterator{inner: inner} }},
		{name: "expand-list", wrap: func(inner TableRowIterator) TableRowIterator { return &expandListColumnIterator{inner: inner} }},
		{name: "expand-table-outer", wrap: func(inner TableRowIterator) TableRowIterator { return &expandTableColumnIterator{outer: inner} }},
		{name: "stream-join-left", wrap: func(inner TableRowIterator) TableRowIterator { return &streamJoinIterator{left: inner} }},
		{name: "project-distinct", wrap: func(inner TableRowIterator) TableRowIterator { return &projectDistinctTableIterator{inner: inner} }},
	}

	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			owner := &localGroupStreamingIterator{pendingChildErr: closeFailure}
			wrapped := builder.wrap(owner)
			if err := tableIteratorPendingCloseDiagnostic(wrapped); !errors.Is(err, closeFailure) {
				t.Fatalf("pending close diagnostic=%v, want nested source cause", err)
			}
		})
	}
}

func TestStreamJoinPropagatesLocalGroupCloseHandoff(t *testing.T) {
	owner := &localGroupStreamingIterator{closeAttemptedFromNext: true}
	iterator := &streamJoinIterator{left: owner}

	if !hasTableIteratorCloseAttempted(iterator) {
		t.Fatal("StreamJoin hid the left child's Next-owned Close attempt")
	}
	if !hasLocalGroupNextCloseHandoff(iterator) {
		t.Fatal("StreamJoin hid the left child's LocalGroup handoff")
	}
	if !consumeLocalGroupNextCloseHandoff(iterator) {
		t.Fatal("StreamJoin did not consume the left child's LocalGroup handoff")
	}
	if owner.closeAttemptedFromNext {
		t.Fatal("consumed StreamJoin handoff left the LocalGroup marker set")
	}
	if hasLocalGroupNextCloseHandoff(iterator) {
		t.Fatal("consumed StreamJoin handoff is still reported")
	}

	owner.closeAttemptedFromNext = true
	clearTableIteratorCloseAttemptedFromNext(iterator)
	if owner.closeAttemptedFromNext || hasTableIteratorCloseAttempted(iterator) {
		t.Fatal("StreamJoin clear traversal did not clear the left child's Close provenance")
	}
}

func TestConsumeLocalGroupHandoffPreservesValidatorCloseProvenance(t *testing.T) {
	builders := []struct {
		name string
		wrap func(TableRowIterator) TableRowIterator
	}{
		{
			name: "project-filter-distinct",
			wrap: func(inner TableRowIterator) TableRowIterator {
				return &filterProjectDistinctTableIterator{inner: inner, distinct: distinctTableIterator{seen: make(map[string]struct{})}}
			},
		},
		{
			name: "filter-project-distinct",
			wrap: func(inner TableRowIterator) TableRowIterator {
				return &filterThenProjectDistinctTableIterator{inner: inner, distinct: distinctTableIterator{seen: make(map[string]struct{})}}
			},
		},
	}
	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			localGroup := &localGroupStreamingIterator{closeAttemptedFromNext: true}
			validator := &validatingTableIterator{inner: localGroup, closeAttemptedFromNext: true}
			fused := builder.wrap(validator)

			if !hasLocalGroupNextCloseHandoff(fused) {
				t.Fatal("fused wrapper did not find nested LocalGroup handoff")
			}
			if !consumeLocalGroupNextCloseHandoff(validator) {
				t.Fatal("first fused Close boundary did not consume LocalGroup handoff")
			}
			if localGroup.closeAttemptedFromNext {
				t.Fatal("LocalGroup handoff marker remains set after consumption")
			}
			if !validator.closeAttemptedFromNext {
				t.Fatal("consuming LocalGroup handoff cleared descendant validator provenance")
			}
			if hasLocalGroupNextCloseHandoff(fused) {
				t.Fatal("consumed LocalGroup handoff is still reported")
			}
			if !hasTableIteratorCloseAttempted(fused) {
				t.Fatal("descendant validator Close provenance was lost")
			}

			// The next explicit retry boundary, not the handoff consumer,
			// clears the retained descendant one-shot marker.
			clearTableIteratorCloseAttemptedFromNext(validator)
			if validator.closeAttemptedFromNext || hasTableIteratorCloseAttempted(fused) {
				t.Fatal("fresh retry boundary did not clear descendant provenance")
			}
		})
	}
}

func TestFusedDistinctWrappersRetainPendingChildCleanup(t *testing.T) {
	closeFailure := errors.New("fused distinct child cleanup pending")
	builders := []struct {
		name  string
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
			state, ok := any(iterator).(tableIteratorCleanupState)
			if !ok || !state.tableIteratorCleanupPending() {
				t.Fatal("fused wrapper did not expose pending child cleanup")
			}
			if err := iterator.Close(); err != nil {
				t.Fatalf("retry Close=%v, want nil after transient child cleanup completed", err)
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
