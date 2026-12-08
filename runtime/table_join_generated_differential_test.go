package runtime

import (
	"strings"
	"testing"
)

func TestHashAndNestedLoopJoinDifferentialGeneratedCompositeKeys(t *testing.T) {
	makeRows := func(prefix, firstName, secondName, tagName string, count int, multiplier, offset int64) []Value {
		rows := make([]Value, 0, count)
		for i := 0; i < count; i++ {
			ordinal := int64(i)
			first := ListValue(NumberFromInt64((ordinal*multiplier+offset)%11), NullValue())
			second := ListValue(TextValue(string(rune('a'+(ordinal*3+offset)%5))), NumberFromInt64((ordinal+offset)%7))
			rows = append(rows, mustRecord(t,
				RecordField{Name: firstName, Value: first},
				RecordField{Name: secondName, Value: second},
				RecordField{Name: tagName, Value: TextValue(prefix + string(rune('A'+i)))}))
		}
		return rows
	}

	left, err := TableFromRecords(makeRows("L", "left_a", "left_b", "left_tag", 31, 3, 1))
	if err != nil { t.Fatal(err) }
	right, err := TableFromRecords(makeRows("R", "right_a", "right_b", "right_tag", 27, 5, 2))
	if err != nil { t.Fatal(err) }

	serialize := func(t *testing.T, table *Table) []string {
		t.Helper()
		rows := make([]string, 0, len(table.rows))
		for rowIndex, row := range table.rows {
			fields := make([]string, 0, len(table.columns))
			for _, column := range table.columns {
				value, found, fieldErr := row.FieldWithContext(column.Name, NewEvaluationContext())
				if fieldErr != nil { t.Fatalf("row %d field %q: %v", rowIndex, column.Name, fieldErr) }
				if !found { t.Fatalf("row %d missing field %q", rowIndex, column.Name) }
				fields = append(fields, column.Name+"="+value.String())
			}
			rows = append(rows, strings.Join(fields, "|"))
		}
		return rows
	}

	kinds := []JoinKind{JoinKindInner, JoinKindLeftOuter, JoinKindRightOuter, JoinKindFullOuter,
		JoinKindLeftAnti, JoinKindRightAnti, JoinKindLeftSemi, JoinKindRightSemi}
	for _, kind := range kinds {
		t.Run(joinKindName(kind), func(t *testing.T) {
			hash, err := left.joinLazyWithStrategy(right, []string{"left_a", "left_b"}, []string{"right_a", "right_b"}, kind, JoinStrategyHash)
			if err != nil { t.Fatal(err) }
			nested, err := left.joinLazyWithStrategy(right, []string{"left_a", "left_b"}, []string{"right_a", "right_b"}, kind, JoinStrategyNestedLoop)
			if err != nil { t.Fatal(err) }
			hashTable, err := hash.Materialize(NewEvaluationContext(), 0)
			if err != nil { t.Fatal(err) }
			nestedTable, err := nested.Materialize(NewEvaluationContext(), 0)
			if err != nil { t.Fatal(err) }
			hashRows, nestedRows := serialize(t, hashTable), serialize(t, nestedTable)
			if len(hashRows) != len(nestedRows) {
				t.Fatalf("row counts differ: hash=%d nested=%d", len(hashRows), len(nestedRows))
			}
			for i := range hashRows {
				if hashRows[i] != nestedRows[i] {
					t.Fatalf("row %d differs: hash=%q nested=%q", i, hashRows[i], nestedRows[i])
				}
			}
		})
	}
}
