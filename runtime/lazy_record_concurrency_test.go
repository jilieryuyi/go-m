package runtime

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestLazyRecordConcurrentFieldAccessSharesEvaluation(t *testing.T) {
	const callers = 16
	started := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseNow := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(releaseNow)
	var evaluations int32
	field := NewThunk(func(*EvaluationContext) (Value, error) {
		if atomic.AddInt32(&evaluations, 1) == 1 {
			close(started)
		}
		<-release
		return NumberFromInt64(271), nil
	})
	record := lazyRecordValue([]LazyRecordField{
		{Name: "Shared", Thunk: field},
		{Name: "Unused", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(999), nil
		})},
	})

	type result struct {
		value Value
		found bool
		err   error
	}
	results := make(chan result, callers)
	registered := make(chan struct{}, callers)
	var ready sync.WaitGroup
	ready.Add(callers)
	var start sync.WaitGroup
	start.Add(1)
	for i := 0; i < callers; i++ {
		host := &afterFuncObservedContext{Context: context.Background(), registered: make(chan struct{})}
		go func(ctx *afterFuncObservedContext) {
			ready.Done()
			start.Wait()
			value, found, err := record.FieldWithContext("Shared", NewEvaluationContextWithContext(ctx))
			results <- result{value: value, found: found, err: err}
		}(host)
		go func(ctx *afterFuncObservedContext) {
			select {
			case <-ctx.registered:
				registered <- struct{}{}
			case <-release:
			}
		}(host)
	}
	ready.Wait()
	start.Done()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("lazy field evaluator did not start")
	}
	for i := 0; i < callers-1; i++ {
		select {
		case <-registered:
		case <-time.After(time.Second):
			t.Fatal("caller did not reach the thunk condition-variable wait path")
		}
	}
	// Every waiter has now registered its wake-up hook and reached the
	// condition-variable wait path before the owner is allowed to finish.
	releaseNow()

	for i := 0; i < callers; i++ {
		select {
		case got := <-results:
			if got.err != nil || !got.found || got.value.String() != "271" {
				t.Fatalf("caller %d got (%v, %v, %v), want (271, true, nil)", i, got.value, got.found, got.err)
			}
		case <-time.After(time.Second):
			t.Fatalf("caller %d blocked while reading shared lazy field", i)
		}
	}
	if got := atomic.LoadInt32(&evaluations); got != 1 {
		t.Fatalf("field evaluations = %d, want exactly one shared evaluation", got)
	}
	if _, found, err := record.FieldWithContext("Missing", NewEvaluationContext()); err != nil || found {
		t.Fatalf("missing field lookup = found %v, err %v; want false, nil", found, err)
	}
	if got := atomic.LoadInt32(&evaluations); got != 1 {
		t.Fatalf("missing field lookup evaluated a field: calls = %d", got)
	}
}

func TestLazyRecordFieldAccessDoesNotForceUnrequestedFields(t *testing.T) {
	var requested, unrequested int32
	record := lazyRecordValue([]LazyRecordField{
		{Name: "Requested", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			atomic.AddInt32(&requested, 1)
			return TextValue("ready"), nil
		})},
		{Name: "Unrequested", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			atomic.AddInt32(&unrequested, 1)
			return TextValue("not evaluated"), nil
		})},
	})
	value, found, err := record.FieldWithContext("Requested", NewEvaluationContext())
	if err != nil || !found || value.String() != `"ready"` {
		t.Fatalf("requested field = %v, %v, %v", value, found, err)
	}
	if atomic.LoadInt32(&requested) != 1 || atomic.LoadInt32(&unrequested) != 0 {
		t.Fatalf("evaluation counts requested=%d unrequested=%d; want 1, 0", requested, unrequested)
	}
}

