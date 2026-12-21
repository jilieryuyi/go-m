package runtime

import (
	"fmt"
	"testing"
)

type benchmarkGroupCountAccumulator struct{ count int64 }

func (a *benchmarkGroupCountAccumulator) Add(Value, *EvaluationContext) error {
	a.count++
	return nil
}

func (a *benchmarkGroupCountAccumulator) Result(*EvaluationContext) (Value, error) {
	return NumberFromInt64(a.count), nil
}

func benchmarkGroupIncrementalTable(b *testing.B, rows, duplicateEvery int, composite bool) *Table {
	b.Helper()
	values := make([]Value, rows)
	for i := range values {
		key := int64(i)
		if duplicateEvery > 0 {
			key = int64(i % duplicateEvery)
		}
		var keyValue Value
		if composite {
			keyValue = ListValue(NumberFromInt64(key), TextValue("apac"))
		} else {
			keyValue = NumberFromInt64(key)
		}
		row, err := RecordValue(
			RecordField{Name: "key", Value: keyValue},
			RecordField{Name: "payload", Value: TextValue(fmt.Sprintf("row-%d", i))},
		)
		if err != nil { b.Fatal(err) }
		values[i] = row
	}
	table, err := NewTable([]TableColumn{{Name: "key"}, {Name: "payload"}}, values)
	if err != nil { b.Fatal(err) }
	return table
}

// BenchmarkTableGroupIncremental separates key-cardinality and key-shape costs.
// Composite cases exercise semantic-equality fallback rather than scalar hashing.
func BenchmarkTableGroupIncremental(b *testing.B) {
	for _, scenario := range []struct {
		name string
		rows int
		duplicateEvery int
		composite bool
	}{
		{name: "ScalarUnique256", rows: 256},
		{name: "ScalarHighDuplicate256", rows: 256, duplicateEvery: 16},
		{name: "ScalarAllDuplicate256", rows: 256, duplicateEvery: 1},
		{name: "ScalarUnique4096", rows: 4096},
		{name: "CompositeUnique256", rows: 256, composite: true},
		{name: "CompositeHighDuplicate256", rows: 256, duplicateEvery: 16, composite: true},
	} {
		b.Run(scenario.name, func(b *testing.B) {
			table := benchmarkGroupIncrementalTable(b, scenario.rows, scenario.duplicateEvery, scenario.composite)
			aggregations := []IncrementalTableAggregation{{
				Name: "count",
				NewAccumulator: func() TableAccumulator { return &benchmarkGroupCountAccumulator{} },
			}}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := table.GroupIncremental(NewEvaluationContext(), []string{"key"}, aggregations, GroupKindGlobal); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
