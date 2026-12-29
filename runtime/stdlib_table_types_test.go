package runtime

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
	"github.com/jilieryuyi/go-m/semantic"
)

func TestTableTransformColumnTypesLazyAndTyped(t *testing.T) {
	opened := 0
	rows := []Value{
		mustRecord(t, RecordField{Name: "amount", Value: TextValue("12.50")}, RecordField{Name: "flag", Value: TextValue("true")}),
		mustRecord(t, RecordField{Name: "amount", Value: TextValue("7/2")}, RecordField{Name: "flag", Value: NumberFromInt64(0)}),
	}
	source, err := NewLazyTable([]TableColumn{{Name: "amount"}, {Name: "flag"}}, func() (TableRowIterator, error) {
		opened++
		return &sliceTableIterator{rows: rows}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	if err := env.Define("source", TableValue(source)); err != nil {
		t.Fatal(err)
	}
	program, diagnostics := parser.Parse(`Table.TransformColumnTypes(source, {{"amount", type number}, {"flag", type logical}})`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	value, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil {
		t.Fatal(err)
	}
	result, ok := value.Table()
	if !ok {
		t.Fatalf("result kind = %v", value.Kind())
	}
	if opened != 0 {
		t.Fatalf("planning opened source %d times", opened)
	}
	columns := result.Columns()
	if columns[0].Type == nil || columns[0].Type.Name != "number" || columns[1].Type == nil || columns[1].Type.Name != "logical" {
		t.Fatalf("typed schema = %#v", columns)
	}
	materialized, err := result.Materialize(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if opened != 1 {
		t.Fatalf("source opened %d times", opened)
	}
	amount, _, _ := materialized.rows[0].FieldWithContext("amount", NewEvaluationContext())
	if amount.String() != "25/2" {
		t.Fatalf("amount = %s", amount)
	}
	flag, _, _ := materialized.rows[1].FieldWithContext("flag", NewEvaluationContext())
	if got, valid := flag.Logical(); !valid || got {
		t.Fatalf("flag = %v", flag)
	}
}

func TestTableTransformColumnTypesReportsRowAndColumn(t *testing.T) {
	table, err := NewTable([]TableColumn{{Name: "amount"}}, []Value{
		mustRecord(t, RecordField{Name: "amount", Value: TextValue("not-a-number")}),
	})
	if err != nil {
		t.Fatal(err)
	}
	typed, err := table.TransformColumnTypesLazy([]TableColumnTypeTransform{{Column: "amount", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = typed.Materialize(NewEvaluationContext(), 0)
	if err == nil || !strings.Contains(err.Error(), "row 0") || !strings.Contains(err.Error(), "column \"amount\"") {
		t.Fatalf("error = %v, want row and column context", err)
	}
}

func TestTableTransformColumnTypesRejectsUnsupportedAndUnknown(t *testing.T) {
	table, _ := NewTable([]TableColumn{{Name: "value"}}, nil)
	if _, err := table.TransformColumnTypesLazy([]TableColumnTypeTransform{{Column: "missing", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}}}); err == nil {
		t.Fatal("expected unknown column error")
	}
	if _, err := table.TransformColumnTypesLazy([]TableColumnTypeTransform{{Column: "value", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "binary"}}}); err == nil {
		t.Fatal("expected unsupported type error for binary")
	}
}

func TestTableTransformColumnTypesTemporalTargets(t *testing.T) {
	table, err := NewTable([]TableColumn{{Name: "date"}, {Name: "time"}, {Name: "datetime"}, {Name: "datetimezone"}}, []Value{
		mustRecord(t,
			RecordField{Name: "date", Value: TextValue("29.02.2024")},
			RecordField{Name: "time", Value: TextValue("12:34:56.123")},
			RecordField{Name: "datetime", Value: TextValue("29.02.2024 12:34:56")},
			RecordField{Name: "datetimezone", Value: TextValue("2024-02-29T12:34:56+08:00")},
		),
	})
	if err != nil {
		t.Fatal(err)
	}
	operations := []TableColumnTypeTransform{
		{Column: "date", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "date"}},
		{Column: "time", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "time"}},
		{Column: "datetime", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "datetime"}},
		{Column: "datetimezone", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "datetimezone"}},
	}
	typed, err := table.TransformColumnTypesWithCultureLazy(operations, "de-DE")
	if err != nil {
		t.Fatal(err)
	}
	result, err := typed.Materialize(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"date":         "2024-02-29",
		"time":         "12:34:56.123",
		"datetime":     "2024-02-29T12:34:56",
		"datetimezone": "2024-02-29T12:34:56+08:00",
	}
	for name, expected := range want {
		value, found, err := result.rows[0].FieldWithContext(name, NewEvaluationContext())
		if err != nil || !found {
			t.Fatalf("field %s: found=%v err=%v", name, found, err)
		}
		temporal, ok := value.Temporal()
		if !ok || temporal.String() != expected {
			t.Fatalf("%s = %s, want %s", name, value, expected)
		}
	}
}

func TestTableTransformColumnTypesTemporalConversionRejectsInvalidText(t *testing.T) {
	table, err := NewTable([]TableColumn{{Name: "date"}}, []Value{
		mustRecord(t, RecordField{Name: "date", Value: TextValue("31.02.2024")}),
	})
	if err != nil {
		t.Fatal(err)
	}
	typed, err := table.TransformColumnTypesWithCultureLazy([]TableColumnTypeTransform{{
		Column: "date", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "date"},
	}}, "de-DE")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := typed.Materialize(NewEvaluationContext(), 0); err == nil {
		t.Fatal("expected invalid date text conversion error")
	}
}

