package runtime

import (
	"errors"
	"math/big"
	"fmt"
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

type metadataTestCallable struct{}

func (metadataTestCallable) Call(arguments []Value) Value {
	if len(arguments) == 0 {
		return NullValue()
	}
	return arguments[0]
}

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

	recordFields := []RecordField{{Name: "A", Value: NumberFromInt64(2)}}
	record, err := RecordValue(recordFields...)
	if err != nil {
		t.Fatal(err)
	}
	recordFields[0] = RecordField{Name: "changed", Value: NullValue()}
	field, ok := record.Field("A")
	if !ok || field.String() != "2" {
		t.Fatalf("record constructor exposed input slice: %v, %v", field, ok)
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


// TestRecordFieldIndexesPreserveLookupSemantics covers indexed lookup for both
// eager and lazy records, including misses and declaration-order preservation.
func TestRecordFieldIndexesPreserveLookupSemantics(t *testing.T) {
	fields := make([]RecordField, 256)
	lazyFields := make([]LazyRecordField, 256)
	for i := range fields {
		name := fmt.Sprintf("field_%03d", i)
		fields[i] = RecordField{Name: name, Value: NumberFromInt64(int64(i))}
		value := NumberFromInt64(int64(i))
		lazyFields[i] = LazyRecordField{Name: name, Thunk: NewThunk(func(*EvaluationContext) (Value, error) { return value, nil })}
	}
	eager, err := RecordValue(fields...)
	if err != nil { t.Fatal(err) }
	lazy := lazyRecordValue(lazyFields)
	for _, record := range []Value{eager, lazy} {
		for _, index := range []int{0, 63, 127, 255} {
			name := fmt.Sprintf("field_%03d", index)
			value, found, err := record.FieldWithContext(name, NewEvaluationContext())
			if err != nil || !found { t.Fatalf("lookup %q: found=%v err=%v", name, found, err) }
			number, ok := value.Number()
			if !ok || number.RatString() != fmt.Sprint(index) { t.Fatalf("lookup %q = %v", name, value) }
		}
		if _, found, err := record.FieldWithContext("missing", NewEvaluationContext()); err != nil || found {
			t.Fatalf("missing lookup: found=%v err=%v", found, err)
		}
		got, err := record.FieldsWithContext(NewEvaluationContext())
		if err != nil { t.Fatal(err) }
		if len(got) != len(fields) || got[0].Name != "field_000" || got[len(got)-1].Name != "field_255" {
			t.Fatalf("field order changed: first/last/len = %q/%q/%d", got[0].Name, got[len(got)-1].Name, len(got))
		}
	}
}

func BenchmarkRecordFieldLookup(b *testing.B) {
	for _, size := range []int{8, 128, 1024, 10000} {
		b.Run(fmt.Sprintf("eager_%d", size), func(b *testing.B) {
			fields := make([]RecordField, size)
			for i := range fields {
				fields[i] = RecordField{Name: fmt.Sprintf("field_%d", i), Value: NumberFromInt64(int64(i))}
			}
			record, err := RecordValue(fields...)
			if err != nil { b.Fatal(err) }
			name := fmt.Sprintf("field_%d", size-1)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, ok := record.Field(name); !ok { b.Fatal("field not found") }
			}
		})
		b.Run(fmt.Sprintf("lazy_%d", size), func(b *testing.B) {
			fields := make([]LazyRecordField, size)
			for i := range fields {
				value := NumberFromInt64(int64(i))
				fields[i] = LazyRecordField{Name: fmt.Sprintf("field_%d", i), Thunk: NewThunk(func(*EvaluationContext) (Value, error) { return value, nil })}
			}
			record := lazyRecordValue(fields)
			name := fmt.Sprintf("field_%d", size-1)
			ctx := NewEvaluationContext()
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, found, err := record.FieldWithContext(name, ctx); err != nil || !found { b.Fatalf("field lookup found=%v err=%v", found, err) }
			}
		})
	}
}


