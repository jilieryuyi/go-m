package runtime

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
)

func TestListSetFilterConcurrentIndependentConsumersSharePublishedResults(t *testing.T) {
	const workers = 24
	var firstReads atomic.Int32
	var membershipReads atomic.Int32

	first := &listGeneratorData{}
	first.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		firstReads.Add(1)
		if index >= 4 {
			return Value{}, false, nil
		}
		return NumberFromInt64(index + 1), true, nil
	}
	membership := &listGeneratorData{}
	membership.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		membershipReads.Add(1)
		switch index {
		case 0:
			return NumberFromInt64(2), true, nil
		case 1:
			return NumberFromInt64(4), true, nil
		default:
			return Value{}, false, nil
		}
	}

	result, err := listSetFilterListsValue(
		ListValue(
			Value{kind: KindList, listGenerator: first},
			Value{kind: KindList, listGenerator: membership},
		),
		NewEvaluationContext(),
		"intersect",
	)
	if err != nil {
		t.Fatal(err)
	}

	start := make(chan struct{})
	var ready sync.WaitGroup
	var done sync.WaitGroup
	ready.Add(workers)
	done.Add(workers)
	errs := make(chan error, workers)
	for worker := 0; worker < workers; worker++ {
		go func(worker int) {
			defer done.Done()
			iterator, iteratorErr := NewListIterator(result, NewEvaluationContext())
			if iteratorErr != nil {
				errs <- fmt.Errorf("worker %d create iterator: %w", worker, iteratorErr)
				return
			}
			defer iterator.Close()
			ready.Done()
			<-start
			var got []string
			for {
				item, ok, nextErr := iterator.NextWithContext(NewEvaluationContext())
				if nextErr != nil {
					errs <- fmt.Errorf("worker %d next: %w", worker, nextErr)
					return
				}
				if !ok {
					break
				}
				got = append(got, item.String())
			}
			if len(got) != 2 || got[0] != "2" || got[1] != "4" {
				errs <- fmt.Errorf("worker %d results=%v, want [2 4]", worker, got)
			}
		}(worker)
	}
	ready.Wait()
	close(start)
	done.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}

	// The shared lazy generator publishes one output prefix. Its internal
	// source iterators and membership builder must therefore not be replayed
	// independently for each consumer.
	if got := firstReads.Load(); got != 5 {
		t.Fatalf("first source reads=%d, want four items plus one EOF probe", got)
	}
	if got := membershipReads.Load(); got != 3 {
		t.Fatalf("membership source reads=%d, want two items plus one EOF probe", got)
	}
}

func TestListSetFilterCanceledConsumerDoesNotPoisonIndependentCursor(t *testing.T) {
	tests := []struct {
		name      string
		operation string
		inputs    Value
		want      []string
	}{
		{
			name:      "intersect",
			operation: "intersect",
			inputs: ListValue(
				ListValue(NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3)),
				ListValue(NumberFromInt64(2), NumberFromInt64(3)),
			),
			want: []string{"2", "3"},
		},
		{
			name:      "difference",
			operation: "difference",
			inputs: ListValue(
				ListValue(NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3)),
				ListValue(NumberFromInt64(2)),
			),
			want: []string{"1", "3"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result, err := listSetFilterListsValue(test.inputs, NewEvaluationContext(), test.operation)
			if err != nil {
				t.Fatal(err)
			}
			canceledCursor, err := NewListIterator(result, NewEvaluationContext())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if closeErr := canceledCursor.Close(); closeErr != nil {
					t.Errorf("close canceled List-set cursor: %v", closeErr)
				}
			})
			liveCursor, err := NewListIterator(result, NewEvaluationContext())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if closeErr := liveCursor.Close(); closeErr != nil {
					t.Errorf("close live List-set cursor: %v", closeErr)
				}
			})

			host, cancel := context.WithCancel(context.Background())
			cancel()
			if _, ok, nextErr := canceledCursor.NextWithContext(NewEvaluationContextWithContext(host)); !errors.Is(nextErr, context.Canceled) || ok {
				t.Fatalf("canceled cursor first read = ok:%t err:%v; want context.Canceled", ok, nextErr)
			}

			var live []string
			for {
				item, ok, nextErr := liveCursor.NextWithContext(NewEvaluationContext())
				if nextErr != nil {
					t.Fatalf("live cursor: %v", nextErr)
				}
				if !ok {
					break
				}
				live = append(live, item.String())
			}
			if len(live) != len(test.want) {
				t.Fatalf("live results=%v, want %v", live, test.want)
			}
			for i := range live {
				if live[i] != test.want[i] {
					t.Fatalf("live results=%v, want %v", live, test.want)
				}
			}

			first, ok, retryErr := canceledCursor.NextWithContext(NewEvaluationContext())
			if retryErr != nil || !ok || first.String() != test.want[0] {
				t.Fatalf("canceled cursor retry = %v, ok:%t err:%v; want %s", first, ok, retryErr, test.want[0])
			}
			remaining := []string{first.String()}
			for {
				item, more, nextErr := canceledCursor.NextWithContext(NewEvaluationContext())
				if nextErr != nil {
					t.Fatalf("retried cursor: %v", nextErr)
				}
				if !more {
					break
				}
				remaining = append(remaining, item.String())
			}
			if len(remaining) != len(test.want) {
				t.Fatalf("retried results=%v, want %v", remaining, test.want)
			}
			for i := range remaining {
				if remaining[i] != test.want[i] {
					t.Fatalf("retried results=%v, want %v", remaining, test.want)
				}
			}
		})
	}
}

