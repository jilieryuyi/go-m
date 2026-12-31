package runtime

import (
	"fmt"
	"testing"
)

// BenchmarkWindowDistinctOrderings compares the two legal logical orderings.
// The result cardinality intentionally differs; the benchmark measures their
// actual work and must not be interpreted as an equivalence claim.
func BenchmarkWindowDistinctOrderings(b *testing.B) {
	for _, distribution := range []struct {
		name string
		rows int
		key func(int) int64
	}{
		{
			name: "duplicate-heavy",
			rows: 4096,
			key: func(i int) int64 { return int64(i % 64) },
		},
		{
			name: "mostly-unique",
			rows: 4096,
			key: func(i int) int64 { return int64(i) },
		},
	} {
		records := make([]Value, distribution.rows)
		for i := range records {
			record, err := RecordValue(RecordField{
				Name: "id", Value: NumberFromInt64(distribution.key(i)),
			})
			if err != nil { b.Fatal(err) }
			records[i] = record
		}
		source, err := TableFromRecords(records)
		if err != nil {
			b.Fatal(err)
		}
		b.Run(distribution.name+"/DistinctThenTake", func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				distinct, err := source.DistinctLazy()
				if err != nil { b.Fatal(err) }
				window, err := distinct.TakeRowsLazy(32)
				if err != nil { b.Fatal(err) }
				count, err := window.CountRows(NewEvaluationContext())
				if err != nil { b.Fatal(err) }
				if count > 32 { b.Fatalf("rows=%d", count) }
			}
		})
		b.Run(distribution.name+"/TakeThenDistinct", func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				window, err := source.TakeRowsLazy(32)
				if err != nil { b.Fatal(err) }
				distinct, err := window.DistinctLazy()
				if err != nil { b.Fatal(err) }
				count, err := distinct.CountRows(NewEvaluationContext())
				if err != nil { b.Fatal(err) }
				if count > 32 { b.Fatalf("rows=%d", count) }
			}
		})
	}
}

func BenchmarkWindowDistinctOffsetOrderings(b *testing.B) {
	records := make([]Value, 2048)
	for i := range records {
		record, err := RecordValue(RecordField{
			Name: "id", Value: NumberFromInt64(int64(i % 128)),
		})
		if err != nil { b.Fatal(err) }
		records[i] = record
	}
	source, err := TableFromRecords(records)
	if err != nil { b.Fatal(err) }
	for _, offset := range []int{0, 64, 512} {
		b.Run(fmt.Sprintf("offset=%d/DistinctThenSlice", offset), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				distinct, err := source.DistinctLazy()
				if err != nil { b.Fatal(err) }
				window, err := distinct.SliceRowsLazy(offset, 32)
				if err != nil { b.Fatal(err) }
				if _, err := window.CountRows(NewEvaluationContext()); err != nil { b.Fatal(err) }
			}
		})
		b.Run(fmt.Sprintf("offset=%d/SliceThenDistinct", offset), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				window, err := source.SliceRowsLazy(offset, 32)
				if err != nil { b.Fatal(err) }
				distinct, err := window.DistinctLazy()
				if err != nil { b.Fatal(err) }
				if _, err := distinct.CountRows(NewEvaluationContext()); err != nil { b.Fatal(err) }
			}
		})
	}
}
