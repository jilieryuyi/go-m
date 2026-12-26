package runtime

import (
	"context"
	"errors"
	"testing"
)

type p10995Source struct {
	rows []Value
	index int
	nextCalls int
	closeCalls int
}

func (it *p10995Source) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.index >= len(it.rows) {
		return Value{}, false, nil
	}
	row := it.rows[it.index]
	it.index++
	return row, true, nil
}

func (it *p10995Source) Close() error {
	it.closeCalls++
	return nil
}

func (it *p10995Source) tableIteratorCleanupPending() bool { return false }

func TestJoinFilterGroupPreservesEarlierAggregationsWhenLaterAggregationCancels(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	source := &p10995Source{rows: []Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(23)},
			RecordField{Name: "team", Value: TextValue("Runtime")},
		),
	}}
	left, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "team"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t,
			RecordField{Name: "right_id", Value: NumberFromInt64(23)},
			RecordField{Name: "enabled", Value: LogicalValue(true)},
		),
	})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"right_id"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}

	predicateCalls := 0
	filtered, err := joined.SelectRowsLazy(FunctionValue(&NativeFunction{
		Name: "P10995Filter",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			predicateCalls++
			return LogicalValue(true), nil
		},
	}))
	if err != nil {
		t.Fatal(err)
	}

	firstCalls, secondCalls := 0, 0
	aggregations := []TableAggregation{
		{
			Name: "member_count",
			Function: FunctionValue(&NativeFunction{
				Name: "P10995FirstAggregate",
				Parameters: []NativeParameter{{Name: "group"}},
				Contextual: func([]Value, *EvaluationContext) (Value, error) {
					firstCalls++
					return NumberFromInt64(1), nil
				},
			}),
		},
		{
			Name: "weighted_count",
			Function: FunctionValue(&NativeFunction{
				Name: "P10995SecondAggregateThenCancel",
				Parameters: []NativeParameter{{Name: "group"}},
				Contextual: func([]Value, *EvaluationContext) (Value, error) {
					secondCalls++
					cancel()
					return NumberFromInt64(23), nil
				},
			}),
		},
	}
	grouped, err := filtered.GroupLocalStreaming([]string{"team"}, aggregations)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := grouped.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next=(ok=%t, err=%v), want cancellation after second aggregation", ok, err)
	}
	if firstCalls != 1 || secondCalls != 1 || predicateCalls != 1 {
		t.Fatalf("after cancellation first/second/filter calls=%d/%d/%d, want 1/1/1", firstCalls, secondCalls, predicateCalls)
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next=(ok=%t, err=%v), want completed group", ok, err)
	}
	for name, want := range map[string]string{"member_count": "1", "weighted_count": "23"} {
		value, found := row.Field(name)
		if !found || value.String() != want {
			t.Fatalf("%s=%v found=%t, want %s", name, value, found, want)
		}
	}
	if firstCalls != 1 || secondCalls != 1 || predicateCalls != 1 {
		t.Fatalf("after retry first/second/filter calls=%d/%d/%d, want 1/1/1", firstCalls, secondCalls, predicateCalls)
	}
	if source.nextCalls != 2 || source.closeCalls != 1 {
		t.Fatalf("source Next/Close=%d/%d, want 2/1 (one row plus EOF, one close)", source.nextCalls, source.closeCalls)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF Next=(ok=%t, err=%v), want clean EOF", ok, err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want exactly 1", source.closeCalls)
	}
}


func TestJoinFilterGroupRetainsLookaheadAcrossAggregationCancellation(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	source := &p10995Source{rows: []Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(31)},
			RecordField{Name: "team", Value: TextValue("Compiler")},
		),
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(32)},
			RecordField{Name: "team", Value: TextValue("Runtime")},
		),
	}}
	left, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "team"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "right_id", Value: NumberFromInt64(31)}),
		mustRecord(t, RecordField{Name: "right_id", Value: NumberFromInt64(32)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"right_id"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	filterCalls := 0
	filtered, err := joined.SelectRowsLazy(FunctionValue(&NativeFunction{
		Name: "P10996Filter",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			filterCalls++
			return LogicalValue(true), nil
		},
	}))
	if err != nil {
		t.Fatal(err)
	}
	firstCalls, secondCalls := 0, 0
	grouped, err := filtered.GroupLocalStreaming([]string{"team"}, []TableAggregation{
		{
			Name: "first",
			Function: FunctionValue(&NativeFunction{
				Name: "P10996First",
				Parameters: []NativeParameter{{Name: "group"}},
				Contextual: func([]Value, *EvaluationContext) (Value, error) {
					firstCalls++
					return NumberFromInt64(int64(firstCalls)), nil
				},
			}),
		},
		{
			Name: "second",
			Function: FunctionValue(&NativeFunction{
				Name: "P10996Second",
				Parameters: []NativeParameter{{Name: "group"}},
				Contextual: func([]Value, *EvaluationContext) (Value, error) {
					secondCalls++
					if secondCalls == 1 {
						cancel()
					}
					return NumberFromInt64(int64(secondCalls * 10)), nil
				},
			}),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := grouped.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next=(ok=%t, err=%v), want cancellation after first group's aggregation", ok, err)
	}
	if firstCalls != 1 || secondCalls != 1 || filterCalls != 2 {
		t.Fatalf("after cancellation aggregate/filter calls=%d/%d/%d, want 1/1/2", firstCalls, secondCalls, filterCalls)
	}

	first, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry first group=(ok=%t, err=%v), want first group", ok, err)
	}
	if key, found := first.Field("team"); !found {
		t.Fatalf("first group key=%v found=%t, want Compiler", key, found)
	} else if text, isText := key.Text(); !isText || text != "Compiler" {
		t.Fatalf("first group key=%v text=%q isText=%t, want Compiler", key, text, isText)
	}
	if firstCalls != 1 || secondCalls != 1 || filterCalls != 2 {
		t.Fatalf("after first retry aggregate/filter calls=%d/%d/%d, want 1/1/2", firstCalls, secondCalls, filterCalls)
	}

	second, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("second group=(ok=%t, err=%v), want retained lookahead group", ok, err)
	}
	if key, found := second.Field("team"); !found {
		t.Fatalf("second group key=%v found=%t, want Runtime", key, found)
	} else if text, isText := key.Text(); !isText || text != "Runtime" {
		t.Fatalf("second group key=%v text=%q isText=%t, want Runtime", key, text, isText)
	}
	if firstCalls != 2 || secondCalls != 2 || filterCalls != 2 {
		t.Fatalf("after second group aggregate/filter calls=%d/%d/%d, want 2/2/2", firstCalls, secondCalls, filterCalls)
	}
	if source.nextCalls != 3 || source.closeCalls != 1 {
		t.Fatalf("source Next/Close=%d/%d, want 3/1", source.nextCalls, source.closeCalls)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF Next=(ok=%t, err=%v), want clean EOF", ok, err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want exactly 1", source.closeCalls)
	}
}
