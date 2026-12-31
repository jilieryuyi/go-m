package runtime

import (
	"context"
	"errors"
	"fmt"
	"testing"
)


func tableIteratorHasPendingCleanupForDiagnostic(iterator TableRowIterator) bool {
	if iterator == nil {
		return false
	}
	pending, _ := tableIteratorCleanupPendingSafely(iterator)
	return pending
}

// joinDistinctGroupReservationSnapshot reports every still-reachable retained
// reservation in the composed iterator after Close. It is intentionally kept
// beside the grouped lifecycle regressions so a ledger mismatch identifies
// the concrete owner layer instead of only reporting an aggregate byte count.
func joinDistinctGroupReservationLedger(snapshot []string) string {
	if len(snapshot) == 0 {
		return "<missing>"
	}
	return snapshot[len(snapshot)-1]
}

func joinDistinctGroupReservationSnapshot(iterator TableRowIterator, owner *EvaluationContext) []string {
	var entries []string
	var trackedOwnerBytes int64
	add := func(layer, name string, token *retainedByteReservation) {
		if token == nil {
			return
		}
		tokenBytes := token.Bytes()
		ownerMatch := token.Context() == owner
		if ownerMatch {
			trackedOwnerBytes += tokenBytes
		}
		ownerBalance := int64(-1)
		if token != nil && token.Context() != nil {
			ownerBalance = token.Context().BytesConsumed()
		}
		entries = append(entries, fmt.Sprintf("%s.%s=%d bytes (owner-match=%t owner-balance=%d)", layer, name, tokenBytes, ownerMatch, ownerBalance))
	}
	addWorkingSet := func(layer string, workingSet *tableWorkingSet) {
		if workingSet != nil {
			add(layer, "working-set", workingSet.reservation)
		}
	}
	addCallbacks := func(layer string, reservations []*retainedByteReservation) {
		for i, token := range reservations {
			add(layer, fmt.Sprintf("callback-argument[%d]", i), token)
		}
	}
	visited := make(map[TableRowIterator]bool)
	var visit func(TableRowIterator)
	var visitEquality func(string, *valueEqualityState)
	visitEquality = func(layer string, state *valueEqualityState) {
		if state == nil {
			return
		}
		add(layer, "equality-pending", state.pendingReservation)
		for i := range state.pending {
			pair := &state.pending[i]
			entries = append(entries, fmt.Sprintf("%s.equality-frame[%d](left=%T, right=%T)", layer, i, pair.leftTableIterator, pair.rightTableIterator))
			visit(pair.leftTableIterator)
			visit(pair.rightTableIterator)
		}
	}
	visit = func(current TableRowIterator) {
		if current == nil || visited[current] {
			return
		}
		visited[current] = true
		switch it := current.(type) {
		case *sliceTableIterator:
			entries = append(entries, fmt.Sprintf("slice(index=%d, rows=%d)", it.index, len(it.rows)))
		case *windowTableIterator:
			entries = append(entries, fmt.Sprintf("window(closed=%t, child=%T, pending-row=%t)", it.closed, it.inner, it.hasPendingRow))
			visit(it.inner)
		case *lastNTableIterator:
			entries = append(entries, fmt.Sprintf("last-n(closed=%t, child=%T, rows=%d, pending-row=%t, retained=%d bytes, context-match=%t)", it.closed, it.inner, len(it.rows), it.hasPendingRow, it.retainedBytes, it.context == owner))
			visit(it.inner)
		case *groupLazyIterator:
			entries = append(entries, fmt.Sprintf("group-lazy(closed=%t, source-child=%T, result-child=%T)", it.closed, it.sourceIterator, it.inner))
			add("group-lazy", "source", it.sourceReservation)
			add("group-lazy", "materialized", it.materializedReservation)
			visit(it.sourceIterator)
			visit(it.inner)
		case *deferredTableIterator:
			entries = append(entries, fmt.Sprintf("deferred(child=%T)", it.inner))
			visit(it.inner)
		case *validatingTableIterator:
			entries = append(entries, fmt.Sprintf("validate(closed=%t, child=%T, child-pending=%t, columns=%d, column-indexes=%d, index-token=%d, index-owner-match=%t, pending-row-token=%d, published-row-token=%d, returned-row-token=%d, index-release-err=%v, row-release-err=%v)", it.closed, it.inner, it.inner != nil && tableIteratorHasPendingCleanupForDiagnostic(it.inner), len(it.columns), len(it.columnIndexes), it.indexReservation.Bytes(), it.indexReservation != nil && it.indexReservation.Context() == owner, it.pendingRowReservation.Bytes(), it.publishedRowReservation.Bytes(), it.returnedRowReservation.Bytes(), it.indexReleaseErr, it.pendingRowReleaseErr))
			add("validate", "index", it.indexReservation)
			add("validate", "pending-row", it.pendingRowReservation)
			add("validate", "published-row", it.publishedRowReservation)
			add("validate", "returned-row", it.returnedRowReservation)
			visit(it.inner)
		case *filterTableIterator:
			entries = append(entries, fmt.Sprintf("filter(closed=%t, child=%T, source-row-pending=%t, published-row=%t)", it.closed, it.inner, it.pendingSourceRowOwned, it.publishedRowOwned))
			add("filter", "pending-callback", it.pendingCallbackArgumentReservation)
			addCallbacks("filter", it.callbackArgumentReservations)
			visit(it.inner)
		case *fusedFilterTableIterator:
			entries = append(entries, fmt.Sprintf("fused-filter(closed=%t, child=%T, source-row-pending=%t, published-row=%t)", it.closed, it.inner, it.pendingSourceRowOwned, it.publishedRowOwned))
			addCallbacks("fused-filter", it.callbackArgumentReservations)
			visit(it.inner)
		case *projectFilterTableIterator:
			entries = append(entries, fmt.Sprintf("project-filter(closed=%t, child=%T, source-row-pending=%t, published-row=%t)", it.closed, it.inner, it.pendingSourceRowOwned, it.publishedRowOwned))
			addWorkingSet("project-filter", it.workingSet)
			addCallbacks("project-filter", it.callbackArgumentReservations)
			visit(it.inner)
		case *filterProjectTableIterator:
			entries = append(entries, fmt.Sprintf("filter-project(closed=%t, child=%T, source-row-pending=%t, published-row=%t)", it.closed, it.inner, it.pendingSourceRowOwned, it.publishedRowOwned))
			addWorkingSet("filter-project", it.workingSet)
			addCallbacks("filter-project", it.callbackArgumentReservations)
			visit(it.inner)
		case *transformColumnsTableIterator:
			entries = append(entries, fmt.Sprintf("transform-columns(child=%T, pending-result=%t)", it.inner, it.pendingResultReservation != nil))
			addWorkingSet("transform-columns", it.workingSet)
			add("transform-columns", "pending-result", it.pendingResultReservation)
			visit(it.inner)
		case *transformTableIterator:
			entries = append(entries, fmt.Sprintf("transform(closed=%t, child=%T, source-row-pending=%t)", it.closed, it.inner, it.pendingSourceRowOwned))
			addWorkingSet("transform", it.workingSet)
			visit(it.inner)
		case *distinctTableIterator:
			entries = append(entries, fmt.Sprintf("distinct-standalone(closed=%t, child=%T, pending-row=%t, pending-source-row=%t, published-source-row=%t, pending-keep=%t)", it.closed, it.inner, it.hasPendingRow, it.pendingSourceRowOwned, it.publishedRowOwned, it.hasPendingKeep))
			add("distinct-standalone", "index-fallback", it.resourceReservation)
			visitEquality("distinct-standalone", it.pendingEquality)
			addCallbacks("distinct-standalone", it.callbackArgumentReservations)
			visit(it.inner)
		case *localGroupStreamingIterator:
			entries = append(entries, fmt.Sprintf("group(closed=%t, child=%T, source-row-pending=%t, closeErr=%v, completedChildCloseErr=%v, pendingChildErr=%v, pendingHandoff=%v, terminalErr=%v, childCompleted=%v, childTerminal=%v)", it.closed, it.inner, it.candidateSourceRowPendingRelease, it.closeErr, it.completedChildCloseErr, it.pendingChildErr, it.pendingCloseHandoffErr, it.terminalErr, tableIteratorCompletedCloseDiagnostic(it.inner), tableIteratorStableTerminalError(it.inner)))
			add("group", "retained", it.retainedReservation)
			visitEquality("group", it.candidateEquality)
			visit(it.inner)
		case *projectDistinctTableIterator:
			entries = append(entries, fmt.Sprintf("distinct(closed=%t, child=%T, pending-source-row=%t, published-source-row=%t)", it.closed, it.inner, it.pendingSourceRowOwned, it.publishedRowOwned))
			add("distinct", "index", it.distinct.resourceReservation)
			visitEquality("distinct", it.distinct.pendingEquality)
			for i, token := range it.distinct.callbackArgumentReservations {
				add("distinct", fmt.Sprintf("callback-argument[%d]", i), token)
			}
			visit(it.inner)
		case *streamJoinIterator:
			entries = append(entries, fmt.Sprintf("join(closed=%t, child=%T, left-row-owned=%t)", it.closed, it.left, it.leftRowOwned))
			add("join", "build", it.materializedRightReservation)
			add("join", "fallback-key", it.fallbackLeftKeyValuesReservation)
			add("join", "output", it.outputReservation)
			add("join", "published-output", it.publishedOutputReservation)
			add("join", "returned-output", it.returnedOutputReservation)
			add("join", "index", it.indexReservation)
			add("join", "match-tracking", it.matchTrackingReservation)
			visitEquality("join", it.pendingEquality)
			visit(it.left)
		}
	}
	visit(iterator)
	if owner != nil {
		ownerBytes := owner.BytesConsumed()
		entries = append(entries, fmt.Sprintf("reservation-accounting(owner-bytes=%d, tracked-owner-tokens=%d, untracked=%d)", ownerBytes, trackedOwnerBytes, ownerBytes-trackedOwnerBytes))
	}
	return entries
}

