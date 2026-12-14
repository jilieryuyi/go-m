package runtime

import (
	"context"
	"errors"
	"testing"
	"unsafe"

	"github.com/jilieryuyi/go-m/parser"
)

func retryTestRow(id int64) Value {
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(id)})
	if err != nil { panic(err) }
	return row
}

func retryTestFunction(name string, implementation func([]Value) (Value, error)) Value {
	return FunctionValue(&NativeFunction{
		Name: name,
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: implementation,
	})
}

// retryTestComparer mirrors retryTestFunction for two-argument callbacks such
// as Distinct equality comparers, which receive the candidate and stored rows.
func retryTestComparer(name string, implementation func([]Value) (Value, error)) Value {
	return FunctionValue(&NativeFunction{
		Name: name,
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Implementation: implementation,
	})
}

// distinctCallbackBytes reports the budget consumed by callback argument
// tuples. Distinct charges one Value slot per predicate argument and two per
// comparer invocation, and those charges are retained after the callback
// returns, so tests that assert retained reservation bytes must add them.
func distinctCallbackBytes(predicateCalls, comparerCalls int) int64 {
	slotBytes := int64(unsafe.Sizeof(Value{}))
	return int64(predicateCalls)*slotBytes + int64(comparerCalls)*2*slotBytes
}

func nextRetryTestRow(t *testing.T, iterator TableRowIterator) Value {
	t.Helper()
	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil { t.Fatalf("Next: %v", err) }
	if !ok { t.Fatal("Next returned EOF, want a row") }
	return row
}

type retryOnceTableIterator struct {
	rows []Value
	index int
	failed bool
	closed bool
}
func (it *retryOnceTableIterator) Next(_ *EvaluationContext) (Value, bool, error) {
	if !it.failed { it.failed = true; return Value{}, false, context.Canceled }
	if it.index >= len(it.rows) { return Value{}, false, nil }
	row := it.rows[it.index]
	it.index++
	return row, true, nil
}
func (it *retryOnceTableIterator) Close() error { it.closed = true; return nil }

func (it *retryOnceTableIterator) tableIteratorCleanupPending() bool { return false }

func TestSliceRowsResumesSkipAndOutputAfterTransientReads(t *testing.T) {
	rows := []Value{retryTestRow(1), retryTestRow(2), retryTestRow(3)}
	var sourceIterator *retryOnceTableIterator
	source, err := NewLazyTable([]TableColumn{{Name:"id"}}, func() (TableRowIterator, error) {
		sourceIterator = &retryOnceTableIterator{rows:rows}
		return sourceIterator, nil
	})
	if err != nil { t.Fatal(err) }
	window, err := source.SliceRowsLazy(1, 1)
	if err != nil { t.Fatal(err) }
	iterator, err := window.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("transient during skip: ok=%v err=%v", ok, err)
	}
	row := nextRetryTestRow(t, iterator)
	value, _ := row.Field("id")
	if value.String() != "2" { t.Fatalf("window row = %s, want 2", value) }
	if sourceIterator.closed { t.Fatal("window closed source before consuming its limited row") }
}

func TestLastNResumesSourceAfterTransientReadError(t *testing.T) {
	rows := []Value{retryTestRow(1), retryTestRow(2), retryTestRow(3), retryTestRow(4)}
	var sourceIterator *retryOnceTableIterator
	source, err := NewLazyTable([]TableColumn{{Name:"id"}}, func() (TableRowIterator, error) {
		sourceIterator = &retryOnceTableIterator{rows:rows}
		return sourceIterator, nil
	})
	if err != nil { t.Fatal(err) }
	last, err := source.LastNRowsLazy(2)
	if err != nil { t.Fatal(err) }
	iterator, err := last.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first LastN Next: ok=%v err=%v, want cancellation", ok, err)
	}
	for i, want := range []int64{3,4} {
		row := nextRetryTestRow(t, iterator)
		value, _ := row.Field("id")
		number, _ := value.Number()
		if number.Num().Int64() != want { t.Fatalf("LastN row %d = %s, want %d", i, number.RatString(), want) }
	}
	if !sourceIterator.closed { t.Fatal("LastN did not close source after successful retry") }
}

