package runtime

import (
	"context"
	"errors"
	"testing"
)

type p10625LifecycleIterator struct {
	rows       []Value
	index      int
	nextCalls  int
	closeCalls int
	cancel     context.CancelFunc
	closeErr   error
}

func (it *p10625LifecycleIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.index >= len(it.rows) {
		return Value{}, false, nil
	}
	row := it.rows[it.index]
	it.index++
	if it.cancel != nil {
		it.cancel()
	}
	return row, true, nil
}

func (it *p10625LifecycleIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *p10625LifecycleIterator) tableIteratorCleanupPending() bool { return false }

func TestFillUpJoinFilterCancellationThenCloseReleasesBothSources(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	leftRow := mustRecord(t, RecordField{Name: "id", Value: NullValue()})
	leftSource := &p10625LifecycleIterator{
		rows:   []Value{leftRow},
		cancel: cancel,
	}
	left, err := NewLazyTable([]TableColumn{{Name: "id", TypeName: "number", Optional: true}}, func() (TableRowIterator, error) {
		return leftSource, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	filledValue, err := tableFillUp([]Value{TableValue(left), ListValue(TextValue("id"))}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	filled, _ := filledValue.Table()

	rightRow := mustRecord(t,
		RecordField{Name: "key", Value: NumberFromInt64(1)},
		RecordField{Name: "label", Value: TextValue("one")},
	)
	rightSource := &p10625LifecycleIterator{rows: []Value{rightRow}}
	right, err := NewLazyTable([]TableColumn{{Name: "key", TypeName: "number"}, {Name: "label", TypeName: "text"}}, func() (TableRowIterator, error) {
		return rightSource, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	joined, err := filled.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	predicate := FunctionValue(&NativeFunction{
		Name:       "P10625Keep",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func([]Value) (Value, error) {
			return LogicalValue(true), nil
		},
	})
	filtered, err := joined.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := filtered.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	_, hasRow, nextErr := iterator.Next(NewEvaluationContextWithContext(host))
	if hasRow || !errors.Is(nextErr, context.Canceled) {
		t.Fatalf("Next = (hasRow=%v, err=%v), want cancellation while FillUp buffers", hasRow, nextErr)
	}
	if leftSource.nextCalls != 1 || leftSource.closeCalls != 0 {
		t.Fatalf("left source after cancellation: Next=%d Close=%d, want 1/0", leftSource.nextCalls, leftSource.closeCalls)
	}
	if rightSource.closeCalls != 1 {
		t.Fatalf("right build source Close calls=%d, want 1 after Join materialization", rightSource.closeCalls)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("Close after cancellation: %v", err)
	}
	if leftSource.closeCalls != 1 || rightSource.closeCalls != 1 {
		t.Fatalf("source close counts after cleanup: left=%d right=%d, want 1/1", leftSource.closeCalls, rightSource.closeCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("repeated Close: %v", err)
	}
	if leftSource.closeCalls != 1 || rightSource.closeCalls != 1 {
		t.Fatalf("repeated Close reclosed a source: left=%d right=%d", leftSource.closeCalls, rightSource.closeCalls)
	}
}

func TestFillUpJoinFilterPropagatesFillUpSourceCloseFailureOnce(t *testing.T) {
	leftCloseErr := errors.New("FillUp source close failed")

	leftRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	leftSource := &p10625LifecycleIterator{rows: []Value{leftRow}, closeErr: leftCloseErr}
	left, err := NewLazyTable([]TableColumn{{Name: "id", TypeName: "number"}}, func() (TableRowIterator, error) {
		return leftSource, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	filledValue, err := tableFillUp([]Value{TableValue(left), ListValue(TextValue("id"))}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	filled, _ := filledValue.Table()

	rightRow := mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)})
	rightSource := &p10625LifecycleIterator{rows: []Value{rightRow}}
	right, err := NewLazyTable([]TableColumn{{Name: "key", TypeName: "number"}}, func() (TableRowIterator, error) {
		return rightSource, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := filled.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := joined.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	_, hasRow, nextErr := iterator.Next(NewEvaluationContext())
	if hasRow || !errors.Is(nextErr, leftCloseErr) {
		t.Fatalf("Next = (hasRow=%v, err=%v), want FillUp source close failure", hasRow, nextErr)
	}
	if leftSource.closeCalls != 1 || rightSource.closeCalls != 1 {
		t.Fatalf("source close counts after terminal error: left=%d right=%d, want 1/1", leftSource.closeCalls, rightSource.closeCalls)
	}
	t.Logf("terminal iterator diagnostics: type=%T completed=%v pending=%v stable-terminal=%v", iterator, tableIteratorCompletedCloseDiagnostic(iterator), tableIteratorPendingCloseAttemptDiagnostic(iterator), tableIteratorStableTerminalError(iterator))
	if validator, ok := iterator.(*validatingTableIterator); ok {
		t.Logf("outer validator diagnostics: child=%T terminal=%v close=%v pending-child=%v completed-child=%v terminal-reported=%t close-only-reported=%t", validator.inner, validator.terminalErr, validator.closeErr, validator.pendingChildErr, tableIteratorCompletedCloseDiagnostic(validator.inner), validator.terminalErrReportedToClose, validator.completedCloseOnlyReportedToClose)
		if join, ok := validator.inner.(*streamJoinIterator); ok {
			t.Logf("Join before explicit Close: terminal=%v terminal-result=%v terminal-reported=%t close=%v pending-child=%v completed-left=%v left=%T left-close-complete=%t closed-result=%v", join.terminalErr, join.terminalResultErr, join.terminalErrReportedToClose, join.closeErr, join.pendingChildErr, tableIteratorCompletedCloseDiagnostic(join.left), join.left, join.leftCloseComplete, join.closedResultErr)
		}
	}
	// A terminal Next result is immutable: replay it without polling either source.
	leftNextCalls, rightNextCalls := leftSource.nextCalls, rightSource.nextCalls
	_, replayHasRow, replayErr := iterator.Next(NewEvaluationContext())
	if replayHasRow || !errors.Is(replayErr, leftCloseErr) {
		t.Fatalf("repeated Next = (hasRow=%v, err=%v), want the original FillUp source close failure", replayHasRow, replayErr)
	}
	if leftSource.nextCalls != leftNextCalls || rightSource.nextCalls != rightNextCalls {
		t.Fatalf("repeated Next polled a source: left Next=%d (was %d), right Next=%d (was %d)", leftSource.nextCalls, leftNextCalls, rightSource.nextCalls, rightNextCalls)
	}
	if closeErr := iterator.Close(); closeErr != nil {
		t.Fatalf("Close after terminal failure=%v, want cleanup already completed", closeErr)
	}
	if leftSource.closeCalls != 1 || rightSource.closeCalls != 1 {
		t.Fatalf("source close counts after cleanup: left=%d right=%d, want 1/1", leftSource.closeCalls, rightSource.closeCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("repeated Close after terminal Next: %v", err)
	}
	if leftSource.closeCalls != 1 || rightSource.closeCalls != 1 {
		t.Fatalf("repeated Close reclosed a source: left=%d right=%d, want 1/1", leftSource.closeCalls, rightSource.closeCalls)
	}
}
