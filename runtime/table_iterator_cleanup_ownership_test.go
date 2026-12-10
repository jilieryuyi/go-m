package runtime

import (
	"errors"
	"testing"
)

type p101965PendingCloseIterator struct {
	calls int
	pending bool
	firstErr error
}

func (it *p101965PendingCloseIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *p101965PendingCloseIterator) Close() error {
	it.calls++
	if it.calls == 1 {
		return it.firstErr
	}
	it.pending = false
	return nil
}

func (it *p101965PendingCloseIterator) tableIteratorCleanupPending() bool {
	return it.pending
}

func TestIteratorWrappersPropagatePendingChildCleanup(t *testing.T) {
	closeFailure := errors.New("wrapped child cleanup pending")
	builders := []struct {
		name string
		build func(TableRowIterator) TableRowIterator
	}{
		{"validating", func(child TableRowIterator) TableRowIterator { return &validatingTableIterator{inner: child} }},
		{"filter", func(child TableRowIterator) TableRowIterator { return &filterTableIterator{inner: child} }},
		{"fused-filter", func(child TableRowIterator) TableRowIterator { return &fusedFilterTableIterator{inner: child} }},
		{"project-filter", func(child TableRowIterator) TableRowIterator { return &projectFilterTableIterator{inner: child} }},
		{"filter-project", func(child TableRowIterator) TableRowIterator { return &filterProjectTableIterator{inner: child} }},
		{"transform", func(child TableRowIterator) TableRowIterator { return &transformTableIterator{inner: child} }},
	}

	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			child := &p101965PendingCloseIterator{pending: true, firstErr: closeFailure}
			wrapper := builder.build(child)
			if err := wrapper.Close(); !errors.Is(err, closeFailure) {
				t.Fatalf("first Close=%v, want child cleanup error", err)
			}
			state, ok := wrapper.(tableIteratorCleanupState)
			if !ok || !state.tableIteratorCleanupPending() {
				t.Fatal("wrapper did not propagate pending child cleanup")
			}
			if child.calls != 1 {
				t.Fatalf("child Close calls=%d after first attempt, want 1", child.calls)
			}
			if err := wrapper.Close(); !errors.Is(err, closeFailure) {
				t.Fatalf("retry Close=%v, want historical diagnostic", err)
			}
			if child.calls != 2 || child.pending {
				t.Fatalf("child calls=%d pending=%t after retry, want 2/false", child.calls, child.pending)
			}
			if state.tableIteratorCleanupPending() {
				t.Fatal("wrapper still reports pending cleanup after child completed")
			}
		})
	}
}