func TestConditionWindowResumesPredicateAfterTransientError(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name:"id"}}, []Value{retryTestRow(1), retryTestRow(2)})
	if err != nil { t.Fatal(err) }
	calls := 0
	predicate := retryTestFunction("condition-retry", func(args []Value) (Value, error) {
		calls++
		if calls == 1 { return Value{}, context.Canceled }
		return LogicalValue(true), nil
	})
	window, err := source.FirstNRowsByConditionLazy(predicate)
	if err != nil { t.Fatal(err) }
	iterator, err := window.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first condition Next: ok=%v err=%v, want cancellation", ok, err)
	}
	row := nextRetryTestRow(t, iterator)
	value, _ := row.Field("id")
	if value.String() != "1" { t.Fatalf("retried condition row = %s, want 1", value) }
	if calls != 2 { t.Fatalf("predicate calls = %d, want 2", calls) }
}

func TestConditionWindowResumesAfterTransientSourceRead(t *testing.T) {
	rows := []Value{retryTestRow(11), retryTestRow(12)}
	var sourceIterator *retryOnceTableIterator
	source, err := NewLazyTable([]TableColumn{{Name:"id"}}, func() (TableRowIterator, error) {
		sourceIterator = &retryOnceTableIterator{rows:rows}
		return sourceIterator, nil
	})
	if err != nil { t.Fatal(err) }
	predicate := retryTestFunction("always-true", func(args []Value) (Value, error) {
		return LogicalValue(true), nil
	})
	window, err := source.FirstNRowsByConditionLazy(predicate)
	if err != nil { t.Fatal(err) }
	iterator, err := window.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first condition source read: ok=%v err=%v, want cancellation", ok, err)
	}
	row := nextRetryTestRow(t, iterator)
	value, _ := row.Field("id")
	if value.String() != "11" { t.Fatalf("retried condition source row = %s, want 11", value) }
	if sourceIterator.closed { t.Fatal("condition window closed source after transient read error") }
}

func TestFusedFilterResumesAtFailedPredicateWithoutSkippingRow(t *testing.T) {
	rows := []Value{retryTestRow(1), retryTestRow(2)}
	opens := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		opens++
		return &sliceTableIterator{rows: rows}, nil
	})
	if err != nil { t.Fatal(err) }

	firstCalls, secondCalls := 0, 0
	first := retryTestFunction("first", func(args []Value) (Value, error) {
		firstCalls++
		return LogicalValue(true), nil
	})
	second := retryTestFunction("second", func(args []Value) (Value, error) {
		secondCalls++
		if secondCalls == 1 { return Value{}, context.Canceled }
		return LogicalValue(true), nil
	})
	filtered, err := source.SelectRowsLazy(first)
	if err != nil { t.Fatal(err) }
	filtered, err = filtered.SelectRowsLazy(second)
	if err != nil { t.Fatal(err) }

	iterator, err := filtered.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next: ok=%v err=%v, want cancellation", ok, err)
	}
	row := nextRetryTestRow(t, iterator)
	id, _ := row.Field("id")
	if id.String() != "1" { t.Fatalf("retried row id = %s, want 1", id) }
	if firstCalls != 1 || secondCalls != 2 {
		t.Fatalf("predicate calls first=%d second=%d, want 1 and 2", firstCalls, secondCalls)
	}
	if opens != 1 { t.Fatalf("source opened %d times, want 1", opens) }
}

func TestProjectThenFilterResumesWithoutReprojectingOrSkippingRow(t *testing.T) {
	rows := []Value{retryTestRow(7), retryTestRow(8)}
	opens := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		opens++
		return &sliceTableIterator{rows: rows}, nil
	})
	if err != nil { t.Fatal(err) }
	projected, err := source.SelectColumnsLazy([]string{"id"})
	if err != nil { t.Fatal(err) }

	calls := 0
	predicate := retryTestFunction("retry-once", func(args []Value) (Value, error) {
		calls++
		if calls == 1 { return Value{}, context.Canceled }
		return LogicalValue(true), nil
	})
	filtered, err := projected.SelectRowsLazy(predicate)
	if err != nil { t.Fatal(err) }
	iterator, err := filtered.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()

	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next: ok=%v err=%v, want cancellation", ok, err)
	}
	row := nextRetryTestRow(t, iterator)
	id, _ := row.Field("id")
	if id.String() != "7" { t.Fatalf("retried projected row id = %s, want 7", id) }
	if calls != 2 { t.Fatalf("predicate calls = %d, want 2", calls) }
	if opens != 1 { t.Fatalf("source opened %d times, want 1", opens) }
}

