package runtime

import (
	"errors"
	"testing"
)

func TestReverseRowsLazyDefersScanUntilConsumption(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}),
	}
	inner := &matchingRowsTestIterator{rows: rows}
	factoryCalls := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		factoryCalls++
		return inner, nil
	})
	if err != nil { t.Fatal(err) }
	result, err := source.ReverseRowsLazy()
	if err != nil { t.Fatal(err) }
	if factoryCalls != 0 { t.Fatalf("source opened during construction: %d", factoryCalls) }

	iterator, err := result.Iterate()
	if err != nil { t.Fatal(err) }
	if inner.index != 0 { t.Fatalf("source consumed before Next: %d", inner.index) }
	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("first reversed row: ok=%t err=%v", ok, err) }
	if inner.index != len(rows) { t.Fatalf("blocking reverse consumed %d rows; want %d", inner.index, len(rows)) }
	value, found, err := row.FieldWithContext("id", NewEvaluationContext())
	if err != nil || !found { t.Fatalf("id lookup: found=%t err=%v", found, err) }
	number, valid := value.Number()
	if !valid || number.RatString() != "3" { t.Fatalf("first reversed id = %v; want 3", value) }
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	if inner.closeCalls != 1 { t.Fatalf("close calls = %d; want 1", inner.closeCalls) }
}

func TestReverseRowsLazyPreservesSchemaAndPlan(t *testing.T) {
	source, err := NewTable(
		[]TableColumn{{Name: "id"}, {Name: "optional", Optional: true}},
		[]Value{mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})},
	)
	if err != nil { t.Fatal(err) }
	result, err := source.ReverseRowsLazy()
	if err != nil { t.Fatal(err) }
	if result.Plan().Operation != "ReverseRows" { t.Fatalf("plan operation = %q", result.Plan().Operation) }
	columns := result.Columns()
	if len(columns) != 2 || !columns[1].Optional { t.Fatalf("schema metadata lost: %#v", columns) }
}

func TestReverseRowsLazyBudgetsRetainedRowsAndRetriesWithFreshContext(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}),
	}
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{rows: rows}, nil
	})
	if err != nil { t.Fatal(err) }
	reversed, err := source.ReverseRowsLazy()
	if err != nil { t.Fatal(err) }
	iterator, err := reversed.iteratorFactory()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()

	tooSmall := NewEvaluationContextWithLimits(nil, 100, distinctFallbackEntryBytes*int64(len(rows))-1)
	if _, ok, err := iterator.Next(tooSmall); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("small-budget Next = (ok=%v, err=%v), want byte-limit error", ok, err)
	}
	wantPartial := distinctFallbackEntryBytes * int64(len(rows)-1)
	if got := tooSmall.BytesConsumed(); got != wantPartial {
		t.Fatalf("small context retained %d bytes, want %d for rows admitted before the rejected slot", got, wantPartial)
	}

	ctx := NewEvaluationContextWithLimits(nil, 100, distinctFallbackEntryBytes*int64(len(rows)))
	row, ok, err := iterator.Next(ctx)
	if err != nil || !ok { t.Fatalf("retry Next = (ok=%v, err=%v), want first reversed row", ok, err) }
	id, found, err := row.FieldWithContext("id", NewEvaluationContext())
	if err != nil || !found { t.Fatalf("id lookup: found=%v err=%v", found, err) }
	if got, _ := id.Number(); got.RatString() != "3" { t.Fatalf("first reversed id = %v, want 3", id) }
	if got := tooSmall.BytesConsumed(); got != 0 {
		t.Fatalf("old context retained %d bytes after ownership transfer, want 0", got)
	}
	if got := ctx.BytesConsumed(); got != distinctFallbackEntryBytes*int64(len(rows)) {
		t.Fatalf("retained reverse buffer bytes = %d, want %d", got, distinctFallbackEntryBytes*int64(len(rows)))
	}
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after explicit Close = %d, want 0", got)
	}
}
