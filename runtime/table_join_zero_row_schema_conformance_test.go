package runtime

import (
	"errors"
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestJoinLazyPreservesDeclaredSchemaForZeroRowInputs(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	nullableText := semantic.NullableType(textType)

	left, err := NewTable([]TableColumn{
		{Name: "id", TypeName: number.String(), Type: &number},
		{Name: "leftOptional", TypeName: textType.String(), Type: &textType, Optional: true},
	}, nil)
	if err != nil { t.Fatal(err) }
	right, err := NewTable([]TableColumn{
		{Name: "key", TypeName: number.String(), Type: &number},
		{Name: "rightNullable", TypeName: nullableText.String(), Type: &nullableText},
		{Name: "rightOptional", TypeName: textType.String(), Type: &textType, Optional: true},
	}, nil)
	if err != nil { t.Fatal(err) }

	cases := []struct {
		name string
		kind JoinKind
		wantNames []string
		leftNullable, rightNullable bool
	}{
		{"inner", JoinKindInner, []string{"id", "leftOptional", "key", "rightNullable", "rightOptional"}, false, false},
		{"left outer", JoinKindLeftOuter, []string{"id", "leftOptional", "key", "rightNullable", "rightOptional"}, false, true},
		{"right outer", JoinKindRightOuter, []string{"id", "leftOptional", "key", "rightNullable", "rightOptional"}, true, false},
		{"full outer", JoinKindFullOuter, []string{"id", "leftOptional", "key", "rightNullable", "rightOptional"}, true, true},
		{"left anti", JoinKindLeftAnti, []string{"id", "leftOptional"}, false, false},
		{"right anti", JoinKindRightAnti, []string{"key", "rightNullable", "rightOptional"}, false, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			joined, joinErr := left.JoinLazy(right, []string{"id"}, []string{"key"}, tc.kind)
			if joinErr != nil { t.Fatal(joinErr) }
			columns := joined.Columns()
			if len(columns) != len(tc.wantNames) { t.Fatalf("schema columns = %#v; want %v", columns, tc.wantNames) }
			for i, name := range tc.wantNames {
				if columns[i].Name != name { t.Fatalf("column[%d] = %q; want %q", i, columns[i].Name, name) }
			}

			for _, name := range []string{"id", "leftOptional", "key", "rightNullable", "rightOptional"} {
				index := tableColumnIndex(columns, name)
				if index < 0 { continue }
				column := columns[index]
				// Preserve nullability declared by the input schema, then add
				// nullability when an outer join can synthesize a missing side.
				inputNullable := name == "rightNullable"
				wantNullable := inputNullable ||
					(name == "id" || name == "leftOptional") && tc.leftNullable ||
					(name == "key" || name == "rightNullable" || name == "rightOptional") && tc.rightNullable
				if column.Type == nil { t.Fatalf("%s lost structural type", name) }
				if got := column.Type.Kind == semantic.TypeNullable; got != wantNullable {
					t.Fatalf("%s nullable=%v; want %v (type %s)", name, got, wantNullable, column.Type.String())
				}
				if (tc.leftNullable && (name == "id" || name == "leftOptional")) ||
					(tc.rightNullable && (name == "key" || name == "rightNullable" || name == "rightOptional")) {
					if column.Optional { t.Fatalf("%s must be required after outer-side null synthesis", name) }
				} else if name == "leftOptional" || name == "rightOptional" {
					if !column.Optional { t.Fatalf("%s must retain input Optional metadata", name) }
				}
			}

			materialized, materializeErr := joined.Materialize(NewEvaluationContext(), 0)
			if materializeErr != nil { t.Fatalf("materialize zero-row join: %v", materializeErr) }
			if materialized.RowCount() != 0 { t.Fatalf("rows=%d; want zero", materialized.RowCount()) }
			if len(materialized.Columns()) != len(columns) { t.Fatalf("materialized schema changed: %#v", materialized.Columns()) }
			for i := range columns {
				if materialized.Columns()[i].Name != columns[i].Name ||
					materialized.Columns()[i].TypeName != columns[i].TypeName ||
					materialized.Columns()[i].Optional != columns[i].Optional {
					t.Fatalf("materialization changed column %d: before=%#v after=%#v", i, columns[i], materialized.Columns()[i])
				}
			}
		})
	}

	if !left.Columns()[1].Optional || !right.Columns()[2].Optional {
		t.Fatal("JoinLazy mutated source Optional metadata")
	}
}

