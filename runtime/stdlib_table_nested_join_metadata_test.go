package runtime

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestMetadataScopeAcrossNestedJoinUnmatchedAndDuplicateRows(t *testing.T) {
	tests := []struct {
		name   string
		source string
		want   string
	}{
		{
			name: "unmatched NestedJoin produces an empty nested table",
			source: `Table.RowCount(Table.ToRecords(Table.NestedJoin(Table.FromRows({{2}}, {"K"}), "K", Table.FromRows({{1, Value.ReplaceMetadata("right", [Origin = "right-cell"])}}, {"K2", "B"}), "K2", "Matches")){0}.Matches)`,
			want: `0`,
		},
		{
			name: "duplicate NestedJoin matches retain each right payload metadata",
			source: `Value.Metadata(Table.ToRecords(Table.ToRecords(Table.NestedJoin(Table.FromRows({{1}}, {"K"}), "K", Table.FromRows({{1, Value.ReplaceMetadata("first", [Origin = "first"])}, {1, Value.ReplaceMetadata("second", [Origin = "second"])}}, {"K2", "B"}), "K2", "Matches")){0}.Matches){1}.B)`,
			want: `[Origin = "second"]`,
		},
		{
			name: "nested table value does not inherit source table metadata",
			source: `Value.Metadata(Table.ToRecords(Table.NestedJoin(Table.FromRows({{1}}, {"K"}), "K", Table.FromRows({{1, "right"}}, {"K2", "B"}), "K2", "Matches")){0}.Matches)`,
			want: `[]`,
		},
		{
			name: "NestedJoin output does not inherit left table container metadata",
			source: `Value.Metadata(Table.NestedJoin(Value.ReplaceMetadata(Table.FromRows({{1}}, {"K"}), [Origin = "left-table"]), "K", Table.FromRows({{1}}, {"K2"}), "K2", "Matches"))`,
			want: `[]`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if rendered := materializedDiagnostic(t, evalWithStandardLibrary(t, test.source)); rendered != test.want {
				t.Fatalf("result = %s, want %s", rendered, test.want)
			}
		})
	}
}


func TestMetadataScopeAcrossNestedJoinCompositeKeys(t *testing.T) {
	tests := []struct {
		name   string
		source string
		want   string
	}{
		{
			name: "composite key match preserves nested payload metadata",
			source: `Value.Metadata(Table.ToRecords(Table.ToRecords(Table.NestedJoin(Table.FromRows({{1, "east"}}, {"K", "Region"}), {"K", "Region"}, Table.FromRows({{1, "east", Value.ReplaceMetadata("matched", [Origin = "composite-right"])}}, {"K2", "Zone", "B"}), {"K2", "Zone"}, "Matches")){0}.Matches){0}.B)`,
			want: `[Origin = "composite-right"]`,
		},
		{
			name: "partial composite key does not produce a false match",
			source: `Table.RowCount(Table.ToRecords(Table.NestedJoin(Table.FromRows({{1, "east"}}, {"K", "Region"}), {"K", "Region"}, Table.FromRows({{1, "west", "different"}}, {"K2", "Zone", "B"}), {"K2", "Zone"}, "Matches")){0}.Matches)`,
			want: `0`,
		},
		{
			name: "duplicate composite matches preserve each payload metadata",
			source: `Value.Metadata(Table.ToRecords(Table.ToRecords(Table.NestedJoin(Table.FromRows({{1, "east"}}, {"K", "Region"}), {"K", "Region"}, Table.FromRows({{1, "east", Value.ReplaceMetadata("first", [Origin = "first"])}, {1, "east", Value.ReplaceMetadata("second", [Origin = "second"])}}, {"K2", "Zone", "B"}), {"K2", "Zone"}, "Matches")){0}.Matches){1}.B)`,
			want: `[Origin = "second"]`,
		},
		{
			name: "left input cell metadata remains on the outer row",
			source: `Value.Metadata(Table.ToRecords(Table.NestedJoin(Table.FromRows({{1, Value.ReplaceMetadata("east", [Origin = "left-key"])}}, {"K", "Region"}), {"K", "Region"}, Table.FromRows({{1, "east", "matched"}}, {"K2", "Zone", "B"}), {"K2", "Zone"}, "Matches")){0}.Region)`,
			want: `[Origin = "left-key"]`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if rendered := materializedDiagnostic(t, evalWithStandardLibrary(t, test.source)); rendered != test.want {
				t.Fatalf("result = %s, want %s", rendered, test.want)
			}
		})
	}
}


