package runtime

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jilieryuyi/go-m/parser"

	"github.com/jilieryuyi/go-m/semantic"
)

// assertNestedJoinExpandTableStageReadable reads one row through an independent
// lazy cursor and snapshots the validator/Expand child state before Close.
func assertNestedJoinExpandTableStageReadable(t *testing.T, table *Table) Value {
	t.Helper()
	iterator, err := table.Iterate()
	if err != nil {
		t.Fatalf("NestedJoin ExpandTable probe Iterate: %v", err)
	}
	row, ok, nextErr := iterator.Next(NewEvaluationContext())
	state := fmt.Sprintf("iterator=%T", iterator)
	if validation, valid := iterator.(*validatingTableIterator); valid {
		state += fmt.Sprintf(" inner=%T childNextType=%q childNextErr=%v terminalErr=%v pendingChildErr=%v",
			validation.inner, validation.lastInnerNextType, validation.lastInnerNextErr,
			validation.terminalErr, validation.pendingChildErr)
		if expand, expanded := validation.inner.(*expandTableColumnIterator); expanded {
			state += fmt.Sprintf(" expand{column=%q fields=%v outputNames=%v hasSource=%v hasNested=%v pendingOuterKind=%d pendingOuterState=%q pendingOuter=%s pendingNestedKind=%d pendingNestedState=%q pendingNested=%s sourceOwner=%t outerOwner=%t nestedOwner=%t nested=%T outer=%T}",
				expand.column, expand.fields, expand.outputNames,
				expand.hasPendingSourceRow, expand.hasPendingNestedRow,
				expand.pendingOuter.Kind(), expand.pendingOuterState, expand.pendingOuter.String(),
				expand.pendingNestedRow.Kind(), expand.pendingNestedState, expand.pendingNestedRow.String(),
				expand.pendingSourceOwner != nil, expand.pendingOuterOwner != nil, expand.pendingNestedOwner != nil,
				expand.nested, expand.outer)
		}
	}
	closeErr := invokeTableIteratorClose(iterator)
	if nextErr != nil || !ok {
		t.Fatalf("NestedJoin ExpandTable probe Next=(row=%v, hasRow=%v, err=%v), Close=%v; schema=%+v; %s; want one row",
			row, ok, nextErr, closeErr, table.Columns(), state)
	}
	if closeErr != nil {
		t.Fatalf("NestedJoin ExpandTable probe Close: %v; schema=%+v; row=%s; %s",
			closeErr, table.Columns(), row.String(), state)
	}
	return row
}

