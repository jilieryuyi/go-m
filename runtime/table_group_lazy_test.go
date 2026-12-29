package runtime

import ("context"; "errors"; "fmt"; "testing"; "github.com/jilieryuyi/go-m/parser")

type closeTrackingGroupIterator struct {
	closeCalls int
	closeErr error
}
func (it *closeTrackingGroupIterator) Next(*EvaluationContext) (Value, bool, error) { return Value{}, false, nil }
func (it *closeTrackingGroupIterator) Close() error { it.closeCalls++; return it.closeErr }

func (it *closeTrackingGroupIterator) tableIteratorCleanupPending() bool { return false }

type countingRowsIterator struct {
	rows []Value
	index int
	read *int
}
func (it *countingRowsIterator) Next(context *EvaluationContext) (Value, bool, error) {
	if it.index >= len(it.rows) { return Value{}, false, nil }
	row := it.rows[it.index]
	it.index++
	*it.read = it.index
	return row, true, nil
}
func (it *countingRowsIterator) Close() error { return nil }

func (it *countingRowsIterator) tableIteratorCleanupPending() bool { return false }

func TestGroupLocalStreamingConsumesOnlyCurrentRunAndLookahead(t *testing.T) {
	row := func(key string, value int64) Value {
		return mustRecord(t,
			RecordField{Name:"key", Value:TextValue(key)},
			RecordField{Name:"value", Value:NumberFromInt64(value)},
		)
	}
	sourceRows := []Value{row("a", 1), row("a", 2), row("b", 3), row("b", 4)}
	read := 0
	source, err := NewLazyTable([]TableColumn{{Name:"key"}, {Name:"value"}}, func() (TableRowIterator, error) {
		return &countingRowsIterator{rows:sourceRows, read:&read}, nil
	})
	if err != nil { t.Fatal(err) }
	countRows := FunctionValue(&NativeFunction{
		Name:"CountGroup", Parameters:[]NativeParameter{{Name:"group"}},
		Implementation:func(args []Value) (Value, error) {
			group, ok := args[0].Table()
			if !ok { return Value{}, ErrTypeMismatch }
			count, err := group.CountRows(NewEvaluationContext())
			if err != nil { return Value{}, err }
			return NumberFromInt64(count), nil
		},
	})
	grouped, err := source.GroupLocalStreaming([]string{"key"}, []TableAggregation{{Name:"count", Function:countRows, TypeName:"number"}})
	if err != nil { t.Fatal(err) }
	if read != 0 { t.Fatalf("source consumed during plan construction: %d", read) }
	iterator, err := grouped.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()
	first, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("first group: ok=%v err=%v", ok, err) }
	if read != 3 { t.Fatalf("first group should consume two rows plus one lookahead, got %d", read) }
	key, _ := first.Field("key")
	count, _ := first.Field("count")
	if key.String() != "\"a\"" || count.String() != "2" { t.Fatalf("first group = %v", first) }
	second, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("second group: ok=%v err=%v", ok, err) }
	key, _ = second.Field("key")
	count, _ = second.Field("count")
	if key.String() != "\"b\"" || count.String() != "2" { t.Fatalf("second group = %v", second) }
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok { t.Fatalf("end: ok=%v err=%v", ok, err) }
}

func TestGroupLocalStreamingValidatesArguments(t *testing.T) {
	table, err := NewTable([]TableColumn{{Name:"key"}}, nil)
	if err != nil { t.Fatal(err) }
	if _, err := table.GroupLocalStreaming(nil, nil); err == nil { t.Fatal("expected empty keys error") }
	if _, err := table.GroupLocalStreaming([]string{"missing"}, nil); err == nil { t.Fatal("expected missing key error") }
}

func TestGroupLazyExecutionStatsIncludeBlockingOutputAndElapsedTime(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("a")}),
		mustRecord(t, RecordField{Name: "key", Value: TextValue("a")}),
		mustRecord(t, RecordField{Name: "key", Value: TextValue("b")}),
	})
	if err != nil { t.Fatal(err) }
	count := FunctionValue(&NativeFunction{
		Name: "CountRows",
		Parameters: []NativeParameter{{Name: "group"}},
		Implementation: func(args []Value) (Value, error) {
			table, ok := args[0].Table()
			if !ok { return Value{}, ErrTypeMismatch }
			rows, err := table.CountRows(NewEvaluationContext())
			if err != nil { return Value{}, err }
			return NumberFromInt64(rows), nil
		},
	})
	grouped, err := source.GroupLazy([]string{"key"}, []TableAggregation{{Name: "count", Function: count}}, GroupKindGlobal)
	if err != nil { t.Fatal(err) }
	iterator, stats, err := grouped.IterateWithStats()
	if err != nil { t.Fatal(err) }
	for {
		_, ok, nextErr := iterator.Next(NewEvaluationContext())
		if nextErr != nil { t.Fatal(nextErr) }
		if !ok { break }
	}
	got := stats.Snapshot().Operators["Group"]
	if got.RowsOut != 2 || got.Groups != 2 {
		t.Fatalf("blocking Group output stats = %#v", got)
	}
	if got.RowsIn != 3 {
		t.Fatalf("blocking Group source rows = %d, want 3", got.RowsIn)
	}
	if got.GroupRetainedRows != 3 {
		t.Fatalf("blocking Group retained rows = %d, want 3", got.GroupRetainedRows)
	}
	// Two one-key group descriptors (136 bytes each) plus one additional
	// retained row slot (24 bytes): deterministic accounting, not heap size.
	if got.GroupRetainedBytes != 296 {
		t.Fatalf("blocking Group retained bytes = %d, want 296", got.GroupRetainedBytes)
	}
	// Each distinct text key encodes to 4 bytes: (4+88) per key,
	// plus one 8-byte map value holding that group's index.
	if got.GroupHashIndexBytes != 200 {
		t.Fatalf("blocking Group hash-index bytes = %d, want 200", got.GroupHashIndexBytes)
	}
	if got.ElapsedNanoseconds == 0 {
		t.Fatalf("blocking Group elapsed time was not recorded: %#v", got)
	}
}

func TestTableGroupLocalStandardLibraryUsesStreamingOperator(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name:"key", Value:TextValue("a")}),
		mustRecord(t, RecordField{Name:"key", Value:TextValue("a")}),
		mustRecord(t, RecordField{Name:"key", Value:TextValue("b")}),
	}
	source, err := NewTable([]TableColumn{{Name:"key"}}, rows)
	if err != nil { t.Fatal(err) }
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
	if err := env.Define("source", TableValue(source)); err != nil { t.Fatal(err) }
	program, diagnostics := parser.Parse(`Table.Group(source, "key", {{"count", each Table.RowCount(_) }}, GroupKind.Local)`)
	if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }
	value, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil { t.Fatal(err) }
	grouped, ok := value.Table()
	if !ok { t.Fatal("Table.Group did not return a table") }
	materialized, err := grouped.Materialize(NewEvaluationContext(), 0)
	if err != nil { t.Fatal(err) }
	if materialized.RowCount() != 2 { t.Fatalf("group count = %d", materialized.RowCount()) }
	firstCount, _ := materialized.rows[0].Field("count")
	secondCount, _ := materialized.rows[1].Field("count")
	if firstCount.String() != "2" || secondCount.String() != "1" {
		t.Fatalf("group sizes = %s, %s", firstCount, secondCount)
	}
}


