package runtime

import (
	"fmt"
	"testing"
)

func benchmarkJoinTables(b *testing.B, rows int, composite bool, duplicateEvery int) (*Table, *Table) {
	b.Helper()
	leftRows := make([]Value, rows)
	rightRows := make([]Value, rows)
	for i := 0; i < rows; i++ {
		key := int64(i)
		if duplicateEvery > 0 { key = int64(i % duplicateEvery) }
		var leftKey, rightKey Value
		if composite {
			leftKey = ListValue(NumberFromInt64(key), TextValue("region"))
			rightKey = ListValue(NumberFromInt64(key), TextValue("region"))
		} else {
			leftKey, rightKey = NumberFromInt64(key), NumberFromInt64(key)
		}
		leftRows[i], _ = RecordValue(RecordField{Name:"id", Value:leftKey}, RecordField{Name:"left_payload", Value:TextValue(fmt.Sprintf("L%d", i))})
		rightRows[i], _ = RecordValue(RecordField{Name:"key", Value:rightKey}, RecordField{Name:"right_payload", Value:TextValue(fmt.Sprintf("R%d", i))})
	}
	left, err := NewTable([]TableColumn{{Name:"id"}, {Name:"left_payload"}}, leftRows)
	if err != nil { b.Fatal(err) }
	right, err := NewTable([]TableColumn{{Name:"key"}, {Name:"right_payload"}}, rightRows)
	if err != nil { b.Fatal(err) }
	return left, right
}

func BenchmarkStreamingJoin(b *testing.B) {
	for _, scenario := range []struct{name string; composite bool; duplicateEvery int}{
		{"ScalarUnique", false, 0},
		{"ScalarHighDuplicate", false, 16},
		{"CompositeUniqueFallback", true, 0},
		{"CompositeHighDuplicateFallback", true, 16},
	} {
		b.Run(scenario.name, func(b *testing.B) {
			left, right := benchmarkJoinTables(b, 256, scenario.composite, scenario.duplicateEvery)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
				if err != nil { b.Fatal(err) }
				if _, err := joined.Materialize(NewEvaluationContext(), 0); err != nil { b.Fatal(err) }
			}
		})
	}
}
