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
		err error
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
			<-ctx.registered
			registered <- struct{}{}
		}(host)
	}
	ready.Wait()
	start.Done()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("lazy field evaluator did not start")
	}
	for i := 0; i < callers; i++ {
		select {
		case <-registered:
		case <-time.After(time.Second):
			t.Fatal("caller did not reach the thunk condition-variable wait path")
		}
	}
	// Every caller has now registered its wake-up hook and reached the
	// condition-variable wait path before the owner is allowed to finish.
	close(release)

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
	if err != nil || !found || value.String() != ""ready"" {
		t.Fatalf("requested field = %v, %v, %v", value, found, err)
	}
	if atomic.LoadInt32(&requested) != 1 || atomic.LoadInt32(&unrequested) != 0 {
		t.Fatalf("evaluation counts requested=%d unrequested=%d; want 1, 0", requested, unrequested)
	}
}
