package runtime

import (
	"errors"
	"strconv"
	"testing"
)

func TestTableDistinctUsesCallerRowBudgetForOutput(t *testing.T) {
	table, err := NewTable([]TableColumn{{Name: "key"}}, []Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)}),
	})
	if err != nil { t.Fatal(err) }

	ctx := NewEvaluationContextWithLimits(nil, 1, 1<<20)
	_, err = table.Distinct(ctx)
	if !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("Distinct error = %v, want caller row-budget limit", err)
	}
}

func TestTableDistinctPreservesFirstSeenOrder(t *testing.T) {
	table, err := NewTable([]TableColumn{{Name: "key"}}, []Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)}),
	})
	if err != nil { t.Fatal(err) }
	result, err := table.Distinct(NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	rows := result.Rows()
	if len(rows) != 2 { t.Fatalf("Distinct rows = %d, want 2", len(rows)) }
	first, _, err := rows[0].FieldWithContext("key", NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	second, _, err := rows[1].FieldWithContext("key", NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	if first.String() != "2" || second.String() != "1" {
		t.Fatalf("Distinct order = [%s, %s], want [2, 1]", first, second)
	}
}


func TestTableDistinctRollsBackTemporaryWorkingSetAndCanRetry(t *testing.T) {
	keyCalls := 0
	row := lazyRecordValue([]LazyRecordField{
		{Name: "key", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			keyCalls++
			if keyCalls == 1 { return Value{}, ErrEvaluationByteLimit }
			return NumberFromInt64(7), nil
		})},
	})
	source := &Table{columns: []TableColumn{{Name: "key"}}, rows: []Value{row}}
	ctx := NewEvaluationContextWithLimits(nil, 100, 4096)

	if _, err := source.Distinct(ctx); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first Distinct error = %v; want transient key error", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after failed Distinct = %d; want 0 temporary bytes", got)
	}

	result, err := source.Distinct(ctx)
	if err != nil { t.Fatalf("same-context Distinct retry: %v", err) }
	if result.RowCount() != 1 { t.Fatalf("Distinct rows = %d; want 1", result.RowCount()) }
	if keyCalls != 2 { t.Fatalf("lazy key evaluations = %d; want 2", keyCalls) }
}

func TestTableDistinctReleasesTemporaryInputSnapshotAfterSuccess(t *testing.T) {
	source := newBlockingOperatorLazyTable(t)
	ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	result, err := source.Distinct(ctx)
	if err != nil { t.Fatal(err) }
	assertOnlyOutputTableBudget(t, ctx, source, result, "Distinct")
}


func TestDistinctCloseRefundsRetainedIndexBudget(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)}),
	}
	ctx := NewEvaluationContextWithLimits(nil, 100, 4096)
	iterator := &distinctTableIterator{inner: &sliceTableIterator{rows: rows}, keyNames: []string{"key"}}
	if _, ok, err := iterator.Next(ctx); err != nil || !ok {
		t.Fatalf("first Next = (ok=%v, err=%v), want first distinct row", ok, err)
	}
	if got := ctx.BytesConsumed(); got == 0 {
		t.Fatal("Distinct did not retain index budget after emitting a row")
	}
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after Close = %d, want all Distinct index budget refunded", got)
	}
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after repeated Close = %d, want 0", got)
	}
}