func TestMetadataScopeAcrossNestedJoinCustomComparers(t *testing.T) {
	tests := []struct {
		name   string
		source string
		want   string
	}{
		{
			name: "case-insensitive comparer preserves matched payload metadata",
			source: `Value.Metadata(Table.ToRecords(Table.ToRecords(Table.NestedJoin(Table.FromRecords({[key = "ALPHA"]}), {"key"}, Table.FromRecords({[other = "alpha", value = Value.ReplaceMetadata("matched", [Origin = "right-payload"])]}), {"other"}, "Matches", null, {Comparer.OrdinalIgnoreCase})){0}.Matches){0}.value)`,
			want: `[Origin = "right-payload"]`,
		},
		{
			name: "custom comparer does not attach metadata to unmatched nested rows",
			source: `Table.RowCount(Table.ToRecords(Table.NestedJoin(Table.FromRecords({[key = "ALPHA"]}), {"key"}, Table.FromRecords({[other = "beta", value = Value.ReplaceMetadata("unmatched", [Origin = "right-payload"])]}), {"other"}, "Matches", null, {Comparer.OrdinalIgnoreCase})){0}.Matches)`,
			want: `0`,
		},
		{
			name: "composite comparers preserve metadata on the exact matching payload",
			source: `Value.Metadata(Table.ToRecords(Table.ToRecords(Table.NestedJoin(Table.FromRecords({[k1 = "A", k2 = 1]}), {"k1", "k2"}, Table.FromRecords({[other1 = "a", other2 = 1, value = Value.ReplaceMetadata("first", [Origin = "first"])], [other1 = "A", other2 = 2, value = Value.ReplaceMetadata("second", [Origin = "second"])]}), {"other1", "other2"}, "Matches", null, {Comparer.OrdinalIgnoreCase, (x, y) => if x = y then 0 else 1})){0}.Matches){0}.value)`,
			want: `[Origin = "first"]`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if rendered := materializedDiagnostic(t, evalWithStandardLibrary(t, test.source)); rendered != test.want {
				t.Fatalf("result = %s, want %s", rendered, test.want)
			}
		})
	}
}


func TestNestedJoinComparerErrorReleasesTemporaryResources(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("left")}),
	})
	if err != nil { t.Fatal(err) }
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "other", Value: TextValue("right")}),
	})
	if err != nil { t.Fatal(err) }

	wantErr := errors.New("nested comparer failed")
	comparer := FunctionValue(&NativeFunction{
		Name: "FailingNestedJoinComparer",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			return Value{}, wantErr
		},
	})
	ctx := NewEvaluationContext()
	_, err = left.NestedJoin(ctx, right, []string{"key"}, []string{"other"}, "matches", JoinKindLeftOuter, []Value{comparer})
	if !errors.Is(err, wantErr) {
		t.Fatalf("NestedJoin error = %v; want comparer error", err)
	}
	if !strings.Contains(err.Error(), "left row 0 right row 0") {
		t.Fatalf("NestedJoin error lacks row coordinates: %v", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes retained after comparer error = %d; want 0", got)
	}
}

