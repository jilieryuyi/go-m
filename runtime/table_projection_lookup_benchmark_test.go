package runtime

import (
	"fmt"
	"testing"
)

func BenchmarkSelectColumnsLazyWideSparseSchema(b *testing.B) {
	const width = 2048
	const selected = 256
	columns := make([]TableColumn, width)
	names := make([]string, selected)
	for i := range columns {
		columns[i] = TableColumn{Name: fmt.Sprintf("column_%04d", i)}
	}
	for i := range names {
		// Deliberately sparse and non-contiguous to exercise name lookup.
		names[i] = fmt.Sprintf("column_%04d", i*7)
	}
	source, err := NewLazyTable(columns, func() (TableRowIterator, error) {
		return &sliceTableIterator{}, nil
	})
	if err != nil { b.Fatal(err) }

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := source.SelectColumnsLazy(names); err != nil {
			b.Fatal(err)
		}
	}
}