func TestLazyListConcurrentItemAccessSharesEvaluation(t *testing.T) {
	const callers = 16
	started := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseNow := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(releaseNow)
	var evaluations int32
	item := NewThunk(func(*EvaluationContext) (Value, error) {
		if atomic.AddInt32(&evaluations, 1) == 1 {
			close(started)
		}
		<-release
		return NumberFromInt64(272), nil
	})
	list := lazyListValue([]*Thunk{
		item,
		NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(273), nil
		}),
	})

	type result struct {
		value Value
		err   error
	}
	results := make(chan result, callers)
	registered := make(chan struct{}, callers)
	var ready sync.WaitGroup
	ready.Add(callers)
	var start sync.WaitGroup
	start.Add(1)
	for i := 0; i < callers; i++ {
		host := &afterFuncObservedContext{Context: context.Background(), registered: make(chan struct{})}
		go func(ctx *afterFuncObservedContext) {
			ready.Done()
			start.Wait()
			value, err := list.ListItem(NewEvaluationContextWithContext(ctx), 0)
			results <- result{value: value, err: err}
		}(host)
		go func(ctx *afterFuncObservedContext) {
			select {
			case <-ctx.registered:
				registered <- struct{}{}
			case <-release:
			}
		}(host)
	}
	ready.Wait()
	start.Done()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("lazy list item evaluator did not start")
	}
	for i := 0; i < callers-1; i++ {
		select {
		case <-registered:
		case <-time.After(time.Second):
			t.Fatal("caller did not reach the thunk condition-variable wait path")
		}
	}
	releaseNow()
	for i := 0; i < callers; i++ {
		select {
		case got := <-results:
			if got.err != nil || got.value.String() != "272" {
				t.Fatalf("caller %d got (%v, %v), want (272, nil)", i, got.value, got.err)
			}
		case <-time.After(time.Second):
			t.Fatalf("caller %d blocked while reading shared lazy list item", i)
		}
	}
	if got := atomic.LoadInt32(&evaluations); got != 1 {
		t.Fatalf("lazy item evaluations = %d, want exactly one", got)
	}
	// A different index is independent and remains lazy until requested.
	if got := atomic.LoadInt32(&evaluations); got != 1 {
		t.Fatalf("reading index zero unexpectedly evaluated another item: %d", got)
	}
	second, err := list.ListItem(NewEvaluationContext(), 1)
	if err != nil || second.String() != "273" {
		t.Fatalf("second item = %v, %v; want 273", second, err)
	}
	if got := atomic.LoadInt32(&evaluations); got != 1 {
		t.Fatalf("second item changed first-item evaluation count: %d", got)
	}
}

// P10-1839: shape transformations retain the original memoizing thunk. Reads
// through independently transformed records must still share one evaluation.
func TestRecordShapeTransformationsShareConcurrentLazyFieldEvaluation(t *testing.T) {
	const callers = 24
	var evaluations int32
	started := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseNow := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(releaseNow)
	shared := NewThunk(func(*EvaluationContext) (Value, error) {
		if atomic.AddInt32(&evaluations, 1) == 1 {
			close(started)
		}
		<-release
		return NumberFromInt64(1839), nil
	})
	source := lazyRecordValue([]LazyRecordField{
		{Name: "Original", Thunk: shared},
		{Name: "Discarded", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			t.Error("shape transformation forced a discarded field")
			return Value{}, nil
		})},
	})
	selected, err := recordSelectFields([]Value{source, TextValue("Original")}, NewEvaluationContext())
	if err != nil {
		t.Fatalf("SelectFields: %v", err)
	}
	renamed, err := recordRenameFields([]Value{source, ListValue(ListValue(TextValue("Original"), TextValue("Renamed")))}, NewEvaluationContext())
	if err != nil {
		t.Fatalf("RenameFields: %v", err)
	}
	if atomic.LoadInt32(&evaluations) != 0 {
		t.Fatal("shape transformation forced the shared field")
	}

	type readResult struct {
		value Value
		found bool
		err   error
	}
	results := make(chan readResult, callers)
	var ready sync.WaitGroup
	ready.Add(callers)
	start := make(chan struct{})
	for i := 0; i < callers; i++ {
		i := i
		go func() {
			ready.Done()
			<-start
			record, name := selected, "Original"
			if i%2 != 0 {
				record, name = renamed, "Renamed"
			}
			value, found, readErr := record.FieldWithContext(name, NewEvaluationContext())
			results <- readResult{value: value, found: found, err: readErr}
		}()
	}
	ready.Wait()
	close(start)
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("shared field evaluator did not start")
	}
	// Keep the evaluator in flight briefly so callers from both transformed
	// records contend on the same thunk state.
	time.Sleep(10 * time.Millisecond)
	releaseNow()
	for i := 0; i < callers; i++ {
		select {
		case got := <-results:
			if got.err != nil || !got.found || got.value.String() != "1839" {
				t.Fatalf("caller %d = (%v, %v, %v), want (1839, true, nil)", i, got.value, got.found, got.err)
			}
		case <-time.After(time.Second):
			t.Fatalf("caller %d remained blocked", i)
		}
	}
	if got := atomic.LoadInt32(&evaluations); got != 1 {
		t.Fatalf("shared thunk evaluations = %d, want exactly one", got)
	}
}