// P8-177 composes Join -> Distinct -> streaming Group and cancels after a
// completed aggregation callback. The retry must publish the pending group
// without replaying Join, Distinct, or the aggregation callback.
func TestJoinDistinctGroupRetainsAggregationAcrossCancellation(t *testing.T) {
	leftOpens, rightOpens, leftCloses, rightCloses := 0, 0, 0, 0
	left, right := joinDistinctGroupPipelineTables(t, &leftOpens, &rightOpens, &leftCloses, &rightCloses)
	joined, err := left.JoinLazy(right, []string{"dept_id"}, []string{"id"}, JoinKindInner)
	if err != nil {
		t.Fatalf("JoinLazy: %v", err)
	}
	distinct, err := joined.DistinctLazy()
	if err != nil {
		t.Fatalf("DistinctLazy: %v", err)
	}

	host, cancel := context.WithCancel(context.Background())
	aggregationCalls := 0
	aggregation := TableAggregation{
		Name: "uniqueRows",
		Function: FunctionValue(&NativeFunction{
			Name:       "CountUniqueJoinedRows",
			Parameters: []NativeParameter{{Name: "group"}},
			Contextual: func(args []Value, ctx *EvaluationContext) (Value, error) {
				aggregationCalls++
				group, ok := args[0].Table()
				if !ok {
					return Value{}, ErrTypeMismatch
				}
				count, countErr := group.CountRows(ctx)
				if countErr != nil {
					return Value{}, countErr
				}
				if aggregationCalls == 1 {
					cancel()
				}
				return NumberFromInt64(int64(count)), nil
			},
		}),
	}
	grouped, err := distinct.GroupLocalStreaming([]string{"region"}, []TableAggregation{aggregation})
	if err != nil {
		t.Fatalf("GroupLocalStreaming: %v", err)
	}

	plan := grouped.Plan()
	if plan.Operation != "Group" || len(plan.Children) != 1 ||
		plan.Children[0].Operation != "Distinct" ||
		len(plan.Children[0].Children) != 1 ||
		plan.Children[0].Children[0].Operation != "Join" {
		t.Fatalf("unexpected Join -> Distinct -> Group plan: %#v", plan)
	}

	iterator, err := grouped.Iterate()
	if err != nil {
		t.Fatalf("Iterate: %v", err)
	}
	defer iterator.Close()

	if _, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(host)); ok ||
		!errors.Is(nextErr, context.Canceled) {
		t.Fatalf("first Next: ok=%t err=%v, want cancellation after aggregation", ok, nextErr)
	}
	if aggregationCalls != 1 {
		t.Fatalf("aggregation calls after cancellation=%d, want 1", aggregationCalls)
	}
	if leftOpens != 1 || rightOpens != 1 || rightCloses != 1 {
		t.Fatalf("source lifecycle while suspended: opens=(%d,%d) closes=(%d,%d), want opens 1/1 and right close 1",
			leftOpens, rightOpens, leftCloses, rightCloses)
	}

	first, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry first group: ok=%t err=%v", ok, err)
	}
	region, foundRegion := first.Field("region")
	count, foundCount := first.Field("uniqueRows")
	if !foundRegion || !foundCount || region.String() != `"North"` || count.String() != "1" {
		t.Fatalf("first group: region=%v found=%t uniqueRows=%v found=%t, want North/1",
			region, foundRegion, count, foundCount)
	}
	if aggregationCalls != 1 {
		t.Fatalf("retry replayed first aggregation: calls=%d, want 1", aggregationCalls)
	}

	second, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("second group: ok=%t err=%v", ok, err)
	}
	region, foundRegion = second.Field("region")
	count, foundCount = second.Field("uniqueRows")
	if !foundRegion || !foundCount || region.String() != `"South"` || count.String() != "1" {
		t.Fatalf("second group: region=%v found=%t uniqueRows=%v found=%t, want South/1",
			region, foundRegion, count, foundCount)
	}
	if aggregationCalls != 2 {
		t.Fatalf("aggregation calls after second group=%d, want 2", aggregationCalls)
	}

	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF: ok=%t err=%v, want clean EOF", ok, err)
	}
	if leftCloses != 1 || rightCloses != 1 {
		t.Fatalf("final source close counts: left=%d right=%d, want one each", leftCloses, rightCloses)
	}
}


