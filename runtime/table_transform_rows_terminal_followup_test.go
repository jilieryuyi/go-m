package runtime

import (
	"errors"
	"testing"
)

type transformRowsReadCloseIterator struct {
	readErr error
	closeErr error
	closeCalls int
}

func (it *transformRowsReadCloseIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, it.readErr
}

func (it *transformRowsReadCloseIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *transformRowsReadCloseIterator) tableIteratorCleanupPending() bool { return false }

func TestTransformRowsCachesPermanentIteratorOpenFailure(t *testing.T) {
	openErr := errors.New("source factory failed")
	opens := 0
	table, err := NewLazyTable([]TableColumn{{Name:"id"}}, func() (TableRowIterator, error) {
		opens++
		return nil, openErr
	})
	if err != nil { t.Fatal(err) }
	identity := FunctionValue(&NativeFunction{
		Name:"Identity",
		Parameters:[]NativeParameter{{Name:"row"}},
		Implementation:func(args []Value) (Value,error) { return args[0],nil },
	})
	result, err := tableTransformRows([]Value{TableValue(table), identity}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	for i:=0; i<2; i++ {
		_, readErr := result.ListItem(NewEvaluationContext(), 0)
		if !errors.Is(readErr, openErr) {
			t.Fatalf("ListItem attempt %d error=%v, want cached open failure", i+1, readErr)
		}
	}
	if opens != 1 { t.Fatalf("source factory calls=%d, want 1", opens) }
}

func TestTransformRowsAggregatesTerminalReadAndCloseFailures(t *testing.T) {
	readErr := errors.New("source read failed")
	closeErr := errors.New("source close failed")
	source := &transformRowsReadCloseIterator{readErr:readErr, closeErr:closeErr}
	table, err := NewLazyTable([]TableColumn{{Name:"id"}}, func() (TableRowIterator,error) {
		return source,nil
	})
	if err != nil { t.Fatal(err) }
	identity := FunctionValue(&NativeFunction{
		Name:"Identity",
		Parameters:[]NativeParameter{{Name:"row"}},
		Implementation:func(args []Value) (Value,error) { return args[0],nil },
	})
	result, err := tableTransformRows([]Value{TableValue(table),identity},NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	for i:=0; i<2; i++ {
		_, readErr := result.ListItem(NewEvaluationContext(),0)
		if !errors.Is(readErr,source.readErr) || !errors.Is(readErr,source.closeErr) {
			t.Fatalf("ListItem attempt %d error=%v, want read and close failures",i+1,readErr)
		}
	}
	if source.closeCalls != 1 { t.Fatalf("source close calls=%d, want exactly one",source.closeCalls) }
}

func TestTransformRowsReachingEOFDoesNotReopenSource(t *testing.T) {
	opens, closes := 0,0
	table, err := NewLazyTable([]TableColumn{{Name:"id"}},func()(TableRowIterator,error){
		opens++
		return &countingTransformRowsIterator{onClose:func(){closes++}},nil
	})
	if err != nil { t.Fatal(err) }
	identity := FunctionValue(&NativeFunction{
		Name:"Identity",
		Parameters:[]NativeParameter{{Name:"row"}},
		Implementation:func(args []Value)(Value,error){return args[0],nil},
	})
	result, err := tableTransformRows([]Value{TableValue(table),identity},NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	for i:=0;i<3;i++ {
		if _, readErr := result.ListItem(NewEvaluationContext(),int64(i)); !errors.Is(readErr,ErrListIndexOutOfRange) {
			t.Fatalf("ListItem(%d) error=%v, want out of range",i,readErr)
		}
	}
	if opens != 1 || closes != 1 { t.Fatalf("source opens/closes=%d/%d, want 1/1",opens,closes) }
}


type retryableTransformRowsCloseIterator struct {
	nextCalls int
	nextErr error
	closeCalls int
	pending bool
	closeFailure error
}

func (it *retryableTransformRowsCloseIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	return Value{}, false, it.nextErr
}

func (it *retryableTransformRowsCloseIterator) Close() error {
	it.closeCalls++
	if it.pending {
		it.pending = false
		return it.closeFailure
	}
	return nil
}

func (it *retryableTransformRowsCloseIterator) tableIteratorCleanupPending() bool {
	return it.pending
}

func TestTransformRowsRetriesPendingSourceCloseAfterTerminalPublication(t *testing.T) {
	readFailure := errors.New("terminal source read failure")
	closeFailure := errors.New("temporary source close failure")
	source := &retryableTransformRowsCloseIterator{nextErr: readFailure, pending: true, closeFailure: closeFailure}
	opens := 0
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		opens++
		return source, nil
	})
	if err != nil { t.Fatal(err) }
	transformCalls := 0
	identity := FunctionValue(&NativeFunction{
		Name: "Identity",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func(args []Value) (Value, error) { transformCalls++; return args[0], nil },
	})
	result, err := tableTransformRows([]Value{TableValue(table), identity}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	_, firstErr := result.ListItem(NewEvaluationContext(), 0)
	if !errors.Is(firstErr, readFailure) || !errors.Is(firstErr, closeFailure) {
		t.Fatalf("first ListItem error=%v, want read and initial close failures", firstErr)
	}
	if source.closeCalls != 1 { t.Fatalf("Close calls after first attempt=%d, want 1", source.closeCalls) }
	_, secondErr := result.ListItem(NewEvaluationContext(), 0)
	if !errors.Is(secondErr, readFailure) || !errors.Is(secondErr, closeFailure) {
		t.Fatalf("second ListItem error=%v, want stable cached terminal diagnostics", secondErr)
	}
	if source.closeCalls != 2 { t.Fatalf("Close calls after retry=%d, want 2", source.closeCalls) }
	if opens != 1 { t.Fatalf("source opens=%d, want 1", opens) }
	if source.nextCalls != 1 { t.Fatalf("source Next calls=%d, want 1", source.nextCalls) }
	if transformCalls != 0 { t.Fatalf("transform calls=%d, want 0 after source read failure", transformCalls) }
	_, thirdErr := result.ListItem(NewEvaluationContext(), 0)
	if !errors.Is(thirdErr, readFailure) || !errors.Is(thirdErr, closeFailure) {
		t.Fatalf("third ListItem error=%v, want stable cached terminal diagnostics", thirdErr)
	}
	if source.closeCalls != 2 { t.Fatalf("Close calls after cached failure=%d, want 2", source.closeCalls) }
}