func TestGroupLocalStreamingCloseIsIdempotentAndStopsIteration(t *testing.T) {
	want := fmt.Errorf("group source close failed")
	source := &closeTrackingGroupIterator{closeErr: want}
	iterator := &localGroupStreamingIterator{inner: source}
	if err := iterator.Close(); err != want {
		t.Fatalf("first Close error = %v; want %v", err, want)
	}
	if err := iterator.Close(); err != want {
		t.Fatalf("second Close error = %v; want cached %v", err, want)
	}
	if source.closeCalls != 1 {
		t.Fatalf("underlying Close calls = %d; want 1", source.closeCalls)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || err != want {
		t.Fatalf("Next after Close: ok=%v err=%v; want exhausted with stable Close diagnostic %v", ok, err, want)
	}
}


// failingGroupRowsIterator emits one row and then a deterministic read error.
type failingGroupRowsIterator struct {
	row Value
	calls int
	closeCalls int
	readErr error
	closeErr error
}
func (it *failingGroupRowsIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.calls++
	if it.calls == 1 { return it.row, true, nil }
	return Value{}, false, it.readErr
}
func (it *failingGroupRowsIterator) Close() error { it.closeCalls++; return it.closeErr }

func (it *failingGroupRowsIterator) tableIteratorCleanupPending() bool { return false }

func TestGroupLocalStreamingClosesSourceAfterReadFailure(t *testing.T) {
	readErr := fmt.Errorf("source read failed")
	closeErr := fmt.Errorf("source close failed")
	row := mustRecord(t, RecordField{Name: "key", Value: TextValue("a")})
	source := &failingGroupRowsIterator{row: row, readErr: readErr, closeErr: closeErr}
	iterator := &localGroupStreamingIterator{inner: source, keys: []string{"key"}}
	_, ok, err := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(err, readErr) || !errors.Is(err, closeErr) {
		t.Fatalf("Next = (ok=%v, err=%v); want both read and close errors", ok, err)
	}
	if source.closeCalls != 1 { t.Fatalf("Close calls = %d; want 1", source.closeCalls) }
	if _, ok, nextErr := iterator.Next(NewEvaluationContext()); ok || !errors.Is(nextErr, readErr) || !errors.Is(nextErr, closeErr) {
		t.Fatalf("Next after terminal error = (ok=%v, err=%v); want replay of both terminal causes", ok, nextErr)
	}
}

func TestGroupLocalStreamingClosesSourceOnCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	row := mustRecord(t, RecordField{Name: "key", Value: TextValue("a")})
	source := &failingGroupRowsIterator{row: row, readErr: fmt.Errorf("unexpected read")}
	iterator := &localGroupStreamingIterator{inner: source, keys: []string{"key"}}
	eval := NewEvaluationContextWithContext(ctx)
	_, ok, err := iterator.Next(eval)
	if ok || !errors.Is(err, context.Canceled) { t.Fatalf("Next = (ok=%v, err=%v); want context.Canceled", ok, err) }
	if source.closeCalls != 1 { t.Fatalf("Close calls = %d; want 1", source.closeCalls) }
}


func TestGroupLazyCloseReleasesMaterializedRowsAndPlanReferences(t *testing.T) {
	rows := []Value{mustRecord(t, RecordField{Name: "key", Value: TextValue("a")})}
	source, err := NewTable([]TableColumn{{Name: "key"}}, rows)
	if err != nil { t.Fatal(err) }
	iterator := &groupLazyIterator{
		source: source,
		keys: []string{"key"},
		aggregations: []TableAggregation{{Name: "count"}},
		inner: &sliceTableIterator{rows: append([]Value(nil), rows...)},
		initialized: true,
	}
	inner := iterator.inner.(*sliceTableIterator)
	if err := iterator.Close(); err != nil { t.Fatalf("Close: %v", err) }
	if len(inner.rows) != 0 { t.Fatalf("slice iterator retained %d rows after Close", len(inner.rows)) }
	if iterator.inner != nil || iterator.source != nil || iterator.keys != nil || iterator.aggregations != nil {
		t.Fatal("Group iterator retained materialized state after Close")
	}
	if err := iterator.Close(); err != nil { t.Fatalf("repeated Close: %v", err) }
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("Next after Close: ok=%v err=%v", ok, err)
	}
}

func TestSliceTableIteratorCloseDropsRowReferences(t *testing.T) {
	rows := []Value{TextValue("one"), TextValue("two")}
	iterator := &sliceTableIterator{rows: rows}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || !ok {
		t.Fatalf("Next: ok=%v err=%v", ok, err)
	}
	if err := iterator.Close(); err != nil { t.Fatalf("Close: %v", err) }
	if iterator.rows != nil || iterator.index != 0 {
		t.Fatalf("slice iterator state after Close: rows=%v index=%d", iterator.rows, iterator.index)
	}
}


func TestGroupLazyBudgetFailureCanRetryWithFreshContext(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("a")}),
		mustRecord(t, RecordField{Name: "key", Value: TextValue("b")}),
	})
	if err != nil { t.Fatal(err) }
	grouped, err := source.GroupLazy([]string{"key"}, nil, GroupKindGlobal)
	if err != nil { t.Fatal(err) }
	iterator, err := grouped.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()

	limited := NewEvaluationContextWithRowLimit(nil, 1)
	if _, ok, nextErr := iterator.Next(limited); ok || !errors.Is(nextErr, ErrEvaluationRowLimit) {
		t.Fatalf("limited Next = (ok=%v, err=%v), want row budget error", ok, nextErr)
	}

	retry := NewEvaluationContextWithRowLimit(nil, 100)
	first, ok, err := iterator.Next(retry)
	if err != nil || !ok {
		t.Fatalf("retry first group = (ok=%v, err=%v)", ok, err)
	}
	key, found := first.Field("key")
	if !found || key.String() != "\"a\"" {
		t.Fatalf("retry first group key = %v, found=%v; want a", key, found)
	}
	second, ok, err := iterator.Next(retry)
	if err != nil || !ok {
		t.Fatalf("retry second group = (ok=%v, err=%v)", ok, err)
	}
	key, found = second.Field("key")
	if !found || key.String() != "\"b\"" {
		t.Fatalf("retry second group key = %v, found=%v; want b", key, found)
	}
	if _, ok, err := iterator.Next(retry); err != nil || ok {
		t.Fatalf("end after retry = (ok=%v, err=%v)", ok, err)
	}
}