func TestNestedJoinComparerCancellationReleasesTemporaryResources(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("left")}),
	})
	if err != nil { t.Fatal(err) }
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "other", Value: TextValue("right")}),
	})
	if err != nil { t.Fatal(err) }

	calls := 0
	comparer := FunctionValue(&NativeFunction{
		Name: "CancelNestedJoinComparer",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			calls++
			cancel()
			return NumberFromInt64(0), nil
		},
	})
	ctx := NewEvaluationContextWithContext(host)
	_, err = left.NestedJoin(ctx, right, []string{"key"}, []string{"other"}, "matches", JoinKindLeftOuter, []Value{comparer})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("NestedJoin error = %v; want context.Canceled", err)
	}
	if calls != 1 {
		t.Fatalf("comparer calls = %d; want exactly 1", calls)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes retained after comparer cancellation = %d; want 0", got)
	}
}


func TestNestedJoinComparerFailureCanRetryWithSameContext(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("same")}),
	})
	if err != nil { t.Fatal(err) }
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "other", Value: TextValue("same")}),
	})
	if err != nil { t.Fatal(err) }

	transient := errors.New("temporary comparer failure")
	calls := 0
	comparer := FunctionValue(&NativeFunction{
		Name: "RetryableNestedJoinComparer",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			calls++
			if calls == 1 { return Value{}, transient }
			return NumberFromInt64(0), nil
		},
	})
	ctx := NewEvaluationContext()
	if _, err := left.NestedJoin(ctx, right, []string{"key"}, []string{"other"}, "matches", JoinKindLeftOuter, []Value{comparer}); !errors.Is(err, transient) {
		t.Fatalf("first NestedJoin error = %v; want transient comparer failure", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after failed invocation = %d; want 0", got)
	}

	result, err := left.NestedJoin(ctx, right, []string{"key"}, []string{"other"}, "matches", JoinKindLeftOuter, []Value{comparer})
	if err != nil { t.Fatalf("same-context retry: %v", err) }
	if result.RowCount() != 1 { t.Fatalf("retry rows = %d; want 1", result.RowCount()) }
	nestedValue, found := result.rows[0].Field("matches")
	if !found { t.Fatal("retry output missing matches") }
	nested, ok := nestedValue.Table()
	if !ok || nested.RowCount() != 1 {
		t.Fatalf("retry nested table = %#v; want one matching row", nested)
	}
	if calls != 2 { t.Fatalf("comparer calls = %d; want 2", calls) }
}

func TestNestedJoinComparerMErrorValueIsPropagated(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("left")}),
	})
	if err != nil { t.Fatal(err) }
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "other", Value: TextValue("right")}),
	})
	if err != nil { t.Fatal(err) }

	comparer := FunctionValue(&NativeFunction{
		Name: "MErrorNestedJoinComparer",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			return ErrorValue("M comparer error", TextValue("reason")), nil
		},
	})
	_, err = left.NestedJoin(NewEvaluationContext(), right,
		[]string{"key"}, []string{"other"}, "matches", JoinKindLeftOuter, []Value{comparer})
	if err == nil || !strings.Contains(err.Error(), "M comparer error") {
		t.Fatalf("NestedJoin error = %v; want propagated M error", err)
	}
}


func TestNestedJoinNullKeysMatchNullAndRejectNonNull(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NullValue()}),
		mustRecord(t, RecordField{Name: "key", Value: TextValue("value")}),
	})
	if err != nil { t.Fatal(err) }
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "other", Value: NullValue()}),
		mustRecord(t, RecordField{Name: "other", Value: TextValue("different")}),
	})
	if err != nil { t.Fatal(err) }

	result, err := left.NestedJoin(NewEvaluationContext(), right,
		[]string{"key"}, []string{"other"}, "matches", JoinKindLeftOuter)
	if err != nil { t.Fatalf("NestedJoin with null keys: %v", err) }
	if result.RowCount() != 2 { t.Fatalf("outer rows = %d; want 2", result.RowCount()) }
	firstValue, ok := result.rows[0].Field("matches")
	if !ok { t.Fatal("first output row missing nested column") }
	first, ok := firstValue.Table()
	if !ok || first.RowCount() != 1 {
		t.Fatalf("null-to-null nested matches = %#v; want one row", first)
	}
	secondValue, ok := result.rows[1].Field("matches")
	if !ok { t.Fatal("second output row missing nested column") }
	second, ok := secondValue.Table()
	if !ok || second.RowCount() != 0 {
		t.Fatalf("non-null mismatch nested matches = %#v; want zero rows", second)
	}
}