// P10-1900 cancels two consecutive Group publication attempts in a
// Join -> Distinct -> Group pipeline. Each completed aggregation callback must
// survive its own cancellation and must not be replayed by the next retry.
func TestJoinDistinctGroupPreservesSeparateAggregationCheckpointsAcrossRetries(t *testing.T) {
	leftOpens, rightOpens, leftCloses, rightCloses := 0, 0, 0, 0
	left, right := joinDistinctGroupPipelineTables(t, &leftOpens, &rightOpens, &leftCloses, &rightCloses)
	host1, cancel1 := context.WithCancel(context.Background())
	defer cancel1()
	host2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()

	aggregationCalls := 0
	aggregation := TableAggregation{
		Name: "rowCount",
		Function: FunctionValue(&NativeFunction{
			Name: "CancelEachCompletedGroupOnce",
			Parameters: []NativeParameter{{Name: "group"}},
			Contextual: func(args []Value, ctx *EvaluationContext) (Value, error) {
				aggregationCalls++
				group, ok := args[0].Table()
				if !ok {
					return Value{}, ErrTypeMismatch
				}
				count, err := group.CountRows(ctx)
				if err != nil {
					return Value{}, err
				}
				switch aggregationCalls {
				case 1:
					cancel1()
				case 2:
					cancel2()
				}
				return NumberFromInt64(int64(count)), nil
			},
		}),
	}
	joined, err := left.JoinLazy(right, []string{"dept_id"}, []string{"id"}, JoinKindInner)
	if err != nil {
		t.Fatalf("JoinLazy: %v", err)
	}
	distinct, err := joined.DistinctLazy()
	if err != nil {
		t.Fatalf("DistinctLazy: %v", err)
	}
	grouped, err := distinct.GroupLocalStreaming([]string{"region"}, []TableAggregation{aggregation})
	if err != nil {
		t.Fatalf("GroupLocalStreaming: %v", err)
	}
	plan := grouped.Plan()
	if plan.Operation != "Group" || len(plan.Children) != 1 ||
		plan.Children[0].Operation != "Distinct" ||
		len(plan.Children[0].Children) != 1 ||
		plan.Children[0].Children[0].Operation != "Join" {
		t.Fatalf("unexpected Join -> Distinct -> Group plan: %#v", plan)
	}

	iterator, err := grouped.Iterate()
	if err != nil {
		t.Fatalf("Iterate: %v", err)
	}
	defer iterator.Close()

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host1)); ok ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("first group attempt=(%t,%v), want cancellation after first aggregation", ok, err)
	}
	if aggregationCalls != 1 {
		t.Fatalf("aggregation calls after first cancellation=%d, want 1", aggregationCalls)
	}

	first, ok, err := iterator.Next(NewEvaluationContextWithContext(host2))
	if err != nil || !ok {
		t.Fatalf("first group retry=(%t,%v), want North", ok, err)
	}
	if region, found := first.Field("region"); !found || region.String() != `"North"` {
		t.Fatalf("first group region=%v found=%t, want North", region, found)
	}
	if aggregationCalls != 1 {
		t.Fatalf("first retry replayed aggregation: calls=%d, want 1", aggregationCalls)
	}

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host2)); ok ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("second group attempt=(%t,%v), want cancellation after second aggregation", ok, err)
	}
	if aggregationCalls != 2 {
		t.Fatalf("aggregation calls after second cancellation=%d, want 2", aggregationCalls)
	}

	second, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("second group retry=(%t,%v), want South", ok, err)
	}
	if region, found := second.Field("region"); !found || region.String() != `"South"` {
		t.Fatalf("second group region=%v found=%t, want South", region, found)
	}
	if aggregationCalls != 2 {
		t.Fatalf("second retry replayed aggregation: calls=%d, want 2", aggregationCalls)
	}

	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF=(%t,%v), want clean EOF", ok, err)
	}
	if leftOpens != 1 || rightOpens != 1 || leftCloses != 1 || rightCloses != 1 {
		t.Fatalf("source lifecycle: opens=(%d,%d) closes=(%d,%d), want one each",
			leftOpens, rightOpens, leftCloses, rightCloses)
	}
}