func TestLazyRecordIndexPreservesFirstMatch(t *testing.T) {
	first := NewThunk(func(*EvaluationContext) (Value, error) { return NumberFromInt64(1), nil })
	second := NewThunk(func(*EvaluationContext) (Value, error) { return NumberFromInt64(2), nil })
	record := lazyRecordValue([]LazyRecordField{
		{Name: "duplicate", Thunk: first},
		{Name: "duplicate", Thunk: second},
	})
	value, found, err := record.FieldWithContext("duplicate", NewEvaluationContext())
	if err != nil || !found { t.Fatalf("lookup found=%v err=%v", found, err) }
	if number, _ := value.Number(); number.RatString() != "1" {
		t.Fatalf("duplicate lookup = %v, want first declaration", value)
	}
}


// TestListItemOwnedResultsRemainIsolated verifies that allocation-saving
// ownership transfers do not expose mutable backing slices or number storage.
func TestListItemOwnedResultsRemainIsolated(t *testing.T) {
	rangeValue := numericRangeValue(big.NewInt(10), 4)
	number, err := rangeValue.ListItem(NewEvaluationContext(), 2)
	if err != nil { t.Fatal(err) }
	got, ok := number.Number()
	if !ok || got.RatString() != "12" { t.Fatalf("range item = %v", number) }
	got.SetInt64(-1)
	again, err := rangeValue.ListItem(NewEvaluationContext(), 2)
	if err != nil { t.Fatal(err) }
	if value, _ := again.Number(); value.RatString() != "12" {
		t.Fatalf("mutating returned number changed source: %v", again)
	}

	zip := Value{kind: KindList, listZip: &listZipData{
		sources: []Value{ListValue(NumberFromInt64(1)), ListValue(NumberFromInt64(2))},
		length: 1,
	}}
	item, err := zip.ListItem(NewEvaluationContext(), 0)
	if err != nil { t.Fatal(err) }
	items, ok := item.List()
	if !ok || len(items) != 2 { t.Fatalf("zip item = %v", item) }
	items[0] = NullValue()
	again, err = zip.ListItem(NewEvaluationContext(), 0)
	if err != nil { t.Fatal(err) }
	itemsAgain, _ := again.List()
	if itemsAgain[0].String() != "1" { t.Fatalf("mutating zip result changed source: %v", again) }
}

func BenchmarkListItemRepresentations(b *testing.B) {
	ctx := NewEvaluationContext()
	plain := ListValue(NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3))
	lazy := lazyListValue([]*Thunk{
		NewThunk(func(*EvaluationContext) (Value, error) { return NumberFromInt64(1), nil }),
		NewThunk(func(*EvaluationContext) (Value, error) { return NumberFromInt64(2), nil }),
		NewThunk(func(*EvaluationContext) (Value, error) { return NumberFromInt64(3), nil }),
	})
	rangeList := numericRangeValue(big.NewInt(1), 3)
	zip := Value{kind: KindList, listZip: &listZipData{sources: []Value{plain, plain}, length: 3}}
	concat, ok := listConcatValue([]Value{plain, plain, plain})
	if !ok { b.Fatal("failed to construct concat list") }
	for _, test := range []struct{name string; value Value}{
		{"plain", plain}, {"lazy", lazy}, {"range", rangeList}, {"zip", zip}, {"concat", concat},
	} {
		b.Run(test.name, func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := test.value.ListItem(ctx, 2); err != nil { b.Fatal(err) }
			}
		})
	}
}


// TestListConcatFlattensNestedSegments preserves item order while removing
// nested concatenation layers and empty segments from the index.
func TestListConcatFlattensNestedSegments(t *testing.T) {
	inner, ok := listConcatValue([]Value{
		ListValue(NumberFromInt64(1)),
		ListValue(),
		ListValue(NumberFromInt64(2), NumberFromInt64(3)),
	})
	if !ok { t.Fatal("failed to construct inner concat") }
	outer, ok := listConcatValue([]Value{
		ListValue(NumberFromInt64(0)),
		inner,
		ListValue(),
		ListValue(NumberFromInt64(4)),
	})
	if !ok { t.Fatal("failed to construct outer concat") }
	if outer.listConcat == nil { t.Fatal("expected indexed concat representation") }
	if len(outer.listConcat.segments) != 4 {
		t.Fatalf("flattened segments = %d, want 4", len(outer.listConcat.segments))
	}
	if len(outer.listConcat.ends) != 4 || outer.listConcat.ends[0] != 1 ||
		outer.listConcat.ends[1] != 2 || outer.listConcat.ends[2] != 4 ||
		outer.listConcat.ends[3] != 5 {
		t.Fatalf("cumulative ends = %v, want [1 2 4 5]", outer.listConcat.ends)
	}
	for index, want := range []string{"0", "1", "2", "3", "4"} {
		got, err := outer.ListItem(NewEvaluationContext(), int64(index))
		if err != nil || got.String() != want {
			t.Fatalf("item %d = %v, %v; want %v", index, got, err, want)
		}
	}
	if _, err := outer.ListItem(NewEvaluationContext(), 5); err != ErrListIndexOutOfRange {
		t.Fatalf("out-of-range error = %v", err)
	}
}

