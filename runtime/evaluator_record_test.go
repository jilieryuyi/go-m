package runtime

import (
	"context"
	"errors"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
	"github.com/jilieryuyi/go-m/semantic"
)

func TestEvaluatorLazyRecordFieldAccess(t *testing.T) {
	tests := []struct{ source, want string }{
		{"[a = 1, b = 2][a]", "1"},
		{"let r = [bad = missing, good = 9] in r[good]", "9"},
		{"[a = 1][missing]?", "null"},
		{"[a = 1][a]", "1"},
	}
	for _, test := range tests {
		got, err := evaluateSource(t, test.source)
		if err != nil || got.String() != test.want {
			t.Errorf("Evaluate(%q) = %v, %v; want %s", test.source, got, err, test.want)
		}
	}
}

func TestEvaluatorRecordDoesNotForceUnselectedFields(t *testing.T) {
	got, err := evaluateSource(t, "let r = [first = missing, selected = 42, last = alsoMissing] in r[selected]")
	if err != nil || got.String() != "42" {
		t.Fatalf("selected record field forced another field: %v, %v", got, err)
	}
}

func TestEvaluatorRecordDuplicateFields(t *testing.T) {
	// Duplicate field names are a static error, so the parser reports them and
	// evaluation never starts.
	_, diagnostics := parser.Parse("[a = 1, a = 2]")
	if len(diagnostics) == 0 { t.Fatal("duplicate record fields unexpectedly parsed") }
}

func TestLazyRecordMaterialization(t *testing.T) {
	value, err := evaluateSource(t, "[a = 1, b = 2]")
	if err != nil { t.Fatal(err) }
	fields, err := value.FieldsWithContext(NewEvaluationContext())
	if err != nil || len(fields) != 2 || fields[1].Value.String() != "2" {
		t.Fatalf("materialized fields = %#v, %v", fields, err)
	}
}

func TestEvaluatorRecordEqualityIgnoresFieldOrder(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{"[a = 1, b = 2] = [b = 2, a = 1]", "true"},
		{"[a = 1, b = 2] <> [b = 2, a = 1]", "false"},
		{"[a = {1, 2}, b = [x = 3]] = [b = [x = 3], a = {1, 2}]", "true"},
		{"[a = 1, b = 2] = [a = 1, c = 2]", "false"},
	}
	for _, test := range tests {
		got, err := evaluateSource(t, test.source)
		if err != nil || got.String() != test.want {
			t.Errorf("Evaluate(%q) = %v, %v; want %s", test.source, got, err, test.want)
		}
	}
}

func TestRecordEqualityMatchesFieldsByNameForEagerValues(t *testing.T) {
	left, err := RecordValue(
		RecordField{Name: "z", Value: ListValue(NumberFromInt64(1))},
		RecordField{Name: "a", Value: NumberFromInt64(2)},
	)
	if err != nil {
		t.Fatal(err)
	}
	right, err := RecordValue(
		RecordField{Name: "a", Value: NumberFromInt64(2)},
		RecordField{Name: "z", Value: ListValue(NumberFromInt64(1))},
	)
	if err != nil {
		t.Fatal(err)
	}
	equal, err := valuesEqualWithContext(left, right, NewEvaluationContext())
	if err != nil || !equal {
		t.Fatalf("reordered eager Record equality = (%t, %v), want (true, nil)", equal, err)
	}
}

func TestRecordEqualityMatchesLazyFieldsByName(t *testing.T) {
	leftCalls := map[string]int{}
	rightCalls := map[string]int{}
	makeRecord := func(order []string, values map[string]int64, calls map[string]int) Value {
		fields := make([]LazyRecordField, 0, len(order))
		for _, name := range order {
			fieldName := name
			fieldValue := values[fieldName]
			fields = append(fields, LazyRecordField{
				Name: fieldName,
				Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
					calls[fieldName]++
					return NumberFromInt64(fieldValue), nil
				}),
			})
		}
		return lazyRecordValue(fields)
	}
	left := makeRecord([]string{"z", "a", "m"}, map[string]int64{"z": 3, "a": 1, "m": 2}, leftCalls)
	right := makeRecord([]string{"m", "z", "a"}, map[string]int64{"z": 3, "a": 1, "m": 2}, rightCalls)

	equal, err := valuesEqualWithContext(left, right, NewEvaluationContext())
	if err != nil || !equal {
		t.Fatalf("lazy reordered Record equality = (%t, %v), want (true, nil)", equal, err)
	}
	for _, name := range []string{"z", "a", "m"} {
		if leftCalls[name] != 1 || rightCalls[name] != 1 {
			t.Errorf("field %q force counts = (%d, %d), want (1, 1)", name, leftCalls[name], rightCalls[name])
		}
	}
}

func TestValueEqualityIgnoresMetadataAnnotations(t *testing.T) {
	metadataA, err := RecordValue(RecordField{Name: "source", Value: TextValue("left")})
	if err != nil { t.Fatal(err) }
	metadataB, err := RecordValue(RecordField{Name: "source", Value: TextValue("right")})
	if err != nil { t.Fatal(err) }
	left, err := NumberFromString("1/2")
	if err != nil { t.Fatal(err) }
	right, err := NumberFromString("2/4")
	if err != nil { t.Fatal(err) }
	left, err = left.WithMetadata(metadataA)
	if err != nil { t.Fatal(err) }
	right, err = right.WithMetadata(metadataB)
	if err != nil { t.Fatal(err) }

	equal, err := valuesEqualWithContext(left, right, NewEvaluationContext())
	if err != nil || !equal {
		t.Fatalf("equality with distinct metadata = (%t, %v), want (true, nil)", equal, err)
	}
}

