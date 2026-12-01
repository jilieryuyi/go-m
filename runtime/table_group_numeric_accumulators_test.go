package runtime

import (
	"errors"
	"math/big"
	"testing"
)

func TestNumericGroupAccumulators(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"group",Value:TextValue("A")}, RecordField{Name:"amount",Value:NumberFromInt64(3)}),
		mustRecord(t, RecordField{Name:"group",Value:TextValue("A")}, RecordField{Name:"amount",Value:NullValue()}),
		mustRecord(t, RecordField{Name:"group",Value:TextValue("A")}, RecordField{Name:"amount",Value:NumberFromStringMust(t,"1/2")}),
		mustRecord(t, RecordField{Name:"group",Value:TextValue("B")}, RecordField{Name:"amount",Value:NullValue()}),
	})
	if err != nil { t.Fatal(err) }

	result, err := source.GroupIncremental(NewEvaluationContext(), []string{"group"}, []IncrementalTableAggregation{
		{Name:"count",TypeName:"number",NewAccumulator:NewCountRowsAccumulator},
		{Name:"sum",TypeName:"number",NewAccumulator:func() TableAccumulator{return NewSumColumnAccumulator("amount")}},
		{Name:"min",TypeName:"number",NewAccumulator:func() TableAccumulator{return NewMinNumberColumnAccumulator("amount")}},
		{Name:"max",TypeName:"number",NewAccumulator:func() TableAccumulator{return NewMaxNumberColumnAccumulator("amount")}},
	}, GroupKindGlobal)
	if err != nil { t.Fatal(err) }
	if result.RowCount()!=2 { t.Fatalf("groups=%d",result.RowCount()) }
	assertFieldString:=func(row int,name,want string){
		t.Helper()
		value,ok:=result.rows[row].Field(name)
		if !ok {t.Fatalf("missing %s",name)}
		if got:=value.String();got!=want {t.Fatalf("row %d %s=%s want %s",row,name,got,want)}
	}
	assertFieldString(0,"count","3")
	assertFieldString(0,"sum","7/2")
	assertFieldString(0,"min","1/2")
	assertFieldString(0,"max","3")
	assertFieldString(1,"count","1")
	assertFieldString(1,"sum","null")
	assertFieldString(1,"min","null")
	assertFieldString(1,"max","null")
}

func TestNumericGroupAccumulatorRejectsNonNumber(t *testing.T) {
	row:=mustRecord(t,RecordField{Name:"amount",Value:TextValue("not a number")})
	for _,accumulator:=range []TableAccumulator{
		NewSumColumnAccumulator("amount"),
		NewMinNumberColumnAccumulator("amount"),
		NewMaxNumberColumnAccumulator("amount"),
	} {
		if err:=accumulator.Add(row,NewEvaluationContext());!errors.Is(err,ErrTypeMismatch) {
			t.Fatalf("%T error=%v; want type mismatch",accumulator,err)
		}
	}
}

func TestNumericGroupAccumulatorMissingColumn(t *testing.T) {
	row:=mustRecord(t,RecordField{Name:"other",Value:NumberFromInt64(1)})
	if err:=NewSumColumnAccumulator("amount").Add(row,NewEvaluationContext());err==nil {
		t.Fatal("expected missing column error")
	}
	if err:=NewMinNumberColumnAccumulator("").Add(row,NewEvaluationContext());err==nil {
		t.Fatal("expected empty column error")
	}
	if err:=NewMaxNumberColumnAccumulator("").Add(row,NewEvaluationContext());err==nil {
		t.Fatal("expected empty column error")
	}
}

func NumberFromStringMust(t *testing.T,value string) Value {
	t.Helper()
	result,err:=NumberFromString(value)
	if err!=nil {t.Fatal(err)}
	return result
}

func TestNumericAccumulatorRetainedBytesRespectGroupBudget(t *testing.T) {
	value := NumberValue(newBigRatWithBits(4096))
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"group",Value:TextValue("A")}, RecordField{Name:"amount",Value:value}),
	})
	if err != nil { t.Fatal(err) }
	ctx := NewEvaluationContextWithLimits(nil, 10, 256)
	_, err = source.GroupIncremental(ctx, []string{"group"}, []IncrementalTableAggregation{{
		Name:"sum", NewAccumulator:func() TableAccumulator { return NewSumColumnAccumulator("amount") },
	}}, GroupKindGlobal)
	if !errors.Is(err, ErrEvaluationByteLimit) { t.Fatalf("error=%v; want byte limit", err) }
}

