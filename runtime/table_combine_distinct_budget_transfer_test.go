package runtime

import "testing"

// P8-47: Combine uses a per-Next temporary working set while Distinct retains
// its index across calls. Switching EvaluationContexts must transfer only the
// retained Distinct balance; the temporary Combine reservation must never leak.
func TestCombineDistinctTransfersOnlyRetainedBudgetAcrossContexts(t *testing.T) {
	left, err := NewTable([]TableColumn{{Name: "id"}}, []Value{
		retryTestRow(1), retryTestRow(2),
	})
	if err != nil { t.Fatal(err) }
	right, err := NewTable([]TableColumn{{Name: "id"}}, []Value{
		retryTestRow(2), retryTestRow(3),
	})
	if err != nil { t.Fatal(err) }

	combinedValue, err := tableCombine([]Value{ListValue(TableValue(left), TableValue(right))}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	combined, ok := combinedValue.Table()
	if !ok { t.Fatal("Table.Combine did not return a table") }
	distinct, err := combined.DistinctLazy()
	if err != nil { t.Fatal(err) }
	iterator, err := distinct.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()

	firstContext := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	first, hasRow, err := iterator.Next(firstContext)
	if err != nil || !hasRow { t.Fatalf("first Next=(%v,%v), want row", hasRow, err) }
	firstKey, hashable, err := tableRowKey(first, []string{"id"}, NewEvaluationContext())
	if err != nil || !hashable { t.Fatalf("first key=(%q,%v,%v), want hashable key", firstKey, hashable, err) }
	firstRetained := int64(tableHashIndexBaseBytes) + distinctHashIndexKeyEntryBytes(firstKey)
	if got := firstContext.BytesConsumed(); got != firstRetained {
		t.Fatalf("first context bytes=%d, want only retained Distinct bytes %d (Combine working set must be released)", got, firstRetained)
	}

	secondContext := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	second, hasRow, err := iterator.Next(secondContext)
	if err != nil || !hasRow { t.Fatalf("second Next=(%v,%v), want row", hasRow, err) }
	secondKey, hashable, err := tableRowKey(second, []string{"id"}, NewEvaluationContext())
	if err != nil || !hashable { t.Fatalf("second key=(%q,%v,%v), want hashable key", secondKey, hashable, err) }
	if got := firstContext.BytesConsumed(); got != 0 {
		t.Fatalf("old context retained %d bytes after transfer, want 0", got)
	}
	wantSecond := firstRetained + distinctHashIndexKeyEntryBytes(secondKey)
	if got := secondContext.BytesConsumed(); got != wantSecond {
		t.Fatalf("new context bytes=%d, want retained Distinct balance %d (no Combine temporary leak)", got, wantSecond)
	}

	if err := iterator.Close(); err != nil { t.Fatal(err) }
	if got := secondContext.BytesConsumed(); got != 0 {
		t.Fatalf("new context bytes after Close=%d, want 0", got)
	}
}