func TestNestedJoinNullKeyMatchesWithComparer(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NullValue()}),
	})
	if err != nil { t.Fatal(err) }
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "other", Value: NullValue()}),
	})
	if err != nil { t.Fatal(err) }

	comparer := FunctionValue(&NativeFunction{
		Name: "NullAwareNestedJoinComparer",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			if len(args) != 2 { return Value{}, errors.New("unexpected comparer arity") }
			if args[0].Kind() == KindNull && args[1].Kind() == KindNull {
				return NumberFromInt64(0), nil
			}
			return NumberFromInt64(1), nil
		},
	})
	result, err := left.NestedJoin(NewEvaluationContext(), right,
		[]string{"key"}, []string{"other"}, "matches", JoinKindLeftOuter, []Value{comparer})
	if err != nil { t.Fatalf("NestedJoin with null comparer keys: %v", err) }
	value, ok := result.rows[0].Field("matches")
	if !ok { t.Fatal("output row missing nested column") }
	nested, ok := value.Table()
	if !ok || nested.RowCount() != 1 {
		t.Fatalf("null comparer nested matches = %#v; want one row", nested)
	}
}


func TestNestedJoinCompositeKeysDoNotMatchWhenLaterComponentDiffersAfterNull(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t,
			RecordField{Name: "k1", Value: NullValue()},
			RecordField{Name: "k2", Value: TextValue("left")}),
	})
	if err != nil { t.Fatal(err) }
	right, err := TableFromRecords([]Value{
		mustRecord(t,
			RecordField{Name: "r1", Value: NullValue()},
			RecordField{Name: "r2", Value: TextValue("right")}),
	})
	if err != nil { t.Fatal(err) }

	result, err := left.NestedJoin(NewEvaluationContext(), right,
		[]string{"k1", "k2"}, []string{"r1", "r2"}, "matches", JoinKindLeftOuter)
	if err != nil { t.Fatalf("NestedJoin composite null key: %v", err) }
	value, ok := result.rows[0].Field("matches")
	if !ok { t.Fatal("output row missing nested column") }
	nested, ok := value.Table()
	if !ok || nested.RowCount() != 0 {
		t.Fatalf("composite null-key mismatch rows = %#v; want empty nested table", nested)
	}
}

func TestNestedJoinComparerReceivesErrorValuedKeys(t *testing.T) {
	leftError := ErrorValue("left key error", TextValue("left reason"))
	rightError := ErrorValue("right key error", TextValue("right reason"))
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: leftError}),
	})
	if err != nil { t.Fatal(err) }
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "other", Value: rightError}),
	})
	if err != nil { t.Fatal(err) }

	calls := 0
	comparer := FunctionValue(&NativeFunction{
		Name: "ErrorKeyNestedJoinComparer",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			calls++
			if len(args) != 2 || args[0].Kind() != KindError || args[1].Kind() != KindError {
				return Value{}, errors.New("comparer did not receive both Error key values")
			}
			return NumberFromInt64(0), nil
		},
	})
	result, err := left.NestedJoin(NewEvaluationContext(), right,
		[]string{"key"}, []string{"other"}, "matches", JoinKindLeftOuter, []Value{comparer})
	if err != nil { t.Fatalf("NestedJoin Error keys with comparer: %v", err) }
	value, ok := result.rows[0].Field("matches")
	if !ok { t.Fatal("output row missing nested column") }
	nested, ok := value.Table()
	if !ok || nested.RowCount() != 1 {
		t.Fatalf("Error-key comparer nested rows = %#v; want one", nested)
	}
	if calls != 1 { t.Fatalf("comparer calls = %d; want 1", calls) }
}