func TestGroupLocalStreamingRetainsLookaheadAcrossBudgetRetry(t *testing.T) {
	row := func(key string) Value {
		return mustRecord(t, RecordField{Name:"key", Value:TextValue(key)})
	}
	source, err := NewTable([]TableColumn{{Name:"key"}}, []Value{row("a"), row("a"), row("b")})
	if err != nil { t.Fatal(err) }
	count := FunctionValue(&NativeFunction{
		Name:"CountGroup",
		Parameters:[]NativeParameter{{Name:"group"}},
		Implementation:func(args []Value) (Value, error) {
			group, _ := args[0].Table()
			rows, err := group.CountRows(NewEvaluationContext())
			if err != nil { return Value{}, err }
			return NumberFromInt64(rows), nil
		},
	})
	grouped, err := source.GroupLocalStreaming([]string{"key"}, []TableAggregation{{Name:"count", Function:count}})
	if err != nil { t.Fatal(err) }
	iterator, err := grouped.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()

	_, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 100, 24))
	if ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first Next = (ok=%v, err=%v); want retained-row budget error", ok, err)
	}
	first, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 100, 1024))
	if err != nil || !ok { t.Fatalf("retry first group: ok=%v err=%v", ok, err) }
	key, _ := first.Field("key")
	countValue, _ := first.Field("count")
	if key.String() != "\"a\"" || countValue.String() != "2" {
		t.Fatalf("first group after retry = %v", first)
	}
	second, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 100, 1024))
	if err != nil || !ok { t.Fatalf("second group: ok=%v err=%v", ok, err) }
	key, _ = second.Field("key")
	if key.String() != "\"b\"" { t.Fatalf("second group key = %s", key) }
}

func TestGroupLocalStreamingRechargesRetainedRowsForFreshContext(t *testing.T) {
	row := func(key string) Value {
		return mustRecord(t, RecordField{Name: "key", Value: TextValue(key)})
	}
	source, err := NewTable([]TableColumn{{Name: "key"}}, []Value{row("a"), row("a"), row("b")})
	if err != nil { t.Fatal(err) }
	calls := 0
	aggregation := FunctionValue(&NativeFunction{
		Name: "RetryAggregation",
		Parameters: []NativeParameter{{Name: "group"}},
		Implementation: func([]Value) (Value, error) {
			calls++
			if calls == 1 { return Value{}, ErrEvaluationByteLimit }
			return NumberFromInt64(2), nil
		},
	})
	grouped, err := source.GroupLocalStreaming([]string{"key"}, []TableAggregation{{Name: "count", Function: aggregation}})
	if err != nil { t.Fatal(err) }
	iterator, err := grouped.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()

	firstContext := NewEvaluationContextWithLimits(nil, 100, 1024)
	if _, ok, err := iterator.Next(firstContext); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("initial Next = (ok=%v, err=%v); want aggregation retry error", ok, err)
	}
	if firstContext.BytesConsumed() != 120 {
		t.Fatalf("initial retained-state charge = %d; want 120 bytes for two active rows, one lookahead row, and active/lookahead key vectors", firstContext.BytesConsumed())
	}

	limitedRetry := NewEvaluationContextWithLimits(nil, 100, 24)
	if _, ok, err := iterator.Next(limitedRetry); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("limited retry = (ok=%v, err=%v); want retained-state budget error", ok, err)
	}
	if limitedRetry.BytesConsumed() != 0 {
		t.Fatalf("failed retained-state re-charge consumed %d bytes; want 0", limitedRetry.BytesConsumed())
	}
	if calls != 1 { t.Fatalf("aggregation calls after failed re-charge = %d; want 1", calls) }

	finalContext := NewEvaluationContextWithLimits(nil, 100, 1024)
	result, ok, err := iterator.Next(finalContext)
	if err != nil || !ok { t.Fatalf("final retry = (ok=%v, err=%v)", ok, err) }
	key, _ := result.Field("key")
	if key.String() != "\"a\"" { t.Fatalf("result key = %s; want a", key) }
	group, ok := iterator.(*validatingTableIterator)
	if !ok {
		t.Fatalf("group iterator = %T; want validatingTableIterator", iterator)
	}
	local, ok := group.inner.(*localGroupStreamingIterator)
	if !ok {
		t.Fatalf("group iterator inner = %T; want localGroupStreamingIterator", group.inner)
	}
	if local.retainedReservation == nil ||
		local.retainedReservation.Context() != finalContext ||
		local.retainedReservation.Bytes() != 48 {
		t.Fatalf("final Group checkpoint reservation = %#v; want 48 bytes for the lookahead row and its key vector in the final context", local.retainedReservation)
	}
	sourceValidator, ok := local.inner.(*validatingTableIterator)
	if !ok {
		t.Fatalf("Group source iterator = %T; want validatingTableIterator", local.inner)
	}
	// NewTable's materialized slice iterator already publishes normalized
	// rows, so its source validator intentionally skips schema-index
	// normalization and never owns an index reservation. The lookahead row
	// remains pending in this still-open source validator.
	if sourceValidator.normalizeRows || sourceValidator.indexReservation != nil || sourceValidator.closed {
		t.Fatalf("source validator state: normalizeRows=%t reservation=%#v closed=%t; want raw-index-free open source",
			sourceValidator.normalizeRows, sourceValidator.indexReservation, sourceValidator.closed)
	}
	if finalContext.BytesConsumed() <= local.retainedReservation.Bytes() {
		t.Fatalf("final context charge = %d; want Group checkpoint %d plus published output ownership",
			finalContext.BytesConsumed(), local.retainedReservation.Bytes())
	}
	if calls != 2 { t.Fatalf("aggregation calls = %d; want 2", calls) }
}

func TestGroupLocalStreamingDoesNotRepeatCompletedAggregationsOnRetry(t *testing.T) {
	row := mustRecord(t, RecordField{Name:"key", Value:TextValue("a")})
	rowB := mustRecord(t, RecordField{Name:"key", Value:TextValue("b")})
	source, err := NewTable([]TableColumn{{Name:"key"}}, []Value{row, rowB})
	if err != nil { t.Fatal(err) }
	firstCalls, secondCalls := 0, 0
	firstAggregation := FunctionValue(&NativeFunction{
		Name:"FirstAggregation", Parameters:[]NativeParameter{{Name:"group"}},
		Implementation:func([]Value) (Value, error) {
			firstCalls++
			return NumberFromInt64(10), nil
		},
	})
	secondAggregation := FunctionValue(&NativeFunction{
		Name:"SecondAggregation", Parameters:[]NativeParameter{{Name:"group"}},
		Implementation:func([]Value) (Value, error) {
			secondCalls++
			if secondCalls == 1 { return Value{}, ErrEvaluationByteLimit }
			return NumberFromInt64(20), nil
		},
	})
	grouped, err := source.GroupLocalStreaming([]string{"key"}, []TableAggregation{
		{Name:"first", Function:firstAggregation},
		{Name:"second", Function:secondAggregation},
	})
	if err != nil { t.Fatal(err) }
	iterator, err := grouped.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()
	_, ok, err := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first Next = (ok=%v, err=%v); want aggregation budget error", ok, err)
	}
	result, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("retry Next: ok=%v err=%v", ok, err) }
	if firstCalls != 1 || secondCalls != 2 {
		t.Fatalf("aggregation calls = (%d,%d), want (1,2)", firstCalls, secondCalls)
	}
	first, _ := result.Field("first")
	second, _ := result.Field("second")
	if first.String() != "10" || second.String() != "20" {
		t.Fatalf("aggregation result = %v", result)
	}
	next, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("next group after aggregation retry: ok=%v err=%v", ok, err) }
	nextKey, _ := next.Field("key")
	if nextKey.String() != "\"b\"" { t.Fatalf("next group key = %s; want b", nextKey) }
	if firstCalls != 2 || secondCalls != 3 { t.Fatalf("all group aggregation calls = (%d,%d), want (2,3)", firstCalls, secondCalls) }
}