func TestMSourceProjectFilterRetryPreservesCurrentRow(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name: "id"}}, []Value{retryTestRow(41), retryTestRow(42)})
	if err != nil { t.Fatal(err) }

	calls := 0
	predicate := retryTestFunction("RetryPredicate", func(args []Value) (Value, error) {
		calls++
		if calls == 1 { return Value{}, context.Canceled }
		return LogicalValue(true), nil
	})
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
	if err := env.Define("source", TableValue(source)); err != nil { t.Fatal(err) }
	if err := env.Define("RetryPredicate", predicate); err != nil { t.Fatal(err) }

	program, diagnostics := parser.Parse(`Table.SelectRows(Table.SelectColumns(source, {"id"}), each RetryPredicate(_))`)
	if len(diagnostics) != 0 { t.Fatalf("parse diagnostics: %v", diagnostics) }
	result, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil { t.Fatalf("evaluate M expression: %v", err) }
	table, ok := result.Table()
	if !ok { t.Fatalf("M result is not a table: %v", result) }

	iterator, err := table.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first M iterator Next: ok=%v err=%v, want cancellation", ok, err)
	}
	row := nextRetryTestRow(t, iterator)
	id, _ := row.Field("id")
	if id.String() != "41" { t.Fatalf("M retry returned row %s, want 41", id) }
	if calls != 2 { t.Fatalf("M predicate calls = %d, want 2", calls) }
}

func TestTransformIteratorWorkingSetBudgetFailureRetainsRowForRetry(t *testing.T) {
	row := retryTestRow(73)
	inner := &sliceTableIterator{rows: []Value{row}}
	calls := 0
	iterator := &transformTableIterator{
		inner: inner,
		label: "Table.TransformColumns",
		transform: func(value Value, _ *EvaluationContext) (Value, error) {
			calls++
			return value, nil
		},
	}
	tooSmall := NewEvaluationContextWithLimits(nil, 100, 63)
	if _, ok, err := iterator.Next(tooSmall); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first Next = (ok=%v, err=%v), want working-set budget error", ok, err)
	}
	if got := tooSmall.BytesConsumed(); got != 0 { t.Fatalf("bytes after failed reservation=%d, want 0", got) }
	if calls != 0 { t.Fatalf("transform calls after failed reservation=%d, want 0", calls) }

	ctx := NewEvaluationContextWithLimits(nil, 100, 128)
	result, ok, err := iterator.Next(ctx)
	if err != nil || !ok { t.Fatalf("retry Next = (ok=%v, err=%v), want row", ok, err) }
	if got := ctx.BytesConsumed(); got != 0 { t.Fatalf("bytes after transform returned=%d, want 0 temporary bytes", got) }
	id, found := result.Field("id")
	if !found || id.String() != "73" { t.Fatalf("retry row id=%v found=%v, want 73", id, found) }
	if calls != 1 { t.Fatalf("transform calls=%d, want 1", calls) }
	if _, ok, err := iterator.Next(ctx); err != nil || ok { t.Fatalf("EOF = (ok=%v, err=%v), want EOF", ok, err) }
}

func TestTransformIteratorCancellationReleasesWorkingSetAndResumes(t *testing.T) {
	row := retryTestRow(84)
	calls := 0
	iterator := &transformTableIterator{
		inner: &sliceTableIterator{rows: []Value{row}},
		label: "Table.TransformColumns",
		transform: func(value Value, _ *EvaluationContext) (Value, error) {
			calls++
			if calls == 1 { return Value{}, context.Canceled }
			return value, nil
		},
	}
	firstContext := NewEvaluationContextWithLimits(nil, 100, 128)
	if _, ok, err := iterator.Next(firstContext); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled Next = (ok=%v, err=%v), want cancellation", ok, err)
	}
	if got := firstContext.BytesConsumed(); got != 0 { t.Fatalf("bytes after cancellation=%d, want 0", got) }
	secondContext := NewEvaluationContextWithLimits(nil, 100, 128)
	result, ok, err := iterator.Next(secondContext)
	if err != nil || !ok { t.Fatalf("resumed Next = (ok=%v, err=%v), want row", ok, err) }
	if got := secondContext.BytesConsumed(); got != 0 { t.Fatalf("bytes after resumed row=%d, want 0", got) }
	id, found := result.Field("id")
	if !found || id.String() != "84" { t.Fatalf("resumed row id=%v found=%v, want 84", id, found) }
	if calls != 2 { t.Fatalf("transform calls=%d, want 2", calls) }
	if _, ok, err := iterator.Next(secondContext); err != nil || ok { t.Fatalf("EOF = (ok=%v, err=%v), want EOF", ok, err) }
}