func TestTableTransformColumnTypesCultureAwareNumbers(t *testing.T) {
	cases := []struct{ culture, input, want string }{
		{"en-US", "1,234.50", "2469/2"},
		{"de-DE", "1.234,50", "2469/2"},
		{"fr-FR", "1\u202f234,50", "2469/2"},
		{"", "1234.50", "2469/2"},
	}
	for _, tc := range cases {
		t.Run(tc.culture+"/"+tc.input, func(t *testing.T) {
			table, err := NewTable([]TableColumn{{Name: "amount"}}, []Value{
				mustRecord(t, RecordField{Name: "amount", Value: TextValue(tc.input)}),
			})
			if err != nil {
				t.Fatal(err)
			}
			typed, err := table.TransformColumnTypesWithCultureLazy([]TableColumnTypeTransform{{
				Column: "amount", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "number"},
			}}, tc.culture)
			if err != nil {
				t.Fatal(err)
			}
			result, err := typed.Materialize(NewEvaluationContext(), 0)
			if err != nil {
				t.Fatal(err)
			}
			got, _, _ := result.rows[0].FieldWithContext("amount", NewEvaluationContext())
			if got.String() != tc.want {
				t.Fatalf("number = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestTableTransformColumnTypesCultureFromMAndLazy(t *testing.T) {
	opened := 0
	source, err := NewLazyTable([]TableColumn{{Name: "amount"}}, func() (TableRowIterator, error) {
		opened++
		return &sliceTableIterator{rows: []Value{mustRecord(t, RecordField{Name: "amount", Value: TextValue("1.234,50")})}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	if err := env.Define("source", TableValue(source)); err != nil {
		t.Fatal(err)
	}
	program, diagnostics := parser.Parse(`Table.TransformColumnTypes(source, {{"amount", type number}}, "de-DE")`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	value, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil {
		t.Fatal(err)
	}
	table, _ := value.Table()
	if opened != 0 {
		t.Fatalf("planning opened source %d times", opened)
	}
	result, err := table.Materialize(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if opened != 1 {
		t.Fatalf("source opened %d times", opened)
	}
	got, _, _ := result.rows[0].FieldWithContext("amount", NewEvaluationContext())
	if got.String() != "2469/2" {
		t.Fatalf("amount = %s", got)
	}
}

func TestTableTransformColumnTypesRejectsUnknownCultureAndBadGrouping(t *testing.T) {
	table, _ := NewTable([]TableColumn{{Name: "amount"}}, nil)
	op := []TableColumnTypeTransform{{Column: "amount", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}}}
	if _, err := table.TransformColumnTypesWithCultureLazy(op, "xx-XX"); err == nil {
		t.Fatal("expected unsupported culture error")
	}
	for _, input := range []string{"12,34.5", "1,23,456", "1.2.3"} {
		if _, err := parseCultureNumber(input, '.', ','); err == nil {
			t.Fatalf("expected invalid grouping for %q", input)
		}
	}
}

func TestTableTransformColumnTypesNullableBoundary(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	nullableNumber := semantic.Type{Kind: semantic.TypeNullable, Item: &number}

	t.Run("nullable target accepts null and converts non-null values", func(t *testing.T) {
		table, err := NewTable([]TableColumn{{Name: "amount"}}, []Value{
			mustRecord(t, RecordField{Name: "amount", Value: NullValue()}),
			mustRecord(t, RecordField{Name: "amount", Value: TextValue("12.5")}),
		})
		if err != nil {
			t.Fatal(err)
		}
		typed, err := table.TransformColumnTypesLazy([]TableColumnTypeTransform{{
			Column: "amount",
			Type:   nullableNumber,
		}})
		if err != nil {
			t.Fatal(err)
		}
		column := typed.Columns()[0]
		if column.Type == nil || column.Type.String() != "number?" || column.TypeName != "number?" {
			t.Fatalf("nullable schema = %#v", column)
		}
		result, err := typed.Materialize(NewEvaluationContext(), 0)
		if err != nil {
			t.Fatal(err)
		}
		nullValue, _, _ := result.rows[0].FieldWithContext("amount", NewEvaluationContext())
		if nullValue.Kind() != KindNull {
			t.Fatalf("null value changed to %v", nullValue)
		}
		numberValue, _, _ := result.rows[1].FieldWithContext("amount", NewEvaluationContext())
		if numberValue.String() != "25/2" {
			t.Fatalf("converted value = %s, want 25/2", numberValue)
		}
	})

	t.Run("non-nullable target rejects null at row validation", func(t *testing.T) {
		table, err := NewTable([]TableColumn{{Name: "amount"}}, []Value{
			mustRecord(t, RecordField{Name: "amount", Value: NullValue()}),
		})
		if err != nil {
			t.Fatal(err)
		}
		typed, err := table.TransformColumnTypesLazy([]TableColumnTypeTransform{{
			Column: "amount",
			Type:   number,
		}})
		if err != nil {
			t.Fatal(err)
		}
		_, err = typed.Materialize(NewEvaluationContext(), 0)
		if err == nil || !strings.Contains(err.Error(), "does not conform to number") {
			t.Fatalf("materialization error = %v, want non-nullable number conformance error", err)
		}
	})
}

func TestTableTransformColumnTypesExposesPlanAndIdentityLineage(t *testing.T) {
	numberType := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	source, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "text", Type: &textType},
		{Name: "label", TypeName: "text", Type: &textType},
	}, []Value{
		mustRecord(t,
			RecordField{Name: "id", Value: TextValue("42")},
			RecordField{Name: "label", Value: TextValue("answer")},
		),
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := source.TransformColumnTypesLazy([]TableColumnTypeTransform{
		{Column: "id", Type: numberType},
	})
	if err != nil {
		t.Fatal(err)
	}
	plan := result.Plan()
	if plan.Operation != "TransformColumnTypes" {
		t.Fatalf("plan operation = %q, want TransformColumnTypes", plan.Operation)
	}
	if len(plan.Children) != 1 {
		t.Fatalf("plan children = %d, want 1", len(plan.Children))
	}
	if len(plan.ColumnLineage) != 2 {
		t.Fatalf("column lineage = %#v, want two identity mappings", plan.ColumnLineage)
	}
	for i, name := range []string{"id", "label"} {
		lineage := plan.ColumnLineage[i]
		if lineage.OutputName != name || lineage.SourceName != name {
			t.Errorf("lineage[%d] = %#v, want %q -> %q", i, lineage, name, name)
		}
	}
	rows, err := result.ToRecords().ListWithContext(NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("row count = %d, want 1", len(rows))
	}
	id, found, err := rows[0].FieldWithContext("id", NewEvaluationContext())
	if err != nil || !found || id.String() != "42" {
		t.Fatalf("converted id = %v, found=%t, err=%v", id, found, err)
	}
}

func TestTableTransformColumnTypesZeroRowsStillExposesSchemaPlan(t *testing.T) {
	numberType := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	source, err := NewTable([]TableColumn{{Name: "amount"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	result, err := source.TransformColumnTypesLazy([]TableColumnTypeTransform{
		{Column: "amount", Type: numberType},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.RowCount() != 0 {
		t.Fatalf("row count = %d, want 0", result.RowCount())
	}
	if got := result.Plan().Operation; got != "TransformColumnTypes" {
		t.Fatalf("plan operation = %q, want TransformColumnTypes", got)
	}
	column := result.Columns()[0]
	if column.Type == nil || column.Type.String() != "number" {
		t.Fatalf("zero-row output schema = %#v", column)
	}
}

func TestTableColumnConversionSupportsAnyUnknownAndNullTypes(t *testing.T) {
	cases := []struct {
		name     string
		target   semantic.Type
		input    Value
		wantKind Kind
		wantErr  bool
	}{
		{name: "any preserves text", target: semantic.Type{Kind: semantic.TypeAny}, input: TextValue("kept"), wantKind: KindText},
		{name: "unknown preserves number", target: semantic.Type{Kind: semantic.TypeUnknown}, input: NumberFromInt64(42), wantKind: KindNumber},
		{name: "any preserves null", target: semantic.Type{Kind: semantic.TypeAny}, input: NullValue(), wantKind: KindNull},
		{name: "null accepts null", target: semantic.Type{Kind: semantic.TypeNull}, input: NullValue(), wantKind: KindNull},
		{name: "null rejects text", target: semantic.Type{Kind: semantic.TypeNull}, input: TextValue("not null"), wantErr: true},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if !supportedColumnConversionType(test.target) {
				t.Fatalf("target %s is not recognized as a supported column type", test.target)
			}
			got, err := convertColumnValue(test.input, test.target)
			if test.wantErr {
				if err == nil {
					t.Fatal("expected type mismatch")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got.Kind() != test.wantKind {
				t.Fatalf("kind = %v, want %v", got.Kind(), test.wantKind)
			}
			if test.input.Kind() == got.Kind() && test.input.String() != got.String() {
				t.Fatalf("value changed from %s to %s", test.input, got)
			}
		})
	}
}

func TestTableColumnConversionNullableNullType(t *testing.T) {
	target := semantic.NullableType(semantic.Type{Kind: semantic.TypeNull})
	if !supportedColumnConversionType(target) {
		t.Fatalf("nullable null target %s is not supported", target)
	}
	got, err := convertColumnValue(NullValue(), target)
	if err != nil {
		t.Fatal(err)
	}
	if got.Kind() != KindNull {
		t.Fatalf("nullable null conversion kind = %v", got.Kind())
	}
}

func TestTableColumnConversionValidatesStructuralTypes(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	text := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	recordType := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{
		{Name: "id", Type: number},
		{Name: "label", Type: text, Optional: true},
	}}
	listType := semantic.Type{Kind: semantic.TypeList, Item: &number}
	cases := []struct {
		name    string
		value   Value
		target  semantic.Type
		wantErr bool
	}{
		{name: "list elements valid", value: ListValue(NumberFromInt64(1), NumberFromInt64(2)), target: listType},
		{name: "list element mismatch", value: ListValue(NumberFromInt64(1), TextValue("bad")), target: listType, wantErr: true},
		{name: "record optional omitted", value: mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(7)}), target: recordType},
		{name: "record field mismatch", value: mustRecord(t, RecordField{Name: "id", Value: TextValue("bad")}), target: recordType, wantErr: true},
		{name: "record required omitted", value: mustRecord(t), target: recordType, wantErr: true},
		{name: "closed record extra field", value: mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(7)}, RecordField{Name: "extra", Value: NullValue()}), target: recordType, wantErr: true},
		{name: "open record extra field", value: mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(7)}, RecordField{Name: "extra", Value: NullValue()}), target: semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{{Name: "id", Type: number}}, Open: true}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if !supportedColumnConversionType(test.target) {
				t.Fatalf("unsupported target %s", test.target)
			}
			_, err := convertColumnValue(test.value, test.target)
			if (err != nil) != test.wantErr {
				t.Fatalf("error = %v, wantErr=%t", err, test.wantErr)
			}
		})
	}
}

func TestTableColumnConversionValidatesTableRowSchema(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	rowType := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{{Name: "id", Type: number}}}
	target := semantic.Type{Kind: semantic.TypeTable, Row: &rowType}
	source, err := NewTable([]TableColumn{{Name: "id", Type: &number}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := convertColumnValue(TableValue(source), target); err != nil {
		t.Fatalf("matching table schema rejected: %v", err)
	}

	text := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	bad, err := NewTable([]TableColumn{{Name: "id", Type: &text}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := convertColumnValue(TableValue(bad), target); err == nil {
		t.Fatal("table with unknown/non-assignable row type should be rejected")
	}
}

func TestTableColumnConversionValidatesActualNestedTableRows(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	rowType := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{{Name: "id", Type: number}}}
	target := semantic.Type{Kind: semantic.TypeTable, Row: &rowType}

	// The declared schema is compatible, but the physical row contains text.
	// Schema-only validation would incorrectly accept this table.
	source, err := NewLazyTable([]TableColumn{{Name: "id", Type: &number}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{rows: []Value{
			mustRecord(t, RecordField{Name: "id", Value: TextValue("not a number")}),
		}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := convertColumnValue(TableValue(source), target); err == nil || !strings.Contains(err.Error(), "table row 0") {
		t.Fatalf("actual row mismatch error = %v, want row-indexed type mismatch", err)
	}
}

func TestTableColumnConversionStreamsNestedListValues(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	listType := semantic.Type{Kind: semantic.TypeList, Item: &number}
	opened := 0
	list := Value{kind: KindList, listGenerator: &listGeneratorData{next: func(context *EvaluationContext, index int64) (Value, bool, error) {
		opened++
		if index >= 3 {
			return Value{}, false, nil
		}
		return NumberFromInt64(index + 1), true, nil
	}}}
	got, err := convertColumnValue(list, listType)
	if err != nil {
		t.Fatal(err)
	}
	if got.Kind() != KindList {
		t.Fatalf("kind = %v, want list", got.Kind())
	}
	if opened != 4 {
		t.Fatalf("generated items requested = %d, want 3 values plus EOF", opened)
	}
}

func TestStructuralValidationUsesBoundedExplicitDepth(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	value := NumberFromInt64(1)
	target := number
	for i := 0; i < 4200; i++ {
		item := target
		target = semantic.Type{Kind: semantic.TypeList, Item: &item}
		value = ListValue(value)
	}
	err := validateColumnValueStructure(value, target, NewEvaluationContext())
	if err == nil || !strings.Contains(err.Error(), "maximum depth") {
		t.Fatalf("deep structural validation error = %v, want bounded-depth diagnostic", err)
	}
}

func TestStructuralValidationAcceptsDeepButBoundedNesting(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	value := NumberFromInt64(7)
	target := number
	for i := 0; i < 512; i++ {
		item := target
		target = semantic.Type{Kind: semantic.TypeList, Item: &item}
		value = ListValue(value)
	}
	if err := validateColumnValueStructure(value, target, NewEvaluationContext()); err != nil {
		t.Fatalf("valid nested structure rejected: %v", err)
	}
}

func TestOpenRecordStructuralValidationDoesNotForceUnrequestedLazyFields(t *testing.T) {
	var unrequested int
	record := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(9), nil
		})},
		{Name: "unused", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			unrequested++
			return TextValue("must stay lazy"), nil
		})},
	})
	target := semantic.Type{Kind: semantic.TypeRecord, Open: true, Fields: []semantic.TypeField{
		{Name: "id", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}},
	}}
	if err := validateColumnValueStructure(record, target, NewEvaluationContext()); err != nil {
		t.Fatalf("open record validation failed: %v", err)
	}
	if unrequested != 0 {
		t.Fatalf("unrequested lazy fields evaluated %d times, want 0", unrequested)
	}
}