type retryingGroupRowsIterator struct {
	row Value
	calls int
	closeCalls int
}
func (it *retryingGroupRowsIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.calls++
	if it.calls == 1 { return Value{}, false, ErrEvaluationByteLimit }
	if it.calls == 2 { return it.row, true, nil }
	return Value{}, false, nil
}
func (it *retryingGroupRowsIterator) Close() error { it.closeCalls++; return nil }

func (it *retryingGroupRowsIterator) tableIteratorCleanupPending() bool { return false }

func TestGroupLocalStreamingRetriesSourceReadBudgetError(t *testing.T) {
	row := mustRecord(t, RecordField{Name:"key", Value:TextValue("a")})
	source := &retryingGroupRowsIterator{row:row}
	iterator := &localGroupStreamingIterator{inner:source, inputColumns:[]TableColumn{{Name:"key"}}, keys:[]string{"key"}}
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first Next = (ok=%v, err=%v); want source byte-budget error", ok, err)
	}
	result, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("retry Next = (ok=%v, err=%v)", ok, err) }
	key, found := result.Field("key")
	if !found || key.String() != "\"a\"" { t.Fatalf("retry result key = %v, found=%v", key, found) }
	if source.calls != 3 { t.Fatalf("source Next calls = %d; want 3 (error,row,EOF)", source.calls) }
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	if iterator.inner != nil || iterator.keys != nil || iterator.inputColumns != nil || iterator.aggregations != nil {
		t.Fatal("Close retained source or schema references")
	}
	if source.closeCalls != 1 { t.Fatalf("source Close calls = %d; want 1", source.closeCalls) }
}


func TestGroupLocalStreamingRetriesAfterTransientDepthFailure(t *testing.T) {
	fieldCalls := 0
	row := Value{kind: KindRecord, lazyFields: []LazyRecordField{{
		Name: "key",
		Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			fieldCalls++
			if fieldCalls == 1 {
				return Value{}, ErrEvaluationDepthLimit
			}
			return TextValue("retryable"), nil
		}),
	}}}
	iterator := &localGroupStreamingIterator{
		inner: &sliceTableIterator{rows: []Value{row}},
		inputColumns: []TableColumn{{Name: "key", TypeName: "text"}},
		keys: []string{"key"},
	}

	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, ErrEvaluationDepthLimit) {
		t.Fatalf("first Next = (ok=%t, err=%v), want transient depth failure", ok, err)
	}
	if iterator.closed {
		t.Fatal("GroupLocalStreaming closed after transient depth failure")
	}
	if !iterator.hasCandidate || iterator.candidateKeyIndex != 0 {
		t.Fatalf("candidate checkpoint lost: hasCandidate=%t keyIndex=%d", iterator.hasCandidate, iterator.candidateKeyIndex)
	}

	result, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok=%t, err=%v), want grouped row", ok, err)
	}
	key, found := result.Field("key")
	if !found || key.String() != "\"retryable\"" {
		t.Fatalf("retry key = %v, found=%t; want retryable", key, found)
	}
	if fieldCalls != 2 {
		t.Fatalf("lazy key thunk calls = %d, want 2", fieldCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
}


func TestGroupLazyRetriesAfterTransientDepthFailure(t *testing.T) {
	fieldCalls := 0
	row := Value{kind: KindRecord, lazyFields: []LazyRecordField{{
		Name: "key",
		Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			fieldCalls++
			if fieldCalls == 1 {
				return Value{}, ErrEvaluationDepthLimit
			}
			return TextValue("retryable"), nil
		}),
	}}}
	source := &Table{
		columns: []TableColumn{{Name: "key", TypeName: "text"}},
		rows: []Value{row},
	}
	grouped, err := source.GroupLazy([]string{"key"}, nil, GroupKindGlobal)
	if err != nil { t.Fatal(err) }
	iterator, err := grouped.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()

	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, ErrEvaluationDepthLimit) {
		t.Fatalf("first Next = (ok=%t, err=%v), want transient depth failure", ok, err)
	}
	result, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok=%t, err=%v), want grouped row", ok, err)
	}
	key, found := result.Field("key")
	if !found || key.String() != "\"retryable\"" {
		t.Fatalf("retry key = %v, found=%t, want retryable", key, found)
	}
	if fieldCalls != 2 {
		t.Fatalf("lazy key thunk calls = %d, want 2", fieldCalls)
	}
}

type failingGroupResultIterator struct {
	nextErr error
	closeErr error
	closeCalls int
}
func (it *failingGroupResultIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, it.nextErr
}
func (it *failingGroupResultIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *failingGroupResultIterator) tableIteratorCleanupPending() bool { return false }


func TestGroupLazyIteratorClosesMaterializedResultAtEOF(t *testing.T) {
	closeErr := errors.New("group result close failed")
	source := &closeTrackingGroupIterator{closeErr: closeErr}
	iterator := &groupLazyIterator{
		initialized: true,
		inner: source,
		source: &Table{},
		keys: []string{"key"},
	}
	for attempt := 1; attempt <= 2; attempt++ {
		if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, closeErr) {
			t.Fatalf("Next attempt %d = (ok=%t, err=%v), want EOF close error", attempt, ok, err)
		}
	}
	if source.closeCalls != 1 {
		t.Fatalf("materialized result Close calls = %d, want 1", source.closeCalls)
	}
	if iterator.source != nil || iterator.keys != nil {
		t.Fatal("group iterator retained source plan references after EOF")
	}
	if err := iterator.Close(); !errors.Is(err, closeErr) {
		t.Fatalf("Close after EOF = %v, want original close error", err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("Close calls after repeated Close = %d, want 1", source.closeCalls)
	}
}