func TestListConcatFlattenDoesNotForceLazySegments(t *testing.T) {
	calls := 0
	lazy := lazyListValue([]*Thunk{NewThunk(func(*EvaluationContext) (Value, error) {
		calls++
		return NumberFromInt64(7), nil
	})})
	inner, ok := listConcatValue([]Value{lazy})
	if !ok { t.Fatal("failed to construct lazy inner concat") }
	outer, ok := listConcatValue([]Value{inner, ListValue(NumberFromInt64(8))})
	if !ok { t.Fatal("failed to construct lazy outer concat") }
	if calls != 0 { t.Fatalf("construction forced lazy segment %d times", calls) }
	if len(outer.listConcat.segments) != 2 { t.Fatalf("segments = %d, want 2", len(outer.listConcat.segments)) }
	item, err := outer.ListItem(NewEvaluationContext(), 0)
	if err != nil || item.String() != "7" { t.Fatalf("first item = %v, %v", item, err) }
	if calls != 1 { t.Fatalf("lazy item forced %d times, want once", calls) }
}

func BenchmarkListConcatLookup(b *testing.B) {
	for _, count := range []int{8, 64, 512, 4096} {
		segments := make([]Value, count)
		for i := range segments {
			segments[i] = ListValue(NumberFromInt64(int64(i)))
		}
		flat, ok := listConcatValue(segments)
		if !ok { b.Fatal("failed to construct flat concat") }
		// Build an equivalent left-associated legacy-style tree directly to
		// isolate lookup cost from construction cost.
		nested := segments[0]
		for i := 1; i < count; i++ {
			nested = Value{kind: KindList, listConcat: &listConcatData{
				segments: []Value{nested, segments[i]},
				ends: []int64{int64(i), int64(i + 1)},
				length: int64(i + 1),
			}}
		}
		b.Run(fmt.Sprintf("flat_%d", count), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := flat.ListItem(nil, 0); err != nil { b.Fatal(err) }
			}
		})
		b.Run(fmt.Sprintf("nested_%d", count), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := nested.ListItem(nil, 0); err != nil { b.Fatal(err) }
			}
		})
	}
}


// TestListViewCompositionCollapsesCoordinates verifies that slicing a view
// composes offsets and strides instead of retaining another view layer.
func TestListViewCompositionCollapsesCoordinates(t *testing.T) {
	base := ListValue(
		NumberFromInt64(0), NumberFromInt64(1), NumberFromInt64(2),
		NumberFromInt64(3), NumberFromInt64(4), NumberFromInt64(5),
		NumberFromInt64(6), NumberFromInt64(7), NumberFromInt64(8),
		NumberFromInt64(9),
	)
	inner := listViewValue(base, 1, 2, 5, nil) // 1, 3, 5, 7, 9
	outer := listViewValue(inner, 1, 2, 2, nil) // 3, 7
	if outer.listView == nil || outer.listView.source.listView != nil {
		t.Fatal("nested view was not collapsed")
	}
	if outer.listView.start != 3 || outer.listView.step != 4 || outer.listView.length != 2 {
		t.Fatalf("composed view = start:%d step:%d length:%d", outer.listView.start, outer.listView.step, outer.listView.length)
	}
	for index, want := range []string{"3", "7"} {
		got, err := outer.ListItem(nil, int64(index))
		if err != nil || got.String() != want {
			t.Fatalf("item %d = %v, %v; want %v", index, got, err, want)
		}
	}
}

