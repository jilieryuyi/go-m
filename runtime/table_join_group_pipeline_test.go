package runtime

import (
	"context"
	"errors"
	"testing"
)

type joinGroupLifecycleIterator struct {
	rows []Value
	index int
	closes *int
}

func (it *joinGroupLifecycleIterator) Next(ctx *EvaluationContext) (Value, bool, error) {
	if ctx != nil {
		if err := ctx.HostContext().Err(); err != nil {
			return Value{}, false, err
		}
	}
	if it.index >= len(it.rows) {
		return Value{}, false, nil
	}
	row := it.rows[it.index]
	it.index++
	return row, true, nil
}

func (it *joinGroupLifecycleIterator) Close() error {
	if it.closes != nil {
		*it.closes++
	}
	it.rows = nil
	return nil
}

// The fixture emits immutable records that are already normalized against
// the table schema. Avoid charging a second normalization workspace when a
// test measures only the Join build snapshot and hash-index reservation.
func (it *joinGroupLifecycleIterator) tableRowsAlreadyNormalized() {}
func (it *joinGroupLifecycleIterator) tableIteratorCleanupPending() bool { return false }

func joinGroupCountAggregation() TableAggregation {
	return joinGroupCountAggregationWithObserver(nil)
}

func joinGroupCountAggregationWithObserver(observer func(before, after int64, count int64, err error)) TableAggregation {
	return TableAggregation{
		Name: "rowCount",
		Function: FunctionValue(&NativeFunction{
			Name: "CountGroupRows",
			Parameters: []NativeParameter{{Name: "group"}},
			Contextual: func(args []Value, ctx *EvaluationContext) (Value, error) {
				group, ok := args[0].Table()
				if !ok {
					return Value{}, ErrTypeMismatch
				}
				before := ctx.BytesConsumed()
				count, err := group.CountRows(ctx)
				if observer != nil {
					observer(before, ctx.BytesConsumed(), count, err)
				}
				if err != nil {
					return Value{}, err
				}
				return NumberFromInt64(int64(count)), nil
			},
		}),
	}
}

func joinGroupPipelineTables(t *testing.T, leftCloses, rightCloses *int) (*Table, *Table) {
	t.Helper()
	leftRows := []Value{
		mustRecord(t, RecordField{Name: "dept_id", Value: NumberFromInt64(1)}, RecordField{Name: "amount", Value: NumberFromInt64(5)}),
		mustRecord(t, RecordField{Name: "dept_id", Value: NumberFromInt64(1)}, RecordField{Name: "amount", Value: NumberFromInt64(7)}),
		mustRecord(t, RecordField{Name: "dept_id", Value: NumberFromInt64(2)}, RecordField{Name: "amount", Value: NumberFromInt64(3)}),
		mustRecord(t, RecordField{Name: "dept_id", Value: NumberFromInt64(2)}, RecordField{Name: "amount", Value: NumberFromInt64(4)}),
	}
	rightRows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "region", Value: TextValue("North")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "region", Value: TextValue("South")}),
	}
	left, err := NewLazyTable([]TableColumn{{Name: "dept_id"}, {Name: "amount"}}, func() (TableRowIterator, error) {
		return &joinGroupLifecycleIterator{rows: append([]Value(nil), leftRows...), closes: leftCloses}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "region"}}, func() (TableRowIterator, error) {
		return &joinGroupLifecycleIterator{rows: append([]Value(nil), rightRows...), closes: rightCloses}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return left, right
}