func TestGroupLazyIteratorPreservesSourceAndCleanupErrors(t *testing.T) {
	sourceErr := errors.New("group result read failed")
	closeErr := errors.New("group result cleanup failed")
	source := &failingGroupResultIterator{nextErr: sourceErr, closeErr: closeErr}
	iterator := &groupLazyIterator{initialized: true, inner: source}

	_, ok, err := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(err, sourceErr) || !errors.Is(err, closeErr) {
		t.Fatalf("Next = (ok=%t, err=%v), want both source and cleanup errors", ok, err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls = %d, want 1", source.closeCalls)
	}
	_, _, replayed := iterator.Next(NewEvaluationContext())
	if !errors.Is(replayed, sourceErr) || !errors.Is(replayed, closeErr) {
		t.Fatalf("replayed error = %v, want both original causes", replayed)
	}
}


type eofClosingGroupIterator struct {
	rows []Value
	index int
	closeCalls int
	closeErr error
}
func (it *eofClosingGroupIterator) Next(*EvaluationContext) (Value, bool, error) {
	if it.index >= len(it.rows) { return Value{}, false, nil }
	row := it.rows[it.index]
	it.index++
	return row, true, nil
}
func (it *eofClosingGroupIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *eofClosingGroupIterator) tableIteratorCleanupPending() bool { return false }

func TestGroupLocalStreamingClosesSourceBeforeReturningFinalGroup(t *testing.T) {
	closeErr := errors.New("streaming group source close failed")
	row := mustRecord(t, RecordField{Name: "key", Value: TextValue("only")})
	source := &eofClosingGroupIterator{rows: []Value{row}, closeErr: closeErr}
	iterator := &localGroupStreamingIterator{
		inner: source,
		inputColumns: []TableColumn{{Name: "key", TypeName: "text"}},
		keys: []string{"key"},
	}

	result, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("final Next = (ok=%t, err=%v), want final group row", ok, err)
	}
	key, found := result.Field("key")
	if !found || key.String() != "\"only\"" {
		t.Fatalf("final group key = %v, found=%t", key, found)
	}
	if !iterator.closed || source.closeCalls != 1 {
		t.Fatalf("after final group: closed=%t source Close calls=%d, want true and 1", iterator.closed, source.closeCalls)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, closeErr) {
		t.Fatalf("terminal Next = (ok=%t, err=%v), want cached close error", ok, err)
	}
	if err := iterator.Close(); !errors.Is(err, closeErr) {
		t.Fatalf("Close = %v, want cached close error", err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls after replay = %d, want 1", source.closeCalls)
	}
}

func TestGroupLocalStreamingEmptyInputClosesSourceAtEOF(t *testing.T) {
	closeErr := errors.New("empty group source close failed")
	source := &eofClosingGroupIterator{closeErr: closeErr}
	iterator := &localGroupStreamingIterator{
		inner: source,
		inputColumns: []TableColumn{{Name: "key"}},
		keys: []string{"key"},
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, closeErr) {
		t.Fatalf("empty Next = (ok=%t, err=%v), want EOF close error", ok, err)
	}
	if !iterator.closed || source.closeCalls != 1 {
		t.Fatalf("after empty EOF: closed=%t source Close calls=%d, want true and 1", iterator.closed, source.closeCalls)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, closeErr) {
		t.Fatalf("repeated empty Next = (ok=%t, err=%v), want replayed close error", ok, err)
	}
}


func TestGroupLocalStreamingAggregationFailureJoinsSourceCloseError(t *testing.T) {
	aggregationErr := errors.New("group aggregation failed")
	closeErr := errors.New("group source cleanup failed")
	row := mustRecord(t, RecordField{Name: "key", Value: TextValue("a")})
	source := &eofClosingGroupIterator{rows: []Value{row}, closeErr: closeErr}
	aggregationCalls := 0
	aggregation := FunctionValue(&NativeFunction{
		Name: "FailGroupAggregation",
		Parameters: []NativeParameter{{Name: "group"}},
		Implementation: func([]Value) (Value, error) {
			aggregationCalls++
			return Value{}, aggregationErr
		},
	})
	iterator := &localGroupStreamingIterator{
		inner: source,
		inputColumns: []TableColumn{{Name: "key", TypeName: "text"}},
		keys: []string{"key"},
		aggregations: []TableAggregation{{Name: "result", Function: aggregation}},
	}
	_, ok, err := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(err, aggregationErr) || !errors.Is(err, closeErr) {
		t.Fatalf("Next = (ok=%t, err=%v), want aggregation and cleanup errors", ok, err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls = %d, want 1", source.closeCalls)
	}
	_, _, replayed := iterator.Next(NewEvaluationContext())
	if !errors.Is(replayed, aggregationErr) || !errors.Is(replayed, closeErr) {
		t.Fatalf("replayed error = %v, want both causes", replayed)
	}
	p1973AssertSingleCause(t, replayed, aggregationErr, "replayed aggregation cause")
	p1973AssertSingleCause(t, replayed, closeErr, "replayed source-close cause")
	if aggregationCalls != 1 {
		t.Fatalf("aggregation calls after terminal replay = %d, want exactly 1", aggregationCalls)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls after terminal replay = %d, want exactly 1", source.closeCalls)
	}
}


func TestGroupLocalStreamingDoesNotRepeatAggregationAfterOutputRowBudgetFailure(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "key", Value: TextValue("a")})
	source, err := NewTable([]TableColumn{{Name: "key", TypeName: "text"}}, []Value{row})
	if err != nil { t.Fatal(err) }

	calls := 0
	aggregation := FunctionValue(&NativeFunction{
		Name: "CountAggregationCalls",
		Parameters: []NativeParameter{{Name: "group"}},
		Implementation: func([]Value) (Value, error) {
			calls++
			return NumberFromInt64(42), nil
		},
	})
	grouped, err := source.GroupLocalStreaming([]string{"key"}, []TableAggregation{{Name: "value", Function: aggregation}})
	if err != nil { t.Fatal(err) }
	iterator, err := grouped.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()

	limited := NewEvaluationContextWithRowLimit(nil, 1)
	if _, ok, err := iterator.Next(limited); ok || !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("limited Next = (ok=%t, err=%v), want output row-limit error", ok, err)
	}
	if calls != 1 {
		t.Fatalf("aggregation calls after output budget failure = %d, want 1", calls)
	}

	retry := NewEvaluationContextWithRowLimit(nil, 1)
	result, ok, err := iterator.Next(retry)
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok=%t, err=%v), want completed group", ok, err)
	}
	value, found := result.Field("value")
	if !found || value.String() != "42" {
		t.Fatalf("retried aggregation value = %v, found=%t; want 42", value, found)
	}
	if calls != 1 {
		t.Fatalf("aggregation calls after successful retry = %d, want exactly 1", calls)
	}
	if _, ok, err := iterator.Next(retry); err != nil || ok {
		t.Fatalf("Next after final group = (ok=%t, err=%v), want EOF", ok, err)
	}
}