func TestStructuralValidationMixedListRecordNesting(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	innerListType := semantic.Type{Kind: semantic.TypeList, Item: &number}
	recordType := semantic.Type{Kind: semantic.TypeRecord, Open: false, Fields: []semantic.TypeField{
		{Name: "values", Type: innerListType},
	}}
	recordValue := mustRecord(t, RecordField{Name: "values", Value: ListValue(NumberFromInt64(1), NumberFromInt64(2))})
	recordListType := semantic.Type{Kind: semantic.TypeList, Item: &recordType}
	outerRecordType := semantic.Type{Kind: semantic.TypeRecord, Open: true, Fields: []semantic.TypeField{
		{Name: "records", Type: recordListType},
	}}
	value := mustRecord(t, RecordField{Name: "records", Value: ListValue(recordValue)})
	if err := validateColumnValueStructure(value, outerRecordType, NewEvaluationContext()); err != nil {
		t.Fatalf("mixed List/Record validation failed: %v", err)
	}
}

func TestStructuralValidationAccountsInitialStackCapacity(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	ctx := NewEvaluationContextWithLimits(nil, 10, 0)
	err := validateColumnValueStructure(NumberFromInt64(1), number, ctx)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("validation error = %v, want byte-budget exhaustion", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed = %d, want 0 after rejected stack reservation", got)
	}
}