func TestNestedJoinPreservesNestedRowSchemaForZeroRowInputs(t *testing.T) {
	numberType := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	nullableNumber := semantic.Type{Kind: semantic.TypeNullable, Item: &numberType}

	left, err := NewTable([]TableColumn{
		{Name: "id", TypeName: numberType.String(), Type: &numberType},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	right, err := NewTable([]TableColumn{
		{Name: "key", TypeName: numberType.String(), Type: &numberType},
		{Name: "requiredNullable", TypeName: nullableNumber.String(), Type: &nullableNumber},
		{Name: "optionalText", TypeName: textType.String(), Type: &textType, Optional: true},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}

	kinds := []struct {
		name string
		kind JoinKind
		leftNullable bool
	}{
		{name: "inner", kind: JoinKindInner},
		{name: "left outer", kind: JoinKindLeftOuter},
		{name: "right outer", kind: JoinKindRightOuter, leftNullable: true},
		{name: "full outer", kind: JoinKindFullOuter, leftNullable: true},
		{name: "left anti", kind: JoinKindLeftAnti},
		{name: "right anti", kind: JoinKindRightAnti, leftNullable: true},
	}

	for _, tc := range kinds {
		t.Run(tc.name, func(t *testing.T) {
			joined, err := left.NestedJoin(NewEvaluationContext(), right,
				[]string{"id"}, []string{"key"}, "matches", tc.kind)
			if err != nil {
				t.Fatal(err)
			}
			if joined.RowCount() != 0 {
				t.Fatalf("zero-row inputs produced %d rows", joined.RowCount())
			}

			columns := joined.Columns()
			if len(columns) != 2 || columns[1].Name != "matches" {
				t.Fatalf("output columns = %#v; want id, matches", columns)
			}
			if got := columns[0].Type.Kind == semantic.TypeNullable; got != tc.leftNullable {
				t.Fatalf("left key nullable = %v; want %v", got, tc.leftNullable)
			}
			if columns[0].Optional {
				t.Fatal("synthesized left key must be Required, not Optional")
			}

			nestedType := columns[1].Type
			if nestedType == nil || nestedType.Kind != semantic.TypeTable || nestedType.Row == nil {
				t.Fatalf("nested column type = %#v; want table row type", nestedType)
			}
			fields := nestedType.Row.Fields
			if len(fields) != 3 {
				t.Fatalf("nested row fields = %#v; want 3 fields", fields)
			}
			if fields[0].Name != "key" || fields[1].Name != "requiredNullable" || fields[2].Name != "optionalText" {
				t.Fatalf("nested field order = %#v", fields)
			}
			if fields[1].Type.String() != nullableNumber.String() || fields[1].Optional {
				t.Fatalf("required nullable field metadata = %#v", fields[1])
			}
			optionalTextType := fields[2].Type
			// NestedJoin stores original right rows inside the nested table.
			// Outer join kinds add empty nested tables; they do not synthesize
			// NULL right-side records, so the nested row schema stays unchanged.
			if optionalTextType.String() != textType.String() {
				t.Fatalf("optional text field type = %#v; want preserved %s", optionalTextType, textType.String())
			}
			if !fields[2].Optional {
				t.Fatalf("optional text field metadata = %#v; want Optional=true", fields[2])
			}
			if columns[1].TypeName != nestedType.String() {
				t.Fatalf("legacy nested TypeName = %q; want %q", columns[1].TypeName, nestedType.String())
			}
		})
	}
}


func TestNestedJoinForcesLazyLeftOutputFieldsWithContext(t *testing.T) {
	fieldCalls := 0
	leftRow := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(1), nil
		})},
		{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			fieldCalls++
			return TextValue("preserved"), nil
		})},
	})
	left, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number"},
		{Name: "payload", TypeName: "text"},
	}, []Value{leftRow})
	if err != nil { t.Fatal(err) }
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
	})
	if err != nil { t.Fatal(err) }

	joined, err := left.NestedJoin(NewEvaluationContext(), right,
		[]string{"id"}, []string{"key"}, "matches", JoinKindInner)
	if err != nil { t.Fatal(err) }
	if joined.RowCount() != 1 { t.Fatalf("NestedJoin rows=%d, want 1", joined.RowCount()) }
	row := joined.Rows()[0]
	payload, found, err := row.FieldWithContext("payload", NewEvaluationContext())
	if err != nil || !found { t.Fatalf("payload found=%v err=%v", found, err) }
	if got, _ := payload.Text(); got != "preserved" {
		t.Fatalf("payload=%q, want preserved", got)
	}
	if fieldCalls != 1 { t.Fatalf("lazy payload evaluated %d times, want 1", fieldCalls) }
}

func TestNestedJoinPropagatesLazyLeftOutputFieldError(t *testing.T) {
	wantErr := errors.New("lazy payload failed")
	leftRow := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(1), nil
		})},
		{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return Value{}, wantErr
		})},
	})
	left, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number"},
		{Name: "payload", TypeName: "text"},
	}, []Value{leftRow})
	if err != nil { t.Fatal(err) }
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
	})
	if err != nil { t.Fatal(err) }

	_, err = left.NestedJoin(NewEvaluationContext(), right,
		[]string{"id"}, []string{"key"}, "matches", JoinKindInner)
	if !errors.Is(err, wantErr) {
		t.Fatalf("NestedJoin error=%v, want wrapped lazy-field error", err)
	}
}


