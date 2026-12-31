package runtime

import (
	"context"
	"errors"
	"math/big"
	"testing"
)

func TestListItemCancellationAppliesToEveryRepresentation(t *testing.T) {
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, _ int64) (Value, bool, error) {
		return NumberFromInt64(7), true, nil
	}
	concat, ok := listConcatValue([]Value{ListValue(NumberFromInt64(1)), ListValue(NumberFromInt64(2))})
	if !ok {
		t.Fatal("build concat list")
	}
	zip := Value{kind: KindList, listZip: &listZipData{
		sources: []Value{ListValue(NumberFromInt64(1)), ListValue(NumberFromInt64(2))},
		length:  1,
	}}

	cases := []struct {
		name string
		list Value
	}{
		{name: "materialized", list: ListValue(NumberFromInt64(1))},
		{name: "numeric range", list: numericRangeValue(big.NewInt(1), 1)},
		{name: "concatenation", list: concat},
		{name: "zip", list: zip},
		{name: "view", list: listViewValue(ListValue(NumberFromInt64(1)), 0, 1, 1, nil)},
		{name: "lazy", list: lazyListValue([]*Thunk{NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(1), nil
		})})},
		{name: "generator", list: Value{kind: KindList, listGenerator: generator}},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			host, cancel := context.WithCancel(context.Background())
			cancel()
			item, err := test.list.ListItem(NewEvaluationContextWithContext(host), 0)
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("ListItem = (%v, %v), want context.Canceled", item, err)
			}
			if item.IsValid() {
				t.Fatalf("canceled ListItem returned value %v", item)
			}
			if _, err := test.list.ListItem(NewEvaluationContext(), 0); err != nil {
				t.Fatalf("healthy ListItem retry = %v", err)
			}
		})
	}
}

func TestRecordContextReadsCheckCancellationBeforeSnapshotOrLookup(t *testing.T) {
	eager, err := RecordValue(RecordField{Name: "A", Value: NumberFromInt64(1)})
	if err != nil {
		t.Fatal(err)
	}
	lazy := lazyRecordValue([]LazyRecordField{{
		Name: "A",
		Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(1), nil
		}),
	}})

	for _, record := range []struct {
		name string
		value Value
	}{{name: "eager", value: eager}, {name: "lazy", value: lazy}} {
		t.Run(record.name, func(t *testing.T) {
			host, cancel := context.WithCancel(context.Background())
			cancel()
			ctx := NewEvaluationContextWithContext(host)

			if fields, err := record.value.FieldsWithContext(ctx); !errors.Is(err, context.Canceled) || fields != nil {
				t.Fatalf("FieldsWithContext = (%v, %v), want (nil, context.Canceled)", fields, err)
			}
			if field, found, err := record.value.FieldWithContext("Missing", ctx); !errors.Is(err, context.Canceled) || found || field.IsValid() {
				t.Fatalf("FieldWithContext missing = (%v, %t, %v), want invalid, false, canceled", field, found, err)
			}
			if _, found, err := record.value.FieldWithContext("A", NewEvaluationContext()); err != nil || !found {
				t.Fatalf("healthy FieldWithContext = (found=%t, err=%v)", found, err)
			}
		})
	}
}