func TestListViewCompositionPreservesOverflowingNestedView(t *testing.T) {
	base := ListValue(NumberFromInt64(1))
	inner := listViewValue(base, int64(^uint64(0)>>1), 1, 1, nil)
	outer := listViewValue(inner, 1, 1, 1, nil)
	if outer.listView == nil || outer.listView.source.listView == nil {
		t.Fatal("overflowing view coordinates must retain the nested representation")
	}
}


func BenchmarkListViewDepth(b *testing.B) {
	const size = 4096
	base := ListValue(make([]Value, size)...)
	for index := 0; index < size; index++ {
		base.list[index] = NumberFromInt64(int64(index))
	}
	flat := listViewValue(base, 0, 1, size, nil)
	for _, depth := range []int{2, 8, 32, 128} {
		nested := base
		for layer := 0; layer < depth; layer++ {
			nested = Value{kind: KindList, listView: &listViewData{
				source: nested, start: 0, step: 1, length: size,
			}}
		}
		b.Run(fmt.Sprintf("nested_%d", depth), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := nested.ListItem(nil, size/2); err != nil { b.Fatal(err) }
			}
		})
	}
	b.Run("flat", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if _, err := flat.ListItem(nil, size/2); err != nil { b.Fatal(err) }
		}
	})
}


func TestListViewCompositionPreservesInnerTransform(t *testing.T) {
	base := ListValue(NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3))
	transform := FunctionValue(testCallable{})
	inner := listViewValue(base, 0, 1, 3, &transform)
	outer := listViewValue(inner, 1, 1, 2, nil)
	if outer.listView == nil || outer.listView.source.listView != nil || outer.listView.transform == nil {
		t.Fatal("flattened view did not retain the inner transform")
	}
	item, err := outer.ListItem(NewEvaluationContext(), 0)
	if err != nil || item.String() != "3" {
		t.Fatalf("transformed item = %v, %v; want 3", item, err)
	}
}


func TestValueStringDoesNotForceLazyContainers(t *testing.T) {
	var listCalls, recordCalls, generatorCalls int
	lazyList := lazyListValue([]*Thunk{
		NewThunk(func(*EvaluationContext) (Value, error) {
			listCalls++
			return NumberFromInt64(1), nil
		}),
	})
	lazyRecord := lazyRecordValue([]LazyRecordField{{
		Name: "Deferred",
		Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			recordCalls++
			return NumberFromInt64(2), nil
		}),
	}})

	generator := &listGeneratorData{}
	generator.next = func(*EvaluationContext, int64) (Value, bool, error) {
		generatorCalls++
		return NumberFromInt64(3), true, nil
	}
	generatedList := Value{kind: KindList, listGenerator: generator}

	if got := lazyList.String(); got != "<lazy-list:1>" {
		t.Fatalf("lazy list diagnostic = %q", got)
	}
	if got := lazyRecord.String(); got != "<lazy-record:1>" {
		t.Fatalf("lazy record diagnostic = %q", got)
	}
	if got := generatedList.String(); got != "<lazy-list:dynamic>" {
		t.Fatalf("generated list diagnostic = %q", got)
	}
	if listCalls != 0 || recordCalls != 0 || generatorCalls != 0 {
		t.Fatalf("String forced lazy values: list=%d record=%d generator=%d", listCalls, recordCalls, generatorCalls)
	}

	// Explicit access remains the only operation that evaluates the containers.
	if _, err := lazyList.ListItem(NewEvaluationContext(), 0); err != nil {
		t.Fatal(err)
	}
	if _, found, err := lazyRecord.FieldWithContext("Deferred", NewEvaluationContext()); err != nil || !found {
		t.Fatalf("lazy record field access found=%v err=%v", found, err)
	}
	if _, err := generatedList.ListItem(NewEvaluationContext(), 0); err != nil {
		t.Fatal(err)
	}
	if listCalls != 1 || recordCalls != 1 || generatorCalls != 1 {
		t.Fatalf("explicit access counts list=%d record=%d generator=%d; want 1 each", listCalls, recordCalls, generatorCalls)
	}
}