func TestStructuralValidationHonorsHostCancellationBeforeTraversal(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	cancel()
	ctx := NewEvaluationContextWithLimits(host, 100, 1<<20)
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	err := validateColumnValueStructure(NumberFromInt64(1), number, ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("validation error = %v, want context cancellation", err)
	}
}

func BenchmarkStructuralValidation(b *testing.B) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	b.Run("nested_list_64", func(b *testing.B) {
		target := number
		value := NumberFromInt64(1)
		for i := 0; i < 64; i++ {
			item := target
			target = semantic.Type{Kind: semantic.TypeList, Item: &item}
			value = ListValue(value)
		}
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if err := validateColumnValueStructure(value, target, NewEvaluationContext()); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("record_16_fields", func(b *testing.B) {
		fields := make([]RecordField, 16)
		typeFields := make([]semantic.TypeField, 16)
		for i := range fields {
			name := fmt.Sprintf("field_%02d", i)
			fields[i] = RecordField{Name: name, Value: NumberFromInt64(int64(i))}
			typeFields[i] = semantic.TypeField{Name: name, Type: number}
		}
		value, valueErr := RecordValue(fields...)
		if valueErr != nil {
			b.Fatal(valueErr)
		}
		target := semantic.Type{Kind: semantic.TypeRecord, Fields: typeFields, Open: false}
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if err := validateColumnValueStructure(value, target, NewEvaluationContext()); err != nil {
				b.Fatal(err)
			}
		}
	})
}

