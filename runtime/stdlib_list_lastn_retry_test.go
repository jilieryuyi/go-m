package runtime

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestListLastNConditionIsLazyAndResumesAfterPredicateCancellation(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	predicateCalls := 0
	predicate := stdlibFunction("test.lastN", []string{"item"}, nil, func(arguments []Value, _ *EvaluationContext) (Value, error) {
		predicateCalls++
		number, ok := arguments[0].Number()
		if !ok {
			return Value{}, ErrTypeMismatch
		}
		if predicateCalls == 1 {
			cancel()
		}
		return LogicalValue(number.Num().Int64() >= 2), nil
	})

	result, err := listLastNCondition(
		ListValue(NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3)),
		FunctionValue(predicate),
		NewEvaluationContext(),
	)
	if err != nil {
		t.Fatalf("construct: %v", err)
	}
	if predicateCalls != 0 {
		t.Fatalf("predicate ran eagerly: %d calls", predicateCalls)
	}

	if _, err := result.ListItem(NewEvaluationContextWithContext(host), 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled read = %v, want context.Canceled", err)
	}
	if predicateCalls != 1 {
		t.Fatalf("predicate calls after cancellation = %d, want 1", predicateCalls)
	}

	retry := NewEvaluationContext()
	first, err := result.ListItem(retry, 0)
	if err != nil || first.String() != "2" {
		t.Fatalf("first suffix item = %s, err=%v; want 2", first.String(), err)
	}
	second, err := result.ListItem(retry, 1)
	if err != nil || second.String() != "3" {
		t.Fatalf("second suffix item = %s, err=%v; want 3", second.String(), err)
	}
	if _, err := result.ListItem(retry, 2); !errors.Is(err, ErrListIndexOutOfRange) {
		t.Fatalf("item after suffix = %v, want EOF", err)
	}
	if predicateCalls != 3 {
		t.Fatalf("predicate calls = %d, want 3; completed callback must not repeat", predicateCalls)
	}
}

func TestListLastNConditionMemoizesPermanentPredicateError(t *testing.T) {
	permanent := errors.New("permanent LastN predicate failure")
	predicateCalls := 0
	predicate := stdlibFunction("test.lastNFailure", []string{"item"}, nil, func([]Value, *EvaluationContext) (Value, error) {
		predicateCalls++
		return Value{}, permanent
	})
	result, err := listLastNCondition(ListValue(NumberFromInt64(1)), FunctionValue(predicate), NewEvaluationContext())
	if err != nil {
		t.Fatalf("construct: %v", err)
	}
	for attempt := 0; attempt < 2; attempt++ {
		if _, err := result.ListItem(NewEvaluationContext(), 0); !errors.Is(err, permanent) {
			t.Fatalf("attempt %d error = %v, want permanent predicate failure", attempt, err)
		}
	}
	if predicateCalls != 1 {
		t.Fatalf("predicate calls = %d, want 1 after memoized permanent failure", predicateCalls)
	}
}


func TestListLastNCountDefersDynamicLengthAndRetriesCancellation(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	sourceCalls := 0
	cancelOnce := true
	source := &listGeneratorData{}
	source.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		sourceCalls++
		if cancelOnce {
			cancelOnce = false
			cancel()
		}
		if index >= 4 {
			return Value{}, false, nil
		}
		return NumberFromInt64(index + 1), true, nil
	}

	result := listLastNCountView(Value{kind: KindList, listGenerator: source}, 2, NewEvaluationContext())
	if sourceCalls != 0 {
		t.Fatalf("LastN materialized source eagerly: calls=%d", sourceCalls)
	}
	if _, err := result.ListItem(NewEvaluationContextWithContext(host), 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("first read error = %v, want context.Canceled", err)
	}
	if sourceCalls != 1 {
		t.Fatalf("source calls after cancellation = %d, want 1", sourceCalls)
	}

	retry := NewEvaluationContext()
	first, err := result.ListItem(retry, 0)
	if err != nil || first.String() != "3" {
		t.Fatalf("first suffix item = %s, err=%v; want 3", first.String(), err)
	}
	second, err := result.ListItem(retry, 1)
	if err != nil || second.String() != "4" {
		t.Fatalf("second suffix item = %s, err=%v; want 4", second.String(), err)
	}
	if _, err := result.ListItem(retry, 2); !errors.Is(err, ErrListIndexOutOfRange) {
		t.Fatalf("item after suffix = %v, want EOF", err)
	}
	if sourceCalls != 5 {
		t.Fatalf("source calls = %d, want 5 (canceled attempt, three items, EOF)", sourceCalls)
	}
}