func TestEmbeddedDocumentEqualityMatchesExportRecord(t *testing.T) {
	var calls int
	document := &LinkedDocument{exports: lazyRecordValue([]LazyRecordField{
		{Name: "z", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			calls++
			return NumberFromInt64(3), nil
		})},
		{Name: "a", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			calls++
			return NumberFromInt64(1), nil
		})},
	})}
	handle, err := EmbedLinkedDocument(document)
	if err != nil { t.Fatal(err) }
	embedded, err := EmbeddedDocumentValue(handle)
	if err != nil { t.Fatal(err) }
	record := equalityRecord(t,
		RecordField{Name: "a", Value: NumberFromInt64(1)},
		RecordField{Name: "z", Value: NumberFromInt64(3)},
	)

	for _, pair := range []struct{ left, right Value }{
		{left: embedded, right: record},
		{left: record, right: embedded},
	} {
		equal, compareErr := valuesEqualWithContext(pair.left, pair.right, NewEvaluationContext())
		if compareErr != nil || !equal {
			t.Fatalf("EmbeddedDocument/Record equality = (%t, %v), want (true, nil)", equal, compareErr)
		}
	}
	if calls != 2 {
		t.Fatalf("embedded export thunk calls = %d, want 2 total (memoized across comparisons)", calls)
	}
}

func TestValueEqualityIgnoresDeclaredTypeAnnotations(t *testing.T) {
	left := NumberFromInt64(7).WithDeclaredType(semantic.Type{Kind: semantic.TypePrimitive, Name: "number"})
	right := NumberFromInt64(7).WithDeclaredType(semantic.NullableType(semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}))
	equal, err := valuesEqualWithContext(left, right, NewEvaluationContext())
	if err != nil || !equal {
		t.Fatalf("equality with distinct declared types = (%t, %v), want (true, nil)", equal, err)
	}
}

func TestTableEqualityUsesColumnNamesAndOrderedRows(t *testing.T) {
	tests := []struct {
		source string
		want string
	}{
		{source: `#table({"A", "B"}, {{1, 2}}) = #table({"A", "B"}, {{1, 2}})`, want: "true"},
		{source: `#table({"A", "B"}, {{1, 2}}) = #table({"B", "A"}, {{2, 1}})`, want: "true"},
		{source: `#table({"A", "B"}, {{1, 2}}) = #table({"X", "Y"}, {{1, 2}})`, want: "false"},
		{source: `#table({"A", "B"}, {{1, 2}}) = #table({"A", "B"}, {{2, 1}})`, want: "false"},
		{source: `#table({"A"}, {{1}, {2}}) = #table({"A"}, {{2}, {1}})`, want: "false"},
		{source: `#table({"A"}, {{1}}) = #table({"A"}, {{1}, {2}})`, want: "false"},
		{source: `#table({"A"}, {{[x = 1, y = 2]}}) = #table({"A"}, {{[y = 2, x = 1]}})`, want: "true"},
	}
	for _, test := range tests {
		got, err := evaluateSource(t, test.source)
		if err != nil || got.String() != test.want {
			t.Errorf("Evaluate(%q) = %v, %v; want %s", test.source, got, err, test.want)
		}
	}
}

func TestTableEqualityResumesAfterCancellationBetweenSides(t *testing.T) {
	cancelled, cancel := context.WithCancel(context.Background())
	defer cancel()
	leftCalls, rightCalls := 0, 0
	makeTable := func(calls *int, cancelAfterRead bool) *Table {
		table, err := NewLazyTable([]TableColumn{{Name: "A", TypeName: "number"}}, func() (TableRowIterator, error) {
			return &testEqualityTableIterator{calls: calls, cancel: func() { if cancelAfterRead { cancel() } }}, nil
		})
		if err != nil { t.Fatal(err) }
		return table
	}
	left := TableValue(makeTable(&leftCalls, false))
	right := TableValue(makeTable(&rightCalls, true))
	state := newValueEqualityState(left, right)
	if equal, err := state.Next(NewEvaluationContextWithContext(cancelled)); !errors.Is(err, context.Canceled) || equal {
		t.Fatalf("first equality = (%t, %v), want cancellation", equal, err)
	}
	if leftCalls != 1 || rightCalls != 1 {
		t.Fatalf("row reads after cancellation = (%d, %d), want one each", leftCalls, rightCalls)
	}
	equal, err := state.Next(NewEvaluationContext())
	if err != nil || !equal {
		t.Fatalf("resumed equality = (%t, %v), want true", equal, err)
	}
	if leftCalls != 2 || rightCalls != 2 {
		t.Fatalf("row reads after resume = (%d, %d), want each iterator to reach EOF once", leftCalls, rightCalls)
	}
}

type testEqualityTableIterator struct {
	calls *int
	cancel func()
	index int
}
func (it *testEqualityTableIterator) Next(context *EvaluationContext) (Value, bool, error) {
	if it.index == 0 {
		it.index++
		(*it.calls)++
		row, err := RecordValue(RecordField{Name: "A", Value: NumberFromInt64(1)})
		if err != nil { return Value{}, false, err }
		if it.cancel != nil { it.cancel() }
		return row, true, nil
	}
	*it.calls++
	return Value{}, false, nil
}
func (it *testEqualityTableIterator) Close() error { return nil }

func (it *testEqualityTableIterator) tableIteratorCleanupPending() bool { return false }