func TestValueFmtVerbsDoNotExposeInternalsOrForceLazyValues(t *testing.T) {
	calls := 0
	lazyRecord := lazyRecordValue([]LazyRecordField{{
		Name: "Deferred",
		Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			calls++
			return NumberFromInt64(9), nil
		}),
	}})
	value := ListValue(lazyRecord, ErrorValue("failure", lazyRecord))
	for _, verb := range []string{"%v", "%v", "%q", "%+v", "%#v"} {
		got := fmt.Sprintf(verb, value)
		if got == "" {
			t.Fatalf("fmt verb %v returned an empty diagnostic", verb)
		}
		if strings.Contains(got, "lazyFields") || strings.Contains(got, "Thunk") || strings.Contains(got, "recordIndex") {
			t.Fatalf("fmt verb %v exposed runtime internals: %v", verb, got)
		}
	}
	if calls != 0 {
		t.Fatalf("fmt formatting evaluated %d lazy fields, want zero", calls)
	}
}


func TestListIteratorCloseReleasesCursorReferences(t *testing.T) {
	context := NewEvaluationContext()
	iterator, err := NewListIterator(ListValue(NumberFromInt64(1)), context)
	if err != nil {
		t.Fatal(err)
	}
	if iterator.list.Kind() != KindList || iterator.context == nil {
		t.Fatal("iterator did not retain its initial list and context")
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("first Close() error = %v", err)
	}
	if !iterator.closed || !iterator.exhausted || iterator.list.IsValid() || iterator.context != nil {
		t.Fatalf("closed iterator retained state: closed=%v exhausted=%v list=%v context=%v",
			iterator.closed, iterator.exhausted, iterator.list, iterator.context)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("second Close() error = %v", err)
	}
	if _, ok, err := iterator.Next(); err != nil || ok {
		t.Fatalf("Next after Close() = (ok=%v, err=%v), want (false, nil)", ok, err)
	}
}


func TestListIteratorEOFReleasesStaticListAndContext(t *testing.T) {
	context := NewEvaluationContext()
	iterator, err := NewListIterator(ListValue(NumberFromInt64(3)), context)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := iterator.Next(); err != nil || !ok {
		t.Fatalf("first Next() = (ok=%v, err=%v), want one item", ok, err)
	}
	if _, ok, err := iterator.Next(); err != nil || ok {
		t.Fatalf("EOF Next() = (ok=%v, err=%v), want clean EOF", ok, err)
	}
	if !iterator.exhausted || iterator.list.IsValid() || iterator.context != nil {
		t.Fatalf("EOF retained iterator references: exhausted=%v list=%v context=%v",
			iterator.exhausted, iterator.list, iterator.context)
	}
	if iterator.Remaining() != 0 {
		t.Fatalf("Remaining after EOF = %d, want zero", iterator.Remaining())
	}
}

func TestListIteratorDynamicEOFReleasesListAndContext(t *testing.T) {
	context := NewEvaluationContext()
	var sourceCalls int
	generator := &listGeneratorData{}
	generator.next = func(*EvaluationContext, int64) (Value, bool, error) {
		sourceCalls++
		return Value{}, false, nil
	}
	iterator, err := NewListIterator(Value{kind: KindList, listGenerator: generator}, context)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := iterator.Next(); err != nil || ok {
		t.Fatalf("dynamic EOF Next() = (ok=%v, err=%v), want clean EOF", ok, err)
	}
	if !iterator.exhausted || iterator.list.IsValid() || iterator.context != nil {
		t.Fatalf("dynamic EOF retained iterator references: exhausted=%v list=%v context=%v",
			iterator.exhausted, iterator.list, iterator.context)
	}
	if iterator.Remaining() != 0 {
		t.Fatalf("dynamic Remaining after EOF = %d, want zero", iterator.Remaining())
	}
	if sourceCalls != 1 {
		t.Fatalf("dynamic source calls = %d, want one", sourceCalls)
	}
	// Repeated EOF reads must not restart the producer.
	if _, ok, err := iterator.Next(); err != nil || ok {
		t.Fatalf("repeated EOF Next() = (ok=%v, err=%v), want clean EOF", ok, err)
	}
	if sourceCalls != 1 {
		t.Fatalf("source calls after repeated EOF = %d, want one", sourceCalls)
	}
}