// P7-924: an empty side must not erase the populated side's rows or the
// declared schema; outer joins synthesize NULLs only for the absent side.
func TestJoinLazyPreservesSchemaAndRowsWhenExactlyOneInputIsEmpty(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	leftColumns := []TableColumn{
		{Name: "leftID", TypeName: number.String(), Type: &number},
		{Name: "leftValue", TypeName: textType.String(), Type: &textType},
	}
	rightColumns := []TableColumn{
		{Name: "rightID", TypeName: number.String(), Type: &number},
		{Name: "rightValue", TypeName: textType.String(), Type: &textType},
	}
	emptyLeft, err := NewTable(leftColumns, nil)
	if err != nil { t.Fatal(err) }
	emptyRight, err := NewTable(rightColumns, nil)
	if err != nil { t.Fatal(err) }
	leftPopulated, err := NewTable(leftColumns, []Value{
		mustRecord(t,
			RecordField{Name: "leftID", Value: NumberFromInt64(7)},
			RecordField{Name: "leftValue", Value: TextValue("left-row")},
		),
	})
	if err != nil { t.Fatal(err) }
	rightPopulated, err := NewTable(rightColumns, []Value{
		mustRecord(t,
			RecordField{Name: "rightID", Value: NumberFromInt64(9)},
			RecordField{Name: "rightValue", Value: TextValue("right-row")},
		),
	})
	if err != nil { t.Fatal(err) }

	cases := []struct {
		name string
		kind JoinKind
		leftEmpty, rightEmpty bool
		wantRows int
		wantLeftNull, wantRightNull bool
	}{
		{"empty left inner", JoinKindInner, true, false, 0, false, false},
		{"empty left left outer", JoinKindLeftOuter, true, false, 0, false, false},
		{"empty left right outer", JoinKindRightOuter, true, false, 1, true, false},
		{"empty left full outer", JoinKindFullOuter, true, false, 1, true, false},
		{"empty left left anti", JoinKindLeftAnti, true, false, 0, false, false},
		{"empty left right anti", JoinKindRightAnti, true, false, 1, false, false},
		{"empty right inner", JoinKindInner, false, true, 0, false, false},
		{"empty right left outer", JoinKindLeftOuter, false, true, 1, false, true},
		{"empty right right outer", JoinKindRightOuter, false, true, 0, false, false},
		{"empty right full outer", JoinKindFullOuter, false, true, 1, false, true},
		{"empty right left anti", JoinKindLeftAnti, false, true, 1, false, false},
		{"empty right right anti", JoinKindRightAnti, false, true, 0, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			left, right := leftPopulated, rightPopulated
			if tc.leftEmpty { left = emptyLeft }
			if tc.rightEmpty { right = emptyRight }
			joined, joinErr := left.JoinLazy(right, []string{"leftID"}, []string{"rightID"}, tc.kind)
			if joinErr != nil { t.Fatal(joinErr) }
			// Check the lazy Join cursor independently from Materialize. This
			// distinguishes a missing Join tail row from a downstream
			// materialization/ownership-handoff regression.
			iterator, iterateErr := joined.Iterate()
			if iterateErr != nil { t.Fatal(iterateErr) }
			streamRows := 0
			cleanupRetries := 0
			for {
				_, streamOK, streamErr := iterator.Next(NewEvaluationContext())
				if streamErr != nil {
					var cleanupOnly joinCleanupOnlyError
					if errors.As(streamErr, &cleanupOnly) || errors.Is(streamErr, ErrTableRetainedResourceCleanup) {
						// EOF cleanup may be deferred by a nested validating
						// iterator. The Join retains that child and requires a
						// separate Next demand to retry the exact cleanup owner.
						cleanupRetries++
						if cleanupRetries > 8 {
							_ = iterator.Close()
							t.Fatalf("stream Join EOF cleanup did not settle after %d retries: %v", cleanupRetries, streamErr)
						}
						continue
					}
					_ = iterator.Close()
					t.Fatalf("stream Join Next after %d rows: %v", streamRows, streamErr)
				}
				if !streamOK { break }
				streamRows++
				if streamRows > tc.wantRows {
					_ = iterator.Close()
					t.Fatalf("stream Join emitted more than %d rows", tc.wantRows)
				}
			}
			if closeErr := iterator.Close(); closeErr != nil {
				t.Fatalf("stream Join Close after %d rows: %v", streamRows, closeErr)
			}
			if streamRows != tc.wantRows {
				t.Fatalf("stream Join rows=%d; want %d", streamRows, tc.wantRows)
			}
			materialized, materializeErr := joined.Materialize(NewEvaluationContext(), 0)
			if materializeErr != nil { t.Fatal(materializeErr) }
			if materialized.RowCount() != tc.wantRows {
				t.Fatalf("rows=%d; want %d", materialized.RowCount(), tc.wantRows)
			}
			columns := materialized.Columns()
			wantColumnCount := len(leftColumns) + len(rightColumns)
			if tc.kind == JoinKindLeftAnti { wantColumnCount = len(leftColumns) }
			if tc.kind == JoinKindRightAnti { wantColumnCount = len(rightColumns) }
			if len(columns) != wantColumnCount { t.Fatalf("schema columns=%#v; want %d", columns, wantColumnCount) }

			leftNullable := tc.kind == JoinKindRightOuter || tc.kind == JoinKindFullOuter
			rightNullable := tc.kind == JoinKindLeftOuter || tc.kind == JoinKindFullOuter
			for _, name := range []string{"leftID", "leftValue", "rightID", "rightValue"} {
				index := tableColumnIndex(columns, name)
				if index < 0 { continue }
				column := columns[index]
				wantNullable := (name == "leftID" || name == "leftValue") && leftNullable ||
					(name == "rightID" || name == "rightValue") && rightNullable
				if column.Type == nil { t.Fatalf("%s lost structural type", name) }
				if got := column.Type.Kind == semantic.TypeNullable; got != wantNullable {
					t.Fatalf("%s nullable=%v; want %v (type %s)", name, got, wantNullable, column.Type.String())
				}
				if column.Optional { t.Fatalf("%s unexpectedly became Optional", name) }
			}

			if tc.wantRows == 0 { return }
			row := materialized.rows[0]
			checkField := func(name, wantText string, wantNull bool) {
				t.Helper()
				value, found := row.Field(name)
				if !found { t.Fatalf("missing %s", name) }
				if wantNull {
					if value.Kind() != KindNull { t.Fatalf("%s=%s; want NULL", name, value) }
					return
				}
				if value.Kind() == KindNull { t.Fatalf("%s unexpectedly NULL", name) }
				if got, ok := value.Text(); !ok || got != wantText {
					t.Fatalf("%s=%v; want text %q", name, value, wantText)
				}
			}
			if tc.kind != JoinKindRightAnti {
				if tc.leftEmpty { checkField("leftID", "", true) } else { checkField("leftValue", "left-row", false) }
			}
			if tc.kind != JoinKindLeftAnti {
				if tc.rightEmpty { checkField("rightID", "", true) } else { checkField("rightValue", "right-row", false) }
			}
		})
	}
}