func TestDistinctRetryTransfersRetainedIndexBudgetBetweenContexts(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)}),
	}
	iterator := &distinctTableIterator{inner: &sliceTableIterator{rows: rows}, keyNames: []string{"key"}}
	first := NewEvaluationContextWithLimits(nil, 100, 4096)
	if _, ok, err := iterator.Next(first); err != nil || !ok {
		t.Fatalf("first Next = (ok=%v, err=%v), want first distinct row", ok, err)
	}
	firstCharge := first.BytesConsumed()
	if firstCharge == 0 { t.Fatal("first context has no retained Distinct charge") }

	second := NewEvaluationContextWithLimits(nil, 100, 4096)
	if _, ok, err := iterator.Next(second); err != nil || !ok {
		t.Fatalf("second Next = (ok=%v, err=%v), want second distinct row", ok, err)
	}
	if got := first.BytesConsumed(); got != 0 {
		t.Fatalf("old context retained %d bytes after transfer, want 0", got)
	}
	if got := second.BytesConsumed(); got <= firstCharge {
		t.Fatalf("new context charge = %d, want prior index plus second key (> %d)", got, firstCharge)
	}
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	if got := second.BytesConsumed(); got != 0 {
		t.Fatalf("new context retained %d bytes after Close, want 0", got)
	}
}


func TestDistinctFailedContextTransferPreservesPreviousReservationAndPendingRow(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)}),
	}
	iterator := &distinctTableIterator{inner: &sliceTableIterator{rows: rows}, keyNames: []string{"key"}}
	first := NewEvaluationContextWithLimits(nil, 100, 4096)
	if _, ok, err := iterator.Next(first); err != nil || !ok {
		t.Fatalf("first Next = (ok=%v, err=%v), want first distinct row", ok, err)
	}
	firstCharge := first.BytesConsumed()
	if firstCharge == 0 { t.Fatal("first context has no retained reservation") }

	tooSmall := NewEvaluationContextWithLimits(nil, 100, 1)
	if _, ok, err := iterator.Next(tooSmall); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("Next with undersized context = (ok=%v, err=%v), want byte-limit error", ok, err)
	}
	if got := first.BytesConsumed(); got != firstCharge {
		t.Fatalf("old context charge after failed transfer = %d, want unchanged %d", got, firstCharge)
	}
	if got := tooSmall.BytesConsumed(); got != 0 {
		t.Fatalf("undersized context charge after failed transfer = %d, want 0", got)
	}

	third := NewEvaluationContextWithLimits(nil, 100, 4096)
	row, ok, err := iterator.Next(third)
	if err != nil || !ok { t.Fatalf("retry after failed transfer = (ok=%v, err=%v), want pending second row", ok, err) }
	value, found, err := row.FieldWithContext("key", third)
	if err != nil || !found || value.String() != "2" {
		t.Fatalf("retried row key = (%v, found=%v, err=%v), want 2", value, found, err)
	}
	if got := first.BytesConsumed(); got != 0 {
		t.Fatalf("old context charge after successful retry = %d, want 0", got)
	}
	if got := third.BytesConsumed(); got <= 0 {
		t.Fatalf("new context charge after successful retry = %d, want positive retained bytes", got)
	}
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	if got := third.BytesConsumed(); got != 0 {
		t.Fatalf("new context charge after Close = %d, want 0", got)
	}
}


func TestDistinctRebindsRetainedBudgetBeforeDuplicateOrEOF(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
	}
	source := &lifecycleTestIterator{rows: rows}
	iterator := &distinctTableIterator{inner: source, keyNames: []string{"key"}}
	first := NewEvaluationContextWithLimits(nil, 10, 4096)
	if _, ok, err := iterator.Next(first); err != nil || !ok {
		t.Fatalf("first Next=(ok=%v, err=%v)", ok, err)
	}
	firstCharge := first.BytesConsumed()
	if firstCharge == 0 { t.Fatal("first context has no retained distinct charge") }

	tooSmall := NewEvaluationContextWithLimits(nil, 10, firstCharge-1)
	if _, ok, err := iterator.Next(tooSmall); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("Next with undersized context=(ok=%v, err=%v), want retained-budget transfer failure", ok, err)
	}
	if source.nextCalls != 1 {
		t.Fatalf("source Next calls after failed transfer=%d, want 1 (transfer must precede source advancement)", source.nextCalls)
	}
	if got := first.BytesConsumed(); got != firstCharge {
		t.Fatalf("old context charge=%d, want unchanged %d", got, firstCharge)
	}
	if got := tooSmall.BytesConsumed(); got != 0 {
		t.Fatalf("undersized context charge=%d, want 0", got)
	}

	second := NewEvaluationContextWithLimits(nil, 10, 4096)
	if _, ok, err := iterator.Next(second); err != nil || ok {
		t.Fatalf("duplicate Next=(ok=%v, err=%v), want clean EOF", ok, err)
	}
	if got := first.BytesConsumed(); got != 0 {
		t.Fatalf("old context retained %d bytes after transfer, want 0", got)
	}
	if got := second.BytesConsumed(); got != 0 {
		t.Fatalf("new context retained %d bytes after EOF auto-close, want 0", got)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want exactly 1", source.closeCalls)
	}
}

