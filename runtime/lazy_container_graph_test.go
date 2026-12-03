package runtime

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestNestedRecordListConcurrentAccessSharesSingleEvaluation(t *testing.T) {
	const callers = 12
	started := make(chan struct{})
	release := make(chan struct{})
	var evaluations int32
	item := NewThunk(func(*EvaluationContext) (Value, error) {
		if atomic.AddInt32(&evaluations, 1) == 1 {
			close(started)
		}
		<-release
		return NumberFromInt64(276), nil
	})
	list := lazyListValue([]*Thunk{item})
	record := lazyRecordValue([]LazyRecordField{{
		Name: "Rows",
		Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return list, nil
		}),
	}})

	type result struct {
		value Value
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
			evalContext := NewEvaluationContextWithContext(ctx)
			rows, found, err := record.FieldWithContext("Rows", evalContext)
			if err == nil && !found {
				err = ErrUnknownBinding
			}
			var value Value
			if err == nil {
				value, err = rows.ListItem(evalContext, 0)
			}
			results <- result{value: value, err: err}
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
		t.Fatal("nested list item evaluator did not start")
	}
	for i := 0; i < callers-1; i++ {
		select {
		case <-registered:
		case <-time.After(time.Second):
			t.Fatal("caller did not register its cancellation wake-up hook")
		}
	}
	close(release)
	for i := 0; i < callers; i++ {
		select {
		case got := <-results:
			if got.err != nil || got.value.String() != "276" {
				t.Fatalf("caller %d got (%v, %v), want (276, nil)", i, got.value, got.err)
			}
		case <-time.After(time.Second):
			t.Fatalf("caller %d blocked in nested container access", i)
		}
	}
	if got := atomic.LoadInt32(&evaluations); got != 1 {
		t.Fatalf("nested list item evaluations = %d, want exactly one", got)
	}
}

func TestEvaluationContextDetectsCycleAcrossThunkRecordAndList(t *testing.T) {
	var outer *Thunk
	inner := NewThunk(func(context *EvaluationContext) (Value, error) {
		return outer.Force(context)
	})
	rows := lazyListValue([]*Thunk{inner})
	record := lazyRecordValue([]LazyRecordField{{
		Name: "Rows",
		Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return rows, nil
		}),
	}})
	outer = NewThunk(func(context *EvaluationContext) (Value, error) {
		value, found, err := record.FieldWithContext("Rows", context)
		if err != nil {
			return Value{}, err
		}
		if !found {
			return Value{}, ErrUnknownBinding
		}
		return value.ListItem(context, 0)
	})

	_, err := outer.Force(NewEvaluationContext())
	if err != ErrCyclicThunk {
		t.Fatalf("mixed thunk/record/list cycle error = %v, want ErrCyclicThunk", err)
	}
}