// P10-1901 combines cancellation and budget exhaustion in one composed
// Join -> Distinct -> Group pipeline. A failed context handoff between two
// retries must not discard either completed aggregation checkpoint.
func TestJoinDistinctGroupRecoversAcrossCancellationAndBudgetFailure(t *testing.T) {
	leftOpens, rightOpens, leftCloses, rightCloses := 0, 0, 0, 0
	left, right := joinDistinctGroupPipelineTables(t, &leftOpens, &rightOpens, &leftCloses, &rightCloses)
	cancelHost, cancel := context.WithCancel(context.Background())
	defer cancel()
	secondHost, secondCancel := context.WithCancel(context.Background())
	defer secondCancel()

	aggregationCalls := 0
	aggregation := TableAggregation{
		Name: "rowCount",
		Function: FunctionValue(&NativeFunction{
			Name: "CancelFirstCompletedGroup",
			Parameters: []NativeParameter{{Name: "group"}},
			Contextual: func(args []Value, ctx *EvaluationContext) (Value, error) {
				aggregationCalls++
				group, ok := args[0].Table()
				if !ok {
					return Value{}, ErrTypeMismatch
				}
				count, err := group.CountRows(ctx)
				if err != nil {
					return Value{}, err
				}
				switch aggregationCalls {
				case 1:
					cancel()
				case 2:
					secondCancel()
				}
				return NumberFromInt64(int64(count)), nil
			},
		}),
	}
	joined, err := left.JoinLazy(right, []string{"dept_id"}, []string{"id"}, JoinKindInner)
	if err != nil {
		t.Fatalf("JoinLazy: %v", err)
	}
	distinct, err := joined.DistinctLazy()
	if err != nil {
		t.Fatalf("DistinctLazy: %v", err)
	}
	grouped, err := distinct.GroupLocalStreaming([]string{"region"}, []TableAggregation{aggregation})
	if err != nil {
		t.Fatalf("GroupLocalStreaming: %v", err)
	}
	iterator, err := grouped.Iterate()
	if err != nil {
		t.Fatalf("Iterate: %v", err)
	}
	defer iterator.Close()

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(cancelHost)); ok ||
		!errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled Next=(%t,%v), want context cancellation", ok, err)
	}
	if aggregationCalls != 1 {
		t.Fatalf("aggregation calls after cancellation=%d, want 1", aggregationCalls)
	}

	// A tiny context must fail to accept the retained Join/Distinct/Group
	// state. This failure is transient and must not consume the checkpoint.
	tooSmall := NewEvaluationContextWithLimits(nil, 100, 1)
	if _, ok, err := iterator.Next(tooSmall); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("undersized retry=(%t,%v), want byte-limit error", ok, err)
	}
	if got := tooSmall.BytesConsumed(); got != 0 {
		t.Fatalf("undersized context retained %d bytes after failed handoff, want 0", got)
	}
	if aggregationCalls != 1 {
		t.Fatalf("budget failure replayed aggregation: calls=%d, want 1", aggregationCalls)
	}

	firstContext := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	first, ok, err := iterator.Next(firstContext)
	if err != nil || !ok {
		t.Fatalf("first successful retry=(%t,%v), want North", ok, err)
	}
	if region, found := first.Field("region"); !found || region.String() != `"North"` {
		t.Fatalf("first region=%v found=%t, want North", region, found)
	}
	if aggregationCalls != 1 {
		t.Fatalf("successful retry replayed aggregation: calls=%d, want 1", aggregationCalls)
	}

	secondContext := NewEvaluationContextWithContext(secondHost)
	// The callback for South completes and cancellation is observed before
	// publication. Its result must remain checkpointed for the next retry.
	if _, ok, err := iterator.Next(secondContext); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled South attempt=(%t,%v), want context cancellation", ok, err)
	}
	if aggregationCalls != 2 {
		t.Fatalf("aggregation calls after South cancellation=%d, want 2", aggregationCalls)
	}
	second, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("South retry=(%t,%v), want South", ok, err)
	}
	if region, found := second.Field("region"); !found || region.String() != `"South"` {
		t.Fatalf("second region=%v found=%t, want South", region, found)
	}
	if aggregationCalls != 2 {
		t.Fatalf("South retry replayed aggregation: calls=%d, want 2", aggregationCalls)
	}

	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF=(%t,%v), want clean EOF", ok, err)
	}
	if leftOpens != 1 || rightOpens != 1 || leftCloses != 1 || rightCloses != 1 {
		t.Fatalf("source lifecycle: opens=(%d,%d) closes=(%d,%d), want one each",
			leftOpens, rightOpens, leftCloses, rightCloses)
	}
	if got := tooSmall.BytesConsumed(); got != 0 {
		t.Fatalf("undersized context final charge=%d, want 0", got)
	}
}


// P10-1985: a canceled Join -> Distinct -> Group pipeline may be abandoned
// instead of resumed. Closing the outermost iterator must release every
// retained reservation across all three layers and close both leaf sources
// exactly once.
func TestJoinDistinctGroupCloseAfterCancellationReleasesAllRetainedBudget(t *testing.T) {
	leftOpens, rightOpens, leftCloses, rightCloses := 0, 0, 0, 0
	left, right := joinDistinctGroupPipelineTables(t, &leftOpens, &rightOpens, &leftCloses, &rightCloses)

	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	aggregationCalls := 0
	aggregation := TableAggregation{
		Name: "rowCount",
		Function: FunctionValue(&NativeFunction{
			Name: "CancelCompletedGroupBeforePublication",
			Parameters: []NativeParameter{{Name: "group"}},
			Contextual: func(args []Value, ctx *EvaluationContext) (Value, error) {
				aggregationCalls++
				group, ok := args[0].Table()
				if !ok { return Value{}, ErrTypeMismatch }
				count, err := group.CountRows(ctx)
				if err != nil { return Value{}, err }
				cancel()
				return NumberFromInt64(int64(count)), nil
			},
		}),
	}
	joined, err := left.JoinLazy(right, []string{"dept_id"}, []string{"id"}, JoinKindInner)
	if err != nil { t.Fatalf("JoinLazy: %v", err) }
	distinct, err := joined.DistinctLazy()
	if err != nil { t.Fatalf("DistinctLazy: %v", err) }
	grouped, err := distinct.GroupLocalStreaming([]string{"region"}, []TableAggregation{aggregation})
	if err != nil { t.Fatalf("GroupLocalStreaming: %v", err) }
	iterator, err := grouped.Iterate()
	if err != nil { t.Fatalf("Iterate: %v", err) }

	owner := NewEvaluationContextWithLimits(host, 1<<20, 1<<20)
	if _, ok, nextErr := iterator.Next(owner); ok || !errors.Is(nextErr, context.Canceled) {
		t.Fatalf("Next=(ok=%t, err=%v), want cancellation after aggregation", ok, nextErr)
	}
	if aggregationCalls != 1 {
		t.Fatalf("aggregation calls after cancellation=%d, want 1", aggregationCalls)
	}
	retained := owner.BytesConsumed()
	beforeCloseOwners := joinDistinctGroupReservationSnapshot(iterator, owner)
	t.Logf("reservation owners before injected refund failure: bytes=%d entries=%d", retained, len(beforeCloseOwners))
	if retained <= 0 {
		t.Fatal("canceled composed pipeline retained no budget; test did not reach retained-state checkpoint")
	}
	if leftOpens != 1 || rightOpens != 1 {
		t.Fatalf("source opens after cancellation=(%d,%d), want one each", leftOpens, rightOpens)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("Close abandoned canceled pipeline: %v", err)
	}
	if got := owner.BytesConsumed(); got != 0 {
		t.Fatalf("owner bytes after outer Close=%d, want 0 (retained before Close=%d)", got, retained)
	}
	if leftCloses != 1 || rightCloses != 1 {
		t.Fatalf("source closes after outer Close=(%d,%d), want exactly one each", leftCloses, rightCloses)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("repeated outer Close: %v", err)
	}
	if got := owner.BytesConsumed(); got != 0 {
		t.Fatalf("owner bytes after repeated Close=%d, want 0", got)
	}
	if leftCloses != 1 || rightCloses != 1 {
		t.Fatalf("source closes after repeated Close=(%d,%d), want exactly one each", leftCloses, rightCloses)
	}
	if aggregationCalls != 1 {
		t.Fatalf("aggregation replayed during cleanup: calls=%d, want 1", aggregationCalls)
	}
}