func TestProjectDistinctRebindsRetainedBudgetBeforeResuming(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)}),
	}
	source := &lifecycleTestIterator{rows: rows}
	iterator := &projectDistinctTableIterator{
		inner: source,
		names: []string{"key"},
		distinct: distinctTableIterator{keyNames: []string{"key"}},
	}
	first := NewEvaluationContextWithLimits(nil, 10, 4096)
	if _, ok, err := iterator.Next(first); err != nil || !ok {
		t.Fatalf("first Next=(ok=%v, err=%v)", ok, err)
	}
	firstCharge := first.BytesConsumed()
	if firstCharge == 0 { t.Fatal("first context has no retained project-distinct charge") }

	tooSmall := NewEvaluationContextWithLimits(nil, 10, firstCharge-1)
	if _, ok, err := iterator.Next(tooSmall); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("Next with undersized context=(ok=%v, err=%v), want retained-budget transfer failure", ok, err)
	}
	if source.nextCalls != 1 {
		t.Fatalf("source Next calls after failed transfer=%d, want 1", source.nextCalls)
	}
	if got := first.BytesConsumed(); got != firstCharge {
		t.Fatalf("old context charge=%d, want unchanged %d", got, firstCharge)
	}

	second := NewEvaluationContextWithLimits(nil, 10, 4096)
	row, ok, err := iterator.Next(second)
	if err != nil || !ok {
		t.Fatalf("retry Next=(ok=%v, err=%v), want second projected row", ok, err)
	}
	value, found, err := row.FieldWithContext("key", second)
	if err != nil || !found || value.String() != "2" {
		t.Fatalf("projected key=(%v, found=%v, err=%v), want 2", value, found, err)
	}
	if got := first.BytesConsumed(); got != 0 {
		t.Fatalf("old context retained %d bytes after successful transfer, want 0", got)
	}
	if got := second.BytesConsumed(); got <= firstCharge {
		t.Fatalf("new context charge=%d, want transferred index plus next key (> %d)", got, firstCharge)
	}
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	if got := second.BytesConsumed(); got != 0 {
		t.Fatalf("new context retained %d bytes after Close, want 0", got)
	}
}

func TestTableRecordFieldsKeyMatchesValueVectorEncoding(t *testing.T) {
	fraction, err := NumberFromString("-7/5")
	if err != nil { t.Fatal(err) }
	values := []Value{
		NullValue(),
		LogicalValue(true),
		NumberFromInt64(-42),
		fraction,
		TextValue("a:b"),
		TextValue("新加坡🙂"),
	}
	fields := make([]RecordField, len(values))
	for i, value := range values {
		fields[i] = RecordField{Name: "field", Value: value}
	}
	want, wantOK, wantErr := tableValuesKey(values)
	got, gotOK, gotErr := tableRecordFieldsKey(fields)
	if wantErr != nil || gotErr != nil { t.Fatalf("encoding errors: values=%v fields=%v", wantErr, gotErr) }
	if got != want || gotOK != wantOK {
		t.Fatalf("field key = (%q, %t), value key = (%q, %t)", got, gotOK, want, wantOK)
	}
}