func TestDeepTransformPipelineReleasesNestedWorkingSets(t *testing.T) {
	var iterator TableRowIterator = &sliceTableIterator{rows: []Value{retryTestRow(95)}}
	const stages = 16
	for i := 0; i < stages; i++ {
		iterator = &transformTableIterator{
			inner: iterator,
			label: "Table.TransformColumns",
			transform: func(value Value, _ *EvaluationContext) (Value, error) { return value, nil },
		}
	}
	ctx := NewEvaluationContextWithLimits(nil, 100, stages*64)
	result, ok, err := iterator.Next(ctx)
	if err != nil || !ok { t.Fatalf("deep pipeline Next = (ok=%v, err=%v), want row", ok, err) }
	id, found := result.Field("id")
	if !found || id.String() != "95" { t.Fatalf("deep pipeline id=%v found=%v, want 95", id, found) }
	if got := ctx.BytesConsumed(); got != 0 { t.Fatalf("bytes after nested transforms=%d, want 0", got) }
	if _, ok, err := iterator.Next(ctx); err != nil || ok { t.Fatalf("deep pipeline EOF = (ok=%v, err=%v), want EOF", ok, err) }
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	if got := ctx.BytesConsumed(); got != 0 { t.Fatalf("bytes after close=%d, want 0", got) }
}


func TestTransformIteratorPendingRowDoesNotRunCallbackAfterCancellation(t *testing.T) {
	row := retryTestRow(85)
	calls := 0
	iterator := &transformTableIterator{
		inner: &sliceTableIterator{rows: []Value{row}},
		label: "Table.TransformColumns",
		transform: func(value Value, _ *EvaluationContext) (Value, error) {
			calls++
			return value, nil
		},
	}

	// Acquire and retain the source row under a healthy context, then cancel
	// the next consumer before the pending transform is allowed to run.
	iterator.pendingRow = row
	iterator.hasPendingRow = true
	host, cancel := context.WithCancel(context.Background())
	cancel()
	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled pending-row Next = (ok=%t, err=%v), want context.Canceled", ok, err)
	}
	if calls != 0 {
		t.Fatalf("transform calls after canceled read = %d, want 0", calls)
	}

	result, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok || result.String() != row.String() {
		t.Fatalf("healthy retry = (%v, %t, %v), want original row", result, ok, err)
	}
	if calls != 1 {
		t.Fatalf("transform calls after retry = %d, want 1", calls)
	}
}

func TestFilterIteratorPendingRowDoesNotRunPredicateAfterCancellation(t *testing.T) {
	row := retryTestRow(86)
	calls := 0
	predicate := retryTestFunction("count-predicate", func([]Value) (Value, error) {
		calls++
		return LogicalValue(true), nil
	})
	iterator := &filterTableIterator{
		inner: &sliceTableIterator{rows: []Value{row}},
		predicate: predicate,
		pendingRow: row,
		hasPendingRow: true,
	}

	host, cancel := context.WithCancel(context.Background())
	cancel()
	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled pending-row Next = (ok=%t, err=%v), want context.Canceled", ok, err)
	}
	if calls != 0 {
		t.Fatalf("predicate calls after canceled read = %d, want 0", calls)
	}

	result, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok || result.String() != row.String() {
		t.Fatalf("healthy retry = (%v, %t, %v), want original row", result, ok, err)
	}
	if calls != 1 {
		t.Fatalf("predicate calls after retry = %d, want 1", calls)
	}
}