// P10-1986: a leaf source Close error must remain observable at the outer
// Join -> Distinct -> Group boundary without preventing retained-budget refund.
// The terminal diagnostic is stable, while the source itself is not closed twice.
func invokeTableIteratorNextOwnedWithBudgetTrace(t *testing.T, iterator TableRowIterator, owner *EvaluationContext) (Value, bool, error) {
	t.Helper()
	restore := setTableIteratorNextBudgetObserver(func(observation tableIteratorNextBudgetObservation) {
		if observation.context != owner || observation.before == observation.after {
			return
		}
		t.Logf("iterator budget: type=%T owned=%t before=%d after=%d delta=%d err=%v", observation.iterator, observation.owned, observation.before, observation.after, observation.after-observation.before, observation.err)
	})
	defer restore()
	return invokeTableIteratorNextOwned(iterator, owner)
}

func TestJoinDistinctGroupClosePropagatesLeafErrorAndRefundsBudget(t *testing.T) {
	source := &p10801CloseErrorSource{rows: []Value{
		mustRecord(t, RecordField{Name: "dept_id", Value: NumberFromInt64(1)}, RecordField{Name: "amount", Value: NumberFromInt64(10)}),
		mustRecord(t, RecordField{Name: "dept_id", Value: NumberFromInt64(2)}, RecordField{Name: "amount", Value: NumberFromInt64(20)}),
	}}
	left, err := NewLazyTable([]TableColumn{{Name: "dept_id"}, {Name: "amount"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil { t.Fatalf("NewLazyTable: %v", err) }
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}, RecordField{Name: "region", Value: TextValue("North")}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)}, RecordField{Name: "region", Value: TextValue("South")}),
	})
	if err != nil { t.Fatalf("TableFromRecords: %v", err) }
	joined, err := left.JoinLazy(right, []string{"dept_id"}, []string{"key"}, JoinKindInner)
	if err != nil { t.Fatalf("JoinLazy: %v", err) }
	distinct, err := joined.DistinctLazy()
	if err != nil { t.Fatalf("DistinctLazy: %v", err) }
	grouped, err := distinct.GroupLocalStreaming([]string{"region"}, []TableAggregation{joinGroupCountAggregationWithObserver(func(before, after int64, count int64, countErr error) {
		t.Logf("nested CountRows budget: before=%d after=%d delta=%d rows=%d err=%v", before, after, after-before, count, countErr)
	})})
	if err != nil { t.Fatalf("GroupLocalStreaming: %v", err) }
	iterator, err := grouped.Iterate()
	if err != nil { t.Fatalf("Iterate: %v", err) }

	owner := NewEvaluationContextWithLimits(nil, 1<<20, 1<<20)
	// This is an iterator-owned read: explicit Close below must refund the
	// output row reservation, not leave it detached to a public caller.
	if _, ok, nextErr := invokeTableIteratorNextOwnedWithBudgetTrace(t, iterator, owner); nextErr != nil || !ok {
		t.Fatalf("first Next=(ok=%t, err=%v), want first grouped row", ok, nextErr)
	}
	charged := owner.BytesConsumed()
	beforeCloseOwners := joinDistinctGroupReservationSnapshot(iterator, owner)
	t.Logf("reservation owners before Close (bytes=%d): %v", charged, beforeCloseOwners)
	if charged <= 0 {
		t.Fatal("pipeline retained no budget before explicit Close")
	}
	if source.closeCalls != 0 {
		t.Fatalf("leaf Close calls before explicit Close=%d, want 0", source.closeCalls)
	}

	closeErr := iterator.Close()
	if !errors.Is(closeErr, errP10801SourceClose) {
		t.Fatalf("outer Close error=%v, want leaf source close diagnostic", closeErr)
	}
	if got := owner.BytesConsumed(); got != 0 {
		t.Logf("remaining reservation owners after Close: %v", joinDistinctGroupReservationSnapshot(iterator, owner))
		t.Fatalf("owner bytes after Close=%d, want 0 (before Close=%d); before-Close ledger=%s; before-Close owners=%v; remaining reservation owners=%v", got, charged, joinDistinctGroupReservationLedger(beforeCloseOwners), beforeCloseOwners, joinDistinctGroupReservationSnapshot(iterator, owner))
	}
	if source.closeCalls != 1 {
		t.Fatalf("leaf Close calls after failed outer Close=%d, want 1", source.closeCalls)
	}

	repeatErr := iterator.Close()
	if !errors.Is(repeatErr, errP10801SourceClose) {
		t.Fatalf("repeated Close error=%v, want stable leaf diagnostic", repeatErr)
	}
	if got := owner.BytesConsumed(); got != 0 {
		t.Fatalf("owner bytes after repeated Close=%d, want 0", got)
	}
	if source.closeCalls != 1 {
		t.Fatalf("leaf Close calls after repeated Close=%d, want still 1", source.closeCalls)
	}
}


// P10-1987: a failed reservation refund in a composed pipeline must not
// discard ownership handles. Restoring the owner's ledger and closing again
// must finish every layer's refund without reopening or reclosing leaf sources.
func TestNestedStatsCloseErrorDoesNotPromoteRetryableDistinctRelease(t *testing.T) {
	permanentErr := errors.New("completed nested Close diagnostic")
	transientErr := errors.New("Distinct retained resource release")

	t.Run("Distinct", func(t *testing.T) {
		iterator := &distinctTableIterator{
			closeErr: permanentErr,
			resourceReleaseErr: transientErr,
			resourceReservation: &retainedByteReservation{},
		}
		got := tableIteratorNestedStatsCloseError(iterator)
		if !errors.Is(got, permanentErr) {
			t.Fatalf("nested Close diagnostic=%v, want permanent error %v", got, permanentErr)
		}
		if errors.Is(got, transientErr) {
			t.Fatalf("nested Close diagnostic=%v includes retryable resource-release error %v", got, transientErr)
		}
	})

	t.Run("ProjectDistinct", func(t *testing.T) {
		iterator := &projectDistinctTableIterator{
			closeErr: permanentErr,
			distinct: distinctTableIterator{
				resourceReleaseErr: transientErr,
				resourceReservation: &retainedByteReservation{},
			},
		}
		got := tableIteratorNestedStatsCloseError(iterator)
		if !errors.Is(got, permanentErr) {
			t.Fatalf("nested Close diagnostic=%v, want permanent error %v", got, permanentErr)
		}
		if errors.Is(got, transientErr) {
			t.Fatalf("nested Close diagnostic=%v includes retryable resource-release error %v", got, transientErr)
		}
	})
	t.Run("StreamJoin", func(t *testing.T) {
		iterator := &streamJoinIterator{
			closeErr: permanentErr,
			resourceCleanupErr: transientErr,
		}
		got := tableIteratorNestedStatsCloseError(iterator)
		if !errors.Is(got, permanentErr) {
			t.Fatalf("nested Join Close diagnostic=%v, want permanent error %v", got, permanentErr)
		}
		if errors.Is(got, transientErr) {
			t.Fatalf("nested Join Close diagnostic=%v includes retryable resource-release error %v", got, transientErr)
		}
	})
}