// tableValueOwned is an ownership-transfer path for freshly constructed
// immutable tables; it must not duplicate their backing row/schema slices.
func TestTableValueOwnedTransfersFreshTableWithoutCloning(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(1)})
	if err != nil { t.Fatal(err) }
	table, err := NewTable([]TableColumn{{Name: "id", TypeName: "number"}}, []Value{row})
	if err != nil { t.Fatal(err) }
	owned := tableValueOwned(table)
	if owned.Kind() != KindTable || owned.table != table {
		t.Fatal("owned table Value did not take the freshly constructed table directly")
	}
	if len(owned.table.rows) != 1 || owned.table.rows[0].Kind() != KindRecord {
		t.Fatal("owned table Value lost its row payload")
	}
}

// The public constructor retains its defensive snapshot semantics; the new
// internal ownership-transfer helper must not weaken the public API contract.
func TestTableValueStillCreatesIndependentSnapshot(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(1)})
	if err != nil { t.Fatal(err) }
	table, err := NewTable([]TableColumn{{Name: "id", TypeName: "number"}}, []Value{row})
	if err != nil { t.Fatal(err) }
	value := TableValue(table)
	if value.table == table { t.Fatal("TableValue unexpectedly shared the caller's table pointer") }
	if len(value.table.rows) != 1 { t.Fatalf("snapshot row count = %d, want 1", len(value.table.rows)) }
	if &value.table.rows[0] == &table.rows[0] { t.Fatal("TableValue unexpectedly shared the caller's row backing array") }
}

func TestMetadataAnnotationsAreIndependentOfUnderlyingValueKind(t *testing.T) {
	metadata := lazyRecordValue([]LazyRecordField{
		{Name: "label", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return TextValue("annotation"), nil
		})},
	})
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(1)})
	if err != nil {
		t.Fatal(err)
	}
	table, err := NewTable([]TableColumn{{Name: "id", TypeName: "number"}}, []Value{row})
	if err != nil {
		t.Fatal(err)
	}
	linked := &LinkedDocument{exports: lazyRecordValue(nil)}
	embedded, err := EmbeddedDocumentValue(&EmbeddedDocument{document: linked})
	if err != nil {
		t.Fatal(err)
	}
	values := []Value{
		NullValue(),
		LogicalValue(true),
		NumberFromInt64(7),
		TextValue("text"),
		ListValue(NumberFromInt64(1)),
		lazyRecordValue(nil),
		FunctionValue(metadataTestCallable{}),
		TypeValue(semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}),
		ErrorValue("failure", TextValue("reason")),
		TableValue(table),
		embedded,
	}
	for _, original := range values {
		annotated, err := original.WithMetadata(metadata)
		if err != nil {
			t.Fatalf("WithMetadata(%v): %v", original.Kind(), err)
		}
		if annotated.Kind() != original.Kind() {
			t.Errorf("metadata changed kind from %v to %v", original.Kind(), annotated.Kind())
		}
		gotMetadata, found := annotated.Metadata()
		if !found {
			t.Errorf("metadata missing for kind %v", original.Kind())
			continue
		}
		label, exists, fieldErr := gotMetadata.FieldWithContext("label", NewEvaluationContext())
		if fieldErr != nil || !exists || label.String() != `"annotation"` {
			t.Errorf("metadata label for %v = %v, %v, %v", original.Kind(), label, exists, fieldErr)
		}
		without := annotated.WithoutMetadata()
		if without.Kind() != original.Kind() {
			t.Errorf("WithoutMetadata changed kind from %v to %v", original.Kind(), without.Kind())
		}
		if _, stillFound := without.Metadata(); stillFound {
			t.Errorf("WithoutMetadata retained annotation for kind %v", original.Kind())
		}
	}
}

func TestMergedMetadataUsesCallerEvaluationBudget(t *testing.T) {
	base := lazyRecordValue([]LazyRecordField{
		{Name: "old", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(1), nil
		})},
	})
	additional := lazyRecordValue([]LazyRecordField{
		{Name: "new", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(2), nil
		})},
	})
	value, err := TextValue("value").WithMetadata(base)
	if err != nil {
		t.Fatal(err)
	}
	limited := NewEvaluationContextWithLimits(nil, 10, 0)
	if _, err := value.WithMergedMetadataContext(additional, limited); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("metadata merge error = %v, want byte-limit error", err)
	}
	if consumed := limited.BytesConsumed(); consumed != 0 {
		t.Fatalf("rejected metadata merge consumed %d bytes, want 0", consumed)
	}
}