func TestNestedJoinExpandTableColumnPreservesNullMatchAndDropsUnmatchedRows(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(1)},
			RecordField{Name: "key", Value: NullValue()}),
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(2)},
			RecordField{Name: "key", Value: TextValue("unmatched")}),
	})
	if err != nil { t.Fatal(err) }
	right, err := TableFromRecords([]Value{
		mustRecord(t,
			RecordField{Name: "other", Value: NullValue()},
			RecordField{Name: "payload", Value: TextValue("null-match")}),
	})
	if err != nil { t.Fatal(err) }

	joined, err := left.NestedJoin(NewEvaluationContext(), right,
		[]string{"key"}, []string{"other"}, "matches", JoinKindLeftOuter)
	if err != nil { t.Fatalf("NestedJoin: %v", err) }
	expanded, err := joined.ExpandTableColumn(NewEvaluationContext(), "matches", []string{"payload"}, []string{"joinedPayload"})
	if err != nil { t.Fatalf("ExpandTableColumn: %v", err) }
	if expanded.RowCount() != 1 { t.Fatalf("expanded rows = %d; want only the matched row", expanded.RowCount()) }
	row := expanded.Rows()[0]
	if got, found := row.Field("id"); !found || got.String() != "1" {
		t.Fatalf("expanded id = %v, found=%t; want 1", got, found)
	}
	if got, found := row.Field("joinedPayload"); !found || got.String() != `"null-match"` {
		t.Fatalf("expanded payload = %v, found=%t; want null-match", got, found)
	}
}


func TestNestedJoinFullOuterExpandPreservesMultiplicityMetadataAndSyntheticNulls(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(1)},
			RecordField{Name: "key", Value: TextValue("matched")}),
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(2)},
			RecordField{Name: "key", Value: TextValue("left-only")}),
	})
	if err != nil { t.Fatal(err) }

	firstPayload, err := TextValue("first").WithMetadata(mustRecord(t,
		RecordField{Name: "Origin", Value: TextValue("first-right")} ))
	if err != nil { t.Fatal(err) }
	secondPayload, err := TextValue("second").WithMetadata(mustRecord(t,
		RecordField{Name: "Origin", Value: TextValue("second-right")} ))
	if err != nil { t.Fatal(err) }
	right, err := TableFromRecords([]Value{
		mustRecord(t,
			RecordField{Name: "other", Value: TextValue("matched")},
			RecordField{Name: "payload", Value: firstPayload}),
		mustRecord(t,
			RecordField{Name: "other", Value: TextValue("matched")},
			RecordField{Name: "payload", Value: secondPayload}),
		mustRecord(t,
			RecordField{Name: "other", Value: TextValue("right-only")},
			RecordField{Name: "payload", Value: TextValue("right-only-payload")}),
	})
	if err != nil { t.Fatal(err) }

	joined, err := left.NestedJoin(NewEvaluationContext(), right,
		[]string{"key"}, []string{"other"}, "matches", JoinKindFullOuter)
	if err != nil { t.Fatalf("full outer NestedJoin: %v", err) }
	if joined.RowCount() != 3 { t.Fatalf("NestedJoin rows = %d; want 3 (two left rows and one right-only row)", joined.RowCount()) }

	expanded, err := joined.ExpandTableColumn(NewEvaluationContext(),
		"matches", []string{"payload"}, []string{"joinedPayload"})
	if err != nil { t.Fatalf("ExpandTableColumn: %v", err) }
	if expanded.RowCount() != 3 { t.Fatalf("expanded rows = %d; want 3 (two matches plus one right-only row)", expanded.RowCount()) }

	rows := expanded.Rows()
	for i, want := range []string{"first", "second"} {
		value, found := rows[i].Field("joinedPayload")
		if !found || value.String() != `"`+want+`"` {
			t.Fatalf("expanded row %d payload = %v, found=%t; want %q", i, value, found, want)
		}
		metadata, found := value.Metadata()
		if !found { t.Fatalf("expanded row %d payload metadata missing", i) }
		origin, found := metadata.Field("Origin")
		if !found || origin.String() != `"`+want+`-right"` {
			t.Fatalf("expanded row %d metadata Origin = %v, found=%t", i, origin, found)
		}
	}
	lastID, found := rows[2].Field("id")
	if !found || lastID.Kind() != KindNull {
		t.Fatalf("right-only expanded row id = %v, found=%t; want synthetic Null", lastID, found)
	}
	lastPayload, found := rows[2].Field("joinedPayload")
	if !found || lastPayload.String() != `"right-only-payload"` {
		t.Fatalf("right-only expanded payload = %v, found=%t", lastPayload, found)
	}
}