func TestJoinDistinctGroupCloseRetriesAllReservationRefunds(t *testing.T) {
	leftOpens, rightOpens, leftCloses, rightCloses := 0, 0, 0, 0
	left, right := joinDistinctGroupPipelineTables(t, &leftOpens, &rightOpens, &leftCloses, &rightCloses)
	joined, err := left.JoinLazy(right, []string{"dept_id"}, []string{"id"}, JoinKindInner)
	if err != nil { t.Fatalf("JoinLazy: %v", err) }
	distinct, err := joined.DistinctLazy()
	if err != nil { t.Fatalf("DistinctLazy: %v", err) }
	grouped, err := distinct.GroupLocalStreaming([]string{"region"}, []TableAggregation{joinGroupCountAggregationWithObserver(func(int64, int64, int64, error) {})})
	if err != nil { t.Fatalf("GroupLocalStreaming: %v", err) }
	iterator, err := grouped.Iterate()
	if err != nil { t.Fatalf("Iterate: %v", err) }

	owner := NewEvaluationContextWithLimits(nil, 1<<20, 1<<20)
	// This is an iterator-owned read: explicit Close below must refund the
	// output row reservation, not leave it detached to a public caller.
	if _, ok, nextErr := invokeTableIteratorNextOwned(iterator, owner); nextErr != nil || !ok {
		t.Fatalf("first Next=(ok=%t, err=%v), want first grouped row", ok, nextErr)
	}
	retained := owner.BytesConsumed()
	beforeCloseOwners := joinDistinctGroupReservationSnapshot(iterator, owner)
	t.Logf("reservation owners before injected refund failure (bytes=%d): %s", retained, joinDistinctGroupReservationLedger(beforeCloseOwners))
	if retained <= 0 { t.Fatal("pipeline retained no budget before injected refund failure") }
	if leftOpens != 1 || rightOpens != 1 {
		t.Fatalf("source opens=(%d,%d), want one each", leftOpens, rightOpens)
	}

	// Simulate a corrupted aggregate ledger. Reservation tokens must retain
	// their original owners and byte counts when releaseBytes rejects refund.
	if !owner.releaseBytes(owner.BytesConsumed()) {
		t.Fatal("failed to inject owner ledger deficit")
	}
	releasePhase := "first-close-with-empty-ledger"
	type phasedReleaseObservation struct {
		phase string
		observation retainedByteReservationReleaseObservation
		ownerAfter int64
	}
	var releaseTrace []phasedReleaseObservation
	restoreReleaseObserver := setRetainedByteReservationReleaseObserver(func(observation retainedByteReservationReleaseObservation) {
		releaseTrace = append(releaseTrace, phasedReleaseObservation{
			phase: releasePhase, observation: observation, ownerAfter: owner.BytesConsumed(),
		})
	})
	defer restoreReleaseObserver()
	firstCloseErr := iterator.Close()
	if firstCloseErr == nil {
		t.Fatal("first Close unexpectedly succeeded with all retained ledger entries removed")
	}
	t.Logf("after injected refund failure: owner bytes=%d; %s", owner.BytesConsumed(), joinDistinctGroupReservationLedger(joinDistinctGroupReservationSnapshot(iterator, owner)))
	logJoinDistinctGroupCloseDiagnostics(t, "after first close", iterator)
	if root, ok := iterator.(*validatingTableIterator); ok {
		if group, ok := root.inner.(*localGroupStreamingIterator); ok && hasTableIteratorCloseAttempted(group.inner) {
			t.Error("completed explicit Close left an in-progress descendant Close marker")
		}
	}
	if leftCloses != 1 || rightCloses != 1 {
		t.Fatalf("leaf closes after first Close=(%d,%d), want one each", leftCloses, rightCloses)
	}

	// Restore precisely the missing aggregate charge; retry should consume
	// the still-live reservation tokens and leave the ledger at zero.
	if err := owner.consumeBytes(retained); err != nil {
		t.Fatalf("restore owner ledger: %v", err)
	}
	t.Logf("after ledger restoration before retry: owner bytes=%d; %s", owner.BytesConsumed(), joinDistinctGroupReservationLedger(joinDistinctGroupReservationSnapshot(iterator, owner)))
	releasePhase = "restored-ledger-retry"
	t.Logf("begin retry token ledger=%d", owner.BytesConsumed())
	retryCloseErr := iterator.Close()
	logJoinDistinctGroupCloseDiagnostics(t, "after restored-ledger retry", iterator)
	if root, ok := iterator.(*validatingTableIterator); ok {
		if group, ok := root.inner.(*localGroupStreamingIterator); ok && group.descendantNextCloseHandoffPublished {
			t.Error("explicit Close retry republished a descendant Next-close handoff")
		}
	}
	var firstAttemptFailed = make(map[*retainedByteReservation]struct{})
	var retryAttemptSeen = make(map[*retainedByteReservation]struct{})
	var retryBytesReleased int64
	var retryBalance int64 = retained
	for _, event := range releaseTrace {
		observation := event.observation
		t.Logf("reservation Release phase=%s token=%p owner=%p bytes=%d balance=%d->%d err=%v owner-now=%d",
			event.phase, observation.reservation, observation.context, observation.bytes,
			observation.before, observation.after, observation.err, event.ownerAfter)
		switch event.phase {
		case "first-close-with-empty-ledger":
			if observation.err != nil {
				firstAttemptFailed[observation.reservation] = struct{}{}
			}
		case "restored-ledger-retry":
			if _, duplicate := retryAttemptSeen[observation.reservation]; duplicate {
				t.Errorf("retry released reservation token %p more than once", observation.reservation)
			}
			retryAttemptSeen[observation.reservation] = struct{}{}
			if observation.err != nil {
				t.Errorf("retry release token %p (%d bytes) failed at balance %d: %v",
					observation.reservation, observation.bytes, observation.before, observation.err)
			} else {
				retryBytesReleased += observation.bytes
			}
			if observation.before != retryBalance || observation.after != retryBalance-observation.bytes {
				t.Errorf("retry release token %p (%d bytes) balance=%d->%d, want %d->%d",
					observation.reservation, observation.bytes, observation.before, observation.after,
					retryBalance, retryBalance-observation.bytes)
			}
			retryBalance = observation.after
		}
	}
	for token := range firstAttemptFailed {
		if _, ok := retryAttemptSeen[token]; !ok {
			t.Errorf("reservation token %p failed first Close but was not retried", token)
		}
	}
	if retryBytesReleased != retained || retryBalance != 0 {
		t.Errorf("retry refunded %d bytes and ended at balance %d, want %d bytes and zero balance",
			retryBytesReleased, retryBalance, retained)
	}
	if retryCloseErr != nil {
		t.Fatalf("Close after ledger restoration: %v", retryCloseErr)
	}
	if got := owner.BytesConsumed(); got != 0 {
		t.Logf("remaining reservation owners after successful retry: %v", joinDistinctGroupReservationSnapshot(iterator, owner))
		t.Fatalf("owner bytes after successful cleanup retry=%d, want 0; before-Close ledger=%s; before-Close owners=%v; remaining reservation owners=%v", got, joinDistinctGroupReservationLedger(beforeCloseOwners), beforeCloseOwners, joinDistinctGroupReservationSnapshot(iterator, owner))
	}
	if leftCloses != 1 || rightCloses != 1 {
		t.Fatalf("leaf closes after retry=(%d,%d), want still one each", leftCloses, rightCloses)
	}
	if leftOpens != 1 || rightOpens != 1 {
		t.Fatalf("leaf opens after retry=(%d,%d), want still one each", leftOpens, rightOpens)
	}
}



