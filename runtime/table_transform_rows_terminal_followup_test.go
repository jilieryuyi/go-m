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
