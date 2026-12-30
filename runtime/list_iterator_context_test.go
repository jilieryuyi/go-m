package runtime

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type iteratorContextKey struct{}

func TestListIteratorNextWithContextUsesActiveConsumerContext(t *testing.T) {
	originalHost := context.WithValue(context.Background(), iteratorContextKey{}, "original")
	retryHost := context.WithValue(context.Background(), iteratorContextKey{}, "retry")
	original := NewEvaluationContextWithLimits(originalHost, 1, 1024)
	retry := NewEvaluationContextWithLimits(retryHost, 2, 1024)
	var observed []string
	generator := &listGeneratorData{}
	generator.next = func(evalContext *EvaluationContext, index int64) (Value, bool, error) {
		observed = append(observed, evalContext.HostContext().Value(iteratorContextKey{}).(string))
		if index >= 2 {
			return Value{}, false, nil
		}
		return NumberFromInt64(index + 1), true, nil
	}
	iterator, err := NewListIterator(Value{kind: KindList, listGenerator: generator}, original)
	if err != nil {
		t.Fatal(err)
	}
	first, ok, err := iterator.NextWithContext(retry)
	if err != nil || !ok || first.String() != "1" {
		t.Fatalf("NextWithContext = (%v, %t, %v), want (1, true, nil)", first, ok, err)
	}
	second, ok, err := iterator.Next()
	if err != nil || !ok || second.String() != "2" {
		t.Fatalf("Next = (%v, %t, %v), want (2, true, nil)", second, ok, err)
	}
	if len(observed) != 2 || observed[0] != "retry" || observed[1] != "original" {
		t.Fatalf("generator contexts = %v, want [retry original]", observed)
	}
	if retry.RowsConsumed() != 1 || original.RowsConsumed() != 1 {
		t.Fatalf("row budgets: retry=%d original=%d, want one each", retry.RowsConsumed(), original.RowsConsumed())
	}
}

func TestListIteratorPreservesContextualGeneratorCancellation(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, _ int64) (Value, bool, error) {
		cancel()
		return Value{}, false, fmt.Errorf("distinct index insertion: %w", context.Canceled)
	}
	iterator, err := NewListIterator(Value{kind: KindList, listGenerator: generator}, NewEvaluationContextWithContext(host))
	if err != nil {
		t.Fatal(err)
	}

	_, ok, nextErr := iterator.Next()
	if ok || !errors.Is(nextErr, context.Canceled) || !strings.Contains(nextErr.Error(), "distinct index insertion") {
		t.Fatalf("Next = (ok=%t, err=%v), want contextual cancellation from generator", ok, nextErr)
	}
}

func TestListIteratorCanceledNextDoesNotAdvanceCursor(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	evalContext := NewEvaluationContextWithLimits(host, 2, 1024)
	iterator, err := NewListIterator(ListValue(NumberFromInt64(10), NumberFromInt64(20)), evalContext)
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	if _, ok, err := iterator.Next(); !errors.Is(err, context.Canceled) || ok {
		t.Fatalf("canceled Next = (ok=%t, err=%v), want canceled and no item", ok, err)
	}
	if remaining := iterator.Remaining(); remaining != 2 {
		t.Fatalf("remaining after cancellation = %d, want 2", remaining)
	}
	if evalContext.RowsConsumed() != 0 {
		t.Fatalf("rows consumed after canceled Next = %d, want 0", evalContext.RowsConsumed())
	}

	retry := NewEvaluationContextWithLimits(nil, 2, 1024)
	first, ok, err := iterator.NextWithContext(retry)
	if err != nil || !ok || first.String() != "10" {
		t.Fatalf("retry NextWithContext = (%v, %t, %v), want (10, true, nil)", first, ok, err)
	}
	if iterator.Remaining() != 1 || retry.RowsConsumed() != 1 {
		t.Fatalf("remaining=%d retry rows=%d, want 1 and 1", iterator.Remaining(), retry.RowsConsumed())
	}
}

func TestListIteratorBudgetRejectionKeepsDynamicItemForNewContext(t *testing.T) {
	calls := 0
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		calls++
		if index >= 1 {
			return Value{}, false, nil
		}
		return NumberFromInt64(279), true, nil
	}
	list := Value{kind: KindList, listGenerator: generator}
	limited := NewEvaluationContextWithLimits(nil, 1, 1)
	if err := limited.consumeRows(1); err != nil {
		t.Fatal(err)
	}
	iterator, err := NewListIterator(list, limited)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := iterator.Next(); !errors.Is(err, ErrEvaluationRowLimit) || ok {
		t.Fatalf("limited Next = (ok=%t, err=%v), want row budget error", ok, err)
	}
	if iterator.Remaining() != -1 {
		t.Fatalf("dynamic Remaining = %d, want -1", iterator.Remaining())
	}
	if calls != 1 {
		t.Fatalf("generator calls after budget rejection = %d, want one cached item", calls)
	}
	retry := NewEvaluationContextWithLimits(nil, 1, 1024)
	item, ok, err := iterator.NextWithContext(retry)
	if err != nil || !ok || item.String() != "279" {
		t.Fatalf("retry = (%v, %t, %v), want (279, true, nil)", item, ok, err)
	}
	if calls != 1 {
		t.Fatalf("generator calls after retry = %d, want cached item", calls)
	}
	if retry.RowsConsumed() != 1 {
		t.Fatalf("retry rows consumed = %d, want one", retry.RowsConsumed())
	}
}