func TestListLastNCountMemoizesPermanentLengthFailure(t *testing.T) {
	permanent := errors.New("permanent LastN source failure")
	sourceCalls := 0
	source := &listGeneratorData{}
	source.next = func(_ *EvaluationContext, _ int64) (Value, bool, error) {
		sourceCalls++
		return Value{}, false, permanent
	}
	result := listLastNCountView(Value{kind: KindList, listGenerator: source}, 2, NewEvaluationContext())
	for attempt := 0; attempt < 2; attempt++ {
		if _, err := result.ListItem(NewEvaluationContext(), 0); !errors.Is(err, permanent) {
			t.Fatalf("attempt %d error = %v, want permanent source error", attempt, err)
		}
	}
	if sourceCalls != 1 {
		t.Fatalf("source calls = %d, want 1 after terminal error memoization", sourceCalls)
	}
}


func TestListRemoveLastNCountMemoizesPermanentLengthFailure(t *testing.T) {
	permanent := errors.New("permanent RemoveLastN source failure")
	sourceCalls := 0
	source := &listGeneratorData{}
	source.next = func(_ *EvaluationContext, _ int64) (Value, bool, error) {
		sourceCalls++
		return Value{}, false, permanent
	}
	result, err := listRemoveLastNCountView(Value{kind: KindList, listGenerator: source}, 2, NewEvaluationContext())
	if err != nil {
		t.Fatalf("construct: %v", err)
	}
	for attempt := 0; attempt < 2; attempt++ {
		if _, err := result.ListItem(NewEvaluationContext(), 0); !errors.Is(err, permanent) {
			t.Fatalf("attempt %d error = %v, want permanent source error", attempt, err)
		}
	}
	if sourceCalls != 1 {
		t.Fatalf("source calls = %d, want 1 after terminal error memoization", sourceCalls)
	}
}

func TestListRemoveLastNCountIsLazyAndResumesCancellation(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	sourceCalls := 0
	cancelOnce := true
	source := &listGeneratorData{}
	source.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		sourceCalls++
		if cancelOnce {
			cancelOnce = false
			cancel()
		}
		if index >= 4 {
			return Value{}, false, nil
		}
		return NumberFromInt64(index + 1), true, nil
	}
	result, err := listRemoveLastNCountView(Value{kind: KindList, listGenerator: source}, 2, NewEvaluationContext())
	if err != nil {
		t.Fatalf("construct: %v", err)
	}
	if sourceCalls != 0 {
		t.Fatalf("RemoveLastN materialized source eagerly: calls=%d", sourceCalls)
	}
	if _, err := result.ListItem(NewEvaluationContextWithContext(host), 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("first read error = %v, want context.Canceled", err)
	}
	retry := NewEvaluationContext()
	first, err := result.ListItem(retry, 0)
	if err != nil || first.String() != "1" {
		t.Fatalf("first retained item = %s, err=%v; want 1", first.String(), err)
	}
	second, err := result.ListItem(retry, 1)
	if err != nil || second.String() != "2" {
		t.Fatalf("second retained item = %s, err=%v; want 2", second.String(), err)
	}
	if _, err := result.ListItem(retry, 2); !errors.Is(err, ErrListIndexOutOfRange) {
		t.Fatalf("item after retained prefix = %v, want EOF", err)
	}
}


func TestListSkipConditionResumesAfterPredicateCancellation(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	predicateCalls := 0
	predicate := stdlibFunction("test.skip", []string{"item"}, nil, func(arguments []Value, _ *EvaluationContext) (Value, error) {
		predicateCalls++
		number, ok := arguments[0].Number()
		if !ok {
			return Value{}, ErrTypeMismatch
		}
		if predicateCalls == 1 {
			cancel()
		}
		return LogicalValue(number.Num().Int64() < 2), nil
	})
	result, err := listSkipCondition(
		ListValue(NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3)),
		FunctionValue(predicate),
		NewEvaluationContext(),
		"List.Skip",
	)
	if err != nil {
		t.Fatalf("construct: %v", err)
	}
	if predicateCalls != 0 {
		t.Fatalf("predicate ran eagerly: %d calls", predicateCalls)
	}
	if _, err := result.ListItem(NewEvaluationContextWithContext(host), 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled read = %v, want context.Canceled", err)
	}
	if predicateCalls != 1 {
		t.Fatalf("predicate calls after cancellation = %d, want 1", predicateCalls)
	}
	first, err := result.ListItem(NewEvaluationContext(), 0)
	if err != nil || first.String() != "2" {
		t.Fatalf("first retained item = %s, err=%v; want 2", first.String(), err)
	}
	second, err := result.ListItem(NewEvaluationContext(), 1)
	if err != nil || second.String() != "3" {
		t.Fatalf("second retained item = %s, err=%v; want 3", second.String(), err)
	}
	if predicateCalls != 2 {
		t.Fatalf("predicate calls = %d, want 2 (completed predicate plus first false item)", predicateCalls)
	}
}

