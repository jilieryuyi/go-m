package runtime

import (
	"context"
	"errors"
	"testing"
)

type p8199JoinPipelineSource struct {
	row        Value
	nextCalls  int
	closeCalls int
}

func (it *p8199JoinPipelineSource) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.nextCalls == 1 {
		return it.row, true, nil
	}
	return Value{}, false, nil
}

func (it *p8199JoinPipelineSource) Close() error {
	it.closeCalls++
	return nil
}

func (it *p8199JoinPipelineSource) tableIteratorCleanupPending() bool { return false }

func TestJoinFilterProjectPipelineResumesAfterProjectedFieldCancellation(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	idCalls, payloadCalls, predicateCalls := 0, 0, 0
	leftRow := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			idCalls++
			return NumberFromInt64(42), nil
		})},
		{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			payloadCalls++
			if payloadCalls == 1 {
				cancel()
			}
			return TextValue("resumed-payload"), nil
		})},
		{Name: "keep", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return LogicalValue(true), nil
		})},
	})
	leftSource := &p8199JoinPipelineSource{row: leftRow}
	left, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "payload"}, {Name: "keep"}}, func() (TableRowIterator, error) {
		return leftSource, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(42)}, RecordField{Name: "label", Value: TextValue("matched")}),
	})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	predicate := FunctionValue(&NativeFunction{
		Name: "P8199KeepJoinedRow",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			predicateCalls++
			return LogicalValue(true), nil
		},
	})
	filtered, err := joined.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}
	projected, err := filtered.SelectColumnsLazy([]string{"id", "payload", "label"})
	if err != nil {
		t.Fatal(err)
	}

	plan := projected.Plan()
	if plan.Operation != "SelectColumns" || len(plan.Children) != 1 ||
		plan.Children[0].Operation != "Filter" ||
		len(plan.Children[0].Children) != 1 ||
		plan.Children[0].Children[0].Operation != "Join" {
		t.Fatalf("unexpected SelectColumns -> Filter -> Join plan: %#v", plan)
	}

	iterator, err := projected.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()
	row, ok, nextErr := iterator.Next(NewEvaluationContext())
	if nextErr != nil || !ok {
		t.Fatalf("first Next: ok=%t err=%v, want lazy projected joined row", ok, nextErr)
	}
	if idCalls != 1 || payloadCalls != 0 || predicateCalls != 1 || leftSource.nextCalls != 1 {
		t.Fatalf("after row publication id=%d payload=%d predicate=%d sourceNext=%d, want 1,0,1,1",
			idCalls, payloadCalls, predicateCalls, leftSource.nextCalls)
	}

	if _, found, fieldErr := row.FieldWithContext("payload", NewEvaluationContextWithContext(host)); !found ||
		!errors.Is(fieldErr, context.Canceled) {
		t.Fatalf("first payload demand: found=%t err=%v, want cancellation during lazy projected payload", found, fieldErr)
	}
	if idCalls != 1 || payloadCalls != 1 || predicateCalls != 1 || leftSource.nextCalls != 1 {
		t.Fatalf("after payload cancellation id=%d payload=%d predicate=%d sourceNext=%d, want 1,1,1,1",
			idCalls, payloadCalls, predicateCalls, leftSource.nextCalls)
	}

	id, found, fieldErr := row.FieldWithContext("id", NewEvaluationContext())
	if fieldErr != nil || !found || id.String() != "42" {
		t.Fatalf("projected id=(%v,%t,%v), want 42", id, found, fieldErr)
	}
	payload, payloadFound, fieldErr := row.FieldWithContext("payload", NewEvaluationContext())
	label, labelFound, labelErr := row.FieldWithContext("label", NewEvaluationContext())
	if fieldErr != nil || !payloadFound || payload.String() != `"resumed-payload"` ||
		labelErr != nil || !labelFound || label.String() != `"matched"` {
		t.Fatalf("projected result payload=%v/%t err=%v label=%v/%t err=%v",
			payload, payloadFound, fieldErr, label, labelFound, labelErr)
	}
	if idCalls != 1 || payloadCalls != 2 || predicateCalls != 1 || leftSource.nextCalls != 1 {
		t.Fatalf("after payload retry id=%d payload=%d predicate=%d sourceNext=%d, want 1,2,1,1",
			idCalls, payloadCalls, predicateCalls, leftSource.nextCalls)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF: ok=%t err=%v, want clean EOF", ok, err)
	}
	if leftSource.closeCalls != 1 {
		t.Fatalf("left source Close calls=%d, want exactly one", leftSource.closeCalls)
	}
}


