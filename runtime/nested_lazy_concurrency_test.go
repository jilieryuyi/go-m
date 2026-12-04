package runtime

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestNestedLazyRecordConcurrentFieldDemandEvaluatesOnce(t *testing.T) {
	var outerCalls, fieldCalls atomic.Int32
	entered := make(chan struct{})
	release := make(chan struct{})
	inner := lazyRecordValue([]LazyRecordField{
		{Name: "value", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			fieldCalls.Add(1)
			close(entered)
			<-release
			return NumberFromInt64(73), nil
		})},
	})
	outer := lazyRecordValue([]LazyRecordField{
		{Name: "nested", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			outerCalls.Add(1)
			return inner, nil
		})},
	})
	nested, found, err := outer.FieldWithContext("nested", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("outer field: found=%v err=%v", found, err)
	}

	const workers = 24
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			value, found, err := nested.FieldWithContext("value", NewEvaluationContext())
			if err == nil && (!found || value.String() != "73") {
				err = ErrTypeMismatch
			}
			errs <- err
		}()
	}
	select {
	case <-entered:
	case <-time.After(time.Second):
		close(release)
		t.Fatal("nested field evaluator did not start")
	}
	close(release)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if got := outerCalls.Load(); got != 1 {
		t.Fatalf("outer thunk calls = %d, want 1", got)
	}
	if got := fieldCalls.Load(); got != 1 {
		t.Fatalf("nested field thunk calls = %d, want 1", got)
	}
}

func TestNestedLazyListConcurrentItemDemandGeneratesPrefixOnce(t *testing.T) {
	var outerCalls, generated atomic.Int32
	listGenerator := &listGeneratorData{}
	listGenerator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		generated.Add(1)
		time.Sleep(time.Millisecond)
		if index >= 8 {
			return Value{}, false, nil
		}
		return NumberFromInt64(index * 3), true, nil
	}
	nested := lazyRecordValue([]LazyRecordField{
		{Name: "items", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			outerCalls.Add(1)
			return Value{kind: KindList, listGenerator: listGenerator}, nil
		})},
	})
	items, found, err := nested.FieldWithContext("items", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("nested list field: found=%v err=%v", found, err)
	}

	const workers = 32
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			item, err := items.ListItem(NewEvaluationContext(), 7)
			if err == nil && item.String() != "21" {
				err = ErrTypeMismatch
			}
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if got := outerCalls.Load(); got != 1 {
		t.Fatalf("outer list thunk calls = %d, want 1", got)
	}
	if got := generated.Load(); got != 8 {
		t.Fatalf("nested list generated items = %d, want exactly the prefix 0..7", got)
	}
}