func TestListSetFilterClosingOneCursorDoesNotCloseSharedResult(t *testing.T) {
	tests := []struct {
		name      string
		operation string
		inputs    Value
		want      []string
	}{
		{
			name:      "intersect",
			operation: "intersect",
			inputs: ListValue(
				ListValue(NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3)),
				ListValue(NumberFromInt64(2), NumberFromInt64(3)),
			),
			want: []string{"2", "3"},
		},
		{
			name:      "difference",
			operation: "difference",
			inputs: ListValue(
				ListValue(NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3)),
				ListValue(NumberFromInt64(2)),
			),
			want: []string{"1", "3"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result, err := listSetFilterListsValue(test.inputs, NewEvaluationContext(), test.operation)
			if err != nil {
				t.Fatal(err)
			}

			closedBeforeDemand, err := NewListIterator(result, NewEvaluationContext())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if closeErr := closedBeforeDemand.Close(); closeErr != nil {
					t.Errorf("close pre-demand List-set cursor: %v", closeErr)
				}
			})
			active, err := NewListIterator(result, NewEvaluationContext())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if closeErr := active.Close(); closeErr != nil {
					t.Errorf("close active List-set cursor: %v", closeErr)
				}
			})
			if err := closedBeforeDemand.Close(); err != nil {
				t.Fatalf("close before demand: %v", err)
			}
			if err := closedBeforeDemand.Close(); err != nil {
				t.Fatalf("repeated close: %v", err)
			}
			if _, ok, nextErr := closedBeforeDemand.NextWithContext(NewEvaluationContext()); nextErr != nil || ok {
				t.Fatalf("closed cursor next = ok:%t err:%v; want stable EOF", ok, nextErr)
			}

			first, ok, nextErr := active.NextWithContext(NewEvaluationContext())
			if nextErr != nil || !ok || first.String() != test.want[0] {
				t.Fatalf("active first item = %v, ok:%t err:%v; want %s", first, ok, nextErr, test.want[0])
			}

			closedAfterDemand, err := NewListIterator(result, NewEvaluationContext())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if closeErr := closedAfterDemand.Close(); closeErr != nil {
					t.Errorf("close post-demand List-set cursor: %v", closeErr)
				}
			})
			if _, ok, nextErr := closedAfterDemand.NextWithContext(NewEvaluationContext()); nextErr != nil || !ok {
				t.Fatalf("secondary cursor first demand = ok:%t err:%v; want item", ok, nextErr)
			}
			if err := closedAfterDemand.Close(); err != nil {
				t.Fatalf("close after demand: %v", err)
			}

			got := []string{first.String()}
			for {
				item, more, err := active.NextWithContext(NewEvaluationContext())
				if err != nil {
					t.Fatalf("active cursor after other close: %v", err)
				}
				if !more {
					break
				}
				got = append(got, item.String())
			}
			if len(got) != len(test.want) {
				t.Fatalf("active results=%v, want %v", got, test.want)
			}
			for i := range got {
				if got[i] != test.want[i] {
					t.Fatalf("active results=%v, want %v", got, test.want)
				}
			}
			if err := active.Close(); err != nil {
				t.Fatalf("active close: %v", err)
			}
		})
	}
}