func BenchmarkTableDistinctRepeatedRows(b *testing.B) {
	rows := make([]Value, 0, 1024)
	for i := 0; i < 1024; i++ {
		row, err := RecordValue(
			RecordField{Name: "key", Value: TextValue(string(rune('A' + i%32)))},
			RecordField{Name: "value", Value: NumberFromInt64(int64(i))},
		)
		if err != nil { b.Fatal(err) }
		rows = append(rows, row)
	}
	table, err := NewTable([]TableColumn{{Name: "key"}, {Name: "value"}}, rows)
	if err != nil { b.Fatal(err) }
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := table.Distinct(NewEvaluationContext()); err != nil { b.Fatal(err) }
	}
}


func TestTableDistinctFallbackFingerprintIsOrderIndependentAndShapeAware(t *testing.T) {
	left, err := RecordValue(
		RecordField{Name: "items", Value: ListValue(NumberFromInt64(1))},
		RecordField{Name: "meta", Value: TextValue("x")},
	)
	if err != nil { t.Fatal(err) }
	right, err := RecordValue(
		RecordField{Name: "meta", Value: TextValue("y")},
		RecordField{Name: "items", Value: ListValue(NumberFromInt64(2))},
	)
	if err != nil { t.Fatal(err) }
	leftFields, err := left.FieldsWithContext(NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	rightFields, err := right.FieldsWithContext(NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	if tableDistinctFallbackFingerprint(leftFields) != tableDistinctFallbackFingerprint(rightFields) {
		t.Fatal("field declaration order or field values must not affect the fallback shape fingerprint")
	}

	differentShape, err := RecordValue(
		RecordField{Name: "items", Value: mustRecordValueForDistinctTest(t, RecordField{Name: "id", Value: NumberFromInt64(1)})},
		RecordField{Name: "meta", Value: TextValue("x")},
	)
	if err != nil { t.Fatal(err) }
	differentFields, err := differentShape.FieldsWithContext(NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	if tableDistinctFallbackFingerprint(leftFields) == tableDistinctFallbackFingerprint(differentFields) {
		t.Fatal("list and record field shapes should be separated")
	}
}

func mustRecordValueForDistinctTest(t *testing.T, fields ...RecordField) Value {
	t.Helper()
	value, err := RecordValue(fields...)
	if err != nil { t.Fatal(err) }
	return value
}

func TestTableDistinctFallbackShapeBucketsPreserveStructuralEquality(t *testing.T) {
	listOne := ListValue(NumberFromInt64(1))
	listTwo := ListValue(NumberFromInt64(2))
	recordOne := mustRecordValueForDistinctTest(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	recordTwo := mustRecordValueForDistinctTest(t, RecordField{Name: "id", Value: NumberFromInt64(2)})
	rows := []Value{
		mustRecordValueForDistinctTest(t, RecordField{Name: "payload", Value: listOne}),
		mustRecordValueForDistinctTest(t, RecordField{Name: "payload", Value: listOne}),
		mustRecordValueForDistinctTest(t, RecordField{Name: "payload", Value: recordOne}),
		mustRecordValueForDistinctTest(t, RecordField{Name: "payload", Value: recordOne}),
		mustRecordValueForDistinctTest(t, RecordField{Name: "payload", Value: listTwo}),
		mustRecordValueForDistinctTest(t, RecordField{Name: "payload", Value: recordTwo}),
	}
	table, err := NewTable([]TableColumn{{Name: "payload"}}, rows)
	if err != nil { t.Fatal(err) }
	result, err := table.Distinct(NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	if got := result.RowCount(); got != 4 {
		t.Fatalf("Distinct rows = %d, want 4", got)
	}
}

func BenchmarkTableDistinctHeterogeneousFallback(b *testing.B) {
	rows := make([]Value, 0, 512)
	for i := 0; i < 512; i++ {
		var payload Value
		if i%2 == 0 {
			payload = ListValue(NumberFromInt64(int64(i % 32)))
		} else {
			var err error
			payload, err = RecordValue(RecordField{Name: "id", Value: NumberFromInt64(int64(i % 32))})
			if err != nil { b.Fatal(err) }
		}
		row, err := RecordValue(RecordField{Name: "payload", Value: payload})
		if err != nil { b.Fatal(err) }
		rows = append(rows, row)
	}
	table, err := NewTable([]TableColumn{{Name: "payload"}}, rows)
	if err != nil { b.Fatal(err) }
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := table.Distinct(NewEvaluationContext()); err != nil { b.Fatal(err) }
	}
}


// P10-1046: equal shape fingerprints are only a prefilter. A large set of
// unequal list payloads intentionally shares one bucket and must all survive.
func TestTableDistinctFallbackFingerprintCollisionsPreserveUnequalRows(t *testing.T) {
	rows := make([]Value, 0, 96)
	var firstFingerprint uint64
	for i := 0; i < 96; i++ {
		payload := ListValue(NumberFromInt64(int64(i)))
		row, err := RecordValue(RecordField{Name: "payload", Value: payload})
		if err != nil { t.Fatal(err) }
		fields, err := row.FieldsWithContext(NewEvaluationContext())
		if err != nil { t.Fatal(err) }
		fingerprint := tableDistinctFallbackFingerprint(fields)
		if i == 0 {
			firstFingerprint = fingerprint
		} else if fingerprint != firstFingerprint {
			t.Fatalf("row %d fingerprint = %d, want shared shape fingerprint %d", i, fingerprint, firstFingerprint)
		}
		rows = append(rows, row)
	}
	// Include a repeated value at the end: it must be removed without
	// disturbing the first-seen representatives of the other candidates.
	duplicate, err := RecordValue(RecordField{Name: "payload", Value: ListValue(NumberFromInt64(0))})
	if err != nil { t.Fatal(err) }
	rows = append(rows, duplicate)

	table, err := NewTable([]TableColumn{{Name: "payload"}}, rows)
	if err != nil { t.Fatal(err) }
	got, err := table.Distinct(NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	if got.RowCount() != 96 {
		t.Fatalf("Distinct row count = %d, want 96 (all unequal colliding candidates retained)", got.RowCount())
	}
	for i, row := range got.Rows() {
		payload, found := row.Field("payload")
		if !found { t.Fatalf("output row %d has no payload", i) }
		values, ok := payload.List()
		if !ok || len(values) != 1 || values[0].String() != NumberFromInt64(int64(i)).String() {
			t.Fatalf("output row %d payload = %v, want singleton list [%d]", i, payload, i)
		}
	}
}


// P10-1047: reserve the complete eager Distinct working-set estimate before
// forcing any lazy row fields. A failed initial reservation must be atomic.
func TestTableDistinctInitialWorkingSetBudgetFailsBeforeForcingRows(t *testing.T) {
	fieldCalls := 0
	row := lazyRecordValue([]LazyRecordField{
		{Name: "key", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			fieldCalls++
			return ListValue(NumberFromInt64(1)), nil
		})},
	})
	table := &Table{
		columns: []TableColumn{{Name: "key"}},
		rows:    []Value{row, row},
	}
	// Distinct reserves 64 bytes plus 80 bytes per input row before it
	// allocates the indexes or asks a row for its fields.
	ctx := NewEvaluationContextWithLimits(nil, 10, 223)
	if _, err := table.Distinct(ctx); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("Distinct error = %v, want initial working-set byte limit", err)
	}
	if fieldCalls != 0 {
		t.Fatalf("lazy field evaluations = %d, want 0 before working-set reservation succeeds", fieldCalls)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after failed initial reservation = %d, want 0", got)
	}
}


// P10-1048: measure the fallback bucket as its candidate count grows. Every
// row has the same non-hashable outer shape and a distinct list payload.
func BenchmarkTableDistinctFallbackBucketGrowth(b *testing.B) {
	for _, rowCount := range []int{32, 128, 256} {
		b.Run(strconv.Itoa(rowCount), func(b *testing.B) {
			rows := make([]Value, 0, rowCount)
			for i := 0; i < rowCount; i++ {
				row, err := RecordValue(RecordField{
					Name:  "payload",
					Value: ListValue(NumberFromInt64(int64(i))),
				})
				if err != nil { b.Fatal(err) }
				rows = append(rows, row)
			}
			table, err := NewTable([]TableColumn{{Name: "payload"}}, rows)
			if err != nil { b.Fatal(err) }
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := table.Distinct(NewEvaluationContext()); err != nil { b.Fatal(err) }
			}
		})
	}
}


// P10-1059: duplicate-heavy eager Distinct must not reserve an index sized
// for every input row when only one scalar key is retained.
func TestTableDistinctDuplicateHeavyInputUsesUniqueKeyBudget(t *testing.T) {
	rows := make([]Value, 128)
	for i := range rows {
		rows[i] = mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(7)})
	}
	table, err := NewTable([]TableColumn{{Name: "key"}}, rows)
	if err != nil { t.Fatal(err) }

	// The previous row-count reservation required more than this budget
	// before inspecting the first row (128 * 80 + fixed metadata). The
	// incremental path accounts for per-row field vectors and one retained
	// unique key, so this budget is sufficient for the actual working set.
	ctx := NewEvaluationContextWithLimits(nil, 256, 4096)
	result, err := table.Distinct(ctx)
	if err != nil {
		t.Fatalf("duplicate-heavy Distinct: %v", err)
	}
	if got := result.RowCount(); got != 1 {
		t.Fatalf("Distinct rows = %d, want 1", got)
	}
}