func TestLazyGroupPlansOwnAggregationDependencySlices(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name: "key"}, {Name: "value"}}, nil)
	if err != nil { t.Fatal(err) }
	inputColumns := []string{"value"}
	aggregation := []TableAggregation{{
		Name: "total",
		InputColumns: inputColumns,
		Function: FunctionValue(&NativeFunction{
			Name: "sumGroup",
			Parameters: []NativeParameter{{Name: "group"}},
			Implementation: func([]Value) (Value, error) { return NumberFromInt64(0), nil },
		}),
	}}

	builders := []struct {
		name string
		build func() (*Table, error)
	}{
		{"global-lazy", func() (*Table, error) {
			return source.GroupLazy([]string{"key"}, aggregation, GroupKindGlobal)
		}},
		{"local-streaming", func() (*Table, error) {
			return source.GroupLocalStreaming([]string{"key"}, aggregation)
		}},
	}
	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			inputColumns[0] = "value"
			grouped, err := builder.build()
			if err != nil { t.Fatal(err) }
			inputColumns[0] = "mutated-after-plan"
			iterator, err := grouped.iteratorFactory()
			if err != nil { t.Fatal(err) }
			defer iterator.Close()
			var retained []TableAggregation
			switch typed := iterator.(type) {
			case *groupLazyIterator:
				retained = typed.aggregations
			case *localGroupStreamingIterator:
				retained = typed.aggregations
			default:
				t.Fatalf("iterator type = %T", iterator)
			}
			if len(retained) != 1 || len(retained[0].InputColumns) != 1 || retained[0].InputColumns[0] != "value" {
				t.Fatalf("retained aggregation dependencies = %#v; want detached [value]", retained)
			}
		})
	}
}


func TestLocalGroupStreamingAccountsAndTransfersKeyVectorReservation(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "key", Value: TextValue("a")})
	iterator := &localGroupStreamingIterator{
		keys: []string{"key"},
		candidate: row,
		hasCandidate: true,
	}
	first := NewEvaluationContextWithLimits(nil, 100, 1024)
	if err := iterator.prepareCandidateKeys(first); err != nil {
		t.Fatalf("prepare candidate keys: %v", err)
	}
	if got := first.BytesConsumed(); got != 24 {
		t.Fatalf("candidate key-vector bytes = %d, want 24", got)
	}
	if err := iterator.activateCandidate(first); err != nil {
		t.Fatalf("activate candidate: %v", err)
	}
	if got := first.BytesConsumed(); got != 48 {
		t.Fatalf("active row plus key-vector bytes = %d, want 48", got)
	}
	if iterator.activeKeyBytes != 24 || iterator.candidateKeyBytes != 0 {
		t.Fatalf("key-vector reservation transfer: active=%d candidate=%d, want 24 and 0", iterator.activeKeyBytes, iterator.candidateKeyBytes)
	}

	second := NewEvaluationContextWithLimits(nil, 100, 1024)
	if err := iterator.rechargeRetainedRows(second); err != nil {
		t.Fatalf("recharge checkpoint in new context: %v", err)
	}
	if got := second.BytesConsumed(); got != 48 {
		t.Fatalf("recharged active row plus key-vector bytes = %d, want 48", got)
	}
	iterator.clearActiveGroup()
	if got := second.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after clearing active group = %d, want 0", got)
	}
}


type retryableGroupEqualityCursor struct {
	calls int
	pending bool
	closeErr error
}

func (it *retryableGroupEqualityCursor) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}
func (it *retryableGroupEqualityCursor) Close() error {
	it.calls++
	if it.calls == 1 {
		it.pending = true
		return it.closeErr
	}
	it.pending = false
	return nil
}
func (it *retryableGroupEqualityCursor) tableIteratorCleanupPending() bool {
	return it.pending
}

func TestGroupCloseRetriesPendingCandidateEqualityCleanup(t *testing.T) {
	closeFailure := errors.New("group nested equality cleanup failed")
	cursor := &retryableGroupEqualityCursor{closeErr: closeFailure}
	state := &valueEqualityState{pending: []valueEqualityPair{{leftTableIterator: cursor}}}
	iterator := &localGroupStreamingIterator{closed: true, candidateEquality: state}

	firstErr := iterator.Close()
	if !errors.Is(firstErr, closeFailure) {
		t.Fatalf("first Close error = %v, want nested equality cleanup failure", firstErr)
	}
	if cursor.calls != 1 || !cursor.pending {
		t.Fatalf("first cleanup state: calls=%d pending=%v, want 1 and true", cursor.calls, cursor.pending)
	}
	if iterator.candidateEquality == nil || !iterator.candidateEquality.hasPendingCleanup() {
		t.Fatal("Group dropped candidate equality cleanup owner after failure")
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("retry Close = %v, want successful cleanup", err)
	}
	if cursor.calls != 2 || cursor.pending {
		t.Fatalf("retry cleanup state: calls=%d pending=%v, want 2 and false", cursor.calls, cursor.pending)
	}
	if iterator.candidateEquality != nil {
		t.Fatal("Group retained candidate equality state after cleanup completed")
	}
}

func TestGroupCleanupPendingIncludesCandidateEquality(t *testing.T) {
	cursor := &retryableGroupEqualityCursor{pending: true}
	iterator := &localGroupStreamingIterator{
		closed: true,
		candidateEquality: &valueEqualityState{pending: []valueEqualityPair{{leftTableIterator: cursor}}},
	}
	if !iterator.tableIteratorCleanupPending() {
		t.Fatal("Group did not report pending nested equality cleanup")
	}
}


func TestGroupCloseRetriesNestedJoinEqualityCleanup(t *testing.T) {
	closeFailure := errors.New("nested Join equality cursor cleanup failed")
	cursor := &retryableGroupEqualityCursor{closeErr: closeFailure}
	equality := &valueEqualityState{pending: []valueEqualityPair{{leftTableIterator: cursor}}}
	join := &streamJoinIterator{pendingEquality: equality}
	group := &localGroupStreamingIterator{inner: join}

	firstErr := group.Close()
	if !errors.Is(firstErr, closeFailure) {
		t.Fatalf("first Group Close error = %v, want nested Join cleanup failure", firstErr)
	}
	if cursor.calls != 1 || !cursor.pending {
		t.Fatalf("first nested cleanup state: calls=%d pending=%v, want 1 and true", cursor.calls, cursor.pending)
	}
	if group.inner == nil || !group.tableIteratorCleanupPending() {
		t.Fatal("Group dropped nested Join while its equality cursor still needed cleanup")
	}
	if !join.tableIteratorCleanupPending() {
		t.Fatal("Join did not retain its nested equality cleanup state")
	}

	if err := group.Close(); err != nil {
		t.Fatalf("retry Group Close = %v, want successful nested cleanup", err)
	}
	if cursor.calls != 2 || cursor.pending {
		t.Fatalf("retry nested cleanup state: calls=%d pending=%v, want 2 and false", cursor.calls, cursor.pending)
	}
	if group.inner != nil || group.tableIteratorCleanupPending() {
		t.Fatal("Group retained nested Join after its equality cursor cleanup completed")
	}
	if join.tableIteratorCleanupPending() {
		t.Fatal("Join still reports pending cleanup after nested cursor closed")
	}
}



