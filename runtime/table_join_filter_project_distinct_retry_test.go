package runtime

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
)

type p8200JoinDistinctSource struct {
	rows       []Value
	index      int
	nextCalls  int
	closeCalls int
}

func (it *p8200JoinDistinctSource) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.index >= len(it.rows) {
		return Value{}, false, nil
	}
	row := it.rows[it.index]
	it.index++
	return row, true, nil
}

func (it *p8200JoinDistinctSource) Close() error {
	it.closeCalls++
	return nil
}

func (it *p8200JoinDistinctSource) tableIteratorCleanupPending() bool { return false }

func TestJoinFilterProjectDistinctResumesAcrossRepeatedCancellation(t *testing.T) {
	var cancelCurrent context.CancelFunc
	idCalls, payloadCalls, predicateCalls := 0, 0, 0
	makeLeftRow := func() Value {
		return lazyRecordValue([]LazyRecordField{
			{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
				idCalls++
				return NumberFromInt64(77), nil
			})},
			{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
				payloadCalls++
				if payloadCalls <= 2 && cancelCurrent != nil {
					cancelCurrent()
				}
				return TextValue("same-payload"), nil
			})},
			{Name: "keep", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
				return LogicalValue(true), nil
			})},
		})
	}
	source := &p8200JoinDistinctSource{rows: []Value{makeLeftRow(), makeLeftRow()}}
	left, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "payload"}, {Name: "keep"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(77)}, RecordField{Name: "label", Value: TextValue("joined")}),
	})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	predicate := FunctionValue(&NativeFunction{
		Name:       "P8200KeepJoinedRow",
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
	distinct, err := projected.DistinctLazy()
	if err != nil {
		t.Fatal(err)
	}

	plan := distinct.Plan()
	if plan.Operation != "Distinct" || len(plan.Children) != 1 ||
		plan.Children[0].Operation != "SelectColumns" ||
		len(plan.Children[0].Children) != 1 ||
		plan.Children[0].Children[0].Operation != "Filter" ||
		len(plan.Children[0].Children[0].Children) != 1 ||
		plan.Children[0].Children[0].Children[0].Operation != "Join" {
		t.Fatalf("unexpected Distinct -> SelectColumns -> Filter -> Join plan: %#v", plan)
	}

	iterator, err := distinct.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()
	// Trace the reservation lifecycle independently of iterator-owned token
	// snapshots. A byte balance that is not represented by a reachable owner
	// token must still have an admission event and callsite.
	var reservationEventsMu sync.Mutex
	var reservationEvents []string
	restoreReservationObserver := setRetainedByteReservationReleaseObserver(func(observation retainedByteReservationReleaseObservation) {
		reservationEventsMu.Lock()
		reservationEvents = append(reservationEvents, fmt.Sprintf(
			"op=%s reservation=%p context=%p bytes=%d before=%d after=%d callsite=%q err=%v",
			observation.operation, observation.reservation, observation.context,
			observation.bytes, observation.before, observation.after,
			observation.callsite, observation.err,
		))
		reservationEventsMu.Unlock()
	})
	t.Cleanup(restoreReservationObserver)

	contexts := make([]*EvaluationContext, 0, 3)
	for attempt := 1; attempt <= 2; attempt++ {
		host, cancel := context.WithCancel(context.Background())
		cancelCurrent = cancel
		attemptContext := NewEvaluationContextWithContext(host)
		contexts = append(contexts, attemptContext)
		_, ok, nextErr := iterator.Next(attemptContext)
		cancelCurrent = nil
		cancel()
		if ok || !errors.Is(nextErr, context.Canceled) {
			t.Fatalf("attempt %d: ok=%t err=%v, want cancellation during projected payload", attempt, ok, nextErr)
		}
		if attempt == 1 && attemptContext.BytesConsumed() == 0 {
			t.Fatal("first canceled turn retained no Join/Distinct budget; expected pending pipeline state")
		}
		if attempt == 2 {
			if got := contexts[0].BytesConsumed(); got != 0 {
				t.Fatalf("first context retained %d bytes after second-context retry, want ownership transferred; owners=%s; tokens=%s",
					got, p10802JoinDistinctReservationOwners(iterator),
					p10802JoinDistinctReservationSnapshotBalances(p10802JoinDistinctReservationSnapshots(iterator)))
			}
			if got := attemptContext.BytesConsumed(); got == 0 {
				t.Fatal("second context owns no retained Join/Distinct budget after retry")
			}
		}
		if idCalls != 1 || payloadCalls != attempt || predicateCalls != 1 || source.nextCalls != 1 {
			t.Fatalf("after cancellation %d: id=%d payload=%d predicate=%d sourceNext=%d, want 1,%d,1,1",
				attempt, idCalls, payloadCalls, predicateCalls, source.nextCalls, attempt)
		}
	}

	successContext := NewEvaluationContext()
	contexts = append(contexts, successContext)
	row, ok, err := iterator.Next(successContext)
	if err != nil || !ok {
		t.Fatalf("retry Next: ok=%t err=%v, want distinct joined row", ok, err)
	}
	id, found := row.Field("id")
	payload, payloadFound := row.Field("payload")
	label, labelFound := row.Field("label")
	if !found || id.String() != "77" || !payloadFound || payload.String() != `"same-payload"` ||
		!labelFound || label.String() != `"joined"` {
		t.Fatalf("result id=%v/%t payload=%v/%t label=%v/%t", id, found, payload, payloadFound, label, labelFound)
	}
	if got := contexts[1].BytesConsumed(); got != 0 {
		t.Fatalf("second context retained %d bytes after successful third-context retry, want ownership transferred", got)
	}
	if got := successContext.BytesConsumed(); got == 0 {
		t.Fatal("successful context owns no retained Join output budget")
	}
	if idCalls != 1 || payloadCalls != 3 || predicateCalls != 1 || source.nextCalls != 1 {
		t.Fatalf("after retry id=%d payload=%d predicate=%d sourceNext=%d, want 1,3,1,1",
			idCalls, payloadCalls, predicateCalls, source.nextCalls)
	}

	// Capture the live owner chain before EOF triggers nested Close calls.
	// Post-EOF snapshots alone are insufficient: completed wrappers detach
	// their children, hiding the reservation owner that failed to refund.
	eofOwnersBefore := p10802JoinDistinctReservationOwners(iterator)
	eofTokensBefore := p10802JoinDistinctReservationSnapshotBalances(p10802JoinDistinctReservationSnapshots(iterator))
	eofContext := NewEvaluationContext()
	if _, ok, err := iterator.Next(eofContext); err != nil || ok {
		t.Fatalf("EOF: ok=%t err=%v, want clean EOF; pre-EOF owners=%s; pre-EOF tokens=%s",
			ok, err, eofOwnersBefore, eofTokensBefore)
	}
	if idCalls != 2 || payloadCalls != 4 || predicateCalls != 2 {
		t.Fatalf("after duplicate suppression id=%d payload=%d predicate=%d, want 2,4,2",
			idCalls, payloadCalls, predicateCalls)
	}
	if got := contexts[0].BytesConsumed(); got != 0 {
		t.Fatalf("first context retained %d bytes after EOF, want 0", got)
	}
	if got := contexts[1].BytesConsumed(); got != 0 {
		t.Fatalf("second context retained %d bytes after EOF, want 0", got)
	}
	if got := eofContext.BytesConsumed(); got != 0 {
		t.Fatalf("EOF context retained %d iterator bytes after terminal cleanup, want 0; pre-EOF owners=%s; pre-EOF tokens=%s; post-EOF owners=%s; post-EOF tokens=%s",
			got, eofOwnersBefore, eofTokensBefore, p10802JoinDistinctReservationOwners(iterator),
			p10802JoinDistinctReservationSnapshotBalances(p10802JoinDistinctReservationSnapshots(iterator)))
	}
	if source.nextCalls != 3 || source.closeCalls != 1 {
		t.Fatalf("source calls/closes=%d/%d, want 3/1", source.nextCalls, source.closeCalls)
	}
}

// P10-796 verifies that a transient Distinct comparer failure in a composed
// Join -> Filter -> Project -> Distinct pipeline retains the pending duplicate
// row. Retrying must compare the same candidate again, suppress it, and reach
// EOF without pulling or emitting an extra source row.
func TestJoinFilterProjectDistinctRetriesTransientComparerFailure(t *testing.T) {
	comparerFailure := errors.New("transient distinct comparer failure")
	predicateCalls, comparerCalls := 0, 0
	makeRow := func() Value {
		return lazyRecordValue([]LazyRecordField{
			{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
				return NumberFromInt64(796), nil
			})},
			{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
				return TextValue("duplicate"), nil
			})},
		})
	}
	source := &p8200JoinDistinctSource{rows: []Value{makeRow(), makeRow()}}
	left, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "payload"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(796)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	predicate := FunctionValue(&NativeFunction{
		Name:       "P10796KeepJoinedRow",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func([]Value) (Value, error) {
			predicateCalls++
			return LogicalValue(true), nil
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
	comparer := FunctionValue(&NativeFunction{
		Name:       "P10796TransientDuplicateComparer",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Implementation: func(args []Value) (Value, error) {
			comparerCalls++
			leftID, leftOK := args[0].Field("id")
			rightID, rightOK := args[1].Field("id")
			leftPayload, leftPayloadOK := args[0].Field("payload")
			rightPayload, rightPayloadOK := args[1].Field("payload")
			if !leftOK || !rightOK || !leftPayloadOK || !rightPayloadOK {
				return Value{}, ErrTypeMismatch
			}
			equal := leftID.String() == rightID.String() && leftPayload.String() == rightPayload.String()
			if comparerCalls == 1 {
				return Value{}, comparerFailure
			}
			return LogicalValue(equal), nil
		},
	})
	distinct, err := projected.DistinctLazyWithComparer(comparer)
	if err != nil {
		t.Fatal(err)
	}
	plan := distinct.Plan()
	if plan.Operation != "Distinct" || len(plan.Children) != 1 ||
		plan.Children[0].Operation != "SelectColumns" ||
		len(plan.Children[0].Children) != 1 ||
		plan.Children[0].Children[0].Operation != "Filter" ||
		len(plan.Children[0].Children[0].Children) != 1 ||
		plan.Children[0].Children[0].Children[0].Operation != "Join" {
		t.Fatalf("unexpected Distinct -> SelectColumns -> Filter -> Join plan: %#v", plan)
	}

	iterator, err := distinct.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()
	first, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("first Next: ok=%t err=%v, want first unique row", ok, err)
	}
	firstID, found, fieldErr := first.FieldWithContext("id", NewEvaluationContext())
	if fieldErr != nil || !found || firstID.String() != "796" {
		t.Fatalf("first row id=(%v,%t,%v), want 796", firstID, found, fieldErr)
	}
	if predicateCalls != 1 || comparerCalls != 0 || source.nextCalls != 1 {
		t.Fatalf("after first output predicate=%d comparer=%d sourceNext=%d, want 1,0,1",
			predicateCalls, comparerCalls, source.nextCalls)
	}

	if _, ok, nextErr := iterator.Next(NewEvaluationContext()); ok || !errors.Is(nextErr, comparerFailure) {
		t.Fatalf("duplicate comparer failure: ok=%t err=%v, want transient comparer error", ok, nextErr)
	}
	if predicateCalls != 2 || comparerCalls != 1 || source.nextCalls != 2 {
		t.Fatalf("after comparer failure predicate=%d comparer=%d sourceNext=%d, want 2,1,2",
			predicateCalls, comparerCalls, source.nextCalls)
	}

	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("retry duplicate: ok=%t err=%v, want duplicate suppression followed by EOF", ok, err)
	}
	if predicateCalls != 2 || comparerCalls != 2 || source.nextCalls != 3 || source.closeCalls != 1 {
		t.Fatalf("after retry predicate=%d comparer=%d sourceNext=%d sourceClose=%d, want 2,2,3,1",
			predicateCalls, comparerCalls, source.nextCalls, source.closeCalls)
	}
}