func TestNestedJoinThenExpandPreservesLazyRightPayload(t *testing.T) {
	rightPayloadCalls := 0
	leftRow := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(9), nil
		})},
	})
	rightRow := lazyRecordValue([]LazyRecordField{
		{Name: "key", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(9), nil
		})},
		{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			rightPayloadCalls++
			return TextValue("nested-value"), nil
		})},
	})
	left, err := NewTable([]TableColumn{{Name: "id", TypeName: "number"}}, []Value{leftRow})
	if err != nil { t.Fatal(err) }
	right, err := NewTable([]TableColumn{
		{Name: "key", TypeName: "number"},
		{Name: "payload", TypeName: "text"},
	}, []Value{rightRow})
	if err != nil { t.Fatal(err) }

	nested, err := left.NestedJoin(NewEvaluationContext(), right,
		[]string{"id"}, []string{"key"}, "matches", JoinKindInner)
	if err != nil { t.Fatal(err) }
	if rightPayloadCalls != 0 {
		t.Fatalf("right payload evaluated during NestedJoin: %d times; want deferred", rightPayloadCalls)
	}
	expanded, err := nested.ExpandTableColumn(NewEvaluationContext(), "matches",
		[]string{"payload"}, []string{"rightPayload"})
	if err != nil { t.Fatal(err) }
	if expanded.RowCount() != 1 { t.Fatalf("expanded rows=%d, want 1", expanded.RowCount()) }
	value, found, err := expanded.Rows()[0].FieldWithContext("rightPayload", NewEvaluationContext())
	if err != nil || !found { t.Fatalf("rightPayload found=%v err=%v", found, err) }
	if got, _ := value.Text(); got != "nested-value" {
		t.Fatalf("rightPayload=%q, want nested-value", got)
	}
	if rightPayloadCalls != 1 {
		t.Fatalf("right payload evaluations=%d, want exactly once", rightPayloadCalls)
	}
}


func TestNestedJoinPreservesDuplicateMatchOrderAndIndependentNestedTables(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	})
	if err != nil { t.Fatal(err) }
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}, RecordField{Name: "seq", Value: TextValue("first")}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}, RecordField{Name: "seq", Value: TextValue("second")}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}, RecordField{Name: "seq", Value: TextValue("third")}),
	})
	if err != nil { t.Fatal(err) }

	joined, err := left.NestedJoin(NewEvaluationContext(), right,
		[]string{"id"}, []string{"key"}, "matches", JoinKindInner)
	if err != nil { t.Fatal(err) }
	if joined.RowCount() != 2 { t.Fatalf("outer rows=%d, want 2", joined.RowCount()) }

	for outerIndex, outer := range joined.Rows() {
		nestedValue, found, fieldErr := outer.FieldWithContext("matches", NewEvaluationContext())
		if fieldErr != nil || !found { t.Fatalf("outer row %d matches found=%v err=%v", outerIndex, found, fieldErr) }
		nested, ok := nestedValue.Table()
		if !ok { t.Fatalf("outer row %d matches kind=%d, want table", outerIndex, nestedValue.Kind()) }
		if nested.RowCount() != 3 { t.Fatalf("outer row %d nested rows=%d, want 3", outerIndex, nested.RowCount()) }
		want := []string{"first", "second", "third"}
		for i, row := range nested.Rows() {
			value, exists, err := row.FieldWithContext("seq", NewEvaluationContext())
			if err != nil || !exists { t.Fatalf("outer %d nested %d seq found=%v err=%v", outerIndex, i, exists, err) }
			got, _ := value.Text()
			if got != want[i] { t.Fatalf("outer %d nested order[%d]=%q, want %q", outerIndex, i, got, want[i]) }
		}
	}
	firstNestedValue, _, _ := joined.Rows()[0].FieldWithContext("matches", NewEvaluationContext())
	secondNestedValue, _, _ := joined.Rows()[1].FieldWithContext("matches", NewEvaluationContext())
	firstNested, _ := firstNestedValue.Table()
	secondNested, _ := secondNestedValue.Table()
	if firstNested == secondNested {
		t.Fatal("each left row must receive an independent nested table value")
	}
}


