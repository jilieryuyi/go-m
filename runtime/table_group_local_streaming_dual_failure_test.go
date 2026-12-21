package runtime

import (
	"errors"
	"testing"
)

type p8207GroupDualFailureSource struct {
	nextErr error
	closeErr error
	nextCalls int
	closeCalls int
}

func (it *p8207GroupDualFailureSource) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	return Value{}, false, it.nextErr
}

func (it *p8207GroupDualFailureSource) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *p8207GroupDualFailureSource) tableIteratorCleanupPending() bool { return false }

func TestLocalStreamingGroupPreservesReadAndCloseFailures(t *testing.T) {
	readFailure := errors.New("group source read failed")
	closeFailure := errors.New("group source close failed")
	source := &p8207GroupDualFailureSource{nextErr: readFailure, closeErr: closeFailure}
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
	iterator, err := grouped.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	_, ok, firstErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(firstErr, readFailure) || !errors.Is(firstErr, closeFailure) {
		t.Fatalf("Next()=(ok=%t, err=%v), want both read and close failures", ok, firstErr)
	}
	_, ok, retryErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(retryErr, readFailure) || !errors.Is(retryErr, closeFailure) {
		t.Fatalf("repeated Next()=(ok=%t, err=%v), want both cached failures", ok, retryErr)
	}
	if closeErr := iterator.Close(); !errors.Is(closeErr, closeFailure) {
		t.Fatalf("Close()=%v, want cached close failure", closeErr)
	}
	if source.nextCalls != 1 || source.closeCalls != 1 {
		t.Fatalf("source calls Next=%d Close=%d, want 1/1", source.nextCalls, source.closeCalls)
	}
}