func TestListSkipConditionKeepsFirstPredicateFalseItem(t *testing.T) {
	predicateCalls := 0
	predicate := stdlibFunction("test.skipFalse", []string{"item"}, nil, func(arguments []Value, _ *EvaluationContext) (Value, error) {
		predicateCalls++
		number, ok := arguments[0].Number()
		if !ok {
			return Value{}, ErrTypeMismatch
		}
		return LogicalValue(number.Num().Int64() < 2), nil
	})
	result, err := listSkipCondition(
		ListValue(NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3)),
		FunctionValue(predicate),
		NewEvaluationContext(),
		"List.Skip",
	)
	if err != nil {
		t.Fatalf("construct: %v", err)
	}
	for index, want := range []string{"2", "3"} {
		got, err := result.ListItem(NewEvaluationContext(), int64(index))
		if err != nil || got.String() != want {
			t.Fatalf("item %d = %s, err=%v; want %s", index, got.String(), err, want)
		}
	}
	if predicateCalls != 2 {
		t.Fatalf("predicate calls = %d, want 2 (stop at first false)", predicateCalls)
	}
}


func TestListSkipCountRetriesCancellationAfterSourceItemProduction(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	sourceCalls := 0
	cancelOnce := true
	source := &listGeneratorData{}
	source.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		sourceCalls++
		if cancelOnce {
			cancelOnce = false
			cancel()
		}
		if index >= 3 {
			return Value{}, false, nil
		}
		return NumberFromInt64(index + 1), true, nil
	}
	result, err := listSkipCountView(Value{kind: KindList, listGenerator: source}, 1, NewEvaluationContext(), "List.Skip")
	if err != nil {
		t.Fatalf("construct: %v", err)
	}
	if _, err := result.ListItem(NewEvaluationContextWithContext(host), 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled read = %v, want context.Canceled", err)
	}
	first, err := result.ListItem(NewEvaluationContext(), 0)
	if err != nil || first.String() != "2" {
		t.Fatalf("first item after retry = %s, err=%v; want 2", first.String(), err)
	}
	if sourceCalls != 2 {
		t.Fatalf("source calls = %d, want 2 (memoized canceled item plus next item)", sourceCalls)
	}
}

func TestListFirstNConditionAcceptsNilGeneratorContext(t *testing.T) {
	predicate := stdlibFunction("test.firstNNilContext", []string{"item"}, nil, func([]Value, *EvaluationContext) (Value, error) {
		return LogicalValue(true), nil
	})
	result, err := listFirstNCondition(ListValue(NumberFromInt64(7)), FunctionValue(predicate), NewEvaluationContext())
	if err != nil {
		t.Fatalf("construct: %v", err)
	}
	item, ok, err := result.listGenerator.next(nil, 0)
	if err != nil || !ok || item.String() != "7" {
		t.Fatalf("next(nil) = %s, %v, %v; want 7, true, nil", item.String(), ok, err)
	}
}

func TestListSkipConditionAcceptsNilGeneratorContext(t *testing.T) {
	predicate := stdlibFunction("test.skipNilContext", []string{"item"}, nil, func(arguments []Value, _ *EvaluationContext) (Value, error) {
		number, ok := arguments[0].Number()
		if !ok {
			return Value{}, ErrTypeMismatch
		}
		return LogicalValue(number.Num().Int64() < 2), nil
	})
	result, err := listSkipCondition(
		ListValue(NumberFromInt64(1), NumberFromInt64(2)),
		FunctionValue(predicate),
		NewEvaluationContext(),
		"List.Skip",
	)
	if err != nil {
		t.Fatalf("construct: %v", err)
	}
	item, ok, err := result.listGenerator.next(nil, 0)
	if err != nil || !ok || item.String() != "2" {
		t.Fatalf("next(nil) = %s, %v, %v; want 2, true, nil", item.String(), ok, err)
	}
}