// P10-797: after a transient Distinct comparer failure, explicit Close must
// release retained Join/Distinct byte reservations from the current context.
// Repeated Close must remain idempotent and must not close the source twice.
func TestJoinFilterProjectDistinctCloseRefundsBudgetAfterComparerFailure(t *testing.T) {
	comparerFailure := errors.New("P10-797 transient comparer failure")
	comparerCalls, predicateCalls := 0, 0
	makeRow := func() Value {
		return lazyRecordValue([]LazyRecordField{
			{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
				return NumberFromInt64(797), nil
			})},
			{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
				return TextValue("same"), nil
			})},
		})
	}
	source := &p8200JoinDistinctSource{rows: []Value{makeRow(), makeRow()}}
	left, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "payload"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(797)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	predicate := FunctionValue(&NativeFunction{
		Name:       "P10797KeepJoinedRow",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func([]Value) (Value, error) {
			predicateCalls++
			return LogicalValue(true), nil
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
	comparer := FunctionValue(&NativeFunction{
		Name:       "P10797TransientComparer",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Implementation: func([]Value) (Value, error) {
			comparerCalls++
			if comparerCalls == 1 {
				return Value{}, comparerFailure
			}
			return LogicalValue(true), nil
		},
	})
	distinct, err := projected.DistinctLazyWithComparer(comparer)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := distinct.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	ctx := NewEvaluationContext()
	var releaseEvents []string
	restoreReleaseObserver := setRetainedByteReservationReleaseObserver(func(event retainedByteReservationReleaseObservation) {
		if event.context != ctx {
			return
		}
		releaseEvents = append(releaseEvents, fmt.Sprintf("%s token=%p owner=%p bytes=%d balance=%d->%d err=%v callsite=%s",
			event.operation, event.reservation, event.context, event.bytes, event.before, event.after, event.err, event.callsite))
	})
	defer restoreReleaseObserver()

	if _, ok, err := iterator.Next(ctx); err != nil || !ok {
		t.Fatalf("first Next: ok=%t err=%v, want first unique row", ok, err)
	}
	if got := ctx.BytesConsumed(); got == 0 {
		t.Fatal("first output retained no Join/Distinct budget")
	}
	if _, ok, err := iterator.Next(ctx); ok || !errors.Is(err, comparerFailure) {
		t.Fatalf("duplicate Next: ok=%t err=%v, want transient comparer failure", ok, err)
	}
	if got := ctx.BytesConsumed(); got == 0 {
		t.Fatal("comparer failure unexpectedly released retained iterator budget")
	}
	if source.nextCalls != 2 || predicateCalls != 2 || comparerCalls != 1 {
		t.Fatalf("before Close: sourceNext=%d predicate=%d comparer=%d, want 2,2,1",
			source.nextCalls, predicateCalls, comparerCalls)
	}

	// Snapshot before Close detaches the fused iterator and its Join child.
	closeOwnersBefore := p10802JoinDistinctReservationOwners(iterator)
	closeTokensBefore := p10802JoinDistinctReservationSnapshotBalances(p10802JoinDistinctReservationSnapshots(iterator))
	if err := iterator.Close(); err != nil {
		t.Fatalf("first Close: %v; pre-Close owners=%s; pre-Close tokens=%s", err, closeOwnersBefore, closeTokensBefore)
	}
	t.Logf("reservation Release observations during Close: %s", strings.Join(releaseEvents, " | "))
	wantCallbackBytes := distinctCallbackBytes(predicateCalls, comparerCalls)
	if got := ctx.BytesConsumed(); got != wantCallbackBytes {
		t.Fatalf("context retained %d bytes after Close; want only permanent callback charges %d after all iterator reservations are refunded; releases=%s; pre-Close owners=%s; pre-Close tokens=%s; post-Close owners=%s; post-Close tokens=%s",
			got, wantCallbackBytes, strings.Join(releaseEvents, " | "), closeOwnersBefore, closeTokensBefore,
			p10802JoinDistinctReservationOwners(iterator),
			p10802JoinDistinctReservationSnapshotBalances(p10802JoinDistinctReservationSnapshots(iterator)))
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if got := ctx.BytesConsumed(); got != wantCallbackBytes {
		t.Fatalf("context retained %d bytes after repeated Close; want permanent callback charges %d", got, wantCallbackBytes)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want exactly 1", source.closeCalls)
	}
}

// P10-798 extends the repeated context-handoff scenario with explicit
// termination after the third context successfully receives retained state.
// Close must refund every previous owner's reservation and close the source
// exactly once, even though the iterator never reaches EOF.
func TestJoinFilterProjectDistinctCloseAfterThreeContextHandoffs(t *testing.T) {
	var cancelCurrent context.CancelFunc
	idCalls, payloadCalls, predicateCalls := 0, 0, 0
	type thunkBudgetObservation struct {
		name    string
		context *EvaluationContext
		before  int64
		after   int64
	}
	var thunkBudgetObservations []thunkBudgetObservation
	row := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(ctx *EvaluationContext) (Value, error) {
			before := ctx.BytesConsumed()
			idCalls++
			value := NumberFromInt64(798)
			thunkBudgetObservations = append(thunkBudgetObservations, thunkBudgetObservation{
				name: "id", context: ctx, before: before, after: ctx.BytesConsumed(),
			})
			return value, nil
		})},
		{Name: "payload", Thunk: NewThunk(func(ctx *EvaluationContext) (Value, error) {
			before := ctx.BytesConsumed()
			payloadCalls++
			if payloadCalls <= 2 && cancelCurrent != nil {
				cancelCurrent()
			}
			value := TextValue("handoff")
			thunkBudgetObservations = append(thunkBudgetObservations, thunkBudgetObservation{
				name: "payload", context: ctx, before: before, after: ctx.BytesConsumed(),
			})
			return value, nil
		})},
	})
	source := &p8200JoinDistinctSource{rows: []Value{row}}
	left, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "payload"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(798)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	predicate := FunctionValue(&NativeFunction{
		Name:       "P10798KeepJoinedRow",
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
	projected, err := filtered.SelectColumnsLazy([]string{"id", "payload"})
	if err != nil {
		t.Fatal(err)
	}
	distinct, err := projected.DistinctLazy()
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := distinct.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	var reservationEventsMu sync.Mutex
	var reservationEvents []string
	var byteBudgetEvents []string
	restoreReservationObserver := setRetainedByteReservationReleaseObserver(func(observation retainedByteReservationReleaseObservation) {
		reservationEventsMu.Lock()
		defer reservationEventsMu.Unlock()
		reservationEvents = append(reservationEvents, fmt.Sprintf(
			"op=%s reservation=%p context=%p bytes=%d before=%d after=%d callsite=%q err=%v",
			observation.operation, observation.reservation, observation.context,
			observation.bytes, observation.before, observation.after,
			observation.callsite, observation.err,
		))
	})
	restoreByteBudgetObserver := setEvaluationContextByteBudgetObserver(func(observation evaluationContextByteBudgetObservation) {
		reservationEventsMu.Lock()
		defer reservationEventsMu.Unlock()
		byteBudgetEvents = append(byteBudgetEvents, fmt.Sprintf(
			"op=%s context=%p bytes=%d before=%d after=%d callsite=%s",
			observation.operation, observation.context, observation.bytes,
			observation.before, observation.after, observation.callsite,
		))
	})
	t.Cleanup(restoreReservationObserver)
	t.Cleanup(restoreByteBudgetObserver)

	contexts := make([]*EvaluationContext, 0, 3)
	for attempt := 1; attempt <= 2; attempt++ {
		host, cancel := context.WithCancel(context.Background())
		cancelCurrent = cancel
		ctx := NewEvaluationContextWithContext(host)
		contexts = append(contexts, ctx)
		observationStart := len(thunkBudgetObservations)
		reservationEventStart := 0
		byteBudgetEventStart := 0
		reservationEventsMu.Lock()
		reservationEventStart = len(reservationEvents)
		byteBudgetEventStart = len(byteBudgetEvents)
		reservationEventsMu.Unlock()
		_, ok, nextErr := iterator.Next(ctx)
		t.Logf("handoff %d Next result: ok=%t err=%v owners=%s tokens=%s",
			attempt, ok, nextErr,
			p10802JoinDistinctReservationOwners(iterator),
			p10802JoinDistinctReservationSnapshotBalances(p10802JoinDistinctReservationSnapshots(iterator)))
		for _, observation := range thunkBudgetObservations[observationStart:] {
			t.Logf("handoff %d %s thunk budget: context=%p before=%d after=%d",
				attempt, observation.name, observation.context, observation.before, observation.after)
		}
		t.Logf("handoff %d Next budget: context=%p bytes=%d", attempt, ctx, ctx.BytesConsumed())
		reservationEventsMu.Lock()
		attemptReservationEvents := append([]string(nil), reservationEvents[reservationEventStart:]...)
		reservationEventsMu.Unlock()
		for _, event := range attemptReservationEvents {
			t.Logf("handoff %d reservation event: %s", attempt, event)
		}
		reservationEventsMu.Lock()
		attemptByteBudgetEvents := append([]string(nil), byteBudgetEvents[byteBudgetEventStart:]...)
		reservationEventsMu.Unlock()
		for _, event := range attemptByteBudgetEvents {
			t.Logf("handoff %d byte budget event: %s", attempt, event)
		}
		cancelCurrent = nil
		cancel()
		if ok || !errors.Is(nextErr, context.Canceled) {
			t.Fatalf("handoff %d: ok=%t err=%v, want context cancellation", attempt, ok, nextErr)
		}
		if got := ctx.BytesConsumed(); got == 0 {
			t.Fatalf("handoff %d context retained no iterator budget", attempt)
		}
		if attempt == 2 {
			if got := contexts[0].BytesConsumed(); got != 0 {
				t.Fatalf("first context retained %d bytes after second handoff, want 0; owners=%s; tokens=%s",
					got, p10802JoinDistinctReservationOwners(iterator),
					p10802JoinDistinctReservationSnapshotBalances(p10802JoinDistinctReservationSnapshots(iterator)))
			}
		}
		if idCalls != 1 || payloadCalls != attempt || predicateCalls != 1 || source.nextCalls != 1 {
			t.Fatalf("handoff %d: id=%d payload=%d predicate=%d sourceNext=%d, want 1,%d,1,1",
				attempt, idCalls, payloadCalls, predicateCalls, source.nextCalls, attempt)
		}
	}

	third := NewEvaluationContext()
	contexts = append(contexts, third)
	out, ok, err := iterator.Next(third)
	if err != nil || !ok {
		t.Fatalf("third-context Next: ok=%t err=%v, want row", ok, err)
	}
	id, found := out.Field("id")
	payload, payloadFound := out.Field("payload")
	if !found || id.String() != "798" || !payloadFound || payload.String() != `"handoff"` {
		t.Fatalf("output id=%v/%t payload=%v/%t, want 798/handoff", id, found, payload, payloadFound)
	}
	if contexts[0].BytesConsumed() != 0 || contexts[1].BytesConsumed() != 0 || third.BytesConsumed() == 0 {
		t.Fatalf("budget owners after third handoff: first=%d second=%d third=%d",
			contexts[0].BytesConsumed(), contexts[1].BytesConsumed(), third.BytesConsumed())
	}
	if idCalls != 1 || payloadCalls != 3 || predicateCalls != 1 || source.nextCalls != 1 {
		t.Fatalf("after output: id=%d payload=%d predicate=%d sourceNext=%d, want 1,3,1,1",
			idCalls, payloadCalls, predicateCalls, source.nextCalls)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	for i, ctx := range contexts {
		if got := ctx.BytesConsumed(); got != 0 {
			t.Fatalf("context %d retained %d bytes after Close, want 0", i+1, got)
		}
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("repeated Close: %v", err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want exactly 1", source.closeCalls)
	}
}

// P10-799 pins the terminal contract after natural EOF: repeated Next calls
// remain EOF, Close remains idempotent, and no terminal operation reopens or
// advances the upstream source or refunds retained budget more than once.

// p10802JoinDistinctReservationOwners reports retained reservation owners in
// the Join -> Filter -> Project -> Distinct iterator chain. It is included in
// terminal-budget failures so a non-zero aggregate can be attributed without
// changing iterator behavior or introducing a new test file.
func p10802JoinDistinctReservationOwners(iterator TableRowIterator) string {
	parts := make([]string, 0, 16)
	reservationBytes := func(reservation *retainedByteReservation) int64 {
		if reservation == nil {
			return 0
		}
		return reservation.Bytes()
	}
	var visit func(string, TableRowIterator)
	visit = func(label string, current TableRowIterator) {
		switch it := current.(type) {
		case *validatingTableIterator:
			parts = append(parts, fmt.Sprintf("%s{index=%d schemaColumns=%d pending=%d published=%d returned=%d closed=%t skipChildCloseOnce=%t closeAttemptedFromNext=%t schemaTransferRejected=%t indexToken=%p indexOwner=%p terminalErr=%v pendingChildErr=%v}", label,
				reservationBytes(it.indexReservation), len(it.columns), reservationBytes(it.pendingRowReservation), reservationBytes(it.publishedRowReservation), reservationBytes(it.returnedRowReservation),
				it.closed, it.skipChildCloseOnce, it.closeAttemptedFromNext, it.schemaReservationTransferRejected,
				it.indexReservation,
				func() *EvaluationContext {
					if it.indexReservation == nil {
						return nil
					}
					return it.indexReservation.Context()
				}(),
				it.terminalErr, it.pendingChildErr))
			visit(label+".inner", it.inner)
		case *deferredTableIterator:
			visit(label+".inner", it.inner)
		case *filterTableIterator:
			callbackBytes := reservationBytes(it.pendingCallbackArgumentReservation)
			for _, reservation := range it.callbackArgumentReservations {
				callbackBytes += reservationBytes(reservation)
			}
			parts = append(parts, fmt.Sprintf("%s{pendingSourceOwned=%t publishedRowOwned=%t callbackCharged=%t callbackArguments=%d}",
				label, it.pendingSourceRowOwned, it.publishedRowOwned, it.pendingCallbackArgumentCharged, callbackBytes))
			visit(label+".inner", it.inner)
		case *fusedFilterTableIterator:
			callbackBytes := int64(0)
			for _, reservation := range it.callbackArgumentReservations {
				callbackBytes += reservationBytes(reservation)
			}
			parts = append(parts, fmt.Sprintf("%s{pendingSourceOwned=%t publishedRowOwned=%t pending=%t callbackArguments=%d}", label,
				it.pendingSourceRowOwned, it.publishedRowOwned, it.hasPendingRow, callbackBytes))
			visit(label+".inner", it.inner)
		case *projectFilterTableIterator:
			callbackBytes := int64(0)
			for _, reservation := range it.callbackArgumentReservations {
				callbackBytes += reservationBytes(reservation)
			}
			parts = append(parts, fmt.Sprintf("%s{pendingSourceOwned=%t publishedRowOwned=%t pending=%t callbackArguments=%d}", label,
				it.pendingSourceRowOwned, it.publishedRowOwned, it.hasPendingRow, callbackBytes))
			visit(label+".inner", it.inner)
		case *filterProjectTableIterator:
			callbackBytes := int64(0)
			for _, reservation := range it.callbackArgumentReservations {
				callbackBytes += reservationBytes(reservation)
			}
			parts = append(parts, fmt.Sprintf("%s{pendingSourceOwned=%t publishedRowOwned=%t pending=%t callbackArguments=%d}", label,
				it.pendingSourceRowOwned, it.publishedRowOwned, it.hasPendingRow, callbackBytes))
			visit(label+".inner", it.inner)
		case *transformTableIterator:
			parts = append(parts, fmt.Sprintf("%s{label=%q pendingSourceOwned=%t pendingReleaseErr=%v pending=%t workingSet=%t}",
				label, it.label, it.pendingSourceRowOwned, it.pendingSourceRowReleaseErr, it.hasPendingRow, it.workingSet != nil))
			visit(label+".inner", it.inner)
		case *filterThenProjectDistinctTableIterator:
			pendingEqualityBytes := int64(0)
			pendingEqualityDepth := 0
			if it.distinct.pendingEquality != nil {
				pendingEqualityDepth = len(it.distinct.pendingEquality.pending)
				pendingEqualityBytes = reservationBytes(it.distinct.pendingEquality.pendingReservation)
			}
			callbackBytes := int64(0)
			for _, reservation := range it.callbackArgumentReservations {
				callbackBytes += reservationBytes(reservation)
			}
			comparerBytes := int64(0)
			for _, reservation := range it.distinct.callbackArgumentReservations {
				comparerBytes += reservationBytes(reservation)
			}
			parts = append(parts, fmt.Sprintf("%s{distinct=%d equality=%d equalityDepth=%d callbackArguments=%d comparerArguments=%d pendingSourceOwned=%t}", label,
				reservationBytes(it.distinct.resourceReservation), pendingEqualityBytes, pendingEqualityDepth, callbackBytes, comparerBytes, it.pendingSourceRowOwned))
			visit(label+".inner", it.inner)
		case *filterProjectDistinctTableIterator:
			pendingEqualityBytes := int64(0)
			pendingEqualityDepth := 0
			if it.distinct.pendingEquality != nil {
				pendingEqualityDepth = len(it.distinct.pendingEquality.pending)
				pendingEqualityBytes = reservationBytes(it.distinct.pendingEquality.pendingReservation)
			}
			callbackBytes := int64(0)
			for _, reservation := range it.callbackArgumentReservations {
				callbackBytes += reservationBytes(reservation)
			}
			comparerBytes := int64(0)
			for _, reservation := range it.distinct.callbackArgumentReservations {
				comparerBytes += reservationBytes(reservation)
			}
			parts = append(parts, fmt.Sprintf("%s{distinct=%d equality=%d equalityDepth=%d callbackArguments=%d comparerArguments=%d pendingSourceOwned=%t pending=%t}", label,
				reservationBytes(it.distinct.resourceReservation), pendingEqualityBytes, pendingEqualityDepth, callbackBytes, comparerBytes, it.pendingSourceRowOwned, it.hasPendingRow))
			visit(label+".inner", it.inner)
		case *projectDistinctTableIterator:
			equalityBytes := int64(0)
			equalityDepth := 0
			if it.distinct.pendingEquality != nil {
				equalityBytes = reservationBytes(it.distinct.pendingEquality.pendingReservation)
				equalityDepth = len(it.distinct.pendingEquality.pending)
			}
			comparerBytes := int64(0)
			for _, reservation := range it.distinct.callbackArgumentReservations {
				comparerBytes += reservationBytes(reservation)
			}
			parts = append(parts, fmt.Sprintf("%s{distinct=%d equality=%d equalityDepth=%d comparerArguments=%d pendingSourceOwned=%t publishedSourceOwned=%t pending=%t}", label,
				reservationBytes(it.distinct.resourceReservation), equalityBytes, equalityDepth, comparerBytes, it.pendingSourceRowOwned, it.publishedRowOwned, it.hasPendingRow))
			visit(label+".inner", it.inner)
		case *distinctTableIterator:
			equalityBytes := int64(0)
			equalityDepth := 0
			if it.pendingEquality != nil {
				equalityBytes = reservationBytes(it.pendingEquality.pendingReservation)
				equalityDepth = len(it.pendingEquality.pending)
			}
			comparerBytes := int64(0)
			for _, reservation := range it.callbackArgumentReservations {
				comparerBytes += reservationBytes(reservation)
			}
			parts = append(parts, fmt.Sprintf("%s{distinct=%d equality=%d equalityDepth=%d comparerArguments=%d pending=%t}", label,
				reservationBytes(it.resourceReservation), equalityBytes, equalityDepth, comparerBytes, it.hasPendingRow))
			visit(label+".inner", it.inner)
		case *streamJoinIterator:
			equalityBytes := int64(0)
			equalityDepth := 0
			if it.pendingEquality != nil {
				equalityBytes = reservationBytes(it.pendingEquality.pendingReservation)
				equalityDepth = len(it.pendingEquality.pending)
			}
			parts = append(parts, fmt.Sprintf("%s{materializedRight=%d fallbackKeys=%d output=%d publishedOutput=%d returnedOutput=%d index=%d matchTracking=%d equality=%d equalityDepth=%d leftRowOwned=%t leftCloseComplete=%t leftAttached=%t}",
				label, reservationBytes(it.materializedRightReservation), reservationBytes(it.fallbackLeftKeyValuesReservation),
				reservationBytes(it.outputReservation), reservationBytes(it.publishedOutputReservation), reservationBytes(it.returnedOutputReservation),
				reservationBytes(it.indexReservation), reservationBytes(it.matchTrackingReservation), equalityBytes, equalityDepth, it.leftRowOwned, it.leftCloseComplete, it.left != nil))
			visit(label+".left", it.left)
		default:
			parts = append(parts, fmt.Sprintf("%s{type=%T}", label, current))
		}
	}
	visit("root", iterator)
	return fmt.Sprintf("[%s]", strings.Join(parts, " "))
}

type p10802JoinDistinctReservationSnapshot struct {
	label  string
	token  *retainedByteReservation
	before int64
	owner  *EvaluationContext
}

func p10802JoinDistinctReservationSnapshots(iterator TableRowIterator) []p10802JoinDistinctReservationSnapshot {
	var snapshots []p10802JoinDistinctReservationSnapshot
	add := func(label string, token *retainedByteReservation) {
		if token != nil {
			snapshots = append(snapshots, p10802JoinDistinctReservationSnapshot{label: label, token: token, before: token.Bytes(), owner: token.Context()})
		}
	}
	var visit func(string, TableRowIterator)
	visit = func(label string, current TableRowIterator) {
		switch it := current.(type) {
		case *validatingTableIterator:
			add(label+".index", it.indexReservation)
			add(label+".pending", it.pendingRowReservation)
			add(label+".published", it.publishedRowReservation)
			add(label+".returned", it.returnedRowReservation)
			visit(label+".inner", it.inner)
		case *deferredTableIterator:
			visit(label+".inner", it.inner)
		case *filterTableIterator:
			add(label+".pendingCallbackArgument", it.pendingCallbackArgumentReservation)
			for i, reservation := range it.callbackArgumentReservations {
				add(fmt.Sprintf("%s.callbackArgument[%d]", label, i), reservation)
			}
			visit(label+".inner", it.inner)
		case *fusedFilterTableIterator:
			for i, reservation := range it.callbackArgumentReservations {
				add(fmt.Sprintf("%s.callbackArgument[%d]", label, i), reservation)
			}
			visit(label+".inner", it.inner)
		case *projectFilterTableIterator:
			if it.workingSet != nil {
				add(label+".workingSet", it.workingSet.reservation)
			}
			for i, reservation := range it.callbackArgumentReservations {
				add(fmt.Sprintf("%s.callbackArgument[%d]", label, i), reservation)
			}
			visit(label+".inner", it.inner)
		case *filterProjectTableIterator:
			if it.workingSet != nil {
				add(label+".workingSet", it.workingSet.reservation)
			}
			for i, reservation := range it.callbackArgumentReservations {
				add(fmt.Sprintf("%s.callbackArgument[%d]", label, i), reservation)
			}
			visit(label+".inner", it.inner)
		case *transformTableIterator:
			if it.workingSet != nil {
				add(label+".workingSet", it.workingSet.reservation)
			}
			visit(label+".inner", it.inner)
		case *filterThenProjectDistinctTableIterator:
			add(label+".distinct", it.distinct.resourceReservation)
			if it.distinct.pendingEquality != nil {
				add(label+".equality", it.distinct.pendingEquality.pendingReservation)
			}
			for i, reservation := range it.distinct.callbackArgumentReservations {
				add(fmt.Sprintf("%s.comparerArgument[%d]", label, i), reservation)
			}
			for i, reservation := range it.callbackArgumentReservations {
				add(fmt.Sprintf("%s.callbackArgument[%d]", label, i), reservation)
			}
			visit(label+".inner", it.inner)
		case *filterProjectDistinctTableIterator:
			add(label+".distinct", it.distinct.resourceReservation)
			if it.distinct.pendingEquality != nil {
				add(label+".equality", it.distinct.pendingEquality.pendingReservation)
			}
			for i, reservation := range it.distinct.callbackArgumentReservations {
				add(fmt.Sprintf("%s.comparerArgument[%d]", label, i), reservation)
			}
			for i, reservation := range it.callbackArgumentReservations {
				add(fmt.Sprintf("%s.callbackArgument[%d]", label, i), reservation)
			}
			visit(label+".inner", it.inner)
		case *projectDistinctTableIterator:
			add(label+".distinct", it.distinct.resourceReservation)
			if it.distinct.pendingEquality != nil {
				add(label+".equality", it.distinct.pendingEquality.pendingReservation)
			}
			for i, reservation := range it.distinct.callbackArgumentReservations {
				add(fmt.Sprintf("%s.comparerArgument[%d]", label, i), reservation)
			}
			visit(label+".inner", it.inner)
		case *distinctTableIterator:
			add(label+".distinct", it.resourceReservation)
			if it.pendingEquality != nil {
				add(label+".equality", it.pendingEquality.pendingReservation)
			}
			for i, reservation := range it.callbackArgumentReservations {
				add(fmt.Sprintf("%s.comparerArgument[%d]", label, i), reservation)
			}
			visit(label+".inner", it.inner)
		case *streamJoinIterator:
			if it.pendingEquality != nil {
				add(label+".equality", it.pendingEquality.pendingReservation)
			}
			add(label+".materializedRight", it.materializedRightReservation)
			add(label+".fallbackKeys", it.fallbackLeftKeyValuesReservation)
			add(label+".output", it.outputReservation)
			add(label+".publishedOutput", it.publishedOutputReservation)
			add(label+".returnedOutput", it.returnedOutputReservation)
			add(label+".index", it.indexReservation)
			add(label+".matchTracking", it.matchTrackingReservation)
			visit(label+".left", it.left)
		}
	}
	visit("root", iterator)
	return snapshots
}

func p10802JoinDistinctReservationSnapshotBalances(snapshots []p10802JoinDistinctReservationSnapshot) string {
	parts := make([]string, 0, len(snapshots))
	for _, snapshot := range snapshots {
		parts = append(parts, fmt.Sprintf("%s=%d→%d owner=%p→%p", snapshot.label, snapshot.before, snapshot.token.Bytes(), snapshot.owner, snapshot.token.Context()))
	}
	return fmt.Sprintf("[%s]", strings.Join(parts, " "))
}

func TestJoinFilterProjectDistinctRepeatedEOFAndCloseAreStable(t *testing.T) {
	predicateCalls := 0
	source := &p8200JoinDistinctSource{rows: []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(799)}, RecordField{Name: "payload", Value: TextValue("terminal")}),
	}}
	left, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "payload"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(799)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	predicate := FunctionValue(&NativeFunction{
		Name:       "P10799TerminalPredicate",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func([]Value) (Value, error) {
			predicateCalls++
			return LogicalValue(true), nil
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
	distinct, err := projected.DistinctLazy()
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := distinct.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	ctx := NewEvaluationContext()
	if row, ok, nextErr := iterator.Next(ctx); nextErr != nil || !ok {
		t.Fatalf("first Next: ok=%t err=%v, want one output row", ok, nextErr)
	} else {
		id, found := row.Field("id")
		payload, payloadFound := row.Field("payload")
		if !found || id.String() != "799" || !payloadFound || payload.String() != `"terminal"` {
			t.Fatalf("output id=%v/%t payload=%v/%t", id, found, payload, payloadFound)
		}
	}
	reservations := p10802JoinDistinctReservationSnapshots(iterator)
	ownersBeforeEOF := p10802JoinDistinctReservationOwners(iterator)
	bytesBeforeEOF := ctx.BytesConsumed()
	if _, ok, nextErr := iterator.Next(ctx); nextErr != nil || ok {
		t.Fatalf("first EOF: ok=%t err=%v, want clean EOF", ok, nextErr)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("context retained %d bytes at EOF, want 0; bytesBeforeEOF=%d ownersBeforeEOF=%s ownersAfterEOF=%s reservations=%s", got, bytesBeforeEOF, ownersBeforeEOF, p10802JoinDistinctReservationOwners(iterator), p10802JoinDistinctReservationSnapshotBalances(reservations))
	}
	if source.nextCalls != 2 || source.closeCalls != 1 || predicateCalls != 1 {
		t.Fatalf("at EOF: sourceNext=%d sourceClose=%d predicate=%d, want 2,1,1",
			source.nextCalls, source.closeCalls, predicateCalls)
	}

	for attempt := 1; attempt <= 3; attempt++ {
		if _, ok, nextErr := iterator.Next(NewEvaluationContext()); nextErr != nil || ok {
			t.Fatalf("post-EOF Next %d: ok=%t err=%v, want stable EOF", attempt, ok, nextErr)
		}
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close after EOF: %v", err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("repeated Close after EOF: %v", err)
	}
	if _, ok, nextErr := iterator.Next(NewEvaluationContext()); nextErr != nil || ok {
		t.Fatalf("Next after Close following EOF: ok=%t err=%v, want stable EOF", ok, nextErr)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("original context retained %d bytes after terminal operations, want 0", got)
	}
	if source.nextCalls != 2 || source.closeCalls != 1 || predicateCalls != 1 {
		t.Fatalf("after terminal operations: sourceNext=%d sourceClose=%d predicate=%d, want unchanged 2,1,1",
			source.nextCalls, source.closeCalls, predicateCalls)
	}
}

// P10-800 specifies the explicit-close terminal result for a composed
// Join -> Filter -> Project -> Distinct iterator: after Close, Next returns
// clean terminal EOF (not a reopened source or a second output).
func TestJoinFilterProjectDistinctNextAfterExplicitCloseIsStableEOF(t *testing.T) {
	predicateCalls := 0
	source := &p8200JoinDistinctSource{rows: []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(800)}, RecordField{Name: "payload", Value: TextValue("closed")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(801)}, RecordField{Name: "payload", Value: TextValue("must-not-read")}),
	}}
	left, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "payload"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(800)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	predicate := FunctionValue(&NativeFunction{
		Name:       "P10800KeepJoinedRow",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func([]Value) (Value, error) {
			predicateCalls++
			return LogicalValue(true), nil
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
	distinct, err := projected.DistinctLazy()
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := distinct.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	ctx := NewEvaluationContext()
	row, ok, err := iterator.Next(ctx)
	if err != nil || !ok {
		t.Fatalf("first Next: ok=%t err=%v, want first row", ok, err)
	}
	id, found := row.Field("id")
	if !found || id.String() != "800" {
		t.Fatalf("first row id=%v found=%t, want 800", id, found)
	}
	if source.nextCalls != 1 || predicateCalls != 1 {
		t.Fatalf("before Close: sourceNext=%d predicate=%d, want 1/1", source.nextCalls, predicateCalls)
	}
	reservations := p10802JoinDistinctReservationSnapshots(iterator)
	ownersBeforeClose := p10802JoinDistinctReservationOwners(iterator)
	bytesBeforeClose := ctx.BytesConsumed()
	if err := iterator.Close(); err != nil {
		t.Fatalf("explicit Close: %v", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("context retained %d bytes after explicit Close, want 0; bytesBeforeClose=%d ownersBeforeClose=%s ownersAfterClose=%s reservations=%s", got, bytesBeforeClose, ownersBeforeClose, p10802JoinDistinctReservationOwners(iterator), p10802JoinDistinctReservationSnapshotBalances(reservations))
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want exactly one", source.closeCalls)
	}

	for attempt := 1; attempt <= 3; attempt++ {
		if _, ok, nextErr := iterator.Next(NewEvaluationContext()); nextErr != nil || ok {
			t.Fatalf("Next after explicit Close %d: ok=%t err=%v, want stable EOF", attempt, ok, nextErr)
		}
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("repeated Close: %v", err)
	}
	if source.nextCalls != 1 || source.closeCalls != 1 || predicateCalls != 1 {
		t.Fatalf("after terminal operations: sourceNext=%d sourceClose=%d predicate=%d, want unchanged 1/1/1",
			source.nextCalls, source.closeCalls, predicateCalls)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("original context retained %d bytes after repeated terminal operations, want 0", got)
	}
}

var errP10801SourceClose = errors.New("P10-801 source close failed")

type p10801CloseErrorSource struct {
	rows       []Value
	index      int
	nextCalls  int
	closeCalls int
}

func (it *p10801CloseErrorSource) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.index >= len(it.rows) {
		return Value{}, false, nil
	}
	row := it.rows[it.index]
	it.index++
	return row, true, nil
}
func (it *p10801CloseErrorSource) Close() error {
	it.closeCalls++
	return errP10801SourceClose
}

func (it *p10801CloseErrorSource) tableIteratorCleanupPending() bool { return false }

func p10801JoinFilterProjectDistinct(t *testing.T, left *Table) *Table {
	t.Helper()
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(801)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	predicate := FunctionValue(&NativeFunction{
		Name:           "P10801KeepJoinedRow",
		Parameters:     []NativeParameter{{Name: "row"}},
		Implementation: func([]Value) (Value, error) { return LogicalValue(true), nil },
	})
	filtered, err := joined.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}
	projected, err := filtered.SelectColumnsLazy([]string{"id", "payload"})
	if err != nil {
		t.Fatal(err)
	}
	distinct, err := projected.DistinctLazy()
	if err != nil {
		t.Fatal(err)
	}
	return distinct
}

func TestJoinFilterProjectDistinctCloseBeforeFirstNextDoesNotOpenSource(t *testing.T) {
	factoryCalls := 0
	left, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "payload"}}, func() (TableRowIterator, error) {
		factoryCalls++
		return &p8200JoinDistinctSource{rows: []Value{
			mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(801)}, RecordField{Name: "payload", Value: TextValue("never-open")}),
		}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	table := p10801JoinFilterProjectDistinct(t, left)
	iterator, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close before first Next: %v", err)
	}
	if factoryCalls != 0 {
		t.Fatalf("source factory calls=%d, want 0 when closed before first Next", factoryCalls)
	}
	for attempt := 1; attempt <= 2; attempt++ {
		if _, ok, nextErr := iterator.Next(NewEvaluationContext()); nextErr != nil || ok {
			t.Fatalf("Next after pre-start Close %d: ok=%t err=%v, want clean EOF", attempt, ok, nextErr)
		}
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("repeated Close: %v", err)
	}
	if factoryCalls != 0 {
		t.Fatalf("terminal operations opened source %d times, want 0", factoryCalls)
	}
}

