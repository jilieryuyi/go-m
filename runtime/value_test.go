package runtime

import (
	"math/big"
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestPrimitiveValues(t *testing.T) {
	if NullValue().Kind() != KindNull {
		t.Fatal("null kind mismatch")
	}
	if value, ok := LogicalValue(true).Logical(); !ok || !value {
		t.Fatal("logical accessor mismatch")
	}
	number, err := NumberFromString("12.375")
	if err != nil {
		t.Fatal(err)
	}
	got, ok := number.Number()
	if !ok || got.Cmp(big.NewRat(99, 8)) != 0 {
		t.Fatalf("number = %v, want 99/8", got)
	}
	got.SetInt64(0)
	again, _ := number.Number()
	if again.Cmp(big.NewRat(99, 8)) != 0 {
		t.Fatal("number accessor exposed mutable internal state")
	}
	if value, ok := TextValue("M").Text(); !ok || value != "M" {
		t.Fatal("text accessor mismatch")
	}
}

func TestNumberFromStringRejectsInvalidInput(t *testing.T) {
	if _, err := NumberFromString("not-a-number"); err == nil {
		t.Fatal("expected invalid number error")
	}
}

func TestListAndRecordDefensiveCopies(t *testing.T) {
	items := []Value{NumberFromInt64(1)}
	list := ListValue(items...)
	items[0] = NullValue()
	copiedItems, _ := list.List()
	if copiedItems[0].String() != "1" {
		t.Fatalf("list was mutated through constructor input: %v", copiedItems)
	}
	copiedItems[0] = NullValue()
	again, _ := list.List()
	if again[0].String() != "1" {
		t.Fatal("list accessor exposed internal slice")
	}

	record, err := RecordValue(RecordField{Name: "A", Value: NumberFromInt64(2)})
	if err != nil {
		t.Fatal(err)
	}
	field, ok := record.Field("A")
	if !ok || field.String() != "2" {
		t.Fatalf("record lookup = %v, %v", field, ok)
	}
	fields, _ := record.Fields()
	fields[0].Name = "changed"
	if _, ok := record.Field("A"); !ok {
		t.Fatal("record accessor exposed internal slice")
	}
}

func TestRecordRejectsDuplicateFields(t *testing.T) {
	if _, err := RecordValue(
		RecordField{Name: "A", Value: NullValue()},
		RecordField{Name: "A", Value: LogicalValue(true)},
	); err == nil {
		t.Fatal("expected duplicate field error")
	}
}

type testCallable struct{}

func (testCallable) Call([]Value) Value { return NumberFromInt64(3) }

func TestFunctionTypeAndErrorValues(t *testing.T) {
	function := FunctionValue(testCallable{})
	callable, ok := function.Function()
	if !ok || callable.Call(nil).String() != "3" {
		t.Fatal("function value mismatch")
	}
	errValue := ErrorValue("failed", TextValue("reason"))
	err, ok := errValue.Error()
	if !ok || err.Message != "failed" || err.Reason.String() != "\"reason\"" {
		t.Fatalf("error value = %#v, %v", err, ok)
	}
	err.Message = "changed"
	again, _ := errValue.Error()
	if again.Message != "failed" {
		t.Fatal("error accessor exposed internal state")
	}
}

func TestTypeValueCopiesNestedType(t *testing.T) {
	original := semantic.Type{
		Kind: semantic.TypeList,
		Item: &semantic.Type{Kind: semantic.TypePrimitive, Name: "number"},
	}
	value := TypeValue(original)
	original.Item.Name = "text"
	got, ok := value.TypeInfo()
	if !ok || got.Item == nil || got.Item.Name != "number" {
		t.Fatalf("type value was mutated: %#v", got)
	}
	got.Item.Name = "logical"
	again, _ := value.TypeInfo()
	if again.Item.Name != "number" {
		t.Fatal("type accessor exposed internal state")
	}
}

func TestDynamicListLengthRequiresExplicitEvaluationContext(t *testing.T) {
	calls := 0
	generator := &listGeneratorData{}
	generator.next = func(ctx *EvaluationContext, index int64) (Value, bool, error) {
		calls++
		if index >= 2 { return Value{}, false, nil }
		if err := ctx.consumeBytes(16); err != nil { return Value{}, false, err }
		return NumberFromInt64(index + 1), true, nil
	}
	list := Value{kind: KindList, listGenerator: generator}
	if length, known := list.ListLength(); known || length != 0 {
		t.Fatalf("ListLength = (%d, %t), want (0, false) for a dynamic source", length, known)
	}
	if calls != 0 { t.Fatalf("ListLength executed generator %d times", calls) }

	ctx := NewEvaluationContextWithLimits(nil, 10, 64)
	length, err := list.ListLengthWithContext(ctx)
	if err != nil || length != 2 { t.Fatalf("ListLengthWithContext = %d, %v", length, err) }
	if calls != 3 { t.Fatalf("context-aware length called generator %d times, want 3", calls) }
}