func TestJoinThenLocalGroupAggregateComposition(t *testing.T) {
	leftCloses, rightCloses := 0, 0
	left, right := joinGroupPipelineTables(t, &leftCloses, &rightCloses)
	joined, err := left.JoinLazy(right, []string{"dept_id"}, []string{"id"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	grouped, err := joined.GroupLocalStreaming([]string{"region"}, []TableAggregation{joinGroupCountAggregation()})
	if err != nil {
		t.Fatal(err)
	}

	plan := grouped.Plan()
	if plan.Operation != "Group" || len(plan.Children) != 1 || plan.Children[0].Operation != "Join" {
		t.Fatalf("unexpected composed plan: %#v", plan)
	}
	result, err := grouped.Materialize(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if result.RowCount() != 2 {
		t.Fatalf("group count = %d, want 2", result.RowCount())
	}
	want := []struct {
		region string
		count string
	}{{"North", "2"}, {"South", "2"}}
	for i, row := range result.Rows() {
		region, _ := row.Field("region")
		count, _ := row.Field("rowCount")
		gotRegion, _ := region.Text()
		if gotRegion != want[i].region || count.String() != want[i].count {
			t.Fatalf("group %d = (%q, %s), want (%q, %s)", i, gotRegion, count, want[i].region, want[i].count)
		}
	}
	if leftCloses != 1 || rightCloses != 1 {
		t.Fatalf("source close counts: left=%d right=%d, want one each", leftCloses, rightCloses)
	}
}

func TestJoinThenLocalGroupEarlyCloseReleasesBothSources(t *testing.T) {
	leftCloses, rightCloses := 0, 0
	left, right := joinGroupPipelineTables(t, &leftCloses, &rightCloses)
	joined, err := left.JoinLazy(right, []string{"dept_id"}, []string{"id"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	grouped, err := joined.GroupLocalStreaming([]string{"region"}, []TableAggregation{joinGroupCountAggregation()})
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := grouped.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("first grouped row: ok=%v err=%v", ok, err)
	}
	region, _ := row.Field("region")
	if got, _ := region.Text(); got != "North" {
		t.Fatalf("first region = %v, want North", region)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if leftCloses != 1 || rightCloses != 1 {
		t.Fatalf("early-close counts: left=%d right=%d, want one each", leftCloses, rightCloses)
	}
}


func TestJoinFilterProjectGroupCancellationClosesBothSources(t *testing.T) {
	leftCloses, rightCloses := 0, 0
	left, right := joinGroupPipelineTables(t, &leftCloses, &rightCloses)
	joined, err := left.JoinLazy(right, []string{"dept_id"}, []string{"id"}, JoinKindInner)
	if err != nil { t.Fatal(err) }
	ctx, cancel := context.WithCancel(context.Background())
	predicate := FunctionValue(&NativeFunction{Name: "CancelAfterFirstJoinedRow", Parameters: []NativeParameter{{Name: "row"}}, Contextual: func([]Value, *EvaluationContext) (Value, error) { cancel(); return LogicalValue(true), nil }})
	filtered, err := joined.SelectRowsLazy(predicate)
	if err != nil { t.Fatal(err) }
	projected, err := filtered.SelectColumnsLazy([]string{"region", "amount"})
	if err != nil { t.Fatal(err) }
	grouped, err := projected.GroupLocalStreaming([]string{"region"}, []TableAggregation{joinGroupCountAggregation()})
	if err != nil { t.Fatal(err) }
	iterator, err := grouped.Iterate()
	if err != nil { t.Fatal(err) }
	_, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(ctx))
	if ok || !errors.Is(nextErr, context.Canceled) { t.Fatalf("Next: ok=%v err=%v, want context.Canceled", ok, nextErr) }
	// Cancellation is transient for this pipeline: the completed filter
	// decision and Join probe cursor remain available for a fresh-context
	// retry. The build-side source has already been materialized and closed;
	// the probe-side source must remain open until the consumer closes.
	if leftCloses != 0 || rightCloses != 1 { t.Fatalf("sources while suspended: left=%d right=%d, want 0 and 1", leftCloses, rightCloses) }
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	if leftCloses != 1 || rightCloses != 1 { t.Fatalf("cancellation close counts after explicit Close: left=%d right=%d, want one each", leftCloses, rightCloses) }
}


func TestJoinBuildBudgetFailureRetainsSourcesAndRetriesWithFreshContext(t *testing.T) {
	leftCloses, rightCloses := 0, 0
	left, right := joinGroupPipelineTables(t, &leftCloses, &rightCloses)
	joined, err := left.JoinLazy(right, []string{"dept_id"}, []string{"id"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := joined.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	// Measure the exact retained cost of materializing an equivalent build
	// source. The retry budget must admit that complete snapshot but leave no
	// room for the 64-byte hash-index header. A tiny fixed budget can fail in
	// the snapshot schema stage and would legitimately reopen the build source
	// on retry, so it does not exercise retained-snapshot retry behavior.
	_, budgetProbe := joinGroupPipelineTables(t, nil, nil)
	baselineContext := NewEvaluationContext()
	if _, err := budgetProbe.Materialize(baselineContext, 0); err != nil {
		t.Fatalf("measure build snapshot budget: %v", err)
	}
	snapshotBytes := baselineContext.BytesConsumed()
	ctx := NewEvaluationContextWithLimits(nil, 100, snapshotBytes)
	_, ok, firstErr := iterator.Next(ctx)
	if ok || !errors.Is(firstErr, ErrEvaluationByteLimit) {
		t.Fatalf("first Next: ok=%v err=%v, want byte budget error", ok, firstErr)
	}
	if leftCloses != 0 || rightCloses != 1 {
		t.Fatalf("after retryable budget failure: left=%d right=%d; want 0 and 1", leftCloses, rightCloses)
	}

	_, ok, retryErr := iterator.Next(NewEvaluationContextWithLimits(nil, 100, 1<<20))
	if retryErr != nil || !ok {
		t.Fatalf("retry Next: ok=%v err=%v, want joined row", ok, retryErr)
	}
	if leftCloses != 0 || rightCloses != 1 {
		t.Fatalf("after first joined row: left=%d right=%d; want 0 and 1", leftCloses, rightCloses)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if leftCloses != 1 || rightCloses != 1 {
		t.Fatalf("after explicit close: left=%d right=%d; want one each", leftCloses, rightCloses)
	}
}

func TestJoinGroupFilterProjectCompositionAcrossTraversals(t *testing.T) {
	leftCloses, rightCloses := 0, 0
	left, right := joinGroupPipelineTables(t, &leftCloses, &rightCloses)
	joined, err := left.JoinLazy(right, []string{"dept_id"}, []string{"id"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	grouped, err := joined.GroupLocalStreaming([]string{"region"}, []TableAggregation{joinGroupCountAggregation()})
	if err != nil {
		t.Fatal(err)
	}
	predicate := FunctionValue(&NativeFunction{
		Name: "KeepGroupsWithTwoRows",
		Parameters: []NativeParameter{{Name: "group"}},
		Contextual: func(args []Value, ctx *EvaluationContext) (Value, error) {
			count, found, fieldErr := args[0].FieldWithContext("rowCount", ctx)
			if fieldErr != nil {
				return Value{}, fieldErr
			}
			if !found {
				return Value{}, errors.New("group row is missing rowCount")
			}
			return LogicalValue(count.String() == "2"), nil
		},
	})
	filtered, err := grouped.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}
	projected, err := filtered.SelectColumnsLazy([]string{"region"})
	if err != nil {
		t.Fatal(err)
	}

	// A consumer may stop after the first group. The complete composed
	// pipeline must still be repeatable and must reopen both source factories.
	first, err := projected.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	row, ok, err := first.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("first traversal: ok=%v err=%v", ok, err)
	}
	region, found := row.Field("region")
	if !found {
		t.Fatal("first traversal row is missing region")
	}
	if got, _ := region.Text(); got != "North" {
		t.Fatalf("first traversal region=%v, want North", region)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	if leftCloses != 1 || rightCloses != 1 {
		t.Fatalf("after early close: left=%d right=%d, want one each", leftCloses, rightCloses)
	}

	result, err := projected.Materialize(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatalf("second traversal: %v", err)
	}
	if result.RowCount() != 2 {
		t.Fatalf("second traversal rows=%d, want 2", result.RowCount())
	}
	for i, want := range []string{"North", "South"} {
		value, found := result.rows[i].Field("region")
		if !found {
			t.Fatalf("row %d is missing region", i)
		}
		if got, _ := value.Text(); got != want {
			t.Fatalf("row %d region=%q, want %q", i, got, want)
		}
	}
	if leftCloses != 2 || rightCloses != 2 {
		t.Fatalf("after repeated traversal: left=%d right=%d, want two closes each", leftCloses, rightCloses)
	}
}


func TestJoinThenGroupRetriesCompletedAggregationWithoutReplayingPipeline(t *testing.T) {
	leftCloses, rightCloses := 0, 0
	left, right := joinGroupPipelineTables(t, &leftCloses, &rightCloses)
	joined, err := left.JoinLazy(right, []string{"dept_id"}, []string{"id"}, JoinKindInner)
	if err != nil { t.Fatal(err) }

	host, cancel := context.WithCancel(context.Background())
	callbackCalls := 0
	aggregation := TableAggregation{
		Name: "rowCount",
		Function: FunctionValue(&NativeFunction{
			Name: "CancelFirstGroupAggregation",
			Parameters: []NativeParameter{{Name: "group"}},
			Contextual: func(args []Value, ctx *EvaluationContext) (Value, error) {
				callbackCalls++
				group, ok := args[0].Table()
				if !ok { return Value{}, ErrTypeMismatch }
				count, countErr := group.CountRows(ctx)
				if countErr != nil { return Value{}, countErr }
				if callbackCalls == 1 { cancel() }
				return NumberFromInt64(int64(count)), nil
			},
		}),
	}
	grouped, err := joined.GroupLocalStreaming([]string{"region"}, []TableAggregation{aggregation})
	if err != nil { t.Fatal(err) }
	iterator, err := grouped.Iterate()
	if err != nil { t.Fatal(err) }

	if _, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(nextErr, context.Canceled) {
		t.Fatalf("first pipeline Next: ok=%v err=%v, want cancellation after first aggregation", ok, nextErr)
	}
	if callbackCalls != 1 {
		t.Fatalf("aggregation callback calls after cancellation = %d, want 1", callbackCalls)
	}
	// The Join and both source iterators remain owned by the Group pipeline
	// until the consumer resumes or closes it.
	if leftCloses != 0 || rightCloses != 1 {
		t.Fatalf("source closes while pipeline is suspended: left=%d right=%d, want 0 and 1", leftCloses, rightCloses)
	}

	first, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("retry first group: ok=%v err=%v", ok, err) }
	region, _ := first.Field("region")
	count, _ := first.Field("rowCount")
	if got, _ := region.Text(); got != "North" || count.String() != "2" {
		t.Fatalf("retry first group = (%v, %v), want (North, 2)", region, count)
	}

	second, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("second group: ok=%v err=%v", ok, err) }
	region, _ = second.Field("region")
	count, _ = second.Field("rowCount")
	if got, _ := region.Text(); got != "South" || count.String() != "2" {
		t.Fatalf("second group = (%v, %v), want (South, 2)", region, count)
	}
	if callbackCalls != 2 {
		t.Fatalf("aggregation callback calls after both groups = %d, want exactly 2", callbackCalls)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("pipeline EOF: ok=%v err=%v", ok, err)
	}
	if leftCloses != 1 || rightCloses != 1 {
		t.Fatalf("source closes after pipeline completion: left=%d right=%d, want exactly one each", leftCloses, rightCloses)
	}
}


// P7-428 verifies cancellation recovery across Join -> Group -> Filter -> Project.
// The filter callback cancels after deciding to keep the first grouped row;
// the fused filter/project iterator must retain that decision and projected
// input row so retry neither replays Group aggregation nor invokes the predicate.
func TestJoinGroupFilterProjectRetriesCompletedFilterDecision(t *testing.T) {
	leftCloses, rightCloses := 0, 0
	left, right := joinGroupPipelineTables(t, &leftCloses, &rightCloses)
	joined, err := left.JoinLazy(right, []string{"dept_id"}, []string{"id"}, JoinKindInner)
	if err != nil { t.Fatal(err) }

	aggregationCalls := 0
	aggregation := TableAggregation{
		Name: "rowCount",
		Function: FunctionValue(&NativeFunction{
			Name: "CountGroupRowsWithCounter",
			Parameters: []NativeParameter{{Name: "group"}},
			Contextual: func(args []Value, ctx *EvaluationContext) (Value, error) {
				aggregationCalls++
				group, ok := args[0].Table()
				if !ok { return Value{}, ErrTypeMismatch }
				count, countErr := group.CountRows(ctx)
				if countErr != nil { return Value{}, countErr }
				return NumberFromInt64(int64(count)), nil
			},
		}),
	}
	grouped, err := joined.GroupLocalStreaming([]string{"region"}, []TableAggregation{aggregation})
	if err != nil { t.Fatal(err) }

	host, cancel := context.WithCancel(context.Background())
	predicateCalls := 0
	predicate := FunctionValue(&NativeFunction{
		Name: "KeepGroupedRowsAndCancelOnce",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func(args []Value, ctx *EvaluationContext) (Value, error) {
			predicateCalls++
			count, found, fieldErr := args[0].FieldWithContext("rowCount", ctx)
			if fieldErr != nil { return Value{}, fieldErr }
			if !found { return Value{}, errors.New("group row is missing rowCount") }
			if count.String() != "2" { return LogicalValue(false), nil }
			if predicateCalls == 1 { cancel() }
			return LogicalValue(true), nil
		},
	})
	filtered, err := grouped.SelectRowsLazy(predicate)
	if err != nil { t.Fatal(err) }
	projected, err := filtered.SelectColumnsLazy([]string{"region"})
	if err != nil { t.Fatal(err) }

	iterator, err := projected.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()

	if _, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(nextErr, context.Canceled) {
		t.Fatalf("first pipeline Next: ok=%v err=%v, want cancellation after filter decision", ok, nextErr)
	}
	if predicateCalls != 1 || aggregationCalls != 1 {
		t.Fatalf("calls after cancellation: predicate=%d aggregation=%d, want 1 and 1", predicateCalls, aggregationCalls)
	}
	// Build-side materialization is complete, while the probe source remains
	// owned by the suspended downstream pipeline.
	if leftCloses != 0 || rightCloses != 1 {
		t.Fatalf("source closes while suspended: left=%d right=%d, want 0 and 1", leftCloses, rightCloses)
	}

	first, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("retry first projected row: ok=%v err=%v", ok, err) }
	region, found := first.Field("region")
	if !found { t.Fatal("projected row is missing region") }
	if got, _ := region.Text(); got != "North" { t.Fatalf("first region=%q, want North", got) }
	if predicateCalls != 1 || aggregationCalls != 1 {
		t.Fatalf("retry replayed committed work: predicate=%d aggregation=%d, want 1 and 1", predicateCalls, aggregationCalls)
	}

	second, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("second projected row: ok=%v err=%v", ok, err) }
	region, found = second.Field("region")
	if !found { t.Fatal("second projected row is missing region") }
	if got, _ := region.Text(); got != "South" { t.Fatalf("second region=%q, want South", got) }
	if predicateCalls != 2 || aggregationCalls != 2 {
		t.Fatalf("calls after second row: predicate=%d aggregation=%d, want 2 and 2", predicateCalls, aggregationCalls)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("pipeline EOF: ok=%v err=%v", ok, err)
	}
	if leftCloses != 1 || rightCloses != 1 {
		t.Fatalf("source closes after EOF: left=%d right=%d, want exactly one each", leftCloses, rightCloses)
	}
}


type joinGroupFailingProbeIterator struct {
	readErr error
	closeErr error
	nextCalls int
	closeCalls int
}

func (it *joinGroupFailingProbeIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	return Value{}, false, it.readErr
}

func (it *joinGroupFailingProbeIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *joinGroupFailingProbeIterator) tableIteratorCleanupPending() bool { return false }

func TestJoinGroupPipelinePreservesProbeAndCleanupErrors(t *testing.T) {
	readFailure := errors.New("probe source read failed")
	closeFailure := errors.New("probe source close failed")
	probe := &joinGroupFailingProbeIterator{readErr: readFailure, closeErr: closeFailure}
	left, err := NewLazyTable(
		[]TableColumn{{Name: "dept_id", TypeName: "number"}, {Name: "amount", TypeName: "number"}},
		func() (TableRowIterator, error) { return probe, nil },
	)
	if err != nil { t.Fatal(err) }
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "region", Value: TextValue("North")}),
	})
	if err != nil { t.Fatal(err) }

	joined, err := left.JoinLazy(right, []string{"dept_id"}, []string{"id"}, JoinKindInner)
	if err != nil { t.Fatal(err) }
	grouped, err := joined.GroupLocalStreaming([]string{"region"}, []TableAggregation{joinGroupCountAggregation()})
	if err != nil { t.Fatal(err) }
	predicate := FunctionValue(&NativeFunction{
		Name: "KeepEveryGroup",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) { return LogicalValue(true), nil },
	})
	filtered, err := grouped.SelectRowsLazy(predicate)
	if err != nil { t.Fatal(err) }
	projected, err := filtered.SelectColumnsLazy([]string{"region"})
	if err != nil { t.Fatal(err) }

	iterator, err := projected.Iterate()
	if err != nil { t.Fatal(err) }
	ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	if _, ok, nextErr := iterator.Next(ctx); ok {
		t.Fatal("pipeline returned a row after permanent probe failure")
	} else if !errors.Is(nextErr, readFailure) || !errors.Is(nextErr, closeFailure) {
		t.Fatalf("pipeline error = %v; want both probe read and cleanup errors", nextErr)
	}
	if probe.nextCalls != 1 || probe.closeCalls != 1 {
		t.Fatalf("probe lifecycle: Next=%d Close=%d; want 1 and 1", probe.nextCalls, probe.closeCalls)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("Join-owned build/index bytes after terminal pipeline failure = %d; want 0", got)
	}
	if outer, ok := iterator.(*validatingTableIterator); ok {
		t.Logf("JoinGroup before explicit Close: root terminal=%v close=%v pending=%v completed=%v stable=%v child=%T childCompleted=%v childStable=%v childAttempt=%v",
			outer.terminalErr, outer.closeErr, outer.pendingChildErr,
			tableIteratorCompletedCloseDiagnostic(outer.inner),
			tableIteratorStableTerminalError(outer.inner), outer.inner,
			tableIteratorCompletedCloseDiagnostic(outer.inner),
			tableIteratorStableTerminalError(outer.inner),
			tableIteratorPendingCloseAttemptDiagnostic(outer.inner))
		if group := tableIteratorLocalGroupFromTransparentChain(outer.inner); group != nil {
			t.Logf("JoinGroup before explicit Close: LocalGroup close=%v completedChild=%v completedEquality=%v pendingChild=%v handoff=%v child=%T childCompleted=%v childStable=%v childAttempt=%v",
				group.closeErr, group.completedChildCloseErr, group.completedEqualityCloseErr,
				group.pendingChildErr, group.pendingCloseHandoffErr, group.inner,
				tableIteratorCompletedCloseDiagnostic(group.inner),
				tableIteratorStableTerminalError(group.inner),
				tableIteratorPendingCloseAttemptDiagnostic(group.inner))
			if child, ok := group.inner.(*validatingTableIterator); ok {
				if join, ok := child.inner.(*streamJoinIterator); ok {
					t.Logf("JoinGroup before explicit Close: streamJoin terminal=%v close=%v pending=%v cleanup=%v stableLeft=%v completedLeft=%v left=%T leftCompleted=%v leftStable=%v leftAttempt=%v",
						join.terminalErr, join.closeErr, join.pendingChildErr, join.closeCleanupErr,
						tableIteratorStableTerminalError(join.left),
						tableIteratorCompletedCloseDiagnostic(join.left), join.left,
						tableIteratorCompletedCloseDiagnostic(join.left),
						tableIteratorStableTerminalError(join.left),
						tableIteratorPendingCloseAttemptDiagnostic(join.left))
				}
			}
		}
		// The semantic owner may already have detached from outer.inner during
		// terminal Next. Inspect the validator's durable owner snapshot directly;
		// otherwise this test can report only nil descendants and hide the layer
		// that still owns the Probe Close diagnostic.
		if group := outer.semanticLocalGroupAtTerminal; group != nil {
			t.Logf("JoinGroup before explicit Close: retained semantic LocalGroup close=%v terminal=%v completedChild=%v completedEquality=%v pendingChild=%v handoff=%v child=%T childCompleted=%v childPending=%v childStable=%v childAttempt=%v",
				group.closeErr, group.terminalErr, group.completedChildCloseErr,
				group.completedEqualityCloseErr, group.pendingChildErr, group.pendingCloseHandoffErr,
				group.inner, tableIteratorCompletedCloseDiagnostic(group.inner),
				tableIteratorPendingCloseDiagnostic(group.inner),
				tableIteratorStableTerminalError(group.inner),
				tableIteratorPendingCloseAttemptDiagnostic(group.inner))
			if child, ok := group.inner.(*validatingTableIterator); ok {
				t.Logf("JoinGroup before explicit Close: retained group child validator terminal=%v close=%v pending=%v completed=%v pendingDiagnostic=%v stable=%v child=%T",
					child.terminalErr, child.closeErr, child.pendingChildErr,
					tableIteratorCompletedCloseDiagnostic(child.inner),
					tableIteratorPendingCloseDiagnostic(child.inner),
					tableIteratorStableTerminalError(child.inner), child.inner)
				if join, ok := child.inner.(*streamJoinIterator); ok {
					t.Logf("JoinGroup before explicit Close: retained streamJoin terminal=%v close=%v pending=%v cleanup=%v resourceCleanup=%v stable=%v left=%T leftCompleted=%v leftPending=%v leftStable=%v leftAttempt=%v",
						join.terminalErr, join.closeErr, join.pendingChildErr, join.closeCleanupErr,
						join.resourceCleanupErr, tableIteratorStableTerminalError(join),
						join.left, tableIteratorCompletedCloseDiagnostic(join.left),
						tableIteratorPendingCloseDiagnostic(join.left),
						tableIteratorStableTerminalError(join.left),
						tableIteratorPendingCloseAttemptDiagnostic(join.left))
				}
			}
		} else {
			t.Logf("JoinGroup before explicit Close: semanticLocalGroupAtTerminal=nil terminalErrReportedToClose=%v completedCloseOnlyReportedToClose=%v localGroupCloseHistoryMustReplay=%v",
				outer.terminalErrReportedToClose, outer.completedCloseOnlyReportedToClose,
				outer.localGroupCloseHistoryMustReplay)
		}
	}
	closeErr := iterator.Close()
	t.Logf("JoinGroup explicit Close result: err=%v probe Next=%d Close=%d", closeErr, probe.nextCalls, probe.closeCalls)
	if outer, ok := iterator.(*validatingTableIterator); ok {
		if group := tableIteratorLocalGroupFromTransparentChain(outer.inner); group != nil {
			t.Logf("JoinGroup after explicit Close: LocalGroup close=%v completedChild=%v completedEquality=%v pendingChild=%v handoff=%v child=%T childCompleted=%v childStable=%v childAttempt=%v",
				group.closeErr, group.completedChildCloseErr, group.completedEqualityCloseErr,
				group.pendingChildErr, group.pendingCloseHandoffErr, group.inner,
				tableIteratorCompletedCloseDiagnostic(group.inner),
				tableIteratorStableTerminalError(group.inner),
				tableIteratorPendingCloseAttemptDiagnostic(group.inner))
		}
	}
	if !errors.Is(closeErr, closeFailure) {
		if outer, ok := iterator.(*validatingTableIterator); ok {
			t.Logf("JoinGroup after explicit Close: root terminal=%v close=%v pending=%v child=%T completed=%v stable=%v",
				outer.terminalErr, outer.closeErr, outer.pendingChildErr, outer.inner,
				tableIteratorCompletedCloseDiagnostic(outer.inner), tableIteratorStableTerminalError(outer.inner))
		}
		t.Fatalf("explicit Close after terminal failure = %v; want cached cleanup error", closeErr)
	}
	if probe.closeCalls != 1 {
		t.Fatalf("probe Close calls after explicit cleanup = %d; want 1", probe.closeCalls)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after explicit cleanup = %d; want 0", got)
	}
	if repeatedErr := iterator.Close(); !errors.Is(repeatedErr, closeFailure) || probe.closeCalls != 1 {
		t.Fatalf("repeated Close=%v calls=%d; want cached cleanup error without another source Close", repeatedErr, probe.closeCalls)
	}
}
