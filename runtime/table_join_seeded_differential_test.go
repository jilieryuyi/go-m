package runtime

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
)

// This deterministic property-style matrix varies key shape, duplicate
// frequency, null placement, and input cardinality. It is intentionally
// reproducible: a failing seed can be copied directly into a focused test.
func TestHashAndNestedLoopJoinDifferentialSeededKeyMatrix(t *testing.T) {
	keyValue := func(r *rand.Rand) Value {
		switch r.Intn(5) {
		case 0:
			return NumberFromInt64(int64(r.Intn(5)))
		case 1:
			return TextValue([]string{"alpha", "beta", "gamma"}[r.Intn(3)])
		case 2:
			return NullValue()
		case 3:
			return ListValue(NumberFromInt64(int64(r.Intn(4))), NullValue())
		default:
			return ListValue(TextValue([]string{"x", "y"}[r.Intn(2)]), NumberFromInt64(int64(r.Intn(3))))
		}
	}
	makeTable := func(t *testing.T, seed int64, prefix, first, second, tag string, count int) *Table {
		t.Helper()
		r := rand.New(rand.NewSource(seed))
		rows := make([]Value, 0, count)
		for i := 0; i < count; i++ {
			rows = append(rows, mustRecord(t,
				RecordField{Name:first, Value:keyValue(r)},
				RecordField{Name:second, Value:keyValue(r)},
				RecordField{Name:tag, Value:TextValue(fmt.Sprintf("%s-%02d", prefix, i))},
			))
		}
		table, err := TableFromRecords(rows)
		if err != nil { t.Fatal(err) }
		return table
	}
	serialize := func(t *testing.T, table *Table) []string {
		t.Helper()
		rows := make([]string, 0, len(table.rows))
		for rowIndex, row := range table.rows {
			fields := make([]string, 0, len(table.columns))
			for _, column := range table.columns {
				value, found, err := row.FieldWithContext(column.Name, NewEvaluationContext())
				if err != nil { t.Fatalf("row %d field %q: %v", rowIndex, column.Name, err) }
				if !found { t.Fatalf("row %d missing field %q", rowIndex, column.Name) }
				fields = append(fields, column.Name+"="+value.String())
			}
			rows = append(rows, strings.Join(fields, "|"))
		}
		return rows
	}

	kinds := []JoinKind{JoinKindInner, JoinKindLeftOuter, JoinKindRightOuter, JoinKindFullOuter,
		JoinKindLeftAnti, JoinKindRightAnti, JoinKindLeftSemi, JoinKindRightSemi}
	for seed := int64(1); seed <= 12; seed++ {
		t.Run(fmt.Sprintf("seed-%02d", seed), func(t *testing.T) {
			left := makeTable(t, seed*101, "L", "lk1", "lk2", "left_tag", 5+int(seed%13))
			right := makeTable(t, seed*211, "R", "rk1", "rk2", "right_tag", 4+int(seed%11))
			for _, kind := range kinds {
				t.Run(joinKindName(kind), func(t *testing.T) {
					hash, err := left.joinLazyWithStrategy(right, []string{"lk1", "lk2"}, []string{"rk1", "rk2"}, kind, JoinStrategyHash)
					if err != nil { t.Fatal(err) }
					nested, err := left.joinLazyWithStrategy(right, []string{"lk1", "lk2"}, []string{"rk1", "rk2"}, kind, JoinStrategyNestedLoop)
					if err != nil { t.Fatal(err) }
					hashTable, err := hash.Materialize(NewEvaluationContext(), 0)
					if err != nil { t.Fatal(err) }
					nestedTable, err := nested.Materialize(NewEvaluationContext(), 0)
					if err != nil { t.Fatal(err) }
					hashRows, nestedRows := serialize(t, hashTable), serialize(t, nestedTable)
					if len(hashRows) != len(nestedRows) {
						t.Fatalf("seed=%d kind=%s row counts differ: hash=%d nested=%d", seed, joinKindName(kind), len(hashRows), len(nestedRows))
					}
					for i := range hashRows {
						if hashRows[i] != nestedRows[i] {
							t.Fatalf("seed=%d kind=%s row %d differs: hash=%q nested=%q", seed, joinKindName(kind), i, hashRows[i], nestedRows[i])
						}
					}
				})
			}
		})
	}
}