func TestTransformIteratorCachesSuccessfulResultWhenContextCancelsBeforePublish(t *testing.T) {
	row := retryTestRow(359)
	host, cancel := context.WithCancel(context.Background())
	calls := 0
	iterator := &transformTableIterator{
		inner: &sliceTableIterator{rows: []Value{row}},
		label: "Table.TransformColumns",
		transform: func(value Value, _ *EvaluationContext) (Value, error) {
			calls++
			cancel()
			return value, nil
		},
	}
	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%t, err=%v), want cancellation before publish", ok, err)
	}
	if calls != 1 {
		t.Fatalf("transform calls after canceled publish = %d, want 1", calls)
	}
	result, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("healthy retry = (ok=%t, err=%v), want cached result", ok, err)
	}
	if result.String() != row.String() {
		t.Fatalf("retry result = %v, want original row %v", result, row)
	}
	if calls != 1 {
		t.Fatalf("transform calls after retry = %d, want 1 (no duplicate callback)", calls)
	}
}

func TestFilterIteratorCachesSuccessfulPredicateWhenContextCancelsBeforeCommit(t *testing.T) {
	row := retryTestRow(360)
	host, cancel := context.WithCancel(context.Background())
	calls := 0
	predicate := retryTestFunction("cancel-after-success", func([]Value) (Value, error) {
		calls++
		cancel()
		return LogicalValue(true), nil
	})
	iterator := &filterTableIterator{
		inner: &sliceTableIterator{rows: []Value{row}},
		predicate: predicate,
	}
	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%t, err=%v), want cancellation before commit", ok, err)
	}
	if calls != 1 {
		t.Fatalf("predicate calls after canceled commit = %d, want 1", calls)
	}
	result, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("healthy retry = (ok=%t, err=%v), want retained row", ok, err)
	}
	if result.String() != row.String() {
		t.Fatalf("retry result = %v, want original row %v", result, row)
	}
	if calls != 1 {
		t.Fatalf("predicate calls after retry = %d, want 1 (no duplicate callback)", calls)
	}
}


func TestFusedFilterCachesEachSuccessfulPredicateAcrossCancellation(t *testing.T) {
	row := retryTestRow(361)
	host, cancel := context.WithCancel(context.Background())
	calls := 0
	predicate := retryTestFunction("fused-cancel-after-success", func([]Value) (Value, error) {
		calls++
		cancel()
		return LogicalValue(true), nil
	})
	iterator := &fusedFilterTableIterator{
		inner: &sliceTableIterator{rows: []Value{row}},
		predicates: []Value{predicate},
		indexes: []int{0},
	}
	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%t, err=%v), want cancellation", ok, err)
	}
	result, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok || result.String() != row.String() {
		t.Fatalf("retry = (%v, %t, %v), want original row", result, ok, err)
	}
	if calls != 1 { t.Fatalf("predicate calls = %d, want 1", calls) }
}

func TestProjectFilterCachesPredicateDecisionAcrossCancellation(t *testing.T) {
	row := retryTestRow(362)
	host, cancel := context.WithCancel(context.Background())
	calls := 0
	predicate := retryTestFunction("project-filter-cancel-after-success", func([]Value) (Value, error) {
		calls++
		cancel()
		return LogicalValue(true), nil
	})
	iterator := &projectFilterTableIterator{
		inner: &sliceTableIterator{rows: []Value{row}},
		names: []string{"id"},
		predicates: []Value{predicate},
		indexes: []int{0},
	}
	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%t, err=%v), want cancellation", ok, err)
	}
	result, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("retry = (ok=%t, err=%v), want projected row", ok, err) }
	if _, found := result.Field("id"); !found { t.Fatalf("projected retry row missing id: %v", result) }
	if calls != 1 { t.Fatalf("predicate calls = %d, want 1", calls) }
}

func TestFilterProjectCachesPredicateDecisionAcrossCancellation(t *testing.T) {
	row := retryTestRow(363)
	host, cancel := context.WithCancel(context.Background())
	calls := 0
	predicate := retryTestFunction("filter-project-cancel-after-success", func([]Value) (Value, error) {
		calls++
		cancel()
		return LogicalValue(true), nil
	})
	iterator := &filterProjectTableIterator{
		inner: &sliceTableIterator{rows: []Value{row}},
		predicates: []Value{predicate},
		indexes: []int{0},
		names: []string{"id"},
	}
	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%t, err=%v), want cancellation", ok, err)
	}
	result, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("retry = (ok=%t, err=%v), want projected row", ok, err) }
	if _, found := result.Field("id"); !found { t.Fatalf("projected retry row missing id: %v", result) }
	if calls != 1 { t.Fatalf("predicate calls = %d, want 1", calls) }
}