func TestNestedJoinRightOuterExpandAllUnmatchedRowsAndNullableSchema(t *testing.T) {
	numberType := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	left, err := NewTable([]TableColumn{
		{Name: "id", TypeName: numberType.String(), Type: &numberType},
		{Name: "key", TypeName: textType.String(), Type: &textType},
	}, []Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(7)},
			RecordField{Name: "key", Value: TextValue("left-only")}),
	})
	if err != nil { t.Fatal(err) }
	right, err := NewTable([]TableColumn{
		{Name: "other", TypeName: textType.String(), Type: &textType},
		{Name: "payload", TypeName: textType.String(), Type: &textType},
	}, []Value{
		mustRecord(t,
			RecordField{Name: "other", Value: TextValue("right-a")},
			RecordField{Name: "payload", Value: TextValue("A")}),
		mustRecord(t,
			RecordField{Name: "other", Value: TextValue("right-b")},
			RecordField{Name: "payload", Value: TextValue("B")}),
	})
	if err != nil { t.Fatal(err) }

	joined, err := left.NestedJoin(NewEvaluationContext(), right,
		[]string{"key"}, []string{"other"}, "matches", JoinKindRightOuter)
	if err != nil { t.Fatalf("RightOuter NestedJoin: %v", err) }
	if joined.RowCount() != 2 { t.Fatalf("RightOuter rows = %d; want 2 right-only rows", joined.RowCount()) }
	columns := joined.Columns()
	if len(columns) != 3 ||
		columns[0].Name != "id" || columns[0].Type == nil || columns[0].Type.String() != "number?" || columns[0].Optional ||
		columns[1].Name != "key" || columns[1].Type == nil || columns[1].Type.String() != "text?" || columns[1].Optional {
		t.Fatalf("RightOuter left-side schema = %#v; want required nullable number id and text key", columns)
	}

	expanded, err := joined.ExpandTableColumn(NewEvaluationContext(),
		"matches", []string{"payload"}, []string{"rightPayload"})
	if err != nil { t.Fatalf("RightOuter ExpandTableColumn: %v", err) }
	if expanded.RowCount() != 2 { t.Fatalf("expanded rows = %d; want 2", expanded.RowCount()) }
	for i, want := range []string{"A", "B"} {
		row := expanded.Rows()[i]
		id, found := row.Field("id")
		if !found || id.Kind() != KindNull {
			t.Fatalf("right-only row %d id = %v, found=%t; want Null", i, id, found)
		}
		payload, found := row.Field("rightPayload")
		if !found || payload.String() != `"`+want+`"` {
			t.Fatalf("right-only row %d payload = %v, found=%t; want %q", i, payload, found, want)
		}
	}
	trace, err := expanded.TraceColumnLineage("rightPayload")
	if err != nil { t.Fatalf("trace expanded right payload: %v", err) }
	if len(trace) != 2 ||
		trace[0].SourceName != "matches" ||
		len(trace[0].SourcePath) != 1 || trace[0].SourcePath[0] != "payload" ||
		trace[1].SourceOperation != "NestedJoin" ||
		len(trace[1].Sources) != 2 ||
		trace[1].Sources[1].InputIndex != 1 ||
		trace[1].Sources[1].ColumnName != "payload" {
		t.Fatalf("right payload lineage = %#v; want expansion path plus NestedJoin right-input ancestry", trace)
	}
	passThrough, err := expanded.TraceColumnLineage("id")
	if err != nil || len(passThrough) != 1 || passThrough[0].SourceName != "id" {
		t.Fatalf("synthetic left column lineage = %#v, err=%v", passThrough, err)
	}
}