// P10-3725: wrappers around Join must preserve committed right-tail output
// while Materialize is consuming the pipeline.
func TestJoinMaterializePreservesRightTailThroughProjection(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	left, err := NewTable([]TableColumn{
		{Name: "leftID", TypeName: number.String(), Type: &number},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	right, err := NewTable([]TableColumn{
		{Name: "rightID", TypeName: number.String(), Type: &number},
		{Name: "rightValue", TypeName: textType.String(), Type: &textType},
	}, []Value{
		mustRecord(t,
			RecordField{Name: "rightID", Value: NumberFromInt64(9)},
			RecordField{Name: "rightValue", Value: TextValue("right-row")},
		),
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, kind := range []JoinKind{JoinKindRightOuter, JoinKindFullOuter, JoinKindRightAnti} {
		t.Run(map[JoinKind]string{
			JoinKindRightOuter: "right_outer",
			JoinKindFullOuter:  "full_outer",
			JoinKindRightAnti:  "right_anti",
		}[kind], func(t *testing.T) {
			joined, joinErr := left.JoinLazy(right, []string{"leftID"}, []string{"rightID"}, kind)
			if joinErr != nil {
				t.Fatal(joinErr)
			}
			projected, projectErr := joined.SelectColumns([]string{"rightID", "rightValue"})
			if projectErr != nil {
				t.Fatal(projectErr)
			}
			materialized, materializeErr := projected.Materialize(NewEvaluationContext(), 0)
			if materializeErr != nil {
				t.Fatalf("materialize projected Join: %v", materializeErr)
			}
			if got := materialized.RowCount(); got != 1 {
				t.Fatalf("projected Join rows=%d; want 1", got)
			}
			row := materialized.rows[0]
			id, found := row.Field("rightID")
			if !found || id.Kind() != KindNumber {
				t.Fatalf("rightID=%v, found=%v; want number", id, found)
			}
			if got, ok := id.Number(); !ok || got.RatString() != "9" {
				t.Fatalf("rightID=%v; want 9", id)
			}
			value, found := row.Field("rightValue")
			if !found {
				t.Fatal("projected row is missing rightValue")
			}
			if got, ok := value.Text(); !ok || got != "right-row" {
				t.Fatalf("rightValue=%v; want right-row", value)
			}
		})
	}
}