func TestListStreamingSliceAdaptersRetryCancellation(t *testing.T) {
	tests := []struct {
		name     string
		function string
		args     func(Value) []Value
		want     string
	}{
		{name: "FirstN", function: "List.FirstN", args: func(source Value) []Value { return []Value{source, NumberFromInt64(2)} }, want: "1"},
		{name: "Take", function: "List.Take", args: func(source Value) []Value { return []Value{source, NumberFromInt64(2)} }, want: "1"},
		{name: "RangeOffset", function: "List.Range", args: func(source Value) []Value { return []Value{source, NumberFromInt64(1), NumberFromInt64(2)} }, want: "2"},
	}
	functions := append(listSliceFunctions(), standardListFunctions()...)
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var implementation ContextualNativeImplementation
			for _, function := range functions {
				if function.Name == test.function {
					implementation = function.Contextual
					break
				}
			}
			if implementation == nil {
				t.Fatalf("List.%s implementation not found", test.name)
			}

			host, cancel := context.WithCancel(context.Background())
			defer cancel()
			sourceCalls := 0
			cancelOnce := true
			source := &listGeneratorData{}
			source.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
				sourceCalls++
				if cancelOnce {
					cancelOnce = false
					cancel()
				}
				if index >= 4 {
					return Value{}, false, nil
				}
				return NumberFromInt64(index + 1), true, nil
			}
			result, err := implementation(test.args(Value{kind: KindList, listGenerator: source}), NewEvaluationContext())
			if err != nil {
				t.Fatalf("construct: %v", err)
			}
			if _, err := result.ListItem(NewEvaluationContextWithContext(host), 0); !errors.Is(err, context.Canceled) {
				t.Fatalf("canceled read = %v, want context.Canceled", err)
			}
			if sourceCalls != 1 {
				t.Fatalf("source calls after cancellation = %d, want 1", sourceCalls)
			}
			item, err := result.ListItem(NewEvaluationContext(), 0)
			if err != nil || item.String() != test.want {
				t.Fatalf("first item after retry = %s, err=%v; want %s", item.String(), err, test.want)
			}
			if sourceCalls < 2 {
				t.Fatalf("source calls after retry = %d, want at least 2", sourceCalls)
			}
		})
	}
}


func TestListSliceAdaptersMatchFiniteAndDynamicLists(t *testing.T) {
	tests := []struct {
		name string
		function string
		args func(Value) []Value
	}{
		{name: "FirstN", function: "List.FirstN", args: func(v Value) []Value { return []Value{v, NumberFromInt64(3)} }},
		{name: "Take", function: "List.Take", args: func(v Value) []Value { return []Value{v, NumberFromInt64(3)} }},
		{name: "Skip", function: "List.Skip", args: func(v Value) []Value { return []Value{v, NumberFromInt64(2)} }},
		{name: "RemoveFirstN", function: "List.RemoveFirstN", args: func(v Value) []Value { return []Value{v, NumberFromInt64(2)} }},
		{name: "Range", function: "List.Range", args: func(v Value) []Value { return []Value{v, NumberFromInt64(1), NumberFromInt64(3)} }},
	}
	functions := append(listSliceFunctions(), standardListFunctions()...)
	finite := ListValue(NumberFromInt64(10), NumberFromInt64(20), NumberFromInt64(30), NumberFromInt64(40), NumberFromInt64(50))
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var implementation ContextualNativeImplementation
			for _, function := range functions {
				if function.Name == test.function { implementation = function.Contextual; break }
			}
			if implementation == nil { t.Fatalf("%s implementation not found", test.function) }
			makeDynamic := func() Value {
				generator := &listGeneratorData{}
				generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
					values := []int64{10, 20, 30, 40, 50}
					if index >= int64(len(values)) { return Value{}, false, nil }
					return NumberFromInt64(values[index]), true, nil
				}
				return Value{kind: KindList, listGenerator: generator}
			}
			eagerResult, err := implementation(test.args(finite), NewEvaluationContext())
			if err != nil { t.Fatalf("finite adapter: %v", err) }
			dynamicResult, err := implementation(test.args(makeDynamic()), NewEvaluationContext())
			if err != nil { t.Fatalf("dynamic adapter: %v", err) }
			readAll := func(value Value) []string {
				t.Helper()
				var got []string
				for index := int64(0); index < 10; index++ {
					item, readErr := value.ListItem(NewEvaluationContext(), index)
					if errors.Is(readErr, ErrListIndexOutOfRange) { return got }
					if readErr != nil { t.Fatalf("read item %d: %v", index, readErr) }
					got = append(got, item.String())
				}
				t.Fatalf("result did not terminate within 10 items")
				return nil
			}
			eagerItems, dynamicItems := readAll(eagerResult), readAll(dynamicResult)
			if len(eagerItems) != len(dynamicItems) { t.Fatalf("length mismatch: finite=%v dynamic=%v", eagerItems, dynamicItems) }
			for index := range eagerItems {
				if eagerItems[index] != dynamicItems[index] { t.Fatalf("item %d mismatch: finite=%v dynamic=%v", index, eagerItems, dynamicItems) }
			}
		})
	}
}