type structuralValidationCloseErrorIterator struct {
	rows     []Value
	index    int
	closeErr error
}

func (it *structuralValidationCloseErrorIterator) Next(context *EvaluationContext) (Value, bool, error) {
	if context != nil {
		if err := context.HostContext().Err(); err != nil {
			return Value{}, false, err
		}
	}
	if it.index >= len(it.rows) {
		return Value{}, false, nil
	}
	row := it.rows[it.index]
	it.index++
	return row, true, nil
}

func (it *structuralValidationCloseErrorIterator) Close() error {
	return it.closeErr
}

func (it *structuralValidationCloseErrorIterator) tableIteratorCleanupPending() bool { return false }

func TestStructuralValidationPreservesTableIteratorCloseErrors(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	rowType := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{{Name: "id", Type: number}}}
	target := semantic.Type{Kind: semantic.TypeTable, Row: &rowType}
	closeFailure := errors.New("source iterator close failed")

	tests := []struct {
		name               string
		row                Value
		wantOperationError bool
	}{
		{
			name: "normal exhaustion",
			row:  mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		},
		{
			name:               "validation failure",
			row:                mustRecord(t, RecordField{Name: "id", Value: TextValue("bad")}),
			wantOperationError: true,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			table, err := NewLazyTable([]TableColumn{{Name: "id", Type: &number}}, func() (TableRowIterator, error) {
				return &structuralValidationCloseErrorIterator{rows: []Value{test.row}, closeErr: closeFailure}, nil
			})
			if err != nil {
				t.Fatal(err)
			}

			err = validateColumnValueStructure(TableValue(table), target, NewEvaluationContext())
			if !errors.Is(err, closeFailure) {
				t.Fatalf("validation error = %v, want iterator close failure", err)
			}
			if test.wantOperationError && !errors.Is(err, ErrTypeMismatch) {
				t.Fatalf("validation error = %v, want both type mismatch and close failure", err)
			}
		})
	}
}