func TestGroupJoinGroupEqualityCleanupRetriesAcrossThreeLevels(t *testing.T) {
	closeFailure := errors.New("deepest equality cursor cleanup failed")
	leaf := &retryableGroupEqualityCursor{closeErr: closeFailure}
	deepEquality := &valueEqualityState{pending: []valueEqualityPair{{leftTableIterator: leaf}}}
	innerGroup := &localGroupStreamingIterator{candidateEquality: deepEquality}

	joinEquality := &valueEqualityState{pending: []valueEqualityPair{{leftTableIterator: innerGroup}}}
	join := &streamJoinIterator{pendingEquality: joinEquality}
	outerGroup := &localGroupStreamingIterator{inner: join}

	firstErr := outerGroup.Close()
	if !errors.Is(firstErr, closeFailure) {
		t.Fatalf("first outer Group Close error = %v, want deepest cleanup failure", firstErr)
	}
	if leaf.calls != 1 || !leaf.pending {
		t.Fatalf("first leaf cleanup state: calls=%d pending=%v, want 1 and true", leaf.calls, leaf.pending)
	}
	if innerGroup.candidateEquality == nil || !innerGroup.candidateEquality.hasPendingCleanup() {
		t.Fatal("inner Group dropped its equality cleanup owner")
	}
	if join.pendingEquality == nil || !join.pendingEquality.hasPendingCleanup() {
		t.Fatal("Join dropped its nested Group cleanup owner")
	}
	if outerGroup.inner == nil || !outerGroup.tableIteratorCleanupPending() {
		t.Fatal("outer Group dropped its Join cleanup owner")
	}

	if err := outerGroup.Close(); err != nil {
		t.Fatalf("retry outer Group Close = %v, want successful cleanup", err)
	}
	if leaf.calls != 2 || leaf.pending {
		t.Fatalf("retry leaf cleanup state: calls=%d pending=%v, want 2 and false", leaf.calls, leaf.pending)
	}
	if innerGroup.candidateEquality != nil {
		t.Fatal("inner Group retained equality state after cleanup")
	}
	if join.pendingEquality != nil {
		t.Fatal("Join retained equality state after cleanup")
	}
	if outerGroup.inner != nil || outerGroup.tableIteratorCleanupPending() {
		t.Fatal("outer Group retained nested Join after cleanup")
	}
}

func TestGroupJoinGroupEqualityCleanupRetriesAllDeepFailures(t *testing.T) {
	firstFailure := errors.New("first deep equality cursor cleanup failed")
	secondFailure := errors.New("second deep equality cursor cleanup failed")
	firstLeaf := &retryableGroupEqualityCursor{closeErr: firstFailure}
	secondLeaf := &retryableGroupEqualityCursor{closeErr: secondFailure}
	innerEquality := &valueEqualityState{pending: []valueEqualityPair{
		{leftTableIterator: firstLeaf},
		{leftTableIterator: secondLeaf},
	}}
	innerGroup := &localGroupStreamingIterator{candidateEquality: innerEquality}
	joinEquality := &valueEqualityState{pending: []valueEqualityPair{
		{leftTableIterator: innerGroup},
	}}
	join := &streamJoinIterator{pendingEquality: joinEquality}
	outerGroup := &localGroupStreamingIterator{inner: join}

	firstErr := outerGroup.Close()
	if !errors.Is(firstErr, firstFailure) || !errors.Is(firstErr, secondFailure) {
		t.Fatalf("first outer Group Close error = %v, want both deep cleanup failures", firstErr)
	}
	if firstLeaf.calls != 1 || !firstLeaf.pending || secondLeaf.calls != 1 || !secondLeaf.pending {
		t.Fatalf("first leaf states: first=(%d,%v) second=(%d,%v), want both attempted and pending",
			firstLeaf.calls, firstLeaf.pending, secondLeaf.calls, secondLeaf.pending)
	}
	if innerGroup.candidateEquality == nil || !innerGroup.candidateEquality.hasPendingCleanup() {
		t.Fatal("inner Group dropped one or more failed equality cleanup owners")
	}
	if join.pendingEquality == nil || !join.pendingEquality.hasPendingCleanup() {
		t.Fatal("Join dropped its nested Group cleanup owner")
	}
	if outerGroup.inner == nil || !outerGroup.tableIteratorCleanupPending() {
		t.Fatal("outer Group dropped its Join cleanup owner")
	}

	if err := outerGroup.Close(); err != nil {
		t.Fatalf("retry outer Group Close = %v, want successful cleanup: %v", err, err)
	}
	if firstLeaf.calls != 2 || firstLeaf.pending || secondLeaf.calls != 2 || secondLeaf.pending {
		t.Fatalf("retry leaf states: first=(%d,%v) second=(%d,%v), want both cleared after one retry",
			firstLeaf.calls, firstLeaf.pending, secondLeaf.calls, secondLeaf.pending)
	}
	if innerGroup.candidateEquality != nil || join.pendingEquality != nil {
		t.Fatal("nested Group or Join retained equality state after retry")
	}
	if outerGroup.inner != nil || outerGroup.tableIteratorCleanupPending() {
		t.Fatal("outer Group retained Join after all nested cleanup completed")
	}
}

func TestGroupJoinGroupCleanupKeepsPartialSuccessAcrossLevels(t *testing.T) {
	deepFailure := errors.New("inner Group leaf cleanup failed")
	deepLeaf := &retryableGroupEqualityCursor{closeErr: deepFailure}
	innerGroup := &localGroupStreamingIterator{
		candidateEquality: &valueEqualityState{
			pending: []valueEqualityPair{{leftTableIterator: deepLeaf}},
		},
	}

	// This sibling belongs to the Join's own equality state. It succeeds on
	// the first pass while the nested Group still has a retryable failure.
	joinSibling := &closeTrackingGroupIterator{}
	join := &streamJoinIterator{
		pendingEquality: &valueEqualityState{
			pending: []valueEqualityPair{
				{leftTableIterator: innerGroup},
				{leftTableIterator: joinSibling},
			},
		},
	}
	outerGroup := &localGroupStreamingIterator{inner: join}

	firstErr := outerGroup.Close()
	if !errors.Is(firstErr, deepFailure) {
		t.Fatalf("first outer Group Close error = %v, want inner Group cleanup failure", firstErr)
	}
	if deepLeaf.calls != 1 || !deepLeaf.pending {
		t.Fatalf("deep leaf after first close: calls=%d pending=%v, want 1 and true", deepLeaf.calls, deepLeaf.pending)
	}
	if joinSibling.closeCalls != 1 {
		t.Fatalf("Join sibling Close calls = %d, want exactly 1 successful attempt", joinSibling.closeCalls)
	}
	if innerGroup.candidateEquality == nil || !innerGroup.candidateEquality.hasPendingCleanup() {
		t.Fatal("inner Group did not retain its failed leaf cleanup")
	}
	if join.pendingEquality == nil || !join.pendingEquality.hasPendingCleanup() {
		t.Fatal("Join did not retain the nested Group cleanup owner")
	}
	if outerGroup.inner == nil || !outerGroup.tableIteratorCleanupPending() {
		t.Fatal("outer Group did not retain the Join cleanup owner")
	}

	if err := outerGroup.Close(); err != nil {
		t.Fatalf("retry outer Group Close = %v, want successful cleanup", err)
	}
	if deepLeaf.calls != 2 || deepLeaf.pending {
		t.Fatalf("deep leaf after retry: calls=%d pending=%v, want 2 and false", deepLeaf.calls, deepLeaf.pending)
	}
	if joinSibling.closeCalls != 1 {
		t.Fatalf("successful Join sibling was closed again: calls=%d, want 1", joinSibling.closeCalls)
	}
	if innerGroup.candidateEquality != nil || join.pendingEquality != nil {
		t.Fatal("nested equality owners remain after retry")
	}
	if outerGroup.inner != nil || outerGroup.tableIteratorCleanupPending() {
		t.Fatal("outer Group retained Join after cleanup completed")
	}
}