func TestListSetFilterClosingFailedCursorDoesNotPoisonIndependentCursor(t *testing.T) {
	tests := []struct {
		name      string
		operation string
		members   Value
	}{
		{
			name:      "intersect",
			operation: "intersect",
			members:   ListValue(NumberFromInt64(1), NumberFromInt64(2)),
		},
		{
			name:      "difference",
			operation: "difference",
			members:   ListValue(NumberFromInt64(9)),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			sentinel := errors.New("first input source failed")
			first := &listGeneratorData{}
			first.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
				switch index {
				case 0:
					return NumberFromInt64(1), true, nil
				case 1:
					return NumberFromInt64(2), true, nil
				default:
					return Value{}, false, sentinel
				}
			}

			result, err := listSetFilterListsValue(
				ListValue(
					Value{kind: KindList, listGenerator: first},
					test.members,
				),
				NewEvaluationContext(),
				test.operation,
			)
			if err != nil {
				t.Fatal(err)
			}

			failedCursor, err := NewListIterator(result, NewEvaluationContext())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if closeErr := failedCursor.Close(); closeErr != nil {
					t.Errorf("close failed List-set cursor: %v", closeErr)
				}
			})
			independentCursor, err := NewListIterator(result, NewEvaluationContext())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if closeErr := independentCursor.Close(); closeErr != nil {
					t.Errorf("close independent List-set cursor: %v", closeErr)
				}
			})

			for _, want := range []string{"1", "2"} {
				item, ok, nextErr := failedCursor.NextWithContext(NewEvaluationContext())
				if nextErr != nil || !ok || item.String() != want {
					t.Fatalf("failed cursor item = %v, ok:%t err:%v; want %s", item, ok, nextErr, want)
				}
			}
			if _, ok, nextErr := failedCursor.NextWithContext(NewEvaluationContext()); !errors.Is(nextErr, sentinel) || ok {
				t.Fatalf("failed cursor terminal read = ok:%t err:%v; want source failure", ok, nextErr)
			}
			if err := failedCursor.Close(); err != nil {
				t.Fatalf("close failed cursor: %v", err)
			}

			for _, want := range []string{"1", "2"} {
				item, ok, nextErr := independentCursor.NextWithContext(NewEvaluationContext())
				if nextErr != nil || !ok || item.String() != want {
					t.Fatalf("independent cursor item = %v, ok:%t err:%v; want %s", item, ok, nextErr, want)
				}
			}
			if _, ok, nextErr := independentCursor.NextWithContext(NewEvaluationContext()); !errors.Is(nextErr, sentinel) || ok {
				t.Fatalf("independent cursor terminal read = ok:%t err:%v; want same source failure", ok, nextErr)
			}
			if err := independentCursor.Close(); err != nil {
				t.Fatalf("close independent cursor: %v", err)
			}
		})
	}
}

func TestListSetFilterMembershipFailureIsSharedAcrossIndependentCursors(t *testing.T) {
	sentinel := errors.New("membership builder source failed")
	membership := &listGeneratorData{}
	membership.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		if index == 0 {
			return NumberFromInt64(2), true, nil
		}
		return Value{}, false, sentinel
	}
	result, err := listSetFilterListsValue(
		ListValue(
			ListValue(NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3)),
			Value{kind: KindList, listGenerator: membership},
		),
		NewEvaluationContext(),
		"intersect",
	)
	if err != nil {
		t.Fatal(err)
	}

	first, err := NewListIterator(result, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := first.Close(); closeErr != nil {
			t.Errorf("close first List-set cursor: %v", closeErr)
		}
	})
	second, err := NewListIterator(result, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := second.Close(); closeErr != nil {
			t.Errorf("close second List-set cursor: %v", closeErr)
		}
	})

	if _, ok, nextErr := first.NextWithContext(NewEvaluationContext()); !errors.Is(nextErr, sentinel) || ok {
		t.Fatalf("first cursor = ok:%t err:%v; want membership failure", ok, nextErr)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("close first cursor: %v", err)
	}
	if _, ok, nextErr := second.NextWithContext(NewEvaluationContext()); !errors.Is(nextErr, sentinel) || ok {
		t.Fatalf("second cursor = ok:%t err:%v; want same membership failure", ok, nextErr)
	}
	if err := second.Close(); err != nil {
		t.Fatalf("close second cursor: %v", err)
	}
}