func TestJoinFilterProjectDistinctCachesExplicitCloseFailureForNextAndClose(t *testing.T) {
	source := &p10801CloseErrorSource{rows: []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(801)}, RecordField{Name: "payload", Value: TextValue("close-error")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(802)}, RecordField{Name: "payload", Value: TextValue("must-not-read")}),
	}}
	left, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "payload"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	table := p10801JoinFilterProjectDistinct(t, left)
	iterator, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	ctx := NewEvaluationContext()
	if _, ok, nextErr := iterator.Next(ctx); nextErr != nil || !ok {
		t.Fatalf("first Next: ok=%t err=%v, want row", ok, nextErr)
	}
	reservations := p10802JoinDistinctReservationSnapshots(iterator)
	ownersBeforeClose := p10802JoinDistinctReservationOwners(iterator)
	bytesBeforeClose := ctx.BytesConsumed()
	// Public Next transfers the normalized output row's charge to the caller.
	// Close must refund every iterator-owned token, but must not reclaim that
	// already-published row charge. Derive the caller-owned remainder from the
	// exact reservation snapshot instead of incorrectly requiring a zero total.
	iteratorOwnedBytesBeforeClose := int64(0)
	for _, reservation := range reservations {
		iteratorOwnedBytesBeforeClose += reservation.before
	}
	callerOwnedRowBytes := bytesBeforeClose - iteratorOwnedBytesBeforeClose
	if callerOwnedRowBytes < 0 {
		t.Fatalf("iterator reservation snapshots exceed context balance: snapshots=%d context=%d", iteratorOwnedBytesBeforeClose, bytesBeforeClose)
	}
	closeErr := iterator.Close()
	if !errors.Is(closeErr, errP10801SourceClose) {
		t.Fatalf("Close error=%v, want source close error", closeErr)
	}
	if got := ctx.BytesConsumed(); got != callerOwnedRowBytes {
		t.Fatalf("context retained %d bytes after failed Close, want %d caller-owned published row bytes; bytesBeforeClose=%d iteratorOwnedBeforeClose=%d ownersBeforeClose=%s ownersAfterClose=%s reservations=%s", got, callerOwnedRowBytes, bytesBeforeClose, iteratorOwnedBytesBeforeClose, ownersBeforeClose, p10802JoinDistinctReservationOwners(iterator), p10802JoinDistinctReservationSnapshotBalances(reservations))
	}
	if source.closeCalls != 1 || source.nextCalls != 1 {
		t.Fatalf("after Close: source Next=%d Close=%d, want 1/1", source.nextCalls, source.closeCalls)
	}
	for attempt := 1; attempt <= 2; attempt++ {
		if _, ok, nextErr := iterator.Next(NewEvaluationContext()); ok || !errors.Is(nextErr, errP10801SourceClose) {
			t.Fatalf("Next after failed Close %d: ok=%t err=%v, want cached close error", attempt, ok, nextErr)
		}
	}
	if repeatErr := iterator.Close(); !errors.Is(repeatErr, errP10801SourceClose) {
		t.Fatalf("repeated Close error=%v, want cached source close error", repeatErr)
	}
	if source.closeCalls != 1 || source.nextCalls != 1 {
		t.Fatalf("after terminal replay: source Next=%d Close=%d, want unchanged 1/1", source.nextCalls, source.closeCalls)
	}
}

// P10-3364 verifies that a streaming Join keeps its output reservation attached
// when an upstream fused operator requests an owned row, and refunds it when
// that parent releases the row before closing the Join.
func TestStreamJoinOwnedOutputReservationIsReleasedByParent(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(3364)},
			RecordField{Name: "payload", Value: TextValue("left")},
		),
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(3364)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := joined.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	ctx := NewEvaluationContext()
	if _, ok, nextErr := invokeTableIteratorNextOwned(iterator, ctx); nextErr != nil || !ok {
		t.Fatalf("owned Join Next: ok=%t err=%v, want one row", ok, nextErr)
	}
	beforeRelease := ctx.BytesConsumed()
	if beforeRelease == 0 {
		t.Fatal("owned Join output retained no budget")
	}
	if err := releaseOwnedTableIteratorRow(iterator); err != nil {
		t.Fatalf("release owned Join output: %v", err)
	}
	if got := ctx.BytesConsumed(); got >= beforeRelease {
		t.Fatalf("owned-row release left %d bytes, not below pre-release %d", got, beforeRelease)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("context retained %d bytes after owned Join release and Close, want 0", got)
	}
}
