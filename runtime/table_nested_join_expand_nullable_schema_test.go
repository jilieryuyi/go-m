package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestNestedJoinExpandPreservesNullableAndOptionalSchemaAcrossJoinKinds(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	nullableNumber := semantic.NullableType(number)
	nullableText := semantic.NullableType(textType)

	left, err := NewTable([]TableColumn{
		{Name: "id", TypeName: nullableNumber.String(), Type: &nullableNumber, Optional: true},
		{Name: "leftPayload", TypeName: nullableText.String(), Type: &nullableText, Optional: true},
	}, []Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(1)},
			RecordField{Name: "leftPayload", Value: TextValue("left")},
		),
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := NewTable([]TableColumn{
		{Name: "key", TypeName: nullableNumber.String(), Type: &nullableNumber, Optional: true},
		{Name: "rightPayload", TypeName: nullableText.String(), Type: &nullableText, Optional: true},
	}, []Value{
		mustRecord(t,
			RecordField{Name: "key", Value: NumberFromInt64(2)},
			RecordField{Name: "rightPayload", Value: TextValue("right")},
		),
	})
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		kind JoinKind
		leftSynthesized bool
		wantOuterRows int
		wantRows int
	}{
		{name: "inner", kind: JoinKindInner},
		{name: "left outer", kind: JoinKindLeftOuter, wantOuterRows: 1},
		{name: "right outer", kind: JoinKindRightOuter, leftSynthesized: true, wantOuterRows: 1, wantRows: 1},
		{name: "full outer", kind: JoinKindFullOuter, leftSynthesized: true, wantOuterRows: 2, wantRows: 1},
		{name: "left anti", kind: JoinKindLeftAnti, wantOuterRows: 1},
		{name: "right anti", kind: JoinKindRightAnti, leftSynthesized: true, wantOuterRows: 1, wantRows: 1},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			joined, joinErr := left.NestedJoin(NewEvaluationContext(), right,
				[]string{"id"}, []string{"key"}, "matches", test.kind)
			if joinErr != nil {
				t.Fatal(joinErr)
			}
			// NestedJoin is eager; assert its right-only row before expansion
			// so a failure can be attributed to NestedJoin or Expand precisely.
			if joined.RowCount() != test.wantOuterRows {
				t.Fatalf("nested join outer row count = %d, want %d", joined.RowCount(), test.wantOuterRows)
			}
			readNestedRowCount := func(rowIndex int) int {
				t.Helper()
				nestedValue, found, fieldErr := joined.rows[rowIndex].FieldWithContext("matches", NewEvaluationContext())
				if fieldErr != nil { t.Fatalf("read nested join payload at row %d: %v", rowIndex, fieldErr) }
				if !found { t.Fatalf("nested join output row %d is missing matches field", rowIndex) }
				nestedTable, ok := nestedValue.Table()
				if !ok { t.Fatalf("matches at row %d has kind %v, want table", rowIndex, nestedValue.Kind()) }
				if nestedTable == nil { t.Fatalf("matches at row %d contains nil table", rowIndex) }
				return nestedTable.RowCount()
			}
			assertNestedPayload := func(rowIndex int, field, want string) {
				t.Helper()
				nestedValue, found, fieldErr := joined.rows[rowIndex].FieldWithContext("matches", NewEvaluationContext())
				if fieldErr != nil { t.Fatalf("read nested join payload at row %d: %v", rowIndex, fieldErr) }
				if !found { t.Fatalf("nested join output row %d is missing matches field", rowIndex) }
				nestedTable, ok := nestedValue.Table()
				if !ok || nestedTable == nil { t.Fatalf("matches at row %d is not a valid table", rowIndex) }
				if nestedTable.RowCount() != 1 { t.Fatalf("matches at row %d has %d rows, want one", rowIndex, nestedTable.RowCount()) }
				value, valueFound, valueErr := nestedTable.rows[0].FieldWithContext(field, NewEvaluationContext())
				if valueErr != nil || !valueFound { t.Fatalf("nested field %q at row %d: value=%v found=%v err=%v", field, rowIndex, value, valueFound, valueErr) }
				if got, textOK := value.Text(); !textOK || got != want {
					t.Fatalf("nested field %q at row %d = %v, want %q", field, rowIndex, value, want)
				}
			}
			assertOuterFieldKind := func(rowIndex int, name string, want Kind) {
				t.Helper()
				value, found, fieldErr := joined.rows[rowIndex].FieldWithContext(name, NewEvaluationContext())
				if fieldErr != nil { t.Fatalf("read outer field %q at row %d: %v", name, rowIndex, fieldErr) }
				if !found { t.Fatalf("outer row %d is missing field %q", rowIndex, name) }
				if got := value.Kind(); got != want {
					t.Fatalf("outer field %q at row %d has kind %v, want %v", name, rowIndex, got, want)
				}
			}
			switch test.kind {
			case JoinKindLeftOuter, JoinKindLeftAnti:
				// An unmatched left row remains in the outer table, while its
				// nested right table is empty. Expand consequently emits no row.
				assertOuterFieldKind(0, "id", KindNumber)
				if got := readNestedRowCount(0); got != 0 {
					t.Fatalf("unmatched-left nested table row count = %d, want 0", got)
				}
			case JoinKindFullOuter:
				// FullOuter preserves the unmatched left row first, then adds
				// the right-only row with one nested right record.
				if got := readNestedRowCount(0); got != 0 {
					t.Fatalf("full-outer unmatched-left nested table row count = %d, want 0", got)
				}
				if got := readNestedRowCount(joined.RowCount()-1); got != 1 {
					t.Fatalf("full-outer right-only nested table row count = %d, want 1", got)
				}
				assertOuterFieldKind(joined.RowCount()-1, "id", KindNull)
				assertOuterFieldKind(joined.RowCount()-1, "leftPayload", KindNull)
				assertNestedPayload(joined.RowCount()-1, "rightPayload", "right")
			case JoinKindRightOuter, JoinKindRightAnti:
				if got := readNestedRowCount(joined.RowCount()-1); got != 1 {
					t.Fatalf("right-only nested table row count = %d, want 1", got)
				}
				assertOuterFieldKind(joined.RowCount()-1, "id", KindNull)
				assertOuterFieldKind(joined.RowCount()-1, "leftPayload", KindNull)
				if test.kind == JoinKindRightOuter {
					assertNestedPayload(joined.RowCount()-1, "rightPayload", "right")
				}
			}
			// Inspect the lazy expansion cursor separately from the eager
			// wrapper, which materializes it. This identifies whether rows are
			// lost by the expansion iterator or by its materialization boundary.
			expandContext := NewEvaluationContext()
			lazyValue, lazyErr := tableExpandTableColumn([]Value{
				TableValue(joined),
				TextValue("matches"),
				ListValue(TextValue("rightPayload")),
				ListValue(TextValue("rightPayload")),
			}, expandContext)
			if lazyErr != nil { t.Fatalf("create lazy expansion: %v", lazyErr) }
			lazyExpanded, ok := lazyValue.Table()
			if !ok || lazyExpanded == nil { t.Fatal("lazy expansion did not return a table") }
			expandIterator, iterateErr := lazyExpanded.Iterate()
			if iterateErr != nil { t.Fatalf("open lazy expansion: %v", iterateErr) }
			lazyRows := 0
			for {
				_, rowOK, nextErr := expandIterator.Next(NewEvaluationContext())
				if nextErr != nil {
					_ = expandIterator.Close()
					t.Fatalf("lazy expansion Next after %d rows: %v", lazyRows, nextErr)
				}
				if !rowOK { break }
				lazyRows++
				if lazyRows > test.wantRows {
					_ = expandIterator.Close()
					t.Fatalf("lazy expansion emitted more than %d rows", test.wantRows)
				}
			}
			if closeErr := expandIterator.Close(); closeErr != nil {
				t.Fatalf("lazy expansion Close: %v", closeErr)
			}
			if lazyRows != test.wantRows {
				t.Fatalf("lazy expansion rows = %d, want %d", lazyRows, test.wantRows)
			}

			expanded, expandErr := joined.ExpandTableColumn(NewEvaluationContext(),
				"matches", []string{"rightPayload"}, []string{"rightPayload"})
			if expandErr != nil {
				t.Fatal(expandErr)
			}
			columns := expanded.Columns()
			if len(columns) != 3 {
				t.Fatalf("expanded schema has %d columns: %#v", len(columns), columns)
			}
			if columns[0].Name != "id" || columns[1].Name != "leftPayload" || columns[2].Name != "rightPayload" {
				t.Fatalf("expanded column order = %#v", columns)
			}
			for i, column := range columns[:2] {
				wantType := nullableNumber.String()
				if i == 1 {
					wantType = nullableText.String()
				}
				if column.Type == nil || column.Type.String() != wantType {
					t.Fatalf("left payload type = %#v", column.Type)
				}
				if column.Optional == test.leftSynthesized {
					t.Fatalf("left column %q Optional=%v, want %v", column.Name, column.Optional, !test.leftSynthesized)
				}
			}
			rightColumn := columns[2]
			if rightColumn.Type == nil || rightColumn.Type.String() != nullableText.String() || !rightColumn.Optional {
				t.Fatalf("expanded right payload metadata = %#v; want nullable text + optional", rightColumn)
			}
			if expanded.RowCount() != test.wantRows {
				t.Fatalf("expanded row count = %d, want %d", expanded.RowCount(), test.wantRows)
			}
		})
	}
}