func TestListSetMembershipIndexesRemainIndependentAfterBuilderTeardown(t *testing.T) {
	context := NewEvaluationContext()
	inputs := []Value{
		ListValue(NumberFromInt64(2), NumberFromInt64(4)),
		ListValue(NumberFromInt64(4)),
	}
	builders := make([]listSetMembershipBuilder, len(inputs))
	membership := make([]listValueSet, len(inputs))
	for index, input := range inputs {
		builder, err := newListSetMembershipBuilder(input, context)
		if err != nil {
			t.Fatalf("builder %d: %v", index, err)
		}
		builders[index] = builder
	}
	for index := range builders {
		for {
			done, err := builders[index].advance(context, "intersect", index+1)
			if err != nil {
				t.Fatalf("advance builder %d: %v", index, err)
			}
			if done {
				break
			}
		}
		membership[index] = takeListSetMembershipIndex(&builders[index])
		if !reflect.DeepEqual(builders[index].set, listValueSet{}) {
			t.Fatalf("builder %d retained transferred index: %#v", index, builders[index].set)
		}
	}
	for index := range builders {
		if err := builders[index].close("intersect", index+1); err != nil {
			t.Fatalf("close builder %d: %v", index, err)
		}
	}
	result, err := listSetFilterValueWithMembership(
		ListValue(NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3), NumberFromInt64(4)),
		membership,
		context,
		"intersect",
	)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := NewListIterator(result, context)
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()
	var got []string
	for {
		item, ok, nextErr := iterator.NextWithContext(context)
		if nextErr != nil {
			t.Fatal(nextErr)
		}
		if !ok {
			break
		}
		got = append(got, item.String())
	}
	if !reflect.DeepEqual(got, []string{"4"}) {
		t.Fatalf("intersection after independent builder teardown = %v, want [4]", got)
	}
}

func TestListSetMembershipIndexTransferClearsCompletedBuilder(t *testing.T) {
	context := NewEvaluationContext()
	builder, err := newListSetMembershipBuilder(
		ListValue(NumberFromInt64(2), NumberFromInt64(4)),
		context,
	)
	if err != nil {
		t.Fatal(err)
	}
	for {
		done, advanceErr := builder.advance(context, "intersect", 1)
		if advanceErr != nil {
			t.Fatalf("advance membership builder: %v", advanceErr)
		}
		if done {
			break
		}
	}

	transferred := takeListSetMembershipIndex(&builder)
	if !reflect.DeepEqual(builder.set, listValueSet{}) {
		t.Fatalf("completed builder retained its membership index: %#v", builder.set)
	}
	if err := builder.close("intersect", 1); err != nil {
		t.Fatalf("close completed builder after transfer: %v", err)
	}
	result, err := listSetFilterValueWithMembership(
		ListValue(NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3), NumberFromInt64(4)),
		[]listValueSet{transferred},
		NewEvaluationContext(),
		"intersect",
	)
	if err != nil {
		t.Fatalf("filter with transferred index: %v", err)
	}
	iterator, err := NewListIterator(result, NewEvaluationContext())
	if err != nil {
		t.Fatalf("create filtered iterator: %v", err)
	}
	defer iterator.Close()
	var got []string
	for {
		item, ok, nextErr := iterator.NextWithContext(NewEvaluationContext())
		if nextErr != nil {
			t.Fatalf("read filtered result: %v", nextErr)
		}
		if !ok {
			break
		}
		got = append(got, item.String())
	}
	if !reflect.DeepEqual(got, []string{"2", "4"}) {
		t.Fatalf("filtered values = %v, want [2 4]", got)
	}
}
