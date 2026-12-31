package runtime

import "testing"

func benchmarkTableRows(b *testing.B, count int) (*Table, Value) {
	b.Helper()
	rows := make([]Value, count)
	for i := range rows {
		row, err := RecordValue(
			RecordField{Name: "id", Value: NumberFromInt64(int64(i % 128))},
			RecordField{Name: "payload", Value: TextValue("row-payload")},
		)
		if err != nil {
			b.Fatal(err)
		}
		rows[i] = row
	}
	table, err := NewTable([]TableColumn{{Name: "id"}, {Name: "payload"}}, rows)
	if err != nil {
		b.Fatal(err)
	}
	predicate := FunctionValue(&NativeFunction{
		Name:       "KeepPositiveID",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func(args []Value) (Value, error) {
			value, found := args[0].Field("id")
			if !found {
				return Value{}, ErrTypeMismatch
			}
			number, ok := value.Number()
			if !ok {
				return Value{}, ErrTypeMismatch
			}
			return LogicalValue(number.Sign() > 0), nil
		},
	})
	return table, predicate
}

// These benchmarks establish repeatable baselines for the current lazy
// composition paths. They intentionally benchmark full consumption as well as
// construction so the result includes iterator setup, callbacks and dedup state.
func BenchmarkTableFilterProjectDistinct(b *testing.B) {
	source, predicate := benchmarkTableRows(b, 4096)
	filtered, err := source.SelectRowsLazy(predicate)
	if err != nil {
		b.Fatal(err)
	}
	projected, err := filtered.SelectColumnsLazy([]string{"id"})
	if err != nil {
		b.Fatal(err)
	}
	distinct, err := projected.DistinctLazy()
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := distinct.Materialize(NewEvaluationContext(), 0); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkTableProjectFilterDistinct(b *testing.B) {
	source, predicate := benchmarkTableRows(b, 4096)
	projected, err := source.SelectColumnsLazy([]string{"id"})
	if err != nil {
		b.Fatal(err)
	}
	filtered, err := projected.SelectRowsLazy(predicate)
	if err != nil {
		b.Fatal(err)
	}
	distinct, err := filtered.DistinctLazy()
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := distinct.Materialize(NewEvaluationContext(), 0); err != nil {
			b.Fatal(err)
		}
	}
}