func TestStandardLibraryNestedJoinKeyEqualityComparers(t *testing.T) {
	value := evalWithStandardLibrary(t, `Table.ToRows(Table.ExpandTableColumn(
		Table.NestedJoin(
			Table.FromRecords({[key = "ALPHA"], [key = "Beta"]}),
			{"key"},
			Table.FromRecords({[other = "alpha", value = 1], [other = "BETA", value = 2], [other = "gamma", value = 3]}),
			{"other"},
			"matches",
			null,
			{Comparer.OrdinalIgnoreCase}
		),
		"matches",
		{"value"}
	))`)
	if got, want := value.String(), `{{"ALPHA", 1}, {"Beta", 2}}`; got != want {
		t.Fatalf("NestedJoin comparer result = %s, want %s", got, want)
	}
}

func TestStandardLibraryNestedJoinKeyEqualityComparersValidateArityAndResult(t *testing.T) {
	for _, source := range []string{
		`Table.NestedJoin(Table.FromRecords({[k=1]}), {"k"}, Table.FromRecords({[k=1]}), {"k"}, "m", null, {1})`,
		`Table.NestedJoin(Table.FromRecords({[k=1]}), {"k"}, Table.FromRecords({[k=1]}), {"k"}, "m", null, {(x,y) => true})`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", source, diagnostics) }
		environment := NewEnvironment(nil)
		if err := InstallStandardLibrary(environment); err != nil { t.Fatal(err) }
		if _, err := NewEvaluator().Evaluate(program.Expression, environment); err == nil {
			t.Errorf("%s: expected comparer validation error", source)
		}
	}
}


func TestStandardLibraryNestedJoinCompositeComparerInnerExcludesUnmatchedLeftRows(t *testing.T) {
	value := evalWithStandardLibrary(t, `Table.RowCount(Table.NestedJoin(
		Table.FromRecords({[k1 = "A", k2 = 1], [k1 = "B", k2 = 2]}),
		{"k1", "k2"},
		Table.FromRecords({[other1 = "a", other2 = 1, value = "first"], [other1 = "A", other2 = 2, value = "second"]}),
		{"other1", "other2"},
		"matches",
		JoinKind.Inner,
		{Comparer.OrdinalIgnoreCase, (x, y) => if x = y then 0 else 1}
	))`)
	if got, want := value.String(), "1"; got != want {
		t.Fatalf("composite NestedJoin Inner outer row count = %s, want %s", got, want)
	}
}

func TestStandardLibraryNestedJoinKeyEqualityComparersCompositeKeys(t *testing.T) {
	value := evalWithStandardLibrary(t, `Table.ToRows(Table.ExpandTableColumn(
		Table.NestedJoin(
			Table.FromRecords({[k1 = "A", k2 = 1], [k1 = "B", k2 = 2]}),
			{"k1", "k2"},
			Table.FromRecords({[other1 = "a", other2 = 1, value = "first"], [other1 = "A", other2 = 2, value = "second"]}),
			{"other1", "other2"},
			"matches",
			JoinKind.Inner,
			{Comparer.OrdinalIgnoreCase, (x, y) => if x = y then 0 else 1}
		),
		"matches",
		{"value"}
	))`)
	if got, want := value.String(), `{{"A", 1, "first"}}`; got != want {
		t.Fatalf("composite NestedJoin comparer result = %s, want %s", got, want)
	}
}


func TestStandardLibraryNestedJoinExpandSelectTransformPipeline(t *testing.T) {
	value := evalWithStandardLibrary(t, `Table.ToRows(
		Table.TransformColumns(
			Table.SelectColumns(
				Table.ExpandTableColumn(
					Table.NestedJoin(
						Table.FromRecords({[key = "ALPHA"], [key = "Beta"]}),
						{"key"},
						Table.FromRecords({[other = "alpha", value = "first"], [other = "BETA", value = "second"]}),
						{"other"},
						"matches",
						null,
						{Comparer.OrdinalIgnoreCase}
					),
					"matches",
					{"value"}
				),
				{"key", "value"}
			),
			{{"value", each Text.Upper(_), type text}}
		)
	)`)
	if got, want := value.String(), `{{"ALPHA", "FIRST"}, {"Beta", "SECOND"}}`; got != want {
		t.Fatalf("NestedJoin/Expand/Select/Transform pipeline = %s, want %s", got, want)
	}
}

