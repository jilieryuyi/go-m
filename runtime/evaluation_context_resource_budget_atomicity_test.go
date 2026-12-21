package runtime

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
)

func TestConsumeResourcesDoesNotPartiallyChargeWhenByteBudgetRejects(t *testing.T) {
	evaluation := NewEvaluationContextWithLimits(nil, 100, 8)

	err := evaluation.consumeResources(3, 9)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("consumeResources error = %v, want byte budget limit", err)
	}
	if got := evaluation.RowsConsumed(); got != 0 {
		t.Fatalf("rows consumed after rejected combined reservation = %d, want 0", got)
	}
	if got := evaluation.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed after rejected combined reservation = %d, want 0", got)
	}
}

func TestConsumeResourcesDoesNotPartiallyChargeWhenRowBudgetRejects(t *testing.T) {
	evaluation := NewEvaluationContextWithLimits(nil, 2, 128)

	err := evaluation.consumeResources(3, 64)
	if !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("consumeResources error = %v, want row budget limit", err)
	}
	if got := evaluation.RowsConsumed(); got != 0 {
		t.Fatalf("rows consumed after rejected combined reservation = %d, want 0", got)
	}
	if got := evaluation.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed after rejected combined reservation = %d, want 0", got)
	}
}

func TestConsumeResourcesConcurrentAdmissionIsAtomic(t *testing.T) {
	const (
		attempts = 128
		admitted = 64
		bytesEach = 16
	)
	evaluation := NewEvaluationContextWithLimits(nil, admitted, admitted*bytesEach)

	var accepted atomic.Int64
	var wait sync.WaitGroup
	errs := make(chan error, attempts)
	for i := 0; i < attempts; i++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			err := evaluation.consumeResources(1, bytesEach)
			if err == nil {
				accepted.Add(1)
				return
			}
			errs <- err
		}()
	}
	wait.Wait()
	close(errs)

	for err := range errs {
		if !errors.Is(err, ErrEvaluationRowLimit) && !errors.Is(err, ErrEvaluationByteLimit) {
			t.Fatalf("unexpected reservation error: %v", err)
		}
	}
	if got := accepted.Load(); got != admitted {
		t.Fatalf("accepted reservations = %d, want %d", got, admitted)
	}
	if got := evaluation.RowsConsumed(); got != admitted {
		t.Fatalf("rows consumed = %d, want %d", got, admitted)
	}
	if got, want := evaluation.BytesConsumed(), int64(admitted*bytesEach); got != want {
		t.Fatalf("bytes consumed = %d, want %d", got, want)
	}
}