func TestNestedJoinRightOuterMixedMatchesAndLineage(t *testing.T) {
	left := joinTestTable(t, []TableColumn{{Name: "id"}, {Name: "key"}},
		joinTestNumberRow(t,
			RecordField{Name: "id", Value: NumberFromInt64(1)},
			RecordField{Name: "key", Value: TextValue("match")}),
		joinTestNumberRow(t,
			RecordField{Name: "id", Value: NumberFromInt64(2)},
			RecordField{Name: "key", Value: TextValue("left-only")}),
	)
	right := joinTestTable(t, []TableColumn{{Name: "other"}, {Name: "payload"}},
		joinTestNumberRow(t,
			RecordField{Name: "other", Value: TextValue("match")},
			RecordField{Name: "payload", Value: TextValue("matched-payload")}),
		joinTestNumberRow(t,
			RecordField{Name: "other", Value: TextValue("right-only")},
			RecordField{Name: "payload", Value: TextValue("unmatched-payload")}),
	)

	joined, err := left.NestedJoin(NewEvaluationContext(), right,
		[]string{"key"}, []string{"other"}, "matches", JoinKindRightOuter)
	if err != nil { t.Fatalf("RightOuter NestedJoin: %v", err) }
	if joined.RowCount() != 2 { t.Fatalf("RightOuter rows = %d; want matched + right-only", joined.RowCount()) }
	rows := joined.Rows()
	firstID, _ := rows[0].Field("id")
	if firstID.String() != "1" { t.Fatalf("matched left id = %s; want 1", firstID) }
	secondID, _ := rows[1].Field("id")
	if secondID.Kind() != KindNull { t.Fatalf("right-only left id = %v; want Null", secondID) }

	plan := joined.Plan()
	if plan.Operation != "NestedJoin" || len(plan.Children) != 2 {
		t.Fatalf("NestedJoin plan = %#v; want two input children", plan)
	}
	trace, err := joined.TraceColumnLineage("matches")
	if err != nil { t.Fatalf("trace nested payload column: %v", err) }
	if len(trace) != 1 || trace[0].SourceOperation != "NestedJoin" ||
		len(trace[0].Sources) != 2 || trace[0].Sources[0].InputIndex != 1 ||
		trace[0].Sources[0].ColumnName != "other" ||
		trace[0].Sources[1].InputIndex != 1 ||
		trace[0].Sources[1].ColumnName != "payload" ||
		len(trace[0].Sources[0].Path) != 1 || trace[0].Sources[0].Path[0] != "other" ||
		len(trace[0].Sources[1].Path) != 1 || trace[0].Sources[1].Path[0] != "payload" {
		t.Fatalf("nested payload lineage = %#v; want right-input dependencies with nested field selectors", trace)
	}
	// Plan snapshots must detach nested path slices just like the other
	// lineage collections.
	planSnapshot := joined.Plan()
	planSnapshot.ColumnLineage[len(planSnapshot.ColumnLineage)-1].Sources[1].Path[0] = "mutated"
	freshPlan := joined.Plan()
	if got := freshPlan.ColumnLineage[len(freshPlan.ColumnLineage)-1].Sources[1].Path[0]; got != "payload" {
		t.Fatalf("NestedJoin plan aliases nested source path: %q", got)
	}
	graph, err := joined.TraceColumnLineageGraph("matches")
	if err != nil { t.Fatalf("trace NestedJoin lineage graph: %v", err) }
	if len(graph.Edges) != 2 ||
		len(graph.Edges[0].SourcePath) != 1 ||
		len(graph.Edges[1].SourcePath) != 1 {
		t.Fatalf("NestedJoin graph edges = %#v; want two field-qualified right dependencies", graph.Edges)
	}
	if graph.Edges[0].SourcePath[0] != "other" || graph.Edges[1].SourcePath[0] != "payload" {
		t.Fatalf("NestedJoin graph source paths = %#v; want [other] and [payload]", graph.Edges)
	}

	expanded, err := joined.ExpandTableColumn(NewEvaluationContext(),
		"matches", []string{"payload"}, []string{"rightPayload"})
	if err != nil { t.Fatalf("ExpandTableColumn: %v", err) }
	expandedTrace, err := expanded.TraceColumnLineage("rightPayload")
	if err != nil { t.Fatalf("trace expanded payload: %v", err) }
	if len(expandedTrace) != 2 ||
		expandedTrace[0].SourceName != "matches" ||
		len(expandedTrace[0].SourcePath) != 1 || expandedTrace[0].SourcePath[0] != "payload" ||
		expandedTrace[1].SourceOperation != "NestedJoin" ||
		len(expandedTrace[1].Sources) != 2 ||
		expandedTrace[1].Sources[1].ColumnName != "payload" {
		t.Fatalf("expanded payload lineage = %#v; want expansion path and right input ancestry", expandedTrace)
	}
}

