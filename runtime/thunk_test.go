package runtime

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
)

func TestThunkEvaluatesLazilyAndMemoizesValue(t *testing.T) {
	var calls int32
	thunk := NewThunk(func(*EvaluationContext) (Value, error) {
		atomic.AddInt32(&calls, 1)
		return TextValue("computed"), nil
	})
	if got := atomic.LoadInt32(&calls); got != 0 {
		t.Fatalf("evaluator ran before force: %d", got)
	}
	for i := 0; i < 2; i++ {
		value, err := thunk.Force(nil)
		if err != nil || value.String() != ""computed"" {
			t.Fatalf("Force() = %v, %v", value, err)
		}
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("evaluator calls = %d, want 1", got)
	}
}

func TestThunkMemoizesErrors(t *testing.T) {
	want := errors.New("source failed")
	var calls int32
	thunk := NewThunk(func(*EvaluationContext) (Value, error) {
		atomic.AddInt32(&calls, 1)
		return Value{}, want
	})
	for i := 0; i < 2; i++ {
		_, err := thunk.Force(nil)
		if !errors.Is(err, want) {
			t.Fatalf("Force() error = %v, want %v", err, want)
		}
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("evaluator calls = %d, want 1", got)
	}
}

func TestThunkDetectsRecursiveEvaluation(t *testing.T) {
	var thunk *Thunk
	thunk = NewThunk(func(context *EvaluationContext) (Value, error) {
		return thunk.Force(context)
	})
	_, err := thunk.Force(nil)
	if !errors.Is(err, ErrCyclicThunk) {
		t.Fatalf("Force() error = %v, want ErrCyclicThunk", err)
	}
}

func TestThunkConcurrentForceEvaluatesOnce(t *testing.T) {
	var calls int32
	start := make(chan struct{})
	thunk := NewThunk(func(*EvaluationContext) (Value, error) {
		atomic.AddInt32(&calls, 1)
		<-start
		return NumberFromInt64(42), nil
	})
	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			value, err := thunk.Force(nil)
			if err == nil && value.String() != "42" {
				err = errors.New("unexpected forced value")
			}
			errs <- err
		}()
	}
	for atomic.LoadInt32(&calls) == 0 {
		// Wait until the first worker enters the evaluator before releasing it.
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("evaluator calls = %d, want 1", got)
	}
}

func TestThunkRecoversEvaluatorPanic(t *testing.T) {
	thunk := NewThunk(func(*EvaluationContext) (Value, error) {
		panic("boom")
	})
	_, err := thunk.Force(nil)
	if err == nil {
		t.Fatal("expected panic to become an error")
	}
	if _, again := thunk.Force(nil); again == nil || again.Error() != err.Error() {
		t.Fatalf("panic error was not memoized: first=%v second=%v", err, again)
	}
}

func TestThunkRejectsNilEvaluator(t *testing.T) {
	thunk := NewThunk(nil)
	_, err := thunk.Force(nil)
	if !errors.Is(err, ErrInvalidThunk) {
		t.Fatalf("Force() error = %v, want ErrInvalidThunk", err)
	}
}