func TestDistinctCommitsCachedHashDecisionAfterCancellation(t *testing.T) {
	row := retryTestRow(364)
	key := "already-inserted"
	iterator := &distinctTableIterator{
		seen: map[string]struct{}{key: {}},
		pendingKey: key,
		pendingKeyHashable: true,
		hasPendingKey: true,
		pendingDuplicate: false,
		hasPendingDecision: true,
	}
	host, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := iterator.accept(row, NewEvaluationContextWithContext(host)); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled decision commit error = %v, want context.Canceled", err)
	}
	if iterator.index != 0 { t.Fatalf("index after canceled commit = %d, want 0", iterator.index) }
	if len(iterator.seen) != 1 { t.Fatalf("hash index size after canceled commit = %d, want 1", len(iterator.seen)) }
	keep, err := iterator.accept(row, NewEvaluationContext())
	if err != nil || !keep { t.Fatalf("retry accept = (%t, %v), want keep", keep, err) }
	if iterator.index != 1 { t.Fatalf("index after retry = %d, want 1", iterator.index) }
	if len(iterator.seen) != 1 { t.Fatalf("hash index size after retry = %d, want 1 (no duplicate insertion)", len(iterator.seen)) }
	if iterator.hasPendingDecision || iterator.hasPendingKey { t.Fatal("successful commit retained pending transaction state") }
}

func TestDistinctCommitsCachedDuplicateDecisionAfterCancellation(t *testing.T) {
	row := retryTestRow(365)
	iterator := &distinctTableIterator{
		seen: map[string]struct{}{"duplicate": {}},
		pendingKey: "duplicate",
		pendingKeyHashable: true,
		hasPendingKey: true,
		pendingDuplicate: true,
		hasPendingDecision: true,
	}
	host, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := iterator.accept(row, NewEvaluationContextWithContext(host)); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled duplicate commit error = %v, want context.Canceled", err)
	}
	keep, err := iterator.accept(row, NewEvaluationContext())
	if err != nil || keep { t.Fatalf("duplicate retry = (%t, %v), want rejected row", keep, err) }
	if iterator.index != 1 { t.Fatalf("duplicate index after retry = %d, want 1", iterator.index) }
	if len(iterator.seen) != 1 { t.Fatalf("duplicate hash index size = %d, want 1", len(iterator.seen)) }
}

func TestDistinctCloseReleasesPendingTransactionState(t *testing.T) {
	iterator := &distinctTableIterator{
		pendingRow: retryTestRow(366),
		hasPendingRow: true,
		pendingKey: "pending",
		pendingKeyHashable: true,
		hasPendingKey: true,
		fallbackCursor: 3,
		pendingDuplicate: true,
		hasPendingDecision: true,
	}
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	if iterator.hasPendingRow || iterator.hasPendingKey || iterator.hasPendingDecision || iterator.pendingKey != "" || iterator.fallbackCursor != 0 {
		t.Fatalf("Close retained transaction state: %+v", iterator)
	}
}


func TestDistinctCachesComputedHashKeyAcrossBudgetRetry(t *testing.T) {
	keyCalls := 0
	row := lazyRecordValue([]LazyRecordField{{
		Name: "id",
		Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			keyCalls++
			return NumberFromInt64(912), nil
		}),
	}})
	source := &sliceTableIterator{rows: []Value{row}}
	iterator := &distinctTableIterator{
		inner: source,
		keyNames: []string{"id"},
		seen: make(map[string]struct{}),
	}
	if _, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 10, 128)); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first Next: ok=%v err=%v, want hash-index budget failure", ok, err)
	}
	if keyCalls != 1 { t.Fatalf("key evaluations after budget failure = %d, want 1", keyCalls) }
	if !iterator.hasPendingKey || iterator.pendingKey == "" {
		t.Fatal("successfully computed hash key was not retained across budget failure")
	}
	if len(iterator.seen) != 0 || iterator.index != 0 {
		t.Fatalf("budget failure partially committed distinct state: seen=%d index=%d", len(iterator.seen), iterator.index)
	}
	rowOut, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 10, 4096))
	if err != nil || !ok { t.Fatalf("retry Next: ok=%v err=%v", ok, err) }
	// Distinct emits the source row unchanged. A lazy-record source stays lazy
	// because forcing a field for the key does not materialize the record, so
	// read the field through the context-aware accessor.
	id, found, err := rowOut.FieldWithContext("id", NewEvaluationContext())
	if err != nil || !found || id.String() != "912" { t.Fatalf("retry row id=%v found=%v err=%v, want 912", id, found, err) }
	if keyCalls != 1 { t.Fatalf("key evaluations after retry = %d, want exactly once", keyCalls) }
	if len(iterator.seen) != 1 || iterator.index != 1 {
		t.Fatalf("committed state after retry: seen=%d index=%d, want 1 and 1", len(iterator.seen), iterator.index)
	}
}


