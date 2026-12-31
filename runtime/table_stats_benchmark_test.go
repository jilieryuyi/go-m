package runtime

import (
	"fmt"
	"testing"
)

func benchmarkStatsTable(b *testing.B, rows int) *Table {
	b.Helper()
	values := make([]Value, rows)
	for i := range values {
		row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(int64(i))})
		if err != nil { b.Fatal(err) }
		values[i] = row
	}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{rows: values}, nil
	})
	if err != nil { b.Fatal(err) }
	return table
}

func BenchmarkTableExecutionStatsOverhead(b *testing.B) {
	for _, rows := range []int{128, 4096} {
		b.Run(fmt.Sprintf("Rows%d", rows), func(b *testing.B) {
			source := benchmarkStatsTable(b, rows)
			predicate := FunctionValue(&NativeFunction{
				Name: "KeepEven",
				Parameters: []NativeParameter{{Name: "row"}},
				Implementation: func(args []Value) (Value, error) {
					value, _, err := args[0].FieldWithContext("id", NewEvaluationContext())
					if err != nil { return Value{}, err }
					number, _ := value.Number()
					return LogicalValue(number.Num().Int64()%2 == 0), nil
				},
			})
			filtered, err := source.SelectRowsLazy(predicate)
			if err != nil { b.Fatal(err) }
			b.Run("WithoutStats", func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					iterator, err := filtered.Iterate()
					if err != nil { b.Fatal(err) }
					for { _, ok, err := iterator.Next(NewEvaluationContext()); if err != nil { b.Fatal(err) }; if !ok { break } }
					if err := iterator.Close(); err != nil { b.Fatal(err) }
				}
			})
			b.Run("WithStats", func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					iterator, _, err := filtered.IterateWithStats()
					if err != nil { b.Fatal(err) }
					for { _, ok, err := iterator.Next(NewEvaluationContext()); if err != nil { b.Fatal(err) }; if !ok { break } }
					if err := iterator.Close(); err != nil { b.Fatal(err) }
				}
			})
		})
	}
}