// logJoinDistinctGroupCloseDiagnostics traces attempt-local and permanent Close
// fields through the existing Join -> Distinct -> streaming Group test chain.
func logJoinDistinctGroupCloseDiagnostics(t *testing.T, label string, iterator TableRowIterator) {
	t.Helper()
	var visit func(string, TableRowIterator)
	visit = func(path string, current TableRowIterator) {
		switch it := current.(type) {
		case *validatingTableIterator:
			completed := tableIteratorCompletedCloseDiagnostic(it)
			attempt := tableIteratorPendingCloseAttemptDiagnostic(it)
			t.Logf("%s %s validating: close=%T@%p pending-child=%T@%p completed=%T@%p attempt=%T@%p closed-result=%T@%p terminal=%T@%p index-release=%v row-release=%v",
				label, path, it.closeErr, it.closeErr, it.pendingChildErr, it.pendingChildErr, completed, completed, attempt, attempt, it.closedResultErr, it.closedResultErr, it.terminalErr, it.terminalErr, it.indexReleaseErr, it.pendingRowReleaseErr)
			t.Logf("%s %s validating state: closed=%t skipChildCloseOnce=%t closeAttemptedFromNext=%t fusedCloseHandoffPublished=%t innerNil=%t indexBytes=%d publishedRowBytes=%d pendingRowBytes=%d", label, path, it.closed, it.skipChildCloseOnce, it.closeAttemptedFromNext, it.fusedCloseHandoffPublished, it.inner == nil, it.indexReservation.Bytes(), it.publishedRowReservation.Bytes(), it.pendingRowReservation.Bytes())
			visit(path+".inner", it.inner)
		case *localGroupStreamingIterator:
			completed := tableIteratorCompletedCloseDiagnostic(it)
			attempt := tableIteratorPendingCloseAttemptDiagnostic(it)
			t.Logf("%s %s group: close=%T@%p completed-child=%T@%p pending-child=%T@%p pending-handoff=%T@%p completed=%T@%p attempt=%T@%p closed-result=%T@%p terminal=%T@%p reservation-release=%v reservation-history=%v",
				label, path, it.closeErr, it.closeErr, it.completedChildCloseErr, it.completedChildCloseErr, it.pendingChildErr, it.pendingChildErr, it.pendingCloseHandoffErr, it.pendingCloseHandoffErr, completed, completed, attempt, attempt, it.closedResultErr, it.closedResultErr, it.terminalErr, it.terminalErr, it.reservationReleaseErr, it.reservationReleaseHistoryErr)
			t.Logf("%s %s group state: closed=%t closeCallFromNext=%t closeAttemptedFromNext=%t descendantHandoff=%t candidateSourceRowPending=%t retainedReservationBytes=%d innerNil=%t", label, path, it.closed, it.closeCallFromNext, it.closeAttemptedFromNext, it.descendantNextCloseHandoffPublished, it.candidateSourceRowPendingRelease, it.retainedReservation.Bytes(), it.inner == nil)
			visit(path+".inner", it.inner)
		case *filterTableIterator:
			t.Logf("%s %s filter: close=%v pending-child=%v closed-result=%v terminal=%v", label, path, it.closeErr, it.pendingChildErr, it.closedResultErr, it.terminalErr)
			visit(path+".inner", it.inner)
		case *fusedFilterTableIterator:
			t.Logf("%s %s fused-filter: close=%v pending-child=%v closed-result=%v terminal=%v", label, path, it.closeErr, it.pendingChildErr, it.closedResultErr, it.terminalErr)
			visit(path+".inner", it.inner)
		case *distinctTableIterator:
			completed := tableIteratorCompletedCloseDiagnostic(it)
			attempt := tableIteratorPendingCloseAttemptDiagnostic(it)
			t.Logf("%s %s distinct: close=%T@%p pending-child=%T@%p completed=%T@%p attempt=%T@%p closed-result=%T@%p terminal=%T@%p resource-release=%v",
				label, path, it.closeErr, it.closeErr, it.pendingChildErr, it.pendingChildErr, completed, completed, attempt, attempt, it.closedResultErr, it.closedResultErr, it.terminalErr, it.terminalErr, it.resourceReleaseErr)
			t.Logf("%s %s distinct state: closed=%t skipChildCloseOnce=%t innerNil=%t reservationBytes=%d", label, path, it.closed, it.skipChildCloseOnce, it.inner == nil, it.resourceReservation.Bytes())
			visit(path+".inner", it.inner)
		case *streamJoinIterator:
			completed := tableIteratorCompletedCloseDiagnostic(it)
			attempt := tableIteratorPendingCloseAttemptDiagnostic(it)
			t.Logf("%s %s join: close=%T@%p pending-child=%T@%p completed=%T@%p attempt=%T@%p close-cleanup=%v resource-cleanup=%v closed-result=%T@%p terminal=%T@%p",
				label, path, it.closeErr, it.closeErr, it.pendingChildErr, it.pendingChildErr, completed, completed, attempt, attempt, it.closeCleanupErr, it.resourceCleanupErr, it.closedResultErr, it.closedResultErr, it.terminalErr, it.terminalErr)
			t.Logf("%s %s join state: closed=%t leftNil=%t leftCloseComplete=%t leftRowOwned=%t buildBytes=%d indexBytes=%d outputBytes=%d", label, path, it.closed, it.left == nil, it.leftCloseComplete, it.leftRowOwned, it.materializedRightReservation.Bytes(), it.indexReservation.Bytes(), it.outputReservation.Bytes())
			visit(path+".left", it.left)
		case *deferredTableIterator:
			visit(path+".deferred", it.inner)
		}
	}
	visit("root", iterator)
}

