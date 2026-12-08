package runtime

import (
	"errors"
	"sync"
	"testing"
	"unsafe"
)

func TestListWithContextBudgetsMaterializedBackingArrayGrowth(t *testing.T) {
	list := ListValue(NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3))
	valueBytes := int64(unsafe.Sizeof(Value{}))
	// The shared growth policy allocates capacities 1, 2, then 4. Each
	// replacement is charged in full while the previous array is still live.
	wantBytes := valueBytes * (1 + 2 + 4)

	limited := NewEvaluationContextWithLimits(nil, 10, wantBytes-1)
	if _, err := list.ListWithContext(limited); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("ListWithContext error = %v, want byte-limit error", err)
	}
	if got := limited.BytesConsumed(); got != valueBytes*3 {
		t.Fatalf("bytes consumed before rejected growth = %d, want %d", got, valueBytes*3)
	}

	exact := NewEvaluationContextWithLimits(nil, 10, wantBytes)
	got, err := list.ListWithContext(exact)
	if err != nil {
		t.Fatalf("ListWithContext with exact growth budget: %v", err)
	}
	if len(got) != 3 || got[0].String() != "1" || got[2].String() != "3" {
		t.Fatalf("materialized list = %v, want {1, 2, 3}", got)
	}
	if consumed := exact.BytesConsumed(); consumed != wantBytes {
		t.Fatalf("bytes consumed = %d, want %d", consumed, wantBytes)
	}
}

func TestListWithContextEmptyListDoesNotAllocateOutputSlice(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 10, 0)
	got, err := ListValue().ListWithContext(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("materialized empty list length = %d, want 0", len(got))
	}
	if consumed := ctx.BytesConsumed(); consumed != 0 {
		t.Fatalf("empty materialization charged %d bytes, want 0", consumed)
	}
}


func TestListGeneratorBudgetsCacheGrowthAndRetriesWithoutReproducingValue(t *testing.T) {
	calls := 0
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		calls++
		return NumberFromInt64(index + 1), true, nil
	}
	list := Value{kind: KindList, listGenerator: generator}
	valueBytes := int64(unsafe.Sizeof(Value{}))

	firstContext := NewEvaluationContextWithLimits(nil, 10, valueBytes)
	first, err := list.ListItem(firstContext, 0)
	if err != nil || first.String() != "1" {
		t.Fatalf("first generated item = %v, %v; want 1", first, err)
	}
	if got := firstContext.BytesConsumed(); got != valueBytes {
		t.Fatalf("first cache growth charged %d bytes, want %d", got, valueBytes)
	}

	// The second producer callback succeeds, but the capacity-2 replacement
	// cannot be admitted by the exhausted context. The value must be retained.
	if _, err := list.ListItem(firstContext, 1); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("second generated item error = %v, want byte-limit error", err)
	}
	if calls != 2 {
		t.Fatalf("producer calls after cache admission failure = %d, want 2", calls)
	}
	if got := firstContext.BytesConsumed(); got != valueBytes {
		t.Fatalf("bytes after rejected cache growth = %d, want %d", got, valueBytes)
	}

	// A fresh evaluation admits the pending value. The producer must not run
	// again, because its successful result was already committed.
	retryContext := NewEvaluationContextWithLimits(nil, 10, 2*valueBytes)
	second, err := list.ListItem(retryContext, 1)
	if err != nil || second.String() != "2" {
		t.Fatalf("retried generated item = %v, %v; want 2", second, err)
	}
	if calls != 2 {
		t.Fatalf("producer calls after cache retry = %d, want 2", calls)
	}
	if got := retryContext.BytesConsumed(); got != 2*valueBytes {
		t.Fatalf("retry cache growth charged %d bytes, want %d", got, 2*valueBytes)
	}
}


func TestListGeneratorPendingValueConcurrentBudgetHandoff(t *testing.T) {
	calls := 0
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		calls++
		return NumberFromInt64(index + 1), true, nil
	}
	list := Value{kind: KindList, listGenerator: generator}
	valueBytes := int64(unsafe.Sizeof(Value{}))

	ownerContext := NewEvaluationContextWithLimits(nil, 10, valueBytes)
	first, err := list.ListItem(ownerContext, 0)
	if err != nil || first.String() != "1" {
		t.Fatalf("first item = %v, %v; want 1", first, err)
	}
	if _, err := list.ListItem(ownerContext, 1); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("pending item admission error = %v, want byte-limit error", err)
	}
	if calls != 2 {
		t.Fatalf("producer calls before handoff = %d, want 2", calls)
	}

	// The capacity-2 cache replacement costs two Value slots. One contender
	// cannot admit it; the other has exactly enough budget. Whichever acquires
	// the generator lock first, the pending value must be published once and
	// the losing contender must observe either the budget error or the cache.
	rejectedContext := NewEvaluationContextWithLimits(nil, 10, 0)
	admittingContext := NewEvaluationContextWithLimits(nil, 10, 2*valueBytes)
	start := make(chan struct{})
	type result struct {
		value Value
		err error
	}
	results := make(chan result, 2)
	var wait sync.WaitGroup
	wait.Add(2)
	for _, context := range []*EvaluationContext{rejectedContext, admittingContext} {
		context := context
		go func() {
			defer wait.Done()
			<-start
			value, err := list.ListItem(context, 1)
			results <- result{value: value, err: err}
		}()
	}
	close(start)
	wait.Wait()
	close(results)

	var rejectedErr, admittedValue bool
	for result := range results {
		if result.err != nil {
			if errors.Is(result.err, ErrEvaluationByteLimit) {
				rejectedErr = true
				continue
			}
			t.Fatalf("concurrent handoff error = %v", result.err)
		}
		if result.value.String() != "2" {
			t.Fatalf("concurrent handoff value = %v, want 2", result.value)
		}
		admittedValue = true
	}
	if !admittedValue {
		t.Fatal("no contender observed the published pending value")
	}
	// The low-budget context may either lose before publication or read the
	// already-published cache entry; it must never pay for the other context's
	// allocation.
	if got := rejectedContext.BytesConsumed(); got != 0 {
		t.Fatalf("rejected context consumed %d bytes, want 0", got)
	}
	if got := admittingContext.BytesConsumed(); got != 2*valueBytes {
		t.Fatalf("admitting context consumed %d bytes, want %d", got, 2*valueBytes)
	}
	if calls != 2 {
		t.Fatalf("producer calls after concurrent handoff = %d, want 2", calls)
	}
	generator.mu.Lock()
	defer generator.mu.Unlock()
	if len(generator.items) != 2 || generator.hasPendingValue || generator.pendingValue.IsValid() {
		t.Fatalf("generator cache after handoff: len=%d pendingFlag=%t pending=%v", len(generator.items), generator.hasPendingValue, generator.pendingValue)
	}
	if state := generator.lifecycleStateLocked(); state != listGeneratorIdle {
		t.Fatalf("generator lifecycle after handoff = %s, want idle", state)
	}
}
