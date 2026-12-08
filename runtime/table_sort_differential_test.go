package runtime

import (
	"strconv"
	"testing"
)

func TestTableSortByMatchesStableReferenceAcrossGeneratedInputs(t *testing.T) {
	const rowCount = 127
	rows := make([]Value, rowCount)
	type referenceRow struct { group, rank, original int64 }
	reference := make([]referenceRow, rowCount)
	// A fixed local generator keeps this property-style regression reproducible
	// without adding a dependency or coupling it to global random state.
	state := uint32(0x6d2b79f5)
	next := func() uint32 {
		state ^= state << 13
		state ^= state >> 17
		state ^= state << 5
		return state
	}
	for i := range rows {
		group := int64(next() % 7)
		rank := int64(next()%9) - 4
		reference[i] = referenceRow{group: group, rank: rank, original: int64(i)}
		rows[i] = mustRecord(t,
			RecordField{Name: "group", Value: NumberFromInt64(group)},
			RecordField{Name: "rank", Value: NumberFromInt64(rank)},
			RecordField{Name: "original", Value: NumberFromInt64(int64(i))},
		)
	}
	// Stable insertion sort is intentionally independent of the production
	// sorting implementation and provides a simple ordering oracle.
	for i := 1; i < len(reference); i++ {
		current := reference[i]
		j := i
		for j > 0 {
			previous := reference[j-1]
			before := current.group < previous.group ||
				(current.group == previous.group && current.rank > previous.rank)
			if !before { break }
			reference[j] = previous
			j--
		}
		reference[j] = current
	}
	table, err := NewTable([]TableColumn{{Name: "group"}, {Name: "rank"}, {Name: "original"}}, rows)
	if err != nil { t.Fatal(err) }
	result, err := table.SortBy(NewEvaluationContext(), []SortCriterion{
		{Column: "group"},
		{Column: "rank", Descending: true},
	}, Value{})
	if err != nil { t.Fatalf("SortBy: %v", err) }
	for i, want := range reference {
		got, found, fieldErr := result.rows[i].FieldWithContext("original", NewEvaluationContext())
		if fieldErr != nil || !found { t.Fatalf("row %d original lookup: found=%t err=%v", i, found, fieldErr) }
		actual, ok := got.Number()
		if !ok || !actual.IsInt() || actual.Num().Int64() != want.original {
			t.Fatalf("sorted row %d original=%v, want %d", i, got, want.original)
		}
	}
}

func BenchmarkTableSortByMaterializedRows(b *testing.B) {
	for _, rowCount := range []int{128, 1024, 8192} {
		b.Run(strconv.Itoa(rowCount), func(b *testing.B) {
			rows := make([]Value, rowCount)
			for i := range rows {
				row, err := RecordValue(
					RecordField{Name: "group", Value: NumberFromInt64(int64((i*37)%101))},
					RecordField{Name: "rank", Value: NumberFromInt64(int64((i*19)%67))},
				)
				if err != nil { b.Fatal(err) }
				rows[i] = row
			}
			table, err := NewTable([]TableColumn{{Name: "group"}, {Name: "rank"}}, rows)
			if err != nil { b.Fatal(err) }
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := table.SortBy(NewEvaluationContext(), []SortCriterion{{Column: "group"}, {Column: "rank", Descending: true}}, Value{}); err != nil { b.Fatal(err) }
			}
		})
	}
}
