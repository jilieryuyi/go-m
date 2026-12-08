package runtime

import (
	"errors"
	"strings"
	"sync"
	"testing"
)

func TestListGeneratorReleasesProducerAfterEOF(t *testing.T) {
	calls := 0
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		calls++
		if index == 0 {
			return NumberFromInt64(10), true, nil
		}
		return Value{}, false, nil
	}
	list := Value{kind: KindList, listGenerator: generator}

	first, err := list.ListItem(NewEvaluationContext(), 0)
	if err != nil || first.String() != "10" {
		t.Fatalf("first item = %s, err=%v; want 10", first.String(), err)
	}
	if _, err := list.ListItem(NewEvaluationContext(), 1); !errors.Is(err, ErrListIndexOutOfRange) {
		t.Fatalf("EOF error = %v, want ErrListIndexOutOfRange", err)
	}
	if generator.next != nil {
		t.Fatal("producer callback retained after EOF")
	}
	if calls != 2 {
		t.Fatalf("producer calls = %d, want value plus EOF probe", calls)
	}
	if _, err := list.ListItem(NewEvaluationContext(), 0); err != nil {
		t.Fatalf("cached item after producer release: %v", err)
	}
	if calls != 2 {
		t.Fatalf("cached read called producer again: calls=%d", calls)
	}
}

func TestListGeneratorReleasesProducerAfterPermanentError(t *testing.T) {
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, _ int64) (Value, bool, error) {
		return Value{}, false, ErrTypeMismatch
	}
	list := Value{kind: KindList, listGenerator: generator}

	if _, err := list.ListItem(NewEvaluationContext(), 0); !errors.Is(err, ErrTypeMismatch) {
		t.Fatalf("item error = %v, want ErrTypeMismatch", err)
	}
	if generator.next != nil {
		t.Fatal("producer callback retained after permanent error")
	}
	if _, err := list.ListItem(NewEvaluationContext(), 0); !errors.Is(err, ErrTypeMismatch) {
		t.Fatalf("memoized error = %v, want ErrTypeMismatch", err)
	}
}

func TestListGeneratorRetainsProducerAfterTransientError(t *testing.T) {
	calls := 0
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, _ int64) (Value, bool, error) {
		calls++
		if calls == 1 {
			return Value{}, false, ErrEvaluationRowLimit
		}
		return NumberFromInt64(42), true, nil
	}
	list := Value{kind: KindList, listGenerator: generator}

	if _, err := list.ListItem(NewEvaluationContext(), 0); !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("first item error = %v, want ErrEvaluationRowLimit", err)
	}
	if generator.next == nil {
		t.Fatal("producer callback released after transient error")
	}
	item, err := list.ListItem(NewEvaluationContext(), 0)
	if err != nil || item.String() != "42" {
		t.Fatalf("retried item = %s, err=%v; want 42", item.String(), err)
	}
	if generator.next == nil {
		t.Fatal("producer callback released before EOF")
	}
	if calls != 2 {
		t.Fatalf("producer calls = %d, want 2", calls)
	}
}


func TestListGeneratorRecoversProducerPanicAndReleasesCallback(t *testing.T) {
	calls := 0
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, _ int64) (Value, bool, error) {
		calls++
		panic("producer exploded")
	}
	list := Value{kind: KindList, listGenerator: generator}

	_, firstErr := list.ListItem(NewEvaluationContext(), 0)
	if firstErr == nil || firstErr.Error() != "list generator panic: producer exploded" {
		t.Fatalf("first error = %v, want recovered producer panic", firstErr)
	}
	if generator.next != nil {
		t.Fatal("producer callback retained after permanent panic")
	}
	_, secondErr := list.ListItem(NewEvaluationContext(), 0)
	if secondErr == nil || secondErr.Error() != firstErr.Error() {
		t.Fatalf("memoized error = %v, want %v", secondErr, firstErr)
	}
	if calls != 1 {
		t.Fatalf("producer calls = %d, want 1", calls)
	}
}