func BenchmarkTableDistinctHighDuplicateRatio(b *testing.B) {
	rows := make([]Value, 4096)
	for i := range rows {
		row, err := RecordValue(RecordField{Name: "key", Value: NumberFromInt64(int64(i % 8))})
		if err != nil { b.Fatal(err) }
		rows[i] = row
	}
	table, err := NewTable([]TableColumn{{Name: "key"}}, rows)
	if err != nil { b.Fatal(err) }
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := table.Distinct(NewEvaluationContext()); err != nil { b.Fatal(err) }
	}
}


// P10-1060: per-row detached field vectors are scratch space, not retained
// index state; their byte charge must be refunded before the next input row.
func TestTableDistinctReleasesDuplicateRowFieldVectorBudget(t *testing.T) {
	rows := make([]Value, 1024)
	for i := range rows {
		rows[i] = mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(11)})
	}
	table, err := NewTable([]TableColumn{{Name: "key"}}, rows)
	if err != nil { t.Fatal(err) }

	ctx := NewEvaluationContextWithLimits(nil, 2048, 4096)
	result, err := table.Distinct(ctx)
	if err != nil {
		t.Fatalf("Distinct with reusable per-row scratch budget: %v", err)
	}
	if got := result.RowCount(); got != 1 {
		t.Fatalf("Distinct rows = %d, want 1", got)
	}
	if got := ctx.BytesConsumed(); got == 0 {
		t.Fatal("output table reservation was not retained")
	}
}


// P10-1061: refund the schema-sized reservation even when a row has fewer
// materialized fields than the declared schema.
func TestTableDistinctRefundsFullSchemaScratchReservation(t *testing.T) {
	rows := make([]Value, 1024)
	for i := range rows {
		rows[i] = mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(11)})
	}
	table := &Table{
		columns: []TableColumn{{Name: "key"}, {Name: "optional"}},
		rows: rows,
	}
	ctx := NewEvaluationContextWithLimits(nil, 2048, 4096)
	result, err := table.Distinct(ctx)
	if err != nil {
		t.Fatalf("Distinct with narrower records than schema: %v", err)
	}
	if got := result.RowCount(); got != 1 {
		t.Fatalf("Distinct rows = %d, want 1", got)
	}
}