func TestJoinFilterProjectDoesNotForceProjectedFieldsForRejectedRows(t *testing.T) {
	payloadCalls := 0
	predicateCalls := 0
	leftRow := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(9), nil
		})},
		{Name: "keep", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return LogicalValue(false), nil
		})},
		{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			payloadCalls++
			return TextValue("must-not-be-forced"), nil
		})},
	})
	source := &p8199JoinPipelineSource{row: leftRow}
	left, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "keep"}, {Name: "payload"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t,
			RecordField{Name: "key", Value: NumberFromInt64(9)},
			RecordField{Name: "label", Value: TextValue("matched")},
		),
	})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	predicate := FunctionValue(&NativeFunction{
		Name:       "RejectBeforeProjection",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func(args []Value, context *EvaluationContext) (Value, error) {
			predicateCalls++
			keep, found, fieldErr := args[0].FieldWithContext("keep", context)
			if fieldErr != nil {
				return Value{}, fieldErr
			}
			if !found {
				return Value{}, ErrTypeMismatch
			}
			return keep, nil
		},
	})
	filtered, err := joined.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}
	projected, err := filtered.SelectColumnsLazy([]string{"payload"})
	if err != nil {
		t.Fatal(err)
	}

	iterator, err := projected.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()
	if _, ok, nextErr := iterator.Next(NewEvaluationContext()); nextErr != nil || ok {
		t.Fatalf("Next = (ok=%t, err=%v), want clean EOF after Filter rejection", ok, nextErr)
	}
	if predicateCalls != 1 {
		t.Fatalf("predicate calls=%d, want 1", predicateCalls)
	}
	if payloadCalls != 0 {
		t.Fatalf("projected payload thunk calls=%d, want 0 for rejected row", payloadCalls)
	}
	if source.nextCalls != 2 || source.closeCalls != 1 {
		t.Fatalf("source calls/closes=%d/%d, want 2/1", source.nextCalls, source.closeCalls)
	}
}


type p10789JoinPipelineRows struct {
	rows       []Value
	index      int
	nextCalls  int
	closeCalls int
}

func (it *p10789JoinPipelineRows) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.index >= len(it.rows) {
		return Value{}, false, nil
	}
	row := it.rows[it.index]
	it.index++
	return row, true, nil
}

func (it *p10789JoinPipelineRows) Close() error {
	it.closeCalls++
	return nil
}

func (it *p10789JoinPipelineRows) tableIteratorCleanupPending() bool { return false }

func TestJoinFilterProjectSkipsRejectedPayloadAcrossMultipleRows(t *testing.T) {
	payloadCalls := []int{0, 0, 0}
	makeLeftRow := func(id int64, keep bool, index int) Value {
		return lazyRecordValue([]LazyRecordField{
			{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
				return NumberFromInt64(id), nil
			})},
			{Name: "keep", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
				return LogicalValue(keep), nil
			})},
			{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
				payloadCalls[index]++
				return TextValue("payload-" + NumberFromInt64(id).String()), nil
			})},
		})
	}
	source := &p10789JoinPipelineRows{rows: []Value{
		makeLeftRow(1, false, 0),
		makeLeftRow(2, true, 1),
		makeLeftRow(3, false, 2),
	}}
	left, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "keep"}, {Name: "payload"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(3)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	predicate := FunctionValue(&NativeFunction{
		Name: "P10789KeepSelectedRows",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func(args []Value, context *EvaluationContext) (Value, error) {
			keep, found, fieldErr := args[0].FieldWithContext("keep", context)
			if fieldErr != nil {
				return Value{}, fieldErr
			}
			if !found {
				return Value{}, ErrTypeMismatch
			}
			return keep, nil
		},
	})
	filtered, err := joined.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}
	projected, err := filtered.SelectColumnsLazy([]string{"id", "payload"})
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := projected.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("first Next: ok=%t err=%v, want the sole retained row", ok, err)
	}
	eval := NewEvaluationContext()
	id, idFound, idErr := row.FieldWithContext("id", eval)
	payload, payloadFound, payloadErr := row.FieldWithContext("payload", eval)
	if idErr != nil || !idFound || id.String() != "2" ||
		payloadErr != nil || !payloadFound || payload.String() != `"payload-2"` {
		t.Fatalf("retained row id=%v/%t err=%v payload=%v/%t err=%v",
			id, idFound, idErr, payload, payloadFound, payloadErr)
	}
	if payloadCalls[0] != 0 || payloadCalls[1] != 1 || payloadCalls[2] != 0 {
		t.Fatalf("payload thunk calls=%v, want [0 1 0]", payloadCalls)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF: ok=%t err=%v, want clean EOF", ok, err)
	}
	if source.nextCalls != 4 || source.closeCalls != 1 {
		t.Fatalf("source Next/Close=%d/%d, want 4/1", source.nextCalls, source.closeCalls)
	}
	if payloadCalls[0] != 0 || payloadCalls[1] != 1 || payloadCalls[2] != 0 {
		t.Fatalf("payload thunk calls after EOF=%v, want [0 1 0]", payloadCalls)
	}
}