func newBigRatWithBits(bits int) *big.Rat {
	n := new(big.Int).Lsh(big.NewInt(1), uint(bits))
	return new(big.Rat).SetInt(n)
}


func TestAverageAndCountNonNullGroupAccumulators(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"group",Value:TextValue("A")}, RecordField{Name:"amount",Value:NumberFromInt64(3)}),
		mustRecord(t, RecordField{Name:"group",Value:TextValue("A")}, RecordField{Name:"amount",Value:NullValue()}),
		mustRecord(t, RecordField{Name:"group",Value:TextValue("A")}, RecordField{Name:"amount",Value:NumberFromStringMust(t,"1/2")}),
		mustRecord(t, RecordField{Name:"group",Value:TextValue("B")}, RecordField{Name:"amount",Value:NullValue()}),
	})
	if err != nil { t.Fatal(err) }
	result, err := source.GroupIncremental(NewEvaluationContext(), []string{"group"}, []IncrementalTableAggregation{
		{Name:"average",TypeName:"number",NewAccumulator:func() TableAccumulator{return NewAverageColumnAccumulator("amount")}},
		{Name:"nonNull",TypeName:"number",NewAccumulator:func() TableAccumulator{return NewCountNonNullColumnAccumulator("amount")}},
	}, GroupKindGlobal)
	if err != nil { t.Fatal(err) }
	assert := func(row int, field, want string) {
		t.Helper()
		value, ok := result.rows[row].Field(field)
		if !ok { t.Fatalf("row %d missing %s", row, field) }
		if got := value.String(); got != want { t.Fatalf("row %d %s=%s want %s", row, field, got, want) }
	}
	assert(0, "average", "7/4")
	assert(0, "nonNull", "2")
	assert(1, "average", "null")
	assert(1, "nonNull", "0")
}

func TestAverageAndCountNonNullRejectInvalidValues(t *testing.T) {
	row := mustRecord(t, RecordField{Name:"amount",Value:TextValue("bad")})
	if err := NewAverageColumnAccumulator("amount").Add(row, NewEvaluationContext()); !errors.Is(err, ErrTypeMismatch) {
		t.Fatalf("average error=%v; want type mismatch", err)
	}
	if err := NewCountNonNullColumnAccumulator("amount").Add(row, NewEvaluationContext()); err != nil {
		t.Fatalf("non-null count should count any non-null value: %v", err)
	}
	if err := NewAverageColumnAccumulator("").Add(row, NewEvaluationContext()); err == nil {
		t.Fatal("expected empty average column error")
	}
}


func TestCountDistinctColumnAccumulatorMEqualityAndNull(t *testing.T) {
	acc := NewCountDistinctColumnAccumulator("value")
	ctx := NewEvaluationContext()
	values := []Value{
		NumberFromInt64(1),
		NumberFromStringMust(t, "1/1"),
		NullValue(),
		NullValue(),
		ListValue(NumberFromInt64(1)),
		ListValue(NumberFromInt64(1)),
	}
	for _, value := range values {
		row := mustRecord(t, RecordField{Name: "value", Value: value})
		if err := acc.Add(row, ctx); err != nil {
			t.Fatal(err)
		}
	}
	result, err := acc.Result(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := result.String(); got != "3" {
		t.Fatalf("distinct count = %s, want 3", got)
	}
	if got := acc.RetainedBytes(); got != 96 {
		t.Fatalf("retained estimate = %d, want 96", got)
	}
}

func TestCountDistinctColumnAccumulatorMissingAndEmptyColumn(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "other", Value: NumberFromInt64(1)})
	if err := NewCountDistinctColumnAccumulator("value").Add(row, NewEvaluationContext()); err == nil {
		t.Fatal("expected missing-column error")
	}
	if err := NewCountDistinctColumnAccumulator("").Add(row, NewEvaluationContext()); err == nil {
		t.Fatal("expected empty-column error")
	}
}