func TestNestedJoinRejectsMultipleComparerLists(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
	})
	if err != nil {
		t.Fatal(err)
	}

	comparer := FunctionValue(&NativeFunction{
		Name: "ValidDuplicateComparerList",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			return NumberFromInt64(0), nil
		},
	})
	_, err = left.NestedJoin(NewEvaluationContext(), right,
		[]string{"id"}, []string{"key"}, "matches", JoinKindInner,
		[]Value{comparer}, []Value{comparer},
	)
	if err == nil {
		t.Fatal("NestedJoin silently accepted multiple comparer lists; want argument error")
	}
}

func TestNestedJoinExpandPreservesOptionalAndNullableRightFieldTypes(t *testing.T) {
	numberType := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	nullableText := semantic.Type{Kind: semantic.TypeNullable, Item: &textType}

	leftRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	left, err := NewTable([]TableColumn{
		{Name: "id", TypeName: numberType.String(), Type: &numberType},
	}, []Value{leftRow})
	if err != nil {
		t.Fatal(err)
	}

	// The optional field is deliberately absent from the physical row. The
	// schema, rather than the first observed row, is authoritative.
	rightRow := mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}, RecordField{Name: "requiredNullable", Value: NullValue()})
	right, err := NewTable([]TableColumn{
		{Name: "key", TypeName: numberType.String(), Type: &numberType},
		{Name: "requiredNullable", TypeName: nullableText.String(), Type: &nullableText},
		{Name: "optionalText", TypeName: textType.String(), Type: &textType, Optional: true},
	}, []Value{rightRow})
	if err != nil {
		t.Fatal(err)
	}

	joined, err := left.NestedJoin(NewEvaluationContext(), right,
		[]string{"id"}, []string{"key"}, "matches", JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	// Diagnose the exact deferred-payload boundary before ExpandTableColumn
	// materializes its output. Keep this separate from the operator call so a
	// schema/payload mismatch is distinguishable from expansion-row validation.
	joinedColumns := joined.Columns()
	joinedRows := joined.Rows()
	if len(joinedColumns) != 2 {
		t.Fatalf("NestedJoin columns=%+v, want id and matches", joinedColumns)
	}
	if joinedColumns[1].Type == nil {
		t.Fatalf("NestedJoin matches column has no declared type: %+v", joinedColumns[1])
	}
	if len(joinedRows) != 1 {
		t.Fatalf("NestedJoin rows=%d, want one row; columns=%+v", len(joinedRows), joinedColumns)
	}
	nestedValue, found, fieldErr := joinedRows[0].FieldWithContext("matches", NewEvaluationContext())
	if fieldErr != nil || !found {
		t.Fatalf("NestedJoin matches field found=%v err=%v", found, fieldErr)
	}
	if nestedValue.Kind() != KindTable || nestedValue.table == nil {
		t.Fatalf("NestedJoin matches value kind=%v; want table", nestedValue.Kind())
	}
	// NestedJoin has already validated the right-side source rows. Preserve
	// omitted optional/non-nullable fields as absence in the nested table;
	// eagerly normalizing them to explicit NULL would make its next iterator
	// reject that NULL against the non-nullable field type.
	if len(nestedValue.table.rows) != 1 {
		t.Fatalf("NestedJoin matches rows=%d, want one row", len(nestedValue.table.rows))
	}
	if _, found := nestedValue.table.rows[0].Field("optionalText"); found {
		t.Fatalf("NestedJoin materialized omitted optionalText as a present field: %s", nestedValue.table.rows[0].String())
	}
	matches, typeErr := valueMatchesType(nestedValue, *joinedColumns[1].Type, NewEvaluationContext())
	if typeErr != nil {
		t.Fatalf("NestedJoin matches declared-type check: %v; nested columns=%+v", typeErr, nestedValue.table.Columns())
	}
	if !matches {
		actualColumns := nestedValue.table.Columns()
		typeDetails := make([]string, 0, len(joinedColumns[1].Type.Row.Fields))
		for _, expectedField := range joinedColumns[1].Type.Row.Fields {
			actualIndex := tableColumnIndex(actualColumns, expectedField.Name)
			if actualIndex < 0 {
				typeDetails = append(typeDetails, fmt.Sprintf("%s: missing (optional=%v expected=%s)", expectedField.Name, expectedField.Optional, expectedField.Type.String()))
				continue
			}
			actualColumn := actualColumns[actualIndex]
			actualType := semanticTypeFromName(actualColumn.TypeName)
			if actualColumn.Type != nil { actualType = *actualColumn.Type }
			typeDetails = append(typeDetails, fmt.Sprintf("%s: actual=%s optional=%v assignable=%v expected=%s optional=%v",
				expectedField.Name, actualType.String(), actualColumn.Optional,
				semantic.IsAssignable(actualType, expectedField.Type), expectedField.Type.String(), expectedField.Optional))
		}
		rowDetails := make([]string, 0, len(nestedValue.table.rows))
		for rowIndex, nestedRow := range nestedValue.table.rows {
			rowMatches, rowErr := valueMatchesType(nestedRow, *joinedColumns[1].Type.Row, NewEvaluationContext())
			rowDetails = append(rowDetails, fmt.Sprintf("row[%d] matches=%v err=%v value=%s", rowIndex, rowMatches, rowErr, nestedRow.String()))
		}
		t.Fatalf("NestedJoin matches payload does not conform: declared=%s open=%v actual=%+v fieldChecks=%v rowChecks=%v rows=%+v",
			joinedColumns[1].Type.String(), joinedColumns[1].Type.Row.Open, actualColumns, typeDetails, rowDetails, nestedValue.table.Rows())
	}
	// Probe the lazy ExpandTable cursor before the eager convenience method
	// materializes it. This separates an iterator.Next/type-validation failure
	// from a later Materialize boundary, and captures child state before Close.
	expandedValue, err := tableExpandTableColumn([]Value{
		TableValue(joined),
		TextValue("matches"),
		ListValue(TextValue("requiredNullable"), TextValue("optionalText")),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatalf("lazy ExpandTableColumn construction: %v; joined schema=%+v; nested schema=%+v",
			err, joinedColumns, nestedValue.table.Columns())
	}
	expandedLazy, ok := expandedValue.Table()
	if !ok || expandedLazy == nil {
		t.Fatalf("lazy ExpandTableColumn result kind=%v; want table", expandedValue.Kind())
	}
	probeRow := assertNestedJoinExpandTableStageReadable(t, expandedLazy)
	t.Logf("NestedJoin ExpandTable independent cursor probe row=%s output schema=%+v",
		probeRow.String(), expandedLazy.Columns())

	expanded, err := joined.ExpandTableColumn(NewEvaluationContext(), "matches",
		[]string{"requiredNullable", "optionalText"}, nil)
	if err != nil {
		t.Fatalf("ExpandTableColumn after valid NestedJoin payload and successful lazy cursor probe: %v; joined schema=%+v; nested schema=%+v; nested rows=%v; lazy output schema=%+v; probe row=%s",
			err, joinedColumns, nestedValue.table.Columns(), nestedValue.table.Rows(), expandedLazy.Columns(), probeRow.String())
	}

	columns := expanded.Columns()
	if len(columns) != 3 {
		t.Fatalf("expanded columns = %#v; want id and two nested fields", columns)
	}
	if columns[1].Type == nil || columns[1].Type.String() != nullableText.String() || columns[1].Optional {
		t.Fatalf("required nullable output column = %#v; want required nullable text", columns[1])
	}
	if columns[2].Type == nil || columns[2].Type.String() != textType.String() || !columns[2].Optional {
		t.Fatalf("optional output column = %#v; want optional text", columns[2])
	}

	row := expanded.Rows()[0]
	if value, found, err := row.FieldWithContext("requiredNullable", NewEvaluationContext()); err != nil || !found || value.Kind() != KindNull {
		t.Fatalf("required nullable value=%v found=%v err=%v; want present NULL", value, found, err)
	}
	if value, found, err := row.FieldWithContext("optionalText", NewEvaluationContext()); err != nil || !found || value.Kind() != KindNull {
		t.Fatalf("optional value=%v found=%v err=%v; want synthesized NULL", value, found, err)
	}
}

func TestExpandTableColumnSkipsNullableNullNestedTablesAndPreservesSchema(t *testing.T) {
	numberType := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	rowType := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{
		{Name: "value", Type: textType},
	}}
	tableType := semantic.Type{Kind: semantic.TypeTable, Row: &rowType}
	nullableTableType := semantic.Type{Kind: semantic.TypeNullable, Item: &tableType}

	emptyNested, err := NewTable([]TableColumn{
		{Name: "value", TypeName: textType.String(), Type: &textType},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	outer, err := NewTable([]TableColumn{
		{Name: "id", TypeName: numberType.String(), Type: &numberType},
		{Name: "nested", TypeName: nullableTableType.String(), Type: &nullableTableType},
	}, []Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(1)},
			RecordField{Name: "nested", Value: NullValue()},
		),
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(2)},
			RecordField{Name: "nested", Value: TableValue(emptyNested)},
		),
	})
	if err != nil {
		t.Fatal(err)
	}

	expanded, err := outer.ExpandTableColumn(NewEvaluationContext(), "nested", []string{"value"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := expanded.RowCount(); got != 0 {
		t.Fatalf("expanded row count=%d, want 0 for NULL and empty nested tables", got)
	}
	columns := expanded.Columns()
	if len(columns) != 2 || columns[0].Name != "id" || columns[1].Name != "value" {
		t.Fatalf("expanded columns=%#v; want id, value", columns)
	}
	if columns[1].Type == nil || columns[1].Type.String() != textType.String() || columns[1].Optional {
		t.Fatalf("expanded value column=%#v; want required text from nested row schema", columns[1])
	}
}


func TestNestedJoinPreservesSchemaWhenExactlyOneInputIsEmpty(t *testing.T) {
	numberType := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	leftEmpty, err := NewTable([]TableColumn{{Name: "id", TypeName: numberType.String(), Type: &numberType}}, nil)
	if err != nil { t.Fatal(err) }
	rightRows := []Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}, RecordField{Name: "label", Value: TextValue("one")}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)}, RecordField{Name: "label", Value: TextValue("two")}),
	}
	rightPopulated, err := NewTable([]TableColumn{
		{Name: "key", TypeName: numberType.String(), Type: &numberType},
		{Name: "label", TypeName: textType.String(), Type: &textType, Optional: true},
	}, rightRows)
	if err != nil { t.Fatal(err) }

	for _, tc := range []struct {
		name string
		kind JoinKind
		wantRows int
	}{
		{"inner", JoinKindInner, 0},
		{"left outer", JoinKindLeftOuter, 0},
		{"right outer", JoinKindRightOuter, 2},
		{"full outer", JoinKindFullOuter, 2},
		{"left anti", JoinKindLeftAnti, 0},
		{"right anti", JoinKindRightAnti, 2},
	} {
		t.Run("empty left/"+tc.name, func(t *testing.T) {
			joined, joinErr := leftEmpty.NestedJoin(NewEvaluationContext(), rightPopulated,
				[]string{"id"}, []string{"key"}, "matches", tc.kind)
			if joinErr != nil { t.Fatal(joinErr) }
			if joined.RowCount() != tc.wantRows { t.Fatalf("rows=%d, want %d", joined.RowCount(), tc.wantRows) }
			columns := joined.Columns()
			if len(columns) != 2 || columns[0].Name != "id" || columns[1].Name != "matches" {
				t.Fatalf("columns=%#v; want id, matches", columns)
			}
			wantNullableLeft := tc.kind == JoinKindRightOuter || tc.kind == JoinKindFullOuter || tc.kind == JoinKindRightAnti
			if got := columns[0].Type.Kind == semantic.TypeNullable; got != wantNullableLeft {
				t.Fatalf("left nullable=%v, want %v", got, wantNullableLeft)
			}
			nestedType := columns[1].Type
			if nestedType == nil || nestedType.Kind != semantic.TypeTable || nestedType.Row == nil ||
				len(nestedType.Row.Fields) != 2 || nestedType.Row.Fields[1].Name != "label" ||
				!nestedType.Row.Fields[1].Optional {
				t.Fatalf("nested schema=%#v; want key and optional label", nestedType)
			}
			for rowIndex, row := range joined.Rows() {
				id, found, fieldErr := row.FieldWithContext("id", NewEvaluationContext())
				if fieldErr != nil || !found || id.Kind() != KindNull {
					t.Fatalf("right-only row %d id=%v found=%v err=%v; want null", rowIndex, id, found, fieldErr)
				}
				value, found, fieldErr := row.FieldWithContext("matches", NewEvaluationContext())
				if fieldErr != nil || !found { t.Fatalf("matches found=%v err=%v", found, fieldErr) }
				nested, ok := value.Table()
				if !ok || nested.RowCount() != 1 { t.Fatalf("nested table=%v ok=%v rows=%d; want one row", value, ok, func() int { if ok { return nested.RowCount() }; return -1 }()) }
			}
		})
	}

	leftPopulated, err := NewTable([]TableColumn{
		{Name: "id", TypeName: numberType.String(), Type: &numberType},
	}, []Value{mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(7)})})
	if err != nil { t.Fatal(err) }
	rightEmpty, err := NewTable([]TableColumn{
		{Name: "key", TypeName: numberType.String(), Type: &numberType},
		{Name: "label", TypeName: textType.String(), Type: &textType, Optional: true},
	}, nil)
	if err != nil { t.Fatal(err) }
	for _, tc := range []struct {
		name string
		kind JoinKind
		wantRows int
	}{
		{"inner", JoinKindInner, 0},
		{"left outer", JoinKindLeftOuter, 1},
		{"right outer", JoinKindRightOuter, 0},
		{"full outer", JoinKindFullOuter, 1},
		{"left anti", JoinKindLeftAnti, 1},
		{"right anti", JoinKindRightAnti, 0},
	} {
		t.Run("empty right/"+tc.name, func(t *testing.T) {
			joined, joinErr := leftPopulated.NestedJoin(NewEvaluationContext(), rightEmpty,
				[]string{"id"}, []string{"key"}, "matches", tc.kind)
			if joinErr != nil { t.Fatal(joinErr) }
			if joined.RowCount() != tc.wantRows { t.Fatalf("rows=%d, want %d", joined.RowCount(), tc.wantRows) }
			columns := joined.Columns()
			if len(columns) != 2 || columns[1].Name != "matches" || columns[1].Type == nil ||
				columns[1].Type.Kind != semantic.TypeTable || columns[1].Type.Row == nil ||
				len(columns[1].Type.Row.Fields) != 2 {
				t.Fatalf("empty-right output schema=%#v; want nested key/label schema", columns)
			}
			if tc.wantRows == 1 {
				value, found, fieldErr := joined.Rows()[0].FieldWithContext("matches", NewEvaluationContext())
				if fieldErr != nil || !found { t.Fatalf("matches found=%v err=%v", found, fieldErr) }
				nested, ok := value.Table()
				if !ok || nested.RowCount() != 0 { t.Fatalf("matches=%v ok=%v; want empty nested table", value, ok) }
			}
		})
	}
}