func TestJoinProjectFilterKeepsPredicateDependenciesLazy(t *testing.T) {
	payloadCalls := []int{0, 0, 0}
	makeLeftRow := func(id int64, index int) Value {
		return lazyRecordValue([]LazyRecordField{
			{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
				return NumberFromInt64(id), nil
			})},
			{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
				payloadCalls[index]++
				return TextValue("payload-" + NumberFromInt64(id).String()), nil
			})},
		})
	}
	source := &p10789JoinPipelineRows{rows: []Value{
		makeLeftRow(1, 0),
		makeLeftRow(2, 1),
		makeLeftRow(3, 2),
	}}
	left, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "payload"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}, RecordField{Name: "label", Value: TextValue("one")}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)}, RecordField{Name: "label", Value: TextValue("two")}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(3)}, RecordField{Name: "label", Value: TextValue("three")}),
	})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	projected, err := joined.SelectColumnsLazy([]string{"id", "payload", "label"})
	if err != nil {
		t.Fatal(err)
	}
	predicateCalls := 0
	predicate := FunctionValue(&NativeFunction{
		Name: "P10790KeepIdTwo",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func(args []Value, context *EvaluationContext) (Value, error) {
			predicateCalls++
			id, found, fieldErr := args[0].FieldWithContext("id", context)
			if fieldErr != nil {
				return Value{}, fieldErr
			}
			if !found {
				return Value{}, ErrTypeMismatch
			}
			return LogicalValue(id.String() == "2"), nil
		},
	})
	filtered, err := projected.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}
	plan := filtered.Plan()
	if plan.Operation != "Filter" || len(plan.Children) != 1 ||
		plan.Children[0].Operation != "SelectColumns" ||
		len(plan.Children[0].Children) != 1 ||
		plan.Children[0].Children[0].Operation != "Join" {
		t.Fatalf("unexpected Join -> Project -> Filter plan: %#v", plan)
	}

	iterator, err := filtered.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()
	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("first Next: ok=%t err=%v, want only id=2 row", ok, err)
	}
	if payloadCalls[0] != 0 || payloadCalls[1] != 0 || payloadCalls[2] != 0 {
		t.Fatalf("payload calls after Filter output=%v, want [0 0 0] (projection remains lazy)", payloadCalls)
	}
	id, found, fieldErr := row.FieldWithContext("id", NewEvaluationContext())
	if fieldErr != nil || !found || id.String() != "2" {
		t.Fatalf("output id=(%v,%t,%v), want 2", id, found, fieldErr)
	}
	payload, found, fieldErr := row.FieldWithContext("payload", NewEvaluationContext())
	if fieldErr != nil || !found || payload.String() != `"payload-2"` {
		t.Fatalf("output payload=(%v,%t,%v), want payload-2", payload, found, fieldErr)
	}
	if payloadCalls[0] != 0 || payloadCalls[1] != 1 || payloadCalls[2] != 0 {
		t.Fatalf("payload calls after output read=%v, want [0 1 0]", payloadCalls)
	}
	if predicateCalls != 2 {
		t.Fatalf("predicate calls before first accepted row=%d, want 2 (stop at id=2)", predicateCalls)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF: ok=%t err=%v, want clean EOF", ok, err)
	}
	if predicateCalls != 3 {
		t.Fatalf("predicate calls after EOF=%d, want 3 (one per joined row)", predicateCalls)
	}
	if source.nextCalls != 4 || source.closeCalls != 1 {
		t.Fatalf("source Next/Close=%d/%d, want 4/1", source.nextCalls, source.closeCalls)
	}
	if payloadCalls[0] != 0 || payloadCalls[1] != 1 || payloadCalls[2] != 0 {
		t.Fatalf("payload calls after EOF=%v, want [0 1 0]", payloadCalls)
	}
}