func TestTableColumnConversionDeepNullableTypeIsIterative(t *testing.T) {
	target := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	for i := 0; i < 20000; i++ {
		item := target
		target = semantic.Type{Kind: semantic.TypeNullable, Item: &item}
	}
	if !supportedColumnConversionType(target) {
		t.Fatal("deeply nested nullable number was rejected")
	}
	converted, err := convertColumnValueWithContext(
		TextValue("12.5"), target, "", '.', ',',
		DefaultTemporalConversionContext(), NewEvaluationContext(),
	)
	if err != nil {
		t.Fatalf("convert deeply nested nullable number: %v", err)
	}
	if got := converted.String(); got != "25/2" {
		t.Fatalf("converted value = %s, want 25/2", got)
	}
	nullValue, err := convertColumnValueWithContext(
		NullValue(), target, "", '.', ',',
		DefaultTemporalConversionContext(), NewEvaluationContext(),
	)
	if err != nil || nullValue.Kind() != KindNull {
		t.Fatalf("deep nullable null conversion = %v, err=%v", nullValue, err)
	}
}

func TestTableColumnConversionRejectsMalformedNullableType(t *testing.T) {
	target := semantic.Type{Kind: semantic.TypeNullable}
	if supportedColumnConversionType(target) {
		t.Fatal("nullable type without an item was accepted")
	}
	if _, err := convertColumnValue(NullValue(), target); err == nil {
		t.Fatal("malformed nullable type unexpectedly accepted null")
	}
}