type stagedFailureGroupEqualityCursor struct {
	calls int
	failures []error
	pending bool
}

func (it *stagedFailureGroupEqualityCursor) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *stagedFailureGroupEqualityCursor) Close() error {
	it.calls++
	if it.calls <= len(it.failures) {
		it.pending = true
		return it.failures[it.calls-1]
	}
	it.pending = false
	return nil
}

func (it *stagedFailureGroupEqualityCursor) tableIteratorCleanupPending() bool {
	return it.pending
}

func TestGroupJoinGroupCleanupRetainsOwnershipAcrossRepeatedFailures(t *testing.T) {
	firstFailure := errors.New("first cleanup retry failed")
	secondFailure := errors.New("second cleanup retry failed")
	leaf := &stagedFailureGroupEqualityCursor{
		failures: []error{firstFailure, secondFailure},
	}
	innerGroup := &localGroupStreamingIterator{
		candidateEquality: &valueEqualityState{
			pending: []valueEqualityPair{{leftTableIterator: leaf}},
		},
	}
	join := &streamJoinIterator{
		pendingEquality: &valueEqualityState{
			pending: []valueEqualityPair{{leftTableIterator: innerGroup}},
		},
	}
	outerGroup := &localGroupStreamingIterator{inner: join}

	for attempt, wantErr := range []error{firstFailure, secondFailure} {
		err := outerGroup.Close()
		if !errors.Is(err, wantErr) {
			t.Fatalf("Close attempt %d error = %v, want %v", attempt+1, err, wantErr)
		}
		if leaf.calls != attempt+1 || !leaf.pending {
			t.Fatalf("after attempt %d: leaf calls=%d pending=%v, want %d and true",
				attempt+1, leaf.calls, leaf.pending, attempt+1)
		}
		if innerGroup.candidateEquality == nil || !innerGroup.candidateEquality.hasPendingCleanup() {
			t.Fatalf("inner Group lost cleanup ownership after attempt %d", attempt+1)
		}
		if join.pendingEquality == nil || !join.pendingEquality.hasPendingCleanup() {
			t.Fatalf("Join lost cleanup ownership after attempt %d", attempt+1)
		}
		if outerGroup.inner == nil || !outerGroup.tableIteratorCleanupPending() {
			t.Fatalf("outer Group lost cleanup ownership after attempt %d", attempt+1)
		}
	}

	if err := outerGroup.Close(); err != nil {
		t.Fatalf("third Close attempt = %v, want successful cleanup", err)
	}
	if leaf.calls != 3 || leaf.pending {
		t.Fatalf("after successful retry: leaf calls=%d pending=%v, want 3 and false", leaf.calls, leaf.pending)
	}
	if innerGroup.candidateEquality != nil || join.pendingEquality != nil || outerGroup.inner != nil {
		t.Fatal("nested owners remain after the third cleanup attempt succeeds")
	}
	if err := outerGroup.Close(); err != nil {
		t.Fatalf("idempotent Close after cleanup = %v", err)
	}
	if leaf.calls != 3 {
		t.Fatalf("idempotent Close repeated leaf cleanup: calls=%d, want 3", leaf.calls)
	}
}

type failingNextRetryCloseIterator struct {
	nextErr error
	closeErr error
	closeCalls int
	pending bool
}

func (it *failingNextRetryCloseIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, it.nextErr
}

func (it *failingNextRetryCloseIterator) Close() error {
	it.closeCalls++
	if it.closeCalls == 1 {
		it.pending = true
		return it.closeErr
	}
	it.pending = false
	return nil
}

func (it *failingNextRetryCloseIterator) tableIteratorCleanupPending() bool {
	return it.pending
}

func TestLocalGroupTerminalNextErrorSurvivesRetryableCloseFailure(t *testing.T) {
	nextFailure := errors.New("group source Next failed")
	closeFailure := errors.New("group source Close failed")
	source := &failingNextRetryCloseIterator{nextErr: nextFailure, closeErr: closeFailure}
	iterator := &localGroupStreamingIterator{inner: source}

	_, _, err := iterator.Next(NewEvaluationContext())
	if !errors.Is(err, nextFailure) || !errors.Is(err, closeFailure) {
		t.Fatalf("Next error = %v, want both terminal Next and cleanup failures", err)
	}
	if source.closeCalls != 1 || !source.pending {
		t.Fatalf("source after terminal Next: closeCalls=%d pending=%v, want 1 and true", source.closeCalls, source.pending)
	}
	if !iterator.closed || iterator.inner == nil || !iterator.tableIteratorCleanupPending() {
		t.Fatal("Group did not retain its source while cleanup remained pending")
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("Close retry = %v, want successful cleanup", err)
	}
	if source.closeCalls != 2 || source.pending || iterator.inner != nil {
		t.Fatalf("source after Close retry: calls=%d pending=%v innerRetained=%v, want 2, false, false",
			source.closeCalls, source.pending, iterator.inner != nil)
	}

	_, _, err = iterator.Next(NewEvaluationContext())
	if !errors.Is(err, nextFailure) {
		t.Fatalf("Next after cleanup = %v, want preserved terminal Next failure", err)
	}
	if errors.Is(err, closeFailure) {
		t.Fatalf("Next after successful cleanup retained stale Close failure: %v", err)
	}
	if source.closeCalls != 2 {
		t.Fatalf("Next after Close replayed source cleanup: calls=%d, want 2", source.closeCalls)
	}

	_, _, replayedErr := iterator.Next(NewEvaluationContext())
	if !errors.Is(replayedErr, nextFailure) || errors.Is(replayedErr, closeFailure) {
		t.Fatalf("repeated Next after cleanup = %v, want stable terminal cause without repaired Close failure", replayedErr)
	}
	if source.closeCalls != 2 {
		t.Fatalf("repeated Next after Close replayed source cleanup: calls=%d, want 2", source.closeCalls)
	}
}