// P10-791 exercises cancellation while a Filter predicate forces a nested
// lazy field from a preceding Project. The source row and completed field
// evaluation must survive so retry does not consume the Join input or rerun
// the already-completed predicate.
func TestJoinProjectFilterResumesAfterPredicateDependencyCancellation(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	keepCalls, predicateCalls := 0, 0
	nested := lazyRecordValue([]LazyRecordField{
		{Name: "keep", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			keepCalls++
			if keepCalls == 1 {
				cancel()
			}
			return LogicalValue(true), nil
		})},
	})
	leftRow := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(791), nil
		})},
		{Name: "meta", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return nested, nil
		})},
	})
	source := &p10789JoinPipelineRows{rows: []Value{leftRow}}
	left, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "meta"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(791)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	projected, err := joined.SelectColumnsLazy([]string{"id", "meta"})
	if err != nil {
		t.Fatal(err)
	}
	predicate := FunctionValue(&NativeFunction{
		Name: "P10791NestedProjectedDependency",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func(args []Value, context *EvaluationContext) (Value, error) {
			predicateCalls++
			meta, found, fieldErr := args[0].FieldWithContext("meta", context)
			if fieldErr != nil {
				return Value{}, fieldErr
			}
			if !found {
				return Value{}, ErrTypeMismatch
			}
			keep, found, fieldErr := meta.FieldWithContext("keep", context)
			if fieldErr != nil {
				return Value{}, fieldErr
			}
			if !found {
				return Value{}, ErrTypeMismatch
			}
			return keep, nil
		},
	})
	filtered, err := projected.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := filtered.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	if _, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(host)); ok ||
		!errors.Is(nextErr, context.Canceled) {
		t.Fatalf("first Next: ok=%t err=%v, want cancellation during nested predicate field", ok, nextErr)
	}
	if keepCalls != 1 || predicateCalls != 1 || source.nextCalls != 1 {
		t.Fatalf("after cancellation keep=%d predicate=%d sourceNext=%d, want 1,1,1",
			keepCalls, predicateCalls, source.nextCalls)
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("healthy retry: ok=%t err=%v, want retained joined row", ok, err)
	}
	id, found, fieldErr := row.FieldWithContext("id", NewEvaluationContext())
	if fieldErr != nil || !found || id.String() != "791" {
		t.Fatalf("retry row id=(%v,%t,%v), want 791", id, found, fieldErr)
	}
	if keepCalls != 1 || predicateCalls != 1 || source.nextCalls != 1 {
		t.Fatalf("after retry keep=%d predicate=%d sourceNext=%d, want unchanged 1,1,1",
			keepCalls, predicateCalls, source.nextCalls)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF: ok=%t err=%v, want clean EOF", ok, err)
	}
	if source.nextCalls != 2 || source.closeCalls != 1 {
		t.Fatalf("source Next/Close=%d/%d, want 2/1", source.nextCalls, source.closeCalls)
	}
}

