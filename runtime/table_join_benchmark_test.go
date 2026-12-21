package runtime

import (
	"fmt"
	"testing"
)

func benchmarkJoinTables(b *testing.B, rows int, composite bool, duplicateEvery int, lowSelectivity bool) (*Table, *Table) {
	b.Helper()
	leftRows := make([]Value, rows)
	rightRows := make([]Value, rows)
	for i := 0; i < rows; i++ {
		key := int64(i)
		if duplicateEvery > 0 { key = int64(i % duplicateEvery) }
		rightValue := key
		if lowSelectivity { rightValue += int64(rows - 1) }
		var leftKey, rightKey Value
		if composite {
			leftKey = ListValue(NumberFromInt64(key), TextValue("region"))
			rightKey = ListValue(NumberFromInt64(rightValue), TextValue("region"))
		} else {
			leftKey, rightKey = NumberFromInt64(key), NumberFromInt64(rightValue)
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
	for _, scenario := range []struct{name string; composite bool; duplicateEvery int; lowSelectivity bool; rows int}{
		{"ScalarUnique", false, 0, false, 256},
		{"ScalarHighDuplicate", false, 16, false, 256},
		{"ScalarAllDuplicate", false, 1, false, 256},
		{"ScalarTwoKeys", false, 2, false, 256},
		{"CompositeUniqueFallback", true, 0, false, 256},
		{"CompositeHighDuplicateFallback", true, 16, false, 256},
		{"ScalarUnique4096", false, 0, false, 4096},
		{"ScalarHighDuplicate4096", false, 16, false, 4096},
		{"ScalarAllDuplicate4096", false, 1, false, 4096},
		{"CompositeUniqueFallback4096", true, 0, false, 4096},
		{"CompositeHighDuplicateFallback4096", true, 16, false, 4096},
		{"ScalarLowSelectivity", false, 0, true, 1024},
		{"ScalarLowSelectivity4096", false, 0, true, 4096},
		{"CompositeLowSelectivityFallback", true, 0, true, 256},
	} {
		b.Run(scenario.name, func(b *testing.B) {
			left, right := benchmarkJoinTables(b, scenario.rows, scenario.composite, scenario.duplicateEvery, scenario.lowSelectivity)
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


func BenchmarkStreamingRightSemiRepeatedProbeKeys(b *testing.B) {
	leftRows := make([]Value, 256)
	rightRows := make([]Value, 256)
	for i := 0; i < 256; i++ {
		leftRows[i], _ = RecordValue(RecordField{Name: "id", Value: NumberFromInt64(1)})
		rightRows[i], _ = RecordValue(RecordField{Name: "key", Value: NumberFromInt64(1)})
	}
	left, err := NewTable([]TableColumn{{Name: "id"}}, leftRows)
	if err != nil { b.Fatal(err) }
	right, err := NewTable([]TableColumn{{Name: "key"}}, rightRows)
	if err != nil { b.Fatal(err) }
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindRightSemi)
		if err != nil { b.Fatal(err) }
		if _, err := joined.Materialize(NewEvaluationContext(), 0); err != nil { b.Fatal(err) }
	}
}

func BenchmarkTableRowKeyExtraction(b *testing.B) {
	for _, scenario := range []struct {
		name string
		keys []string
		fields []RecordField
	}{
		{
			name: "SingleScalar",
			keys: []string{"id"},
			fields: []RecordField{{Name: "id", Value: NumberFromInt64(42)}},
		},
		{
			name: "FourScalar",
			keys: []string{"id", "region", "active", "note"},
			fields: []RecordField{
				{Name: "id", Value: NumberFromInt64(42)},
				{Name: "region", Value: TextValue("apac")},
				{Name: "active", Value: LogicalValue(true)},
				{Name: "note", Value: TextValue("quarterly")},
			},
		},
	} {
		b.Run(scenario.name, func(b *testing.B) {
			row, err := RecordValue(scenario.fields...)
			if err != nil { b.Fatal(err) }
			ctx := NewEvaluationContext()
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, ok, err := tableRowKey(row, scenario.keys, ctx); err != nil || !ok {
					b.Fatalf("tableRowKey = (ok=%t, err=%v)", ok, err)
				}
			}
		})
	}
}


func BenchmarkStreamingJoinCompositeFallbackRepeatedProbeKeys(b *testing.B) {
	const rows = 64
	makeKey := func() Value {
		items := make([]Value, 32)
		for i := range items {
			items[i] = NumberFromInt64(int64(i))
		}
		return ListValue(ListValue(items...), TextValue("apac"))
	}
	leftRows := make([]Value, rows)
	rightRows := make([]Value, rows)
	for i := 0; i < rows; i++ {
		leftRows[i], _ = RecordValue(RecordField{Name: "id", Value: makeKey()})
		rightRows[i], _ = RecordValue(RecordField{Name: "key", Value: makeKey()})
	}
	left, err := NewTable([]TableColumn{{Name: "id"}}, leftRows)
	if err != nil { b.Fatal(err) }
	right, err := NewTable([]TableColumn{{Name: "key"}}, rightRows)
	if err != nil { b.Fatal(err) }
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
		if err != nil { b.Fatal(err) }
		if _, err := joined.Materialize(NewEvaluationContext(), 0); err != nil { b.Fatal(err) }
	}
}


// BenchmarkCanonicalTableKeyArity measures the shared scalar key encoder at
// increasing key-vector widths. Values are prepared outside the timed loop.
func BenchmarkCanonicalTableKeyArity(b *testing.B) {
	for _, width := range []int{1, 2, 4, 8, 16, 32} {
		b.Run(fmt.Sprintf("Fields%d", width), func(b *testing.B) {
			values := make([]Value, width)
			for i := range values {
				values[i] = NumberFromInt64(int64(i))
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, ok, err := tableValuesKey(values); err != nil || !ok {
					b.Fatalf("tableValuesKey = (ok=%t, err=%v)", ok, err)
				}
			}
		})
	}
}
