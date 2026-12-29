package runtime

import (
	"errors"
	goruntime "runtime"
	"sync"
	"testing"
	"time"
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
		// A failed close keeps ownership pending; only a later successful
		// attempt completes cleanup and allows the caller to detach the source.
		if it.closeCalls == 1 {
			return it.closeFailure
		}
		it.pending = false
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


func waitForTransformRowsGeneratorWaiters(t *testing.T, value Value, want int) {
	t.Helper()
	if value.listGenerator == nil {
		t.Fatal("expected list generator")
	}
	deadline := time.Now().Add(time.Second)
	for {
		value.listGenerator.mu.Lock()
		waiters := value.listGenerator.waiters
		value.listGenerator.mu.Unlock()
		if waiters >= want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("list generator waiters=%d, want at least %d", waiters, want)
		}
		goruntime.Gosched()
	}
}

type concurrentRetryTransformRowsCloseIterator struct {
	mu sync.Mutex
	nextCalls int
	closeCalls int
	readErr error
	closeErr error
	closeStarted chan struct{}
	releaseFirst chan struct{}
}

func (it *concurrentRetryTransformRowsCloseIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.mu.Lock()
	it.nextCalls++
	it.mu.Unlock()
	return Value{}, false, it.readErr
}

func (it *concurrentRetryTransformRowsCloseIterator) Close() error {
	it.mu.Lock()
	it.closeCalls++
	attempt := it.closeCalls
	it.mu.Unlock()
	if attempt == 1 {
		close(it.closeStarted)
		<-it.releaseFirst
		return it.closeErr
	}
	return nil
}

func (it *concurrentRetryTransformRowsCloseIterator) tableIteratorCleanupPending() bool {
	it.mu.Lock()
	defer it.mu.Unlock()
	return it.closeCalls == 1
}

func TestTransformRowsSerializesConcurrentTerminalCleanupRetries(t *testing.T) {
	readErr := errors.New("terminal source read failure")
	closeErr := errors.New("first source close attempt failed")
	source := &concurrentRetryTransformRowsCloseIterator{
		readErr: readErr,
		closeErr: closeErr,
		closeStarted: make(chan struct{}),
		releaseFirst: make(chan struct{}),
	}
	opens := 0
	table, err := NewLazyTable([]TableColumn{{Name:"id"}}, func() (TableRowIterator, error) {
		opens++
		return source, nil
	})
	if err != nil { t.Fatal(err) }
	identity := FunctionValue(&NativeFunction{
		Name:"Identity",
		Parameters:[]NativeParameter{{Name:"row"}},
		Implementation:func(args []Value) (Value, error) { return args[0], nil },
	})
	result, err := tableTransformRows([]Value{TableValue(table), identity}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }

	firstDone := make(chan error, 1)
	go func() {
		_, err := result.ListItem(NewEvaluationContext(), 0)
		firstDone <- err
	}()
	<-source.closeStarted

	secondStarted := make(chan struct{})
	secondDone := make(chan error, 1)
	go func() {
		close(secondStarted)
		_, err := result.ListItem(NewEvaluationContext(), 0)
		secondDone <- err
	}()
	<-secondStarted
	// Ensure the second ListItem has actually joined the in-flight production
	// before allowing the first Close attempt to finish. Otherwise the test
	// could accidentally exercise a sequential retry depending on scheduling.
	waitForTransformRowsGeneratorWaiters(t, result, 1)
	close(source.releaseFirst)

	firstErr := <-firstDone
	if !errors.Is(firstErr, readErr) || !errors.Is(firstErr, closeErr) {
		t.Fatalf("first concurrent ListItem error=%v, want source and first-close errors", firstErr)
	}
	secondErr := <-secondDone
	if !errors.Is(secondErr, readErr) {
		t.Fatalf("second concurrent ListItem error=%v, want cached source error", secondErr)
	}
	if errors.Is(secondErr, closeErr) {
		t.Fatalf("second concurrent ListItem retained recovered attempt-local close error: %v", secondErr)
	}
	source.mu.Lock()
	nextCalls, closeCalls := source.nextCalls, source.closeCalls
	source.mu.Unlock()
	if opens != 1 || nextCalls != 1 || closeCalls != 2 {
		t.Fatalf("opens/Next/Close=%d/%d/%d, want 1/1/2", opens, nextCalls, closeCalls)
	}
}