// P10-792 covers a transient byte-budget failure while a Filter predicate
// forces a nested field from a preceding Project. The nested thunk must remain
// retryable, while the Join row remains pending and is not acquired twice.
func TestJoinProjectFilterResumesAfterPredicateDependencyByteBudgetFailure(t *testing.T) {
	keepCalls, predicateCalls := 0, 0
	nested := lazyRecordValue([]LazyRecordField{
		{Name: "keep", Thunk: NewThunk(func(eval *EvaluationContext) (Value, error) {
			keepCalls++
			if keepCalls == 1 {
				// Consume the remaining budget (or fail if upstream work has
				// already consumed it), then force a deterministic exhaustion.
				if err := eval.consumeBytes(eval.ByteLimit()); err != nil {
					return Value{}, err
				}
				return Value{}, eval.consumeBytes(1)
			}
			if err := eval.consumeBytes(1); err != nil {
				return Value{}, err
			}
			return LogicalValue(true), nil
		})},
	})
	leftRow := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(792), nil
		})},
		{Name: "meta", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return nested, nil
		})},
	})
	source := &p10789JoinPipelineRows{rows: []Value{leftRow}}
	left, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "meta"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(792)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	projected, err := joined.SelectColumnsLazy([]string{"id", "meta"})
	if err != nil {
		t.Fatal(err)
	}
	predicate := FunctionValue(&NativeFunction{
		Name: "P10792NestedProjectedDependencyBudget",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func(args []Value, eval *EvaluationContext) (Value, error) {
			predicateCalls++
			meta, found, fieldErr := args[0].FieldWithContext("meta", eval)
			if fieldErr != nil {
				return Value{}, fieldErr
			}
			if !found {
				return Value{}, ErrTypeMismatch
			}
			keep, found, fieldErr := meta.FieldWithContext("keep", eval)
			if fieldErr != nil {
				return Value{}, fieldErr
			}
			if !found {
				return Value{}, ErrTypeMismatch
			}
			return keep, nil
		},
	})
	filtered, err := projected.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := filtered.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	limited := NewEvaluationContextWithLimits(nil, 100, 4096)
	if _, ok, nextErr := iterator.Next(limited); ok || !errors.Is(nextErr, ErrEvaluationByteLimit) {
		t.Fatalf("limited Next: ok=%t err=%v, want nested dependency byte-budget failure", ok, nextErr)
	}
	if keepCalls != 1 || predicateCalls != 1 || source.nextCalls != 1 {
		t.Fatalf("after budget failure keep=%d predicate=%d sourceNext=%d, want 1,1,1",
			keepCalls, predicateCalls, source.nextCalls)
	}
	if got := limited.BytesConsumed(); got == 0 {
		t.Fatal("limited context consumed no bytes; budget failure did not exercise accounting")
	}

	retryContext := NewEvaluationContext()
	row, ok, err := iterator.Next(retryContext)
	if err != nil || !ok {
		t.Fatalf("healthy retry: ok=%t err=%v, want retained joined row", ok, err)
	}
	if keepCalls != 2 || predicateCalls != 2 || source.nextCalls != 1 {
		t.Fatalf("after retry keep=%d predicate=%d sourceNext=%d, want 2,2,1",
			keepCalls, predicateCalls, source.nextCalls)
	}
	meta, found, fieldErr := row.FieldWithContext("meta", retryContext)
	if fieldErr != nil || !found {
		t.Fatalf("meta=(found %t, err %v), want projected nested record", found, fieldErr)
	}
	keep, found, fieldErr := meta.FieldWithContext("keep", retryContext)
	if fieldErr != nil || !found || keep.String() != "true" {
		t.Fatalf("meta.keep=(%v, found %t, err %v), want true", keep, found, fieldErr)
	}
	if keepCalls != 2 {
		t.Fatalf("completed nested thunk evaluated %d times after output read, want 2 total", keepCalls)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF: ok=%t err=%v, want clean EOF", ok, err)
	}
	if source.nextCalls != 2 || source.closeCalls != 1 {
		t.Fatalf("source Next/Close=%d/%d, want 2/1", source.nextCalls, source.closeCalls)
	}
}