func TestListIteratorCloseIsIdempotentAndDoesNotCloseSharedGenerator(t *testing.T) {
	calls := 0
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		calls++
		if index >= 2 { return Value{}, false, nil }
		return NumberFromInt64(index + 1), true, nil
	}
	source := Value{kind: KindList, listGenerator: generator}
	first, err := NewListIterator(source, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	second, err := NewListIterator(source, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	if err := first.Close(); err != nil { t.Fatalf("first close: %v", err) }
	if err := first.Close(); err != nil { t.Fatalf("second close: %v", err) }
	if first.Remaining() != 0 { t.Fatalf("closed iterator remaining = %d, want 0", first.Remaining()) }
	value, ok, err := second.Next()
	if err != nil || !ok || value.String() != "1" { t.Fatalf("independent iterator = %s, ok=%v err=%v", value.String(), ok, err) }
	if calls != 1 { t.Fatalf("generator calls = %d, want 1", calls) }
}

func TestListIteratorDynamicRemainingAndEOF(t *testing.T) {
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		if index >= 1 { return Value{}, false, nil }
		return NumberFromInt64(7), true, nil
	}
	iterator, err := NewListIterator(Value{kind: KindList, listGenerator: generator}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	if got := iterator.Remaining(); got != -1 { t.Fatalf("dynamic remaining = %d, want -1", got) }
	if _, ok, err := iterator.Next(); err != nil || !ok { t.Fatalf("first Next ok=%v err=%v", ok, err) }
	if _, ok, err := iterator.Next(); err != nil || ok { t.Fatalf("EOF Next ok=%v err=%v", ok, err) }
	if got := iterator.Remaining(); got != 0 { t.Fatalf("exhausted remaining = %d, want 0", got) }
}


func TestListRangeDynamicBoundariesMatchFiniteLists(t *testing.T) {
	tests := []struct {
		name string
		offset int64
		count *int64
		want []string
		wantOffsetError bool
	}{
		{name: "zeroCountAtStart", offset: 0, count: int64Pointer(0), want: []string{}},
		{name: "zeroCountAtEnd", offset: 5, count: int64Pointer(0), want: []string{}},
		{name: "exactEndWithoutCount", offset: 5, want: []string{}},
		{name: "offsetBeyondEnd", offset: 6, want: []string{}},
		{name: "omittedCount", offset: 2, want: []string{"30", "40", "50"}},
		{name: "exactEndWithCount", offset: 3, count: int64Pointer(2), want: []string{"40", "50"}},
	}
	var implementation ContextualNativeImplementation
	for _, function := range standardListFunctions() {
		if function.Name == "List.Range" { implementation = function.Contextual; break }
	}
	if implementation == nil { t.Fatal("List.Range implementation not found") }
	makeSource := func(dynamic bool) Value {
		values := []int64{10, 20, 30, 40, 50}
		if !dynamic {
			return ListValue(NumberFromInt64(10), NumberFromInt64(20), NumberFromInt64(30), NumberFromInt64(40), NumberFromInt64(50))
		}
		generator := &listGeneratorData{}
		generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
			if index >= int64(len(values)) { return Value{}, false, nil }
			return NumberFromInt64(values[index]), true, nil
		}
		return Value{kind: KindList, listGenerator: generator}
	}
	read := func(value Value) ([]string, error) {
		got := []string{}
		for index := int64(0); index < 10; index++ {
			item, err := value.ListItem(NewEvaluationContext(), index)
			if errors.Is(err, ErrListIndexOutOfRange) { return got, nil }
			if err != nil { return got, err }
			got = append(got, item.String())
		}
		return got, errors.New("range did not terminate")
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			args := func(source Value) []Value {
				values := []Value{source, NumberFromInt64(test.offset)}
				if test.count != nil { values = append(values, NumberFromInt64(*test.count)) }
				return values
			}
			finite, finiteConstructErr := implementation(args(makeSource(false)), NewEvaluationContext())
			dynamic, dynamicConstructErr := implementation(args(makeSource(true)), NewEvaluationContext())
			if test.wantOffsetError {
				if finiteConstructErr == nil || dynamicConstructErr != nil {
					t.Fatalf("expected eager finite offset error and lazy dynamic construction: finite=%v dynamic=%v", finiteConstructErr, dynamicConstructErr)
				}
				if !strings.Contains(finiteConstructErr.Error(), "offset") { t.Fatalf("unexpected finite error: %v", finiteConstructErr) }
				_, dynamicErr := read(dynamic)
				if dynamicErr == nil || !strings.Contains(dynamicErr.Error(), "offset") { t.Fatalf("dynamic offset error = %v, want offset error", dynamicErr) }
				return
			}
			if finiteConstructErr != nil || dynamicConstructErr != nil { t.Fatalf("construction errors: finite=%v dynamic=%v", finiteConstructErr, dynamicConstructErr) }
			finiteItems, finiteErr := read(finite)
			dynamicItems, dynamicErr := read(dynamic)
			if finiteErr != nil || dynamicErr != nil { t.Fatalf("read errors: finite=%v dynamic=%v", finiteErr, dynamicErr) }
			if !reflect.DeepEqual(finiteItems, test.want) || !reflect.DeepEqual(dynamicItems, test.want) {
				t.Fatalf("want %v, finite=%v dynamic=%v", test.want, finiteItems, dynamicItems)
			}
		})
	}
}