func TestListIteratorRetriesDynamicSourceAfterContextCancellation(t *testing.T) {
	calls := 0
	generator := &listGeneratorData{}
	generator.next = func(evalContext *EvaluationContext, index int64) (Value, bool, error) {
		calls++
		if index != 0 {
			return Value{}, false, nil
		}
		if evalContext.HostContext().Err() != nil {
			return Value{}, false, evalContext.HostContext().Err()
		}
		if calls == 1 {
			return Value{}, false, context.Canceled
		}
		return NumberFromInt64(280), true, nil
	}
	list := Value{kind: KindList, listGenerator: generator}
	iterator, err := NewListIterator(list, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := iterator.Next(); !errors.Is(err, context.Canceled) || ok {
		t.Fatalf("first Next = (ok=%t, err=%v), want context.Canceled", ok, err)
	}
	if calls != 1 {
		t.Fatalf("generator calls after transient cancellation = %d, want one", calls)
	}
	retryContext := NewEvaluationContextWithContext(context.Background())
	item, ok, err := iterator.NextWithContext(retryContext)
	if err != nil || !ok || item.String() != "280" {
		t.Fatalf("retry NextWithContext = (%v, %t, %v), want (280, true, nil)", item, ok, err)
	}
	if calls != 2 {
		t.Fatalf("generator calls after retry = %d, want two", calls)
	}
	if retryContext.RowsConsumed() != 1 {
		t.Fatalf("retry rows consumed = %d, want one", retryContext.RowsConsumed())
	}
}


func TestIndependentListIteratorsShareDynamicGeneratorCache(t *testing.T) {
	var producerCalls int
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		producerCalls++
		if index >= 3 {
			return Value{}, false, nil
		}
		return NumberFromInt64(index + 100), true, nil
	}
	list := Value{kind: KindList, listGenerator: generator}
	left, err := NewListIterator(list, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	right, err := NewListIterator(list, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}

	for index, want := range []string{"100", "101", "102"} {
		leftItem, leftOK, leftErr := left.Next()
		if leftErr != nil || !leftOK || leftItem.String() != want {
			t.Fatalf("left item %d = (%v, %t, %v), want %s", index, leftItem, leftOK, leftErr, want)
		}
		rightItem, rightOK, rightErr := right.Next()
		if rightErr != nil || !rightOK || rightItem.String() != want {
			t.Fatalf("right item %d = (%v, %t, %v), want %s", index, rightItem, rightOK, rightErr, want)
		}
	}
	if _, ok, err := left.Next(); err != nil || ok {
		t.Fatalf("left EOF = (%t, %v), want (false, nil)", ok, err)
	}
	if _, ok, err := right.Next(); err != nil || ok {
		t.Fatalf("right EOF = (%t, %v), want (false, nil)", ok, err)
	}
	if producerCalls != 4 {
		t.Fatalf("producer calls = %d, want 3 items plus one EOF probe", producerCalls)
	}
}

func TestListIteratorIsIndependentOfOtherIteratorFailure(t *testing.T) {
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		if index == 0 {
			return NumberFromInt64(501), true, nil
		}
		return Value{}, false, nil
	}
	list := Value{kind: KindList, listGenerator: generator}
	canceledHost, cancel := context.WithCancel(context.Background())
	canceled, err := NewListIterator(list, NewEvaluationContextWithContext(canceledHost))
	if err != nil {
		t.Fatal(err)
	}
	healthy, err := NewListIterator(list, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	if _, ok, err := canceled.Next(); !errors.Is(err, context.Canceled) || ok {
		t.Fatalf("canceled iterator = (ok=%t, err=%v), want cancellation", ok, err)
	}
	item, ok, err := healthy.Next()
	if err != nil || !ok || item.String() != "501" {
		t.Fatalf("healthy iterator = (%v, %t, %v), want (501, true, nil)", item, ok, err)
	}
	if canceled.Remaining() != -1 || healthy.Remaining() != -1 {
		t.Fatalf("dynamic remaining values = %d and %d, want -1 for both", canceled.Remaining(), healthy.Remaining())
	}
}


func TestListIteratorCanceledReadTakesPrecedenceOverDynamicEOF(t *testing.T) {
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		if index == 0 {
			return NumberFromInt64(901), true, nil
		}
		return Value{}, false, nil
	}
	iterator, err := NewListIterator(Value{kind: KindList, listGenerator: generator}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if item, ok, err := iterator.Next(); err != nil || !ok || item.String() != "901" {
		t.Fatalf("first Next = (%v, %t, %v), want (901, true, nil)", item, ok, err)
	}
	if _, ok, err := iterator.Next(); err != nil || ok {
		t.Fatalf("EOF Next = (%t, %v), want (false, nil)", ok, err)
	}

	host, cancel := context.WithCancel(context.Background())
	cancel()
	if _, ok, err := iterator.NextWithContext(NewEvaluationContextWithContext(host)); !errors.Is(err, context.Canceled) || ok {
		t.Fatalf("canceled post-EOF Next = (ok=%t, err=%v), want context.Canceled", ok, err)
	}
	if _, ok, err := iterator.NextWithContext(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("healthy post-EOF Next = (ok=%t, err=%v), want (false, nil)", ok, err)
	}
}

func TestListIteratorCanceledReadTakesPrecedenceOverKnownLengthEOF(t *testing.T) {
	iterator, err := NewListIterator(ListValue(NumberFromInt64(902)), NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if item, ok, err := iterator.Next(); err != nil || !ok || item.String() != "902" {
		t.Fatalf("first Next = (%v, %t, %v), want (902, true, nil)", item, ok, err)
	}

	host, cancel := context.WithCancel(context.Background())
	cancel()
	if _, ok, err := iterator.NextWithContext(NewEvaluationContextWithContext(host)); !errors.Is(err, context.Canceled) || ok {
		t.Fatalf("canceled known-length EOF = (ok=%t, err=%v), want context.Canceled", ok, err)
	}
	if _, ok, err := iterator.NextWithContext(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("healthy known-length EOF = (ok=%t, err=%v), want (false, nil)", ok, err)
	}
}

func TestListIteratorCloseReleasesReferencesAndIsIdempotent(t *testing.T) {
	list := ListValue(TextValue("retained"))
	context := NewEvaluationContext()
	iterator, err := NewListIterator(list, context)
	if err != nil {
		t.Fatal(err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if iterator.list.kind != KindInvalid || iterator.list.list != nil || iterator.list.listGenerator != nil {
		t.Fatalf("closed iterator retained list state: kind=%v list=%v generator=%v", iterator.list.kind, iterator.list.list, iterator.list.listGenerator)
	}
	if iterator.context != nil {
		t.Fatal("closed iterator retained its construction evaluation context")
	}
	if !iterator.closed || !iterator.exhausted || iterator.Remaining() != 0 {
		t.Fatalf("closed state: closed=%t exhausted=%t remaining=%d", iterator.closed, iterator.exhausted, iterator.Remaining())
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("second Close() = %v, want nil", err)
	}
	if _, ok, err := iterator.Next(); err != nil || ok {
		t.Fatalf("Next after Close() = (ok=%t, err=%v), want clean EOF", ok, err)
	}
}

func TestClosingOneDynamicListIteratorDoesNotAffectAnother(t *testing.T) {
	var calls int
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		calls++
		if index >= 1 {
			return Value{}, false, nil
		}
		return TextValue("independent"), true, nil
	}
	list := Value{kind: KindList, listGenerator: generator}
	closed, err := NewListIterator(list, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	active, err := NewListIterator(list, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if err := closed.Close(); err != nil {
		t.Fatal(err)
	}
	item, ok, err := active.Next()
	if err != nil || !ok || item.String() != `"independent"` {
		t.Fatalf("independent iterator Next() = (%v, %t, %v)", item, ok, err)
	}
	if calls != 1 {
		t.Fatalf("shared generator calls=%d, want 1", calls)
	}
}


func TestIndependentListIteratorsUseIsolatedBudgetsForSharedCachedItem(t *testing.T) {
	producerCalls := 0
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		producerCalls++
		if index >= 1 {
			return Value{}, false, nil
		}
		return NumberFromInt64(777), true, nil
	}
	list := Value{kind: KindList, listGenerator: generator}
	limitedContext := NewEvaluationContextWithLimits(nil, 1, 1024)
	if err := limitedContext.consumeRows(1); err != nil {
		t.Fatal(err)
	}
	limited, err := NewListIterator(list, limitedContext)
	if err != nil {
		t.Fatal(err)
	}
	healthyContext := NewEvaluationContextWithLimits(nil, 1, 1024)
	healthy, err := NewListIterator(list, healthyContext)
	if err != nil {
		t.Fatal(err)
	}

	if _, ok, err := limited.Next(); !errors.Is(err, ErrEvaluationRowLimit) || ok {
		t.Fatalf("limited iterator = (ok=%t, err=%v), want row limit", ok, err)
	}
	if limited.Remaining() != -1 {
		t.Fatalf("limited iterator remaining = %d, want -1", limited.Remaining())
	}

	item, ok, err := healthy.Next()
	if err != nil || !ok || item.String() != "777" {
		t.Fatalf("healthy iterator = (%v, %t, %v), want (777, true, nil)", item, ok, err)
	}
	if healthyContext.RowsConsumed() != 1 {
		t.Fatalf("healthy rows consumed = %d, want 1", healthyContext.RowsConsumed())
	}

	retryContext := NewEvaluationContextWithLimits(nil, 1, 1024)
	item, ok, err = limited.NextWithContext(retryContext)
	if err != nil || !ok || item.String() != "777" {
		t.Fatalf("limited retry = (%v, %t, %v), want cached (777, true, nil)", item, ok, err)
	}
	if retryContext.RowsConsumed() != 1 {
		t.Fatalf("retry rows consumed = %d, want 1", retryContext.RowsConsumed())
	}
	if producerCalls != 1 {
		t.Fatalf("generator calls = %d, want one shared production", producerCalls)
	}
}


func TestConcurrentListIteratorsShareInFlightProductionWithIsolatedBudgets(t *testing.T) {
	var producerCalls atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		producerCalls.Add(1)
		if index != 0 {
			return Value{}, false, nil
		}
		close(started)
		<-release
		return NumberFromInt64(778), true, nil
	}
	list := Value{kind: KindList, listGenerator: generator}
	left, err := NewListIterator(list, NewEvaluationContextWithLimits(nil, 1, 1024))
	if err != nil {
		t.Fatal(err)
	}
	defer left.Close()
	right, err := NewListIterator(list, NewEvaluationContextWithLimits(nil, 1, 1024))
	if err != nil {
		t.Fatal(err)
	}
	defer right.Close()

	type result struct {
		item Value
		ok   bool
		err  error
	}
	leftResult := make(chan result, 1)
	rightResult := make(chan result, 1)
	go func() {
		item, ok, nextErr := left.Next()
		leftResult <- result{item: item, ok: ok, err: nextErr}
	}()
	<-started
	go func() {
		item, ok, nextErr := right.Next()
		rightResult <- result{item: item, ok: ok, err: nextErr}
	}()
	close(release)

	for name, ch := range map[string]<-chan result{"left": leftResult, "right": rightResult} {
		got := <-ch
		if got.err != nil || !got.ok || got.item.String() != "778" {
			t.Fatalf("%s Next = (%v, %t, %v), want (778, true, nil)", name, got.item, got.ok, got.err)
		}
	}
	if producerCalls.Load() != 1 {
		t.Fatalf("producer calls = %d, want one shared in-flight production", producerCalls.Load())
	}
}


// TestListIteratorCancellationDoesNotPoisonAnotherConsumer verifies that a
// canceled producer attempt is retryable by a healthy independent cursor.
func TestListIteratorCancellationDoesNotPoisonAnotherConsumer(t *testing.T) {
	firstHost, cancelFirst := context.WithCancel(context.Background())
	defer cancelFirst()
	var producerCalls atomic.Int32
	producerStarted := make(chan struct{})
	generator := &listGeneratorData{}
	generator.next = func(evalContext *EvaluationContext, index int64) (Value, bool, error) {
		call := producerCalls.Add(1)
		if index != 0 {
			return Value{}, false, nil
		}
		if call == 1 {
			close(producerStarted)
			<-evalContext.HostContext().Done()
			return Value{}, false, evalContext.HostContext().Err()
		}
		return NumberFromInt64(779), true, nil
	}
	list := Value{kind: KindList, listGenerator: generator}
	first, err := NewListIterator(list, NewEvaluationContextWithContext(firstHost))
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	healthy, err := NewListIterator(list, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	defer healthy.Close()

	type result struct {
		item Value
		ok   bool
		err  error
	}
	firstResult := make(chan result, 1)
	go func() {
		item, ok, nextErr := first.Next()
		firstResult <- result{item: item, ok: ok, err: nextErr}
	}()
	<-producerStarted

	healthyStarted := make(chan struct{})
	healthyResult := make(chan result, 1)
	go func() {
		close(healthyStarted)
		item, ok, nextErr := healthy.Next()
		healthyResult <- result{item: item, ok: ok, err: nextErr}
	}()
	<-healthyStarted
	cancelFirst()

	firstGot := <-firstResult
	if !errors.Is(firstGot.err, context.Canceled) || firstGot.ok {
		t.Fatalf("canceled consumer = (%v, %t, %v), want context.Canceled", firstGot.item, firstGot.ok, firstGot.err)
	}
	healthyGot := <-healthyResult
	if healthyGot.err != nil || !healthyGot.ok || healthyGot.item.String() != "779" {
		t.Fatalf("healthy consumer = (%v, %t, %v), want (779, true, nil)", healthyGot.item, healthyGot.ok, healthyGot.err)
	}
	if got := producerCalls.Load(); got != 2 {
		t.Fatalf("producer calls = %d, want canceled attempt plus one healthy retry", got)
	}
}


// TestCanceledWaitingIteratorDoesNotCancelSharedProducer verifies that
// cancellation of a waiter only detaches that consumer; it must not cancel
// the independent iterator currently producing the shared item.
func TestCanceledWaitingIteratorDoesNotCancelSharedProducer(t *testing.T) {
	var producerCalls atomic.Int32
	producerStarted := make(chan struct{})
	releaseProducer := make(chan struct{})
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		producerCalls.Add(1)
		if index != 0 {
			return Value{}, false, nil
		}
		close(producerStarted)
		<-releaseProducer
		return NumberFromInt64(780), true, nil
	}
	list := Value{kind: KindList, listGenerator: generator}
	producer, err := NewListIterator(list, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	defer producer.Close()

	producerResult := make(chan struct {
		item Value
		ok   bool
		err  error
	}, 1)
	go func() {
		item, ok, nextErr := producer.Next()
		producerResult <- struct {
			item Value
			ok   bool
			err  error
		}{item: item, ok: ok, err: nextErr}
	}()
	<-producerStarted

	waiterHost, cancelWaiter := context.WithCancel(context.Background())
	defer cancelWaiter()
	waiter, err := NewListIterator(list, NewEvaluationContextWithContext(waiterHost))
	if err != nil {
		t.Fatal(err)
	}
	defer waiter.Close()
	waiterResult := make(chan struct {
		item Value
		ok   bool
		err  error
	}, 1)
	go func() {
		item, ok, nextErr := waiter.Next()
		waiterResult <- struct {
			item Value
			ok   bool
			err  error
		}{item: item, ok: ok, err: nextErr}
	}()

	// Wait until the second cursor is definitely parked on the generator's
	// condition variable before canceling it; this avoids a scheduler race in
	// which it could become the producer instead of a waiter.
	deadline := time.Now().Add(5 * time.Second)
	for {
		generator.mu.Lock()
		waiting := generator.waiters
		generator.mu.Unlock()
		if waiting == 1 {
			break
		}
		if time.Now().After(deadline) {
			close(releaseProducer)
			t.Fatal("waiter did not reach generator condition wait")
		}
		time.Sleep(time.Millisecond)
	}

	cancelWaiter()
	waiterGot := <-waiterResult
	if !errors.Is(waiterGot.err, context.Canceled) || waiterGot.ok {
		t.Fatalf("canceled waiter = (%v, %t, %v), want context.Canceled", waiterGot.item, waiterGot.ok, waiterGot.err)
	}

	// The original producer remains in flight until explicitly released.
	select {
	case got := <-producerResult:
		t.Fatalf("producer finished when only waiter was canceled: (%v, %t, %v)", got.item, got.ok, got.err)
	default:
	}
	close(releaseProducer)
	producerGot := <-producerResult
	if producerGot.err != nil || !producerGot.ok || producerGot.item.String() != "780" {
		t.Fatalf("producer = (%v, %t, %v), want (780, true, nil)", producerGot.item, producerGot.ok, producerGot.err)
	}
	if got := producerCalls.Load(); got != 1 {
		t.Fatalf("producer calls = %d, want one; waiter cancellation must not restart production", got)
	}

	healthy, err := NewListIterator(list, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	defer healthy.Close()
	cached, ok, err := healthy.Next()
	if err != nil || !ok || cached.String() != "780" {
		t.Fatalf("cached item = (%v, %t, %v), want (780, true, nil)", cached, ok, err)
	}
	if got := producerCalls.Load(); got != 1 {
		t.Fatalf("producer calls after cache read = %d, want one", got)
	}
}


// TestListGeneratorTransientBudgetFailureCanBeRetried verifies that a
// context-scoped resource failure is not memoized as a permanent generator
// error and a later consumer can retry the same index.
func TestListGeneratorTransientBudgetFailureCanBeRetried(t *testing.T) {
	var calls atomic.Int32
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		calls.Add(1)
		if index != 0 {
			return Value{}, false, nil
		}
		if calls.Load() == 1 {
			return Value{}, false, ErrEvaluationRowLimit
		}
		return NumberFromInt64(781), true, nil
	}
	list := Value{kind: KindList, listGenerator: generator}

	first, err := NewListIterator(list, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := first.Next(); !errors.Is(err, ErrEvaluationRowLimit) || ok {
		t.Fatalf("first attempt = (ok=%t, err=%v), want row limit", ok, err)
	}
	if generator.err != nil || generator.next == nil {
		t.Fatalf("transient failure poisoned generator: err=%v next-nil=%t", generator.err, generator.next == nil)
	}

	retry, err := NewListIterator(list, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	item, ok, err := retry.Next()
	if err != nil || !ok || item.String() != "781" {
		t.Fatalf("retry = (%v, %t, %v), want (781, true, nil)", item, ok, err)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("producer calls = %d, want two attempts", got)
	}
}

// TestListGeneratorPermanentFailureIsMemoized verifies that a source failure
// is published once and releases the producer closure after becoming terminal.
func TestListGeneratorPermanentFailureIsMemoized(t *testing.T) {
	permanentErr := errors.New("source is permanently unavailable")
	var calls atomic.Int32
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, _ int64) (Value, bool, error) {
		calls.Add(1)
		return Value{}, false, permanentErr
	}
	list := Value{kind: KindList, listGenerator: generator}

	for attempt := 0; attempt < 2; attempt++ {
		iterator, err := NewListIterator(list, NewEvaluationContext())
		if err != nil {
			t.Fatal(err)
		}
		_, ok, gotErr := iterator.Next()
		if !errors.Is(gotErr, permanentErr) || ok {
			t.Fatalf("attempt %d = (ok=%t, err=%v), want memoized source error", attempt, ok, gotErr)
		}
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("producer calls = %d, want one memoized failure", got)
	}
	if generator.err == nil || generator.next != nil || generator.pipeline != nil {
		t.Fatalf("terminal failure did not release producer state: err=%v next=%t pipeline=%t", generator.err, generator.next != nil, generator.pipeline != nil)
	}
}

// TestListGeneratorPanicBecomesMemoizedTerminalFailure verifies that a panic
// cannot strand the generator in its generating state or trigger repeated work.
func TestListGeneratorPanicBecomesMemoizedTerminalFailure(t *testing.T) {
	var calls atomic.Int32
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, _ int64) (Value, bool, error) {
		calls.Add(1)
		panic("broken extension")
	}
	list := Value{kind: KindList, listGenerator: generator}

	for attempt := 0; attempt < 2; attempt++ {
		iterator, err := NewListIterator(list, NewEvaluationContext())
		if err != nil {
			t.Fatal(err)
		}
		_, ok, gotErr := iterator.Next()
		if gotErr == nil || !strings.Contains(gotErr.Error(), "list generator panic: broken extension") || ok {
			t.Fatalf("attempt %d = (ok=%t, err=%v), want recovered panic", attempt, ok, gotErr)
		}
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("producer calls = %d, want one recovered and memoized panic", got)
	}
	if generator.generating || generator.err == nil || generator.next != nil {
		t.Fatalf("panic left invalid terminal state: generating=%t err=%v next=%t", generator.generating, generator.err, generator.next != nil)
	}
}

// TestListGeneratorEOFIsMemoizedAndReleasesProducer verifies that exhaustion
// is a shared terminal state and does not retain the generator callback.
func TestListGeneratorEOFIsMemoizedAndReleasesProducer(t *testing.T) {
	var calls atomic.Int32
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, _ int64) (Value, bool, error) {
		calls.Add(1)
		return Value{}, false, nil
	}
	list := Value{kind: KindList, listGenerator: generator}

	for attempt := 0; attempt < 2; attempt++ {
		iterator, err := NewListIterator(list, NewEvaluationContext())
		if err != nil {
			t.Fatal(err)
		}
		if _, ok, gotErr := iterator.Next(); gotErr != nil || ok {
			t.Fatalf("attempt %d = (ok=%t, err=%v), want EOF", attempt, ok, gotErr)
		}
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("producer calls = %d, want one memoized EOF", got)
	}
	if !generator.done || generator.next != nil || generator.pipeline != nil {
		t.Fatalf("EOF did not release producer state: done=%t next=%t pipeline=%t", generator.done, generator.next != nil, generator.pipeline != nil)
	}
}


// TestCanceledListGeneratorProducerHandsOffToSingleWaitingConsumer verifies
// that when the current producer is canceled, exactly one healthy waiter
// takes ownership of the retry and all healthy waiters observe its result.
func TestCanceledListGeneratorProducerHandsOffToSingleWaitingConsumer(t *testing.T) {
	ownerHost, cancelOwner := context.WithCancel(context.Background())
	defer cancelOwner()
	var calls atomic.Int32
	firstProducerStarted := make(chan struct{})
	retryStarted := make(chan struct{})
	releaseRetry := make(chan struct{})
	generator := &listGeneratorData{}
	generator.next = func(evalContext *EvaluationContext, index int64) (Value, bool, error) {
		call := calls.Add(1)
		if index != 0 {
			return Value{}, false, nil
		}
		switch call {
		case 1:
			close(firstProducerStarted)
			<-evalContext.HostContext().Done()
			return Value{}, false, evalContext.HostContext().Err()
		case 2:
			close(retryStarted)
			<-releaseRetry
			return NumberFromInt64(782), true, nil
		default:
			return Value{}, false, fmt.Errorf("unexpected duplicate production call %d", call)
		}
	}
	list := Value{kind: KindList, listGenerator: generator}
	owner, err := NewListIterator(list, NewEvaluationContextWithContext(ownerHost))
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close()

	type result struct {
		item Value
		ok   bool
		err  error
	}
	ownerResult := make(chan result, 1)
	go func() {
		item, ok, nextErr := owner.Next()
		ownerResult <- result{item: item, ok: ok, err: nextErr}
	}()
	<-firstProducerStarted

	waiterContexts := make([]context.CancelFunc, 2)
	waiterResults := make([]chan result, 2)
	for i := range waiterResults {
		host, cancel := context.WithCancel(context.Background())
		waiterContexts[i] = cancel
		waiter, createErr := NewListIterator(list, NewEvaluationContextWithContext(host))
		if createErr != nil {
			t.Fatal(createErr)
		}
		defer waiter.Close()
		waiterResults[i] = make(chan result, 1)
		go func(ch chan result, iterator *ListIterator) {
			item, ok, nextErr := iterator.Next()
			ch <- result{item: item, ok: ok, err: nextErr}
		}(waiterResults[i], waiter)
	}
	defer func() {
		for _, cancel := range waiterContexts {
			cancel()
		}
	}()

	// Confirm both consumers have joined the in-flight production before
	// canceling its owner. The next production attempt must have one owner.
	deadline := time.Now().Add(5 * time.Second)
	for {
		generator.mu.Lock()
		waiting := generator.waiters
		generator.mu.Unlock()
		if waiting == 2 {
			break
		}
		if time.Now().After(deadline) {
			cancelOwner()
			t.Fatalf("healthy waiters registered = %d, want 2", waiting)
		}
		time.Sleep(time.Millisecond)
	}

	cancelOwner()
	ownerGot := <-ownerResult
	if !errors.Is(ownerGot.err, context.Canceled) || ownerGot.ok {
		t.Fatalf("canceled owner = (%v, %t, %v), want context.Canceled", ownerGot.item, ownerGot.ok, ownerGot.err)
	}
	<-retryStarted

	// The replacement producer is deliberately held in flight. Both waiters
	// must remain attached to that one attempt until it is published.
	if got := calls.Load(); got != 2 {
		t.Fatalf("producer calls while retry is in flight = %d, want exactly 2", got)
	}
	close(releaseRetry)
	for i, ch := range waiterResults {
		got := <-ch
		if got.err != nil || !got.ok || got.item.String() != "782" {
			t.Fatalf("waiter %d = (%v, %t, %v), want (782, true, nil)", i, got.item, got.ok, got.err)
		}
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("total producer calls = %d, want one canceled attempt and one takeover", got)
	}
}


// TestConcurrentGeneratorRequestsPreserveSequentialIndexPublication verifies
// that a consumer requesting a later index cannot cause skipped or reordered
// production, while an independent reader of an earlier index shares the
// in-flight producer and receives the published cache entry.
func TestConcurrentGeneratorRequestsPreserveSequentialIndexPublication(t *testing.T) {
	var calls atomic.Int32
	firstStarted := make(chan struct{})
	releaseFirst := make(chan struct{})
	var orderMu sync.Mutex
	var produced []int64
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		orderMu.Lock()
		produced = append(produced, index)
		orderMu.Unlock()
		calls.Add(1)
		if index == 0 {
			close(firstStarted)
			<-releaseFirst
		}
		if index >= 3 {
			return Value{}, false, nil
		}
		return NumberFromInt64(index + 1), true, nil
	}
	list := Value{kind: KindList, listGenerator: generator}
	type result struct {
		value Value
		err error
	}
	laterResult := make(chan result, 1)
	go func() {
		value, err := list.ListItem(NewEvaluationContext(), 2)
		laterResult <- result{value: value, err: err}
	}()
	<-firstStarted

	earlierResult := make(chan result, 1)
	go func() {
		value, err := list.ListItem(NewEvaluationContext(), 0)
		earlierResult <- result{value: value, err: err}
	}()

	deadline := time.Now().Add(5 * time.Second)
	for {
		generator.mu.Lock()
		waiting := generator.waiters
		generator.mu.Unlock()
		if waiting == 1 {
			break
		}
		if time.Now().After(deadline) {
			close(releaseFirst)
			t.Fatalf("earlier-index reader did not wait for in-flight producer")
		}
		time.Sleep(time.Millisecond)
	}
	close(releaseFirst)

	later := <-laterResult
	if later.err != nil || later.value.String() != "3" {
		t.Fatalf("later index read = (%v, %v), want value 3", later.value, later.err)
	}
	earlier := <-earlierResult
	if earlier.err != nil || earlier.value.String() != "1" {
		t.Fatalf("earlier index read = (%v, %v), want value 1", earlier.value, earlier.err)
	}
	orderMu.Lock()
	gotOrder := append([]int64(nil), produced...)
	orderMu.Unlock()
	if len(gotOrder) != 3 || gotOrder[0] != 0 || gotOrder[1] != 1 || gotOrder[2] != 2 {
		t.Fatalf("producer index order = %v, want [0 1 2]", gotOrder)
	}
	if got := calls.Load(); got != 3 {
		t.Fatalf("producer calls = %d, want exactly three sequential items", got)
	}
}

// TestConcurrentReadersShareMemoizedGeneratorFailure verifies that a
// permanent producer failure is published once and observed consistently by
// all consumers already waiting on the same in-flight request.
func TestConcurrentReadersShareMemoizedGeneratorFailure(t *testing.T) {
	sourceErr := errors.New("concurrent source failure")
	var calls atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, _ int64) (Value, bool, error) {
		calls.Add(1)
		close(started)
		<-release
		return Value{}, false, sourceErr
	}
	list := Value{kind: KindList, listGenerator: generator}
	const readers = 6
	results := make([]chan error, readers)
	for i := range results {
		results[i] = make(chan error, 1)
		go func(ch chan error) {
			_, err := list.ListItem(NewEvaluationContext(), 0)
			ch <- err
		}(results[i])
		if i == 0 {
			<-started
		}
	}

	deadline := time.Now().Add(5 * time.Second)
	for {
		generator.mu.Lock()
		waiting := generator.waiters
		generator.mu.Unlock()
		if waiting == readers-1 {
			break
		}
		if time.Now().After(deadline) {
			close(release)
			t.Fatalf("registered waiters = %d, want %d", waiting, readers-1)
		}
		time.Sleep(time.Millisecond)
	}
	close(release)
	for i, ch := range results {
		if err := <-ch; !errors.Is(err, sourceErr) {
			t.Fatalf("reader %d error = %v, want shared source error", i, err)
		}
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("producer calls = %d, want one memoized failure", got)
	}
	if generator.err == nil || generator.next != nil || generator.generating {
		t.Fatalf("terminal failure state: err=%v next=%t generating=%t", generator.err, generator.next != nil, generator.generating)
	}
}


// TestCanceledGeneratorOwnerCannotPublishLateSuccess verifies that a producer
// callback which ignores cancellation cannot publish its late successful
// result after its owning evaluation context has been canceled.
func TestCanceledGeneratorOwnerCannotPublishLateSuccess(t *testing.T) {
	ownerHost, cancelOwner := context.WithCancel(context.Background())
	defer cancelOwner()
	var calls atomic.Int32
	firstStarted := make(chan struct{})
	releaseFirst := make(chan struct{})
	retryStarted := make(chan struct{})
	releaseRetry := make(chan struct{})
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		if index != 0 {
			return Value{}, false, nil
		}
		switch calls.Add(1) {
		case 1:
			close(firstStarted)
			<-releaseFirst // Deliberately ignore the canceled host context.
			return NumberFromInt64(111), true, nil
		case 2:
			close(retryStarted)
			<-releaseRetry
			return NumberFromInt64(222), true, nil
		default:
			return Value{}, false, fmt.Errorf("unexpected producer call %d", calls.Load())
		}
	}
	list := Value{kind: KindList, listGenerator: generator}
	owner, err := NewListIterator(list, NewEvaluationContextWithContext(ownerHost))
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close()
	ownerResult := make(chan error, 1)
	go func() {
		_, _, nextErr := owner.Next()
		ownerResult <- nextErr
	}()
	<-firstStarted

	healthy, err := NewListIterator(list, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	defer healthy.Close()
	healthyResult := make(chan resultForGeneratorTest, 1)
	go func() {
		item, ok, nextErr := healthy.Next()
		healthyResult <- resultForGeneratorTest{item: item, ok: ok, err: nextErr}
	}()
	deadline := time.Now().Add(5 * time.Second)
	for {
		generator.mu.Lock()
		waiting := generator.waiters
		generator.mu.Unlock()
		if waiting == 1 {
			break
		}
		if time.Now().After(deadline) {
			cancelOwner()
			close(releaseFirst)
			t.Fatalf("healthy waiter registration timed out")
		}
		time.Sleep(time.Millisecond)
	}

	cancelOwner()
	close(releaseFirst)
	if err := <-ownerResult; !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled owner error = %v, want context.Canceled", err)
	}
	<-retryStarted
	generator.mu.Lock()
	publishedBeforeRetry := len(generator.items)
	generator.mu.Unlock()
	if publishedBeforeRetry != 0 {
		t.Fatalf("late canceled result published %d items before retry, want zero", publishedBeforeRetry)
	}
	close(releaseRetry)
	got := <-healthyResult
	if got.err != nil || !got.ok || got.item.String() != "222" {
		t.Fatalf("healthy retry = (%v, %t, %v), want (222, true, nil)", got.item, got.ok, got.err)
	}
	generator.mu.Lock()
	defer generator.mu.Unlock()
	if len(generator.items) != 1 || generator.items[0].String() != "222" {
		t.Fatalf("published generator cache = %v, want only [222]", generator.items)
	}
	if calls.Load() != 2 {
		t.Fatalf("producer calls = %d, want canceled attempt plus successful retry", calls.Load())
	}
}

type resultForGeneratorTest struct {
	item Value
	ok bool
	err error
}