// P10-793 distinguishes a completed nested dependency from an uncommitted
// Filter predicate. The first predicate forces and completes meta.keep, then
// exhausts its context budget before returning. A fresh context must rerun the
// predicate while reusing the completed nested thunk and retained Join row.
func TestJoinProjectFilterRetriesPredicateAfterDependencyCompletionBudgetFailure(t *testing.T) {
	keepCalls, predicateCalls := 0, 0
	nested := lazyRecordValue([]LazyRecordField{
		{Name: "keep", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			keepCalls++
			return LogicalValue(true), nil
		})},
	})
	leftRow := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(793), nil
		})},
		{Name: "meta", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return nested, nil
		})},
	})
	source := &p10789JoinPipelineRows{rows: []Value{leftRow}}
	left, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "meta"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(793)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	projected, err := joined.SelectColumnsLazy([]string{"id", "meta"})
	if err != nil {
		t.Fatal(err)
	}
	predicate := FunctionValue(&NativeFunction{
		Name: "P10793CompletedDependencyBeforePredicateCommit",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func(args []Value, eval *EvaluationContext) (Value, error) {
			predicateCalls++
			meta, found, fieldErr := args[0].FieldWithContext("meta", eval)
			if fieldErr != nil {
				return Value{}, fieldErr
			}
			if !found {
				return Value{}, ErrTypeMismatch
			}
			keep, found, fieldErr := meta.FieldWithContext("keep", eval)
			if fieldErr != nil {
				return Value{}, fieldErr
			}
			if !found {
				return Value{}, ErrTypeMismatch
			}
			if predicateCalls == 1 {
				// The nested field is now successfully memoized. Exhaust the
				// current context only after that commit boundary.
				if budgetErr := eval.consumeBytes(eval.ByteLimit()); budgetErr != nil {
					return Value{}, budgetErr
				}
				return Value{}, eval.consumeBytes(1)
			}
			return keep, nil
		},
	})
	filtered, err := projected.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := filtered.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	limited := NewEvaluationContextWithLimits(nil, 100, 4096)
	if _, ok, nextErr := iterator.Next(limited); ok || !errors.Is(nextErr, ErrEvaluationByteLimit) {
		t.Fatalf("limited Next: ok=%t err=%v, want post-dependency predicate budget failure", ok, nextErr)
	}
	if keepCalls != 1 || predicateCalls != 1 || source.nextCalls != 1 {
		t.Fatalf("after failure keep=%d predicate=%d sourceNext=%d, want 1,1,1",
			keepCalls, predicateCalls, source.nextCalls)
	}
	if got := limited.BytesConsumed(); got == 0 {
		t.Fatal("limited context consumed no bytes; budget failure did not exercise accounting")
	}

	retryContext := NewEvaluationContext()
	row, ok, err := iterator.Next(retryContext)
	if err != nil || !ok {
		t.Fatalf("healthy retry: ok=%t err=%v, want retained joined row", ok, err)
	}
	if keepCalls != 1 || predicateCalls != 2 || source.nextCalls != 1 {
		t.Fatalf("after retry keep=%d predicate=%d sourceNext=%d, want 1,2,1",
			keepCalls, predicateCalls, source.nextCalls)
	}
	meta, found, fieldErr := row.FieldWithContext("meta", retryContext)
	if fieldErr != nil || !found {
		t.Fatalf("meta=(found %t, err %v), want projected nested record", found, fieldErr)
	}
	keep, found, fieldErr := meta.FieldWithContext("keep", retryContext)
	if fieldErr != nil || !found || keep.String() != "true" {
		t.Fatalf("meta.keep=(%v, found %t, err %v), want true", keep, found, fieldErr)
	}
	if keepCalls != 1 {
		t.Fatalf("completed nested thunk evaluated %d times, want exactly once", keepCalls)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF: ok=%t err=%v, want clean EOF", ok, err)
	}
	if source.nextCalls != 2 || source.closeCalls != 1 {
		t.Fatalf("source Next/Close=%d/%d, want 2/1", source.nextCalls, source.closeCalls)
	}
}

