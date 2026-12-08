package runtime

import (
	"fmt"
	"strings"
	"testing"
)

// Mixed hashable and composite-fallback keys exercise the boundary where a
// single build index contains both ordinary buckets and structurally compared
// candidates. Every join kind must preserve the same rows and order regardless
// of the selected physical algorithm.
func TestHashAndNestedLoopJoinDifferentialMixedKeyRepresentations(t *testing.T) {
	leftRows := []Value{
		mustRecord(t, RecordField{Name:"a",Value:NumberFromInt64(1)}, RecordField{Name:"b",Value:TextValue("east")}, RecordField{Name:"left_tag",Value:TextValue("L0")}),
		mustRecord(t, RecordField{Name:"a",Value:NumberFromInt64(2)}, RecordField{Name:"b",Value:ListValue(NumberFromInt64(1))}, RecordField{Name:"left_tag",Value:TextValue("L1")}),
		mustRecord(t, RecordField{Name:"a",Value:NumberFromInt64(1)}, RecordField{Name:"b",Value:TextValue("east")}, RecordField{Name:"left_tag",Value:TextValue("L2")}),
		mustRecord(t, RecordField{Name:"a",Value:NumberFromInt64(3)}, RecordField{Name:"b",Value:ListValue(NumberFromInt64(2))}, RecordField{Name:"left_tag",Value:TextValue("L3")}),
		mustRecord(t, RecordField{Name:"a",Value:NullValue()}, RecordField{Name:"b",Value:TextValue("west")}, RecordField{Name:"left_tag",Value:TextValue("L4")}),
		mustRecord(t, RecordField{Name:"a",Value:NumberFromInt64(4)}, RecordField{Name:"b",Value:ListValue(NumberFromInt64(3))}, RecordField{Name:"left_tag",Value:TextValue("L5")}),
		mustRecord(t, RecordField{Name:"a",Value:NumberFromInt64(2)}, RecordField{Name:"b",Value:ListValue(NumberFromInt64(1))}, RecordField{Name:"left_tag",Value:TextValue("L6")}),
	}
	rightRows := []Value{
		mustRecord(t, RecordField{Name:"x",Value:NumberFromInt64(1)}, RecordField{Name:"y",Value:TextValue("east")}, RecordField{Name:"right_tag",Value:TextValue("R0")}),
		mustRecord(t, RecordField{Name:"x",Value:NumberFromInt64(2)}, RecordField{Name:"y",Value:ListValue(NumberFromInt64(1))}, RecordField{Name:"right_tag",Value:TextValue("R1")}),
		mustRecord(t, RecordField{Name:"x",Value:NumberFromInt64(2)}, RecordField{Name:"y",Value:ListValue(NumberFromInt64(1))}, RecordField{Name:"right_tag",Value:TextValue("R2")}),
		mustRecord(t, RecordField{Name:"x",Value:NumberFromInt64(5)}, RecordField{Name:"y",Value:ListValue(NumberFromInt64(2))}, RecordField{Name:"right_tag",Value:TextValue("R3")}),
		mustRecord(t, RecordField{Name:"x",Value:NullValue()}, RecordField{Name:"y",Value:TextValue("west")}, RecordField{Name:"right_tag",Value:TextValue("R4")}),
		mustRecord(t, RecordField{Name:"x",Value:NumberFromInt64(3)}, RecordField{Name:"y",Value:ListValue(NumberFromInt64(8))}, RecordField{Name:"right_tag",Value:TextValue("R5")}),
		mustRecord(t, RecordField{Name:"x",Value:NumberFromInt64(1)}, RecordField{Name:"y",Value:TextValue("west")}, RecordField{Name:"right_tag",Value:TextValue("R6")}),
	}
	left, err := TableFromRecords(leftRows)
	if err != nil { t.Fatal(err) }
	right, err := TableFromRecords(rightRows)
	if err != nil { t.Fatal(err) }

	serialize := func(table *Table) ([]string, error) {
		rows := make([]string, 0, len(table.rows))
		for rowIndex, row := range table.rows {
			fields := make([]string, 0, len(table.columns))
			for _, column := range table.columns {
				value, found, fieldErr := row.FieldWithContext(column.Name, NewEvaluationContext())
				if fieldErr != nil { return nil, fmt.Errorf("row %d field %q: %w", rowIndex, column.Name, fieldErr) }
				if !found { return nil, fmt.Errorf("row %d missing field %q", rowIndex, column.Name) }
				fields = append(fields, column.Name+"="+value.String())
			}
			rows = append(rows, strings.Join(fields, "|"))
		}
		return rows, nil
	}

	kinds := []JoinKind{JoinKindInner, JoinKindLeftOuter, JoinKindRightOuter, JoinKindFullOuter,
		JoinKindLeftAnti, JoinKindRightAnti, JoinKindLeftSemi, JoinKindRightSemi}
	for _, kind := range kinds {
		t.Run(joinKindName(kind), func(t *testing.T) {
			hash, err := left.joinLazyWithStrategy(right, []string{"a","b"}, []string{"x","y"}, kind, JoinStrategyHash)
			if err != nil { t.Fatal(err) }
			nested, err := left.joinLazyWithStrategy(right, []string{"a","b"}, []string{"x","y"}, kind, JoinStrategyNestedLoop)
			if err != nil { t.Fatal(err) }
			hashTable, err := hash.Materialize(NewEvaluationContext(), 0)
			if err != nil { t.Fatal(err) }
			nestedTable, err := nested.Materialize(NewEvaluationContext(), 0)
			if err != nil { t.Fatal(err) }
			hashRows, err := serialize(hashTable)
			if err != nil { t.Fatal(err) }
			nestedRows, err := serialize(nestedTable)
			if err != nil { t.Fatal(err) }
			if len(hashRows) != len(nestedRows) {
				t.Fatalf("row counts differ: hash=%d nested-loop=%d", len(hashRows), len(nestedRows))
			}
			for i := range hashRows {
				if hashRows[i] != nestedRows[i] {
					t.Fatalf("row %d differs: hash=%q nested-loop=%q", i, hashRows[i], nestedRows[i])
				}
			}
		})
	}
}