func TestListGeneratorLifecycleStateMatrix(t *testing.T) {
	producer := func(*EvaluationContext, int64) (Value, bool, error) {
		return NumberFromInt64(1), true, nil
	}
	permanentErr := errors.New("terminal producer failure")
	tests := []struct {
		name string
		generator *listGeneratorData
		want listGeneratorState
	}{
		{name: "idle", generator: &listGeneratorData{next: producer}, want: listGeneratorIdle},
		{name: "running", generator: &listGeneratorData{generating: true, next: producer}, want: listGeneratorRunning},
		{name: "exhausted by EOF", generator: &listGeneratorData{done: true}, want: listGeneratorExhausted},
		{name: "exhausted without producer", generator: &listGeneratorData{}, want: listGeneratorExhausted},
		{name: "failed", generator: &listGeneratorData{err: permanentErr}, want: listGeneratorFailed},
		{name: "invalid running and EOF", generator: &listGeneratorData{generating: true, done: true, next: producer}, want: listGeneratorInvalid},
		{name: "invalid EOF and error", generator: &listGeneratorData{done: true, err: permanentErr}, want: listGeneratorInvalid},
		{name: "invalid EOF retains producer", generator: &listGeneratorData{done: true, next: producer}, want: listGeneratorInvalid},
		{name: "invalid failure retains producer", generator: &listGeneratorData{err: permanentErr, next: producer}, want: listGeneratorInvalid},
		{name: "invalid terminal pipeline retention", generator: &listGeneratorData{done: true, pipeline: &listTransformPipeline{}}, want: listGeneratorInvalid},
		{name: "pending value", generator: &listGeneratorData{next: producer, hasPendingValue: true, pendingValue: NumberFromInt64(2)}, want: listGeneratorIdle},
		{name: "invalid pending value without flag", generator: &listGeneratorData{next: producer, pendingValue: NumberFromInt64(2)}, want: listGeneratorInvalid},
		{name: "invalid pending value while running", generator: &listGeneratorData{generating: true, next: producer, hasPendingValue: true, pendingValue: NumberFromInt64(2)}, want: listGeneratorInvalid},
		{name: "invalid pending value after EOF", generator: &listGeneratorData{done: true, hasPendingValue: true, pendingValue: NumberFromInt64(2)}, want: listGeneratorInvalid},
		{name: "invalid pending value after failure", generator: &listGeneratorData{err: permanentErr, hasPendingValue: true, pendingValue: NumberFromInt64(2)}, want: listGeneratorInvalid},
		{name: "invalid pending flag without value", generator: &listGeneratorData{next: producer, hasPendingValue: true}, want: listGeneratorInvalid},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := test.generator.lifecycleStateLocked()
			if got != test.want {
				t.Fatalf("lifecycle state = %s, want %s", got, test.want)
			}
		})
	}
}

func TestListGeneratorRejectsInvalidLifecycleBeforeProducing(t *testing.T) {
	calls := 0
	generator := &listGeneratorData{
		generating: true,
		done: true,
		next: func(*EvaluationContext, int64) (Value, bool, error) {
			calls++
			return NumberFromInt64(1), true, nil
		},
	}
	list := Value{kind: KindList, listGenerator: generator}
	_, err := list.ListItem(NewEvaluationContext(), 0)
	if err == nil || !strings.Contains(err.Error(), "invalid list generator lifecycle state") {
		t.Fatalf("error = %v, want invalid lifecycle state", err)
	}
	if calls != 0 {
		t.Fatalf("producer calls = %d, want 0 for invalid state", calls)
	}
}