// P10-794 exercises two independent row-level cancellation boundaries in one
// Join -> Project -> Filter iterator. Each nested dependency completes before
// canceling its consumer context. The next context must observe the committed
// predicate/output state and continue with the following row, not replay it.
func TestJoinProjectFilterContinuesAcrossRepeatedRowDependencyCancellations(t *testing.T) {
	var activeCancel context.CancelFunc
	keepCalls := []int{0, 0}
	predicateCalls := []int{0, 0}
	makeRow := func(id int64, index int) Value {
		nested := lazyRecordValue([]LazyRecordField{
			{Name: "keep", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
				keepCalls[index]++
				if keepCalls[index] == 1 && activeCancel != nil {
					activeCancel()
				}
				return LogicalValue(true), nil
			})},
		})
		return lazyRecordValue([]LazyRecordField{
			{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
				return NumberFromInt64(id), nil
			})},
			{Name: "meta", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
				return nested, nil
			})},
		})
	}
	source := &p10789JoinPipelineRows{rows: []Value{makeRow(7941, 0), makeRow(7942, 1)}}
	left, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "meta"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(7941)}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(7942)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	projected, err := joined.SelectColumnsLazy([]string{"id", "meta"})
	if err != nil {
		t.Fatal(err)
	}
	predicate := FunctionValue(&NativeFunction{
		Name: "P10794RepeatedRowDependencyCancellation",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func(args []Value, eval *EvaluationContext) (Value, error) {
			idValue, found, fieldErr := args[0].FieldWithContext("id", eval)
			if fieldErr != nil {
				return Value{}, fieldErr
			}
			if !found {
				return Value{}, ErrTypeMismatch
			}
			index := 0
			if idValue.String() == "7942" {
				index = 1
			}
			predicateCalls[index]++
			meta, found, fieldErr := args[0].FieldWithContext("meta", eval)
			if fieldErr != nil {
				return Value{}, fieldErr
			}
			if !found {
				return Value{}, ErrTypeMismatch
			}
			keep, found, fieldErr := meta.FieldWithContext("keep", eval)
			if fieldErr != nil {
				return Value{}, fieldErr
			}
			if !found {
				return Value{}, ErrTypeMismatch
			}
			return keep, nil
		},
	})
	filtered, err := projected.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := filtered.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	for index, wantID := range []string{"7941", "7942"} {
		host, cancel := context.WithCancel(context.Background())
		activeCancel = cancel
		_, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(host))
		activeCancel = nil
		cancel()
		if ok || !errors.Is(nextErr, context.Canceled) {
			t.Fatalf("row %d cancellation: ok=%t err=%v, want cancellation after dependency completion", index, ok, nextErr)
		}
		if keepCalls[index] != 1 || predicateCalls[index] != 1 {
			t.Fatalf("row %d after cancellation keep=%d predicate=%d, want 1,1",
				index, keepCalls[index], predicateCalls[index])
		}
		if source.nextCalls != index+1 {
			t.Fatalf("source Next calls after row %d cancellation=%d, want %d",
				index, source.nextCalls, index+1)
		}

		row, ok, err := iterator.Next(NewEvaluationContext())
		if err != nil || !ok {
			t.Fatalf("row %d retry: ok=%t err=%v, want committed row %s", index, ok, err, wantID)
		}
		id, found, fieldErr := row.FieldWithContext("id", NewEvaluationContext())
		if fieldErr != nil || !found || id.String() != wantID {
			t.Fatalf("row %d id=(%v,%t,%v), want %s", index, id, found, fieldErr, wantID)
		}
		if keepCalls[index] != 1 || predicateCalls[index] != 1 {
			t.Fatalf("row %d replayed after cancellation: keep=%d predicate=%d, want 1,1",
				index, keepCalls[index], predicateCalls[index])
		}
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF: ok=%t err=%v, want clean EOF", ok, err)
	}
	if source.nextCalls != 3 || source.closeCalls != 1 {
		t.Fatalf("source Next/Close=%d/%d, want 3/1", source.nextCalls, source.closeCalls)
	}
}