func int64Pointer(value int64) *int64 { return &value }


// Wrapped cancellation errors must remain retryable after lazy list adapters
// add operation context. Keep these regressions with the existing LastN tests.
func TestListLastNAdaptersRetryWrappedCancellation(t *testing.T) {
	tests := []struct {
		name  string
		build func(Value) (Value, error)
		want  []string
	}{
		{
			name: "LastN condition",
			build: func(source Value) (Value, error) {
				predicateCalls := 0
				predicate := stdlibFunction("test.lastNWrappedCancel", []string{"item"}, nil, func(arguments []Value, _ *EvaluationContext) (Value, error) {
					predicateCalls++
					if predicateCalls == 1 {
						return Value{}, fmt.Errorf("predicate context: %w", context.Canceled)
					}
					number, ok := arguments[0].Number()
					if !ok {
						return Value{}, ErrTypeMismatch
					}
					return LogicalValue(number.Num().Int64() >= 2), nil
				})
				return listLastNCondition(source, FunctionValue(predicate), NewEvaluationContext())
			},
			want: []string{"2", "3"},
		},
		{
			name: "RemoveLastN condition",
			build: func(source Value) (Value, error) {
				predicateCalls := 0
				predicate := stdlibFunction("test.removeLastNWrappedCancel", []string{"item"}, nil, func(arguments []Value, _ *EvaluationContext) (Value, error) {
					predicateCalls++
					if predicateCalls == 1 {
						return Value{}, fmt.Errorf("predicate context: %w", context.Canceled)
					}
					number, ok := arguments[0].Number()
					if !ok {
						return Value{}, ErrTypeMismatch
					}
					return LogicalValue(number.Num().Int64() > 2), nil
				})
				return listRemoveLastNCondition(source, FunctionValue(predicate), NewEvaluationContext())
			},
			want: []string{"1", "2"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result, err := test.build(ListValue(NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3)))
			if err != nil {
				t.Fatalf("construct: %v", err)
			}
			if _, err := result.ListItem(NewEvaluationContext(), 0); !errors.Is(err, context.Canceled) {
				t.Fatalf("first read error = %v, want wrapped context cancellation", err)
			}
			for index, want := range test.want {
				item, err := result.ListItem(NewEvaluationContext(), int64(index))
				if err != nil || item.String() != want {
					t.Fatalf("retry item %d = %s, err=%v; want %s", index, item.String(), err, want)
				}
			}
			if _, err := result.ListItem(NewEvaluationContext(), int64(len(test.want))); !errors.Is(err, ErrListIndexOutOfRange) {
				t.Fatalf("item after result = %v, want EOF", err)
			}
		})
	}
}