func TestProjectDistinctResumesProjectionFieldsAfterCancellation(t *testing.T) {
	idCalls := 0
	tagCalls := 0
	host, cancel := context.WithCancel(context.Background())
	row := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			idCalls++
			return NumberFromInt64(73), nil
		})},
		{Name: "tag", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			tagCalls++
			if tagCalls == 1 { cancel() }
			return TextValue("stable"), nil
		})},
	})
	iterator := &projectDistinctTableIterator{
		inner: &sliceTableIterator{rows: []Value{row}},
		names: []string{"id", "tag"},
		distinct: distinctTableIterator{keyNames: []string{"id", "tag"}, seen: make(map[string]struct{})},
	}
	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%v, err=%v), want cancellation while projecting second field", ok, err)
	}
	if idCalls != 1 || tagCalls != 1 {
		t.Fatalf("field evaluations after cancellation: id=%d tag=%d, want 1 and 1", idCalls, tagCalls)
	}
	if iterator.projectionCursor != 1 || len(iterator.pendingFields) != 1 || !iterator.hasPendingRow {
		t.Fatalf("projection checkpoint lost: cursor=%d fields=%d pendingRow=%v", iterator.projectionCursor, len(iterator.pendingFields), iterator.hasPendingRow)
	}
	result, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("healthy retry = (ok=%v, err=%v), want projected row", ok, err) }
	if idCalls != 1 { t.Fatalf("first projected field reevaluated %d times, want once", idCalls) }
	if tagCalls != 2 { t.Fatalf("second projected field evaluations = %d, want retry after context-scoped cancellation", tagCalls) }
	id, foundID := result.Field("id")
	tag, foundTag := result.Field("tag")
	if !foundID || id.String() != "73" || !foundTag || tag.String() != "\"stable\"" {
		t.Fatalf("projected result fields: id=%v (%v), tag=%v (%v)", id, foundID, tag, foundTag)
	}
	if iterator.distinct.index != 1 || len(iterator.distinct.seen) != 1 {
		t.Fatalf("distinct commit state: index=%d seen=%d, want 1 and 1", iterator.distinct.index, len(iterator.distinct.seen))
	}
}

func TestReverseThenRemoveRowsResumesAcrossContextsWithoutSkippingRows(t *testing.T) {
	rows := []Value{retryTestRow(1), retryTestRow(2), retryTestRow(3), retryTestRow(4)}
	var sourceIterator *retryOnceTableIterator
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		sourceIterator = &retryOnceTableIterator{rows: rows}
		return sourceIterator, nil
	})
	if err != nil { t.Fatal(err) }

	reversed, err := source.ReverseRowsLazy()
	if err != nil { t.Fatal(err) }
	window, err := reversed.RemoveRowsLazy(1, 1)
	if err != nil { t.Fatal(err) }
	iterator, err := window.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()

	canceled := NewEvaluationContext()
	if _, ok, err := iterator.Next(canceled); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first composed Next = (ok=%v, err=%v), want transient cancellation", ok, err)
	}
	healthy := NewEvaluationContext()
	for index, want := range []int64{2, 1} {
		row, ok, err := iterator.Next(healthy)
		if err != nil || !ok { t.Fatalf("composed row %d: ok=%v err=%v", index, ok, err) }
		value, found, err := row.FieldWithContext("id", NewEvaluationContext())
		if err != nil || !found { t.Fatalf("row %d id: found=%v err=%v", index, found, err) }
		number, valid := value.Number()
		if !valid || number.Num().Int64() != want {
			t.Fatalf("composed row %d id = %v, want %d", index, value, want)
		}
	}
	if sourceIterator.index != len(rows) {
		t.Fatalf("source consumed %d rows, want %d", sourceIterator.index, len(rows))
	}
	if !sourceIterator.closed { t.Fatal("composed pipeline did not close source after exhaustion") }
}