func TestNestedJoinRightOuterEmptyInputBoundaries(t *testing.T) {
	leftSchema := []TableColumn{{Name: "id", TypeName: "number"}, {Name: "key", TypeName: "text"}}
	rightSchema := []TableColumn{{Name: "other", TypeName: "text"}, {Name: "payload", TypeName: "text"}}
	emptyLeft, err := NewTable(leftSchema, nil)
	if err != nil { t.Fatal(err) }
	emptyRight, err := NewTable(rightSchema, nil)
	if err != nil { t.Fatal(err) }
	leftWithRow := joinTestTable(t, leftSchema,
		joinTestNumberRow(t,
			RecordField{Name: "id", Value: NumberFromInt64(1)},
			RecordField{Name: "key", Value: TextValue("left")}),
	)
	rightWithRow := joinTestTable(t, rightSchema,
		joinTestNumberRow(t,
			RecordField{Name: "other", Value: TextValue("right")},
			RecordField{Name: "payload", Value: TextValue("payload")}),
	)

	cases := []struct {
		name string
		left *Table
		right *Table
		wantRows int
		wantNullableID bool
	}{
		{name: "empty left", left: emptyLeft, right: rightWithRow, wantRows: 1, wantNullableID: true},
		{name: "empty right", left: leftWithRow, right: emptyRight, wantRows: 0, wantNullableID: true},
		{name: "both empty", left: emptyLeft, right: emptyRight, wantRows: 0, wantNullableID: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			joined, joinErr := tc.left.NestedJoin(NewEvaluationContext(), tc.right,
				[]string{"key"}, []string{"other"}, "matches", JoinKindRightOuter)
			if joinErr != nil { t.Fatal(joinErr) }
			if joined.RowCount() != tc.wantRows {
				t.Fatalf("RightOuter rows = %d; want %d", joined.RowCount(), tc.wantRows)
			}
			columns := joined.Columns()
			// These fixtures intentionally use the legacy TypeName-only schema
			// representation. Outer-join nullability must update that name without
			// inventing structural Type metadata that the input did not provide.
			if len(columns) != 3 ||
				columns[0].Name != "id" || columns[0].TypeName != "number?" || columns[0].Type != nil || columns[0].Optional ||
				columns[1].Name != "key" || columns[1].TypeName != "text?" || columns[1].Type != nil || columns[1].Optional {
				t.Fatalf("RightOuter empty-boundary schema = %#v; want required nullable legacy number id and text key", columns)
			}
			if len(joined.Plan().Children) != 2 {
				t.Fatalf("RightOuter plan children = %d; want 2", len(joined.Plan().Children))
			}
			if tc.wantRows == 1 {
				id, found := joined.Rows()[0].Field("id")
				if !found || id.Kind() != KindNull {
					t.Fatalf("empty-left synthetic id = %v found=%t; want Null", id, found)
				}
			}
		})
	}
}
