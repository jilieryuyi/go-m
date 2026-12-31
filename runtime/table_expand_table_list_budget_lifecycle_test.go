package runtime

import (
	"errors"
	"testing"
)

// P10-3276 complements the composed expansion retry tests with a shared
// EvaluationContext ledger assertion across transient list production, all
// emitted items, EOF, and explicit Close. EOF must release cursor and working-
// set reservations while preserving the caller-owned charges for published rows.
func TestNestedExpandTableThenListReleasesSharedBudgetAtEOF(t *testing.T) {
	listCalls := 0
	dynamicItems := Value{kind: KindList, listGenerator: &listGeneratorData{
		next: func(_ *EvaluationContext, index int64) (Value, bool, error) {
			listCalls++
			if listCalls == 1 {
				return Value{}, false, ErrEvaluationByteLimit
			}
			switch index {
			case 0:
				return TextValue("alpha"), true, nil
			case 1:
				return TextValue("beta"), true, nil
			default:
				return Value{}, false, ErrListIndexOutOfRange
			}
		},
	}}
	nestedRow := mustRecord(t, RecordField{Name: "items", Value: dynamicItems})
	nestedSource := &expandCountingIterator{rows: []Value{nestedRow}}
	nestedTable, err := NewLazyTable([]TableColumn{{Name: "items"}}, func() (TableRowIterator, error) {
		return nestedSource, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	outerRow := mustRecord(t,
		RecordField{Name: "id", Value: NumberFromInt64(17)},
		RecordField{Name: "nested", Value: TableValue(nestedTable)},
	)
	outerSource := &expandCountingIterator{rows: []Value{outerRow}}
	outerTable, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "nested"}}, func() (TableRowIterator, error) {
		return outerSource, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	tableExpandedValue, err := tableExpandTableColumn([]Value{
		TableValue(outerTable), TextValue("nested"), ListValue(TextValue("items")),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	tableExpanded, ok := tableExpandedValue.Table()
	if !ok {
		t.Fatal("ExpandTableColumn did not return a table")
	}
	listExpandedValue, err := tableExpandListColumn([]Value{
		TableValue(tableExpanded), TextValue("items"),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	listExpanded, ok := listExpandedValue.Table()
	if !ok {
		t.Fatal("ExpandListColumn did not return a table")
	}
	iterator, err := listExpanded.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = iterator.Close() }()

	ctx := NewEvaluationContextWithLimits(nil, 100, 4096)
	if _, hasRow, nextErr := iterator.Next(ctx); hasRow || !errors.Is(nextErr, ErrEvaluationByteLimit) {
		t.Fatalf("first Next=(ok=%t, err=%v), want retryable list production failure", hasRow, nextErr)
	}

	var got []string
	for {
		row, hasRow, nextErr := iterator.Next(ctx)
		if nextErr != nil {
			t.Fatalf("Next: %v", nextErr)
		}
		if !hasRow {
			break
		}
		got = append(got, row.String())
	}
	want := []string{`[id = 17, items = "alpha"]`, `[id = 17, items = "beta"]`}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("expanded rows=%v, want %v", got, want)
	}
	if listCalls != 4 {
		t.Fatalf("list producer calls=%d, want 4 (transient failure, two items, EOF)", listCalls)
	}
	// Each published two-column output row retains the table conversion
	// estimate (64 bytes of row overhead plus 24 bytes per field). Those
	// caller-owned charges survive EOF and Close; only iterator/cursor
	// reservations must be reclaimed.
	const emittedRowBytes int64 = 64 + 2*24
	publishedRows := len(got)
	wantPublishedBytes := int64(publishedRows) * emittedRowBytes
	if consumed := ctx.BytesConsumed(); consumed != wantPublishedBytes {
		t.Fatalf("bytes after composed expansion EOF=%d, want only %d bytes for %d published rows", consumed, wantPublishedBytes, publishedRows)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("Close after EOF: %v", err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("repeated Close after EOF: %v", err)
	}
	if nestedSource.closeCalls != 1 || outerSource.closeCalls != 1 {
		t.Fatalf("nested/outer source closes=%d/%d, want exactly once", nestedSource.closeCalls, outerSource.closeCalls)
	}
	if got := ctx.BytesConsumed(); got != wantPublishedBytes {
		t.Fatalf("bytes after explicit Close=%d, want caller-owned output charge %d", got, wantPublishedBytes)
	}
}