// P10-795 verifies that a committed output row remains committed when the
// following row's Filter predicate fails after completing a nested dependency.
// A third EvaluationContext must resume the second row without reacquiring its
// source row or re-evaluating the successfully memoized dependency.
func TestJoinProjectFilterBudgetRetryAfterPreviousRowCommit(t *testing.T) {
	keepCalls := []int{0, 0}
	predicateCalls := []int{0, 0}
	makeRow := func(id int64, index int) Value {
		nested := lazyRecordValue([]LazyRecordField{
			{Name: "keep", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
				keepCalls[index]++
				return LogicalValue(true), nil
			})},
		})
		return lazyRecordValue([]LazyRecordField{
			{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
				return NumberFromInt64(id), nil
			})},
			{Name: "meta", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
				return nested, nil
			})},
		})
	}
	source := &p10789JoinPipelineRows{rows: []Value{makeRow(7951, 0), makeRow(7952, 1)}}
	left, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "meta"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil { t.Fatal(err) }
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(7951)}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(7952)}),
	})
	if err != nil { t.Fatal(err) }
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil { t.Fatal(err) }
	projected, err := joined.SelectColumnsLazy([]string{"id", "meta"})
	if err != nil { t.Fatal(err) }
	predicate := FunctionValue(&NativeFunction{
		Name: "P10795BudgetRetryAfterCommittedOutput",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func(args []Value, eval *EvaluationContext) (Value, error) {
			id, found, fieldErr := args[0].FieldWithContext("id", eval)
			if fieldErr != nil { return Value{}, fieldErr }
			if !found { return Value{}, ErrTypeMismatch }
			index := 0
			if id.String() == "7952" { index = 1 }
			predicateCalls[index]++
			meta, found, fieldErr := args[0].FieldWithContext("meta", eval)
			if fieldErr != nil { return Value{}, fieldErr }
			if !found { return Value{}, ErrTypeMismatch }
			keep, found, fieldErr := meta.FieldWithContext("keep", eval)
			if fieldErr != nil { return Value{}, fieldErr }
			if !found { return Value{}, ErrTypeMismatch }
			if index == 1 && predicateCalls[index] == 1 {
				// The nested thunk has completed. Exhaust this context before
				// Filter can publish the second row's predicate result.
				if budgetErr := eval.consumeBytes(eval.ByteLimit()); budgetErr != nil {
					return Value{}, budgetErr
				}
				return Value{}, eval.consumeBytes(1)
			}
			return keep, nil
		},
	})
	filtered, err := projected.SelectRowsLazy(predicate)
	if err != nil { t.Fatal(err) }
	iterator, err := filtered.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()

	first, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("first row: ok=%t err=%v, want committed row 7951", ok, err) }
	firstID, found, fieldErr := first.FieldWithContext("id", NewEvaluationContext())
	if fieldErr != nil || !found || firstID.String() != "7951" {
		t.Fatalf("first row id=(%v,%t,%v), want 7951", firstID, found, fieldErr)
	}
	if predicateCalls[0] != 1 || keepCalls[0] != 1 || source.nextCalls != 1 {
		t.Fatalf("after first commit predicate=%v keep=%v sourceNext=%d, want [1 0], [1 0], 1",
			predicateCalls, keepCalls, source.nextCalls)
	}

	limited := NewEvaluationContextWithLimits(nil, 100, 4096)
	if _, ok, nextErr := iterator.Next(limited); ok || !errors.Is(nextErr, ErrEvaluationByteLimit) {
		t.Fatalf("second row limited Next: ok=%t err=%v, want post-dependency byte-budget failure", ok, nextErr)
	}
	if predicateCalls[1] != 1 || keepCalls[1] != 1 || source.nextCalls != 2 {
		t.Fatalf("after second-row failure predicate=%v keep=%v sourceNext=%d, want [1 1], [1 1], 2",
			predicateCalls, keepCalls, source.nextCalls)
	}
	if limited.BytesConsumed() == 0 { t.Fatal("limited context consumed no bytes; expected budget accounting") }

	retryContext := NewEvaluationContext()
	second, ok, err := iterator.Next(retryContext)
	if err != nil || !ok { t.Fatalf("third-context retry: ok=%t err=%v, want retained row 7952", ok, err) }
	secondID, found, fieldErr := second.FieldWithContext("id", retryContext)
	if fieldErr != nil || !found || secondID.String() != "7952" {
		t.Fatalf("second row id=(%v,%t,%v), want 7952", secondID, found, fieldErr)
	}
	if predicateCalls[0] != 1 || predicateCalls[1] != 2 || keepCalls[0] != 1 ||
		keepCalls[1] != 1 || source.nextCalls != 2 {
		t.Fatalf("after retry predicate=%v keep=%v sourceNext=%d, want [1 2], [1 1], 2",
			predicateCalls, keepCalls, source.nextCalls)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF: ok=%t err=%v, want clean EOF", ok, err)
	}
	if source.nextCalls != 3 || source.closeCalls != 1 {
		t.Fatalf("source Next/Close=%d/%d, want 3/1", source.nextCalls, source.closeCalls)
	}
}