func TestListGeneratorProductionTransitionSequence(t *testing.T) {
	t.Run("success then transient retry then EOF", func(t *testing.T) {
		generator := &listGeneratorData{next: func(*EvaluationContext, int64) (Value, bool, error) {
			return NumberFromInt64(1), true, nil
		}}
		generator.cond = sync.NewCond(&generator.mu)
		generator.mu.Lock()
		next, index, err := generator.beginProductionLocked()
		if err != nil || next == nil || index != 0 || generator.lifecycleStateLocked() != listGeneratorRunning {
			generator.mu.Unlock()
			t.Fatalf("begin = (callback:%t, index:%d, err:%v), state=%s", next != nil, index, err, generator.lifecycleStateLocked())
		}
		generator.publishProductionLocked(NumberFromInt64(1), true, nil)
		if state := generator.lifecycleStateLocked(); state != listGeneratorIdle {
			generator.mu.Unlock()
			t.Fatalf("state after successful publication = %s, want idle", state)
		}
		if len(generator.items) != 1 || generator.items[0].String() != "1" {
			generator.mu.Unlock()
			t.Fatalf("published items = %v, want [1]", generator.items)
		}
		_, index, err = generator.beginProductionLocked()
		if err != nil || index != 1 {
			generator.mu.Unlock()
			t.Fatalf("second begin index=%d err=%v, want index 1", index, err)
		}
		generator.publishProductionLocked(Value{}, false, ErrEvaluationRowLimit)
		if state := generator.lifecycleStateLocked(); state != listGeneratorIdle {
			generator.mu.Unlock()
			t.Fatalf("state after transient error = %s, want idle", state)
		}
		if generator.next == nil || generator.err != nil || generator.done {
			generator.mu.Unlock()
			t.Fatalf("transient error changed terminal fields: next-nil=%t err=%v done=%t", generator.next == nil, generator.err, generator.done)
		}
		_, index, err = generator.beginProductionLocked()
		if err != nil || index != 1 {
			generator.mu.Unlock()
			t.Fatalf("retry begin index=%d err=%v, want index 1", index, err)
		}
		generator.publishProductionLocked(Value{}, false, nil)
		if state := generator.lifecycleStateLocked(); state != listGeneratorExhausted {
			generator.mu.Unlock()
			t.Fatalf("state after EOF = %s, want exhausted", state)
		}
		if generator.next != nil || generator.pipeline != nil || len(generator.items) != 1 {
			generator.mu.Unlock()
			t.Fatalf("EOF publication retained producer state or changed prefix: next=%t pipeline=%t items=%v", generator.next != nil, generator.pipeline != nil, generator.items)
		}
		generator.mu.Unlock()
	})

	t.Run("permanent error", func(t *testing.T) {
		permanentErr := errors.New("permanent transition failure")
		generator := &listGeneratorData{next: func(*EvaluationContext, int64) (Value, bool, error) {
			return Value{}, false, permanentErr
		}}
		generator.cond = sync.NewCond(&generator.mu)
		generator.mu.Lock()
		if _, _, err := generator.beginProductionLocked(); err != nil {
			generator.mu.Unlock()
			t.Fatal(err)
		}
		generator.publishProductionLocked(Value{}, false, permanentErr)
		if state := generator.lifecycleStateLocked(); state != listGeneratorFailed {
			generator.mu.Unlock()
			t.Fatalf("state after permanent error = %s, want failed", state)
		}
		if generator.err != permanentErr || generator.next != nil || generator.pipeline != nil || generator.done {
			generator.mu.Unlock()
			t.Fatalf("permanent transition fields: err=%v next-nil=%t pipeline-nil=%t done=%t", generator.err, generator.next == nil, generator.pipeline == nil, generator.done)
		}
		generator.mu.Unlock()
	})
}


func TestListGeneratorRejectsInvalidPendingLifecycleBeforePublishing(t *testing.T) {
	permanentErr := errors.New("terminal generator failure")
	producer := func(*EvaluationContext, int64) (Value, bool, error) {
		return NumberFromInt64(99), true, nil
	}
	tests := []struct {
		name      string
		generator *listGeneratorData
	}{
		{
			name: "pending while generating",
			generator: &listGeneratorData{
				generating: true, next: producer,
				hasPendingValue: true, pendingValue: NumberFromInt64(7),
			},
		},
		{
			name: "pending after EOF",
			generator: &listGeneratorData{
				done: true, hasPendingValue: true, pendingValue: NumberFromInt64(7),
			},
		},
		{
			name: "pending after permanent failure",
			generator: &listGeneratorData{
				err: permanentErr, hasPendingValue: true, pendingValue: NumberFromInt64(7),
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			list := Value{kind: KindList, listGenerator: test.generator}
			_, err := list.ListItem(NewEvaluationContext(), 0)
			if err == nil || !strings.Contains(err.Error(), "invalid list generator lifecycle state") {
				t.Fatalf("ListItem error = %v, want invalid lifecycle state", err)
			}
			test.generator.mu.Lock()
			defer test.generator.mu.Unlock()
			if len(test.generator.items) != 0 {
				t.Fatalf("invalid pending state published %d items, want none", len(test.generator.items))
			}
			if !test.generator.hasPendingValue || test.generator.pendingValue.String() != "7" {
				t.Fatalf("invalid pending state was mutated: hasPending=%t pending=%v", test.generator.hasPendingValue, test.generator.pendingValue)
			}
		})
	}
}