// P10-1989 combines independent failure domains: a leaf Close error and
// retained-budget refund failures. Cleanup must report both, attempt every
// owner, and allow the still-live reservation tokens to be refunded later.
func TestJoinDistinctGroupCloseJoinsLeafErrorWithRefundFailures(t *testing.T) {
	source := &p10801CloseErrorSource{rows: []Value{
		mustRecord(t, RecordField{Name: "dept_id", Value: NumberFromInt64(1)}, RecordField{Name: "amount", Value: NumberFromInt64(10)}),
		mustRecord(t, RecordField{Name: "dept_id", Value: NumberFromInt64(2)}, RecordField{Name: "amount", Value: NumberFromInt64(20)}),
	}}
	left, err := NewLazyTable([]TableColumn{{Name: "dept_id"}, {Name: "amount"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil { t.Fatalf("NewLazyTable: %v", err) }
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}, RecordField{Name: "region", Value: TextValue("North")}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)}, RecordField{Name: "region", Value: TextValue("South")}),
	})
	if err != nil { t.Fatalf("TableFromRecords: %v", err) }
	joined, err := left.JoinLazy(right, []string{"dept_id"}, []string{"key"}, JoinKindInner)
	if err != nil { t.Fatalf("JoinLazy: %v", err) }
	distinct, err := joined.DistinctLazy()
	if err != nil { t.Fatalf("DistinctLazy: %v", err) }
	grouped, err := distinct.GroupLocalStreaming([]string{"region"}, []TableAggregation{joinGroupCountAggregationWithObserver(func(before, after int64, count int64, countErr error) {
		t.Logf("nested CountRows budget: before=%d after=%d delta=%d rows=%d err=%v", before, after, after-before, count, countErr)
	})})
	if err != nil { t.Fatalf("GroupLocalStreaming: %v", err) }
	iterator, err := grouped.Iterate()
	if err != nil { t.Fatalf("Iterate: %v", err) }

	owner := NewEvaluationContextWithLimits(nil, 1<<20, 1<<20)
	// This is an iterator-owned read: explicit Close below must refund the
	// output row reservation, not leave it detached to a public caller.
	if _, ok, nextErr := invokeTableIteratorNextOwned(iterator, owner); nextErr != nil || !ok {
		t.Fatalf("first Next=(%t,%v), want first grouped row", ok, nextErr)
	}
	retained := owner.BytesConsumed()
	beforeCloseOwners := joinDistinctGroupReservationSnapshot(iterator, owner)
	t.Logf("reservation owners before injected refund failure: bytes=%d, owners=%d, ledger=%s", retained, len(beforeCloseOwners), joinDistinctGroupReservationLedger(beforeCloseOwners))
	if retained <= 0 { t.Fatal("pipeline retained no budget before cleanup") }

	// Remove the aggregate balance without modifying any reservation token.
	if !owner.releaseBytes(retained) { t.Fatal("failed to inject owner ledger deficit") }
	firstCloseErr := iterator.Close()
	if !errors.Is(firstCloseErr, errP10801SourceClose) {
		t.Fatalf("first Close error=%v, want leaf source close diagnostic", firstCloseErr)
	}
	if firstCloseErr.Error() == errP10801SourceClose.Error() {
		t.Fatalf("first Close reported only the source error, lost independent refund failures: %v", firstCloseErr)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls after first attempt=%d, want exactly one", source.closeCalls)
	}
	t.Logf("first Close completed: source-close-calls=%d owner-bytes=%d err=%v", source.closeCalls, owner.BytesConsumed(), firstCloseErr)
	logJoinDistinctGroupCloseDiagnostics(t, "after first Close", iterator)
	completedCloseErr := tableIteratorCompletedCloseDiagnostic(iterator)
	pendingCloseAttemptErr := tableIteratorPendingCloseAttemptDiagnostic(iterator)
	if !errors.Is(completedCloseErr, errP10801SourceClose) {
		t.Fatalf("completed Close history=%v, want durable leaf source Close diagnostic", completedCloseErr)
	}
	if errors.Is(pendingCloseAttemptErr, errP10801SourceClose) {
		t.Fatalf("pending Close attempt=%v, unexpectedly contains completed leaf source Close diagnostic", pendingCloseAttemptErr)
	}
	if pendingCloseAttemptErr == nil {
		t.Fatal("pending Close attempt is nil, want retryable reservation refund failures")
	}

	// Restore the aggregate ledger. The source is already closed, but every
	// failed reservation must remain reachable and be refunded by Close retry.
	if err := owner.consumeBytes(retained); err != nil { t.Fatalf("restore owner ledger: %v", err) }
	retryErr := iterator.Close()
	t.Logf("Close retry completed: leaf-error-preserved=%t owner-bytes=%d source-close-calls=%d err=%v", errors.Is(retryErr, errP10801SourceClose), owner.BytesConsumed(), source.closeCalls, retryErr)
	logJoinDistinctGroupCloseDiagnostics(t, "after Close retry", iterator)
	if owner.BytesConsumed() != 0 { t.Logf("Close state after retry: %v", joinDistinctGroupReservationSnapshot(iterator, owner)) }
	if !errors.Is(retryErr, errP10801SourceClose) {
		t.Fatalf("Close retry error=%v, want stable leaf diagnostic", retryErr)
	}
	if owner.BytesConsumed() != 0 {
		t.Logf("remaining reservation owners after leaf-error retry: %v", joinDistinctGroupReservationSnapshot(iterator, owner))
		t.Fatalf("owner bytes after cleanup retry=%d, want 0; before-Close ledger=%s; before-Close owners=%v; remaining reservation owners=%v", owner.BytesConsumed(), joinDistinctGroupReservationLedger(beforeCloseOwners), beforeCloseOwners, joinDistinctGroupReservationSnapshot(iterator, owner))
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls after retry=%d, want still one", source.closeCalls)
	}
	if _, ok, nextErr := iterator.Next(NewEvaluationContext()); ok || !errors.Is(nextErr, errP10801SourceClose) {
		t.Fatalf("Next after terminal cleanup=(%t,%v), want cached source close diagnostic", ok, nextErr)
	}
}
