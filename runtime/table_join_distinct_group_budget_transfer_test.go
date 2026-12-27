package runtime

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)



func reservationBytes(token *retainedByteReservation) int64 {
	if token == nil { return 0 }
	return token.Bytes()
}

// logJoinDistinctGroupReservations records the concrete token owners in the
// composed pipeline. Keep this probe in the existing Join/Distinct/Group test
// file so a failed handoff identifies the iterator boundary and owner context.
func logJoinDistinctGroupReservations(t *testing.T, label string, iterator TableRowIterator, contexts ...*EvaluationContext) (int64, int64, int64) {
	t.Helper()
	ownerName := func(owner *EvaluationContext) string {
		for i, context := range contexts {
			if owner == context {
				return fmt.Sprintf("context[%d]", i)
			}
		}
		return "other"
	}
	// The retry regression emits a compact observer trace after its final Close.
	// Suppress the ownership-tree dump for that case so the decisive trace is not
	// truncated by test-output collectors; other callers retain verbose logging.
	verbose := !strings.HasPrefix(label, "leaf-retry-")
	seenTokens := make(map[*retainedByteReservation]string)
	logToken := func(path string, token *retainedByteReservation) {
		if token == nil || token.Bytes() == 0 {
			return
		}
		if _, exists := seenTokens[token]; !exists {
			seenTokens[token] = path
		}
		if verbose {
			t.Logf("%s %s: token=%p bytes=%d owner=%s(%p)", label, path, token, token.Bytes(), ownerName(token.Context()), token.Context())
		}
	}
	var visit func(string, TableRowIterator)
	visit = func(path string, current TableRowIterator) {
		switch it := current.(type) {
		case *validatingTableIterator:
			childPending := false
			if probe, ok := it.inner.(interface{ tableIteratorCleanupPending() bool }); ok {
				childPending = probe.tableIteratorCleanupPending()
			}
			if verbose {
				t.Logf("%s validator state: closed=%t child=%T child-pending=%t pending-row=%t normalized=%t index=%d pending=%d published=%d returned=%d",
					path, it.closed, it.inner, childPending, it.hasPendingRow, it.pendingRowNormalized,
					reservationBytes(it.indexReservation), reservationBytes(it.pendingRowReservation),
					reservationBytes(it.publishedRowReservation), reservationBytes(it.returnedRowReservation))
			}
			logToken(path+".index", it.indexReservation)
			logToken(path+".pending-row", it.pendingRowReservation)
			logToken(path+".published-row", it.publishedRowReservation)
			logToken(path+".returned-row", it.returnedRowReservation)
			visit(path+".inner", it.inner)
		case *localGroupStreamingIterator:
			logToken(path+".group-retained", it.retainedReservation)
			if it.candidateEquality != nil {
				logToken(path+".group-equality", it.candidateEquality.pendingReservation)
			}
			visit(path+".inner", it.inner)
		case *distinctTableIterator:
			logToken(path+".distinct-index", it.resourceReservation)
			for i, token := range it.callbackArgumentReservations {
				logToken(fmt.Sprintf("%s.distinct-callback[%d]", path, i), token)
			}
			if it.pendingEquality != nil {
				logToken(path+".distinct-equality", it.pendingEquality.pendingReservation)
			}
			visit(path+".inner", it.inner)
		case *streamJoinIterator:
			leftPending := false
			if probe, ok := it.left.(interface{ tableIteratorCleanupPending() bool }); ok {
				leftPending = probe.tableIteratorCleanupPending()
			}
			if verbose {
				t.Logf("%s Join state: closed=%t left=%T left-pending=%t left-row-owned=%t pending-child=%v cleanup-pending=%t",
					path, it.closed, it.left, leftPending, it.leftRowOwned, it.pendingChildErr, it.tableIteratorCleanupPending())
			}
			logToken(path+".join-build", it.materializedRightReservation)
			logToken(path+".join-index", it.indexReservation)
			logToken(path+".join-match", it.matchTrackingReservation)
			logToken(path+".join-fallback", it.fallbackLeftKeyValuesReservation)
			logToken(path+".join-output", it.outputReservation)
			logToken(path+".join-published-output", it.publishedOutputReservation)
			logToken(path+".join-returned-output", it.returnedOutputReservation)
			if it.pendingEquality != nil {
				logToken(path+".join-equality", it.pendingEquality.pendingReservation)
			}
			visit(path+".left", it.left)
		case *deferredTableIterator:
			visit(path+".deferred", it.inner)
		}
	}
	visit("root", iterator)

	// Compare the aggregate owner balance with the exact reservation tokens
	// still reachable from the iterator tree. Equal-sized tokens at different
	// pipeline layers must not be conflated when diagnosing a residual balance.
	var retainedTotal int64
	var balanceTotal int64
	var reachableTotal int64
	var untrackedTotal int64
	var ownerTotals = make(map[*EvaluationContext]int64)
	for token := range seenTokens {
		bytes := token.Bytes()
		retainedTotal += bytes
		if context := token.Context(); context != nil {
			ownerTotals[context] += bytes
		}
	}
	for i, context := range contexts {
		if context == nil {
			continue
		}
		balance := context.BytesConsumed()
		reachable := ownerTotals[context]
		untracked := balance - reachable
		balanceTotal += balance
		untrackedTotal += untracked
		if verbose {
			t.Logf("%s reservation summary: context[%d]=%p balance=%d reachable-token-bytes=%d untracked-balance=%d",
				label, i, context, balance, reachable, untracked)
		}
	}
	reachableTotal = retainedTotal
	if verbose {
		t.Logf("%s reservation summary: balance-total=%d reachable-token-total=%d untracked-balance-total=%d unique-tokens=%d",
			label, balanceTotal, reachableTotal, untrackedTotal, len(seenTokens))
	}
	return balanceTotal, reachableTotal, untrackedTotal
}

// P8-178 verifies budget ownership when Join, Distinct, and streaming Group
// retain resources across Next calls that use different EvaluationContexts.
func TestJoinDistinctGroupTransfersRetainedBudgetTransactionally(t *testing.T) {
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
	grouped, err := distinct.GroupLocalStreaming([]string{"region"}, []TableAggregation{joinGroupCountAggregation()})
	if err != nil {
		t.Fatalf("GroupLocalStreaming: %v", err)
	}

	iterator, err := grouped.Iterate()
	if err != nil {
		t.Fatalf("Iterate: %v", err)
	}
	defer iterator.Close()

	firstContext := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	first, ok, err := invokeTableIteratorNextOwned(iterator, firstContext)
	if err != nil || !ok {
		t.Fatalf("first Next: ok=%t err=%v", ok, err)
	}
	region, found := first.Field("region")
	count, foundCount := first.Field("rowCount")
	if !found || !foundCount || region.String() != `"North"` || count.String() != "1" {
		t.Fatalf("first group: region=%v found=%t rowCount=%v found=%t, want North/1",
			region, found, count, foundCount)
	}
	firstCharge := firstContext.BytesConsumed()
	logJoinDistinctGroupReservations(t, "after-first", iterator, firstContext, nil, nil, nil)
	if firstCharge == 0 {
		t.Fatal("first EvaluationContext retained no Join/Distinct/Group budget")
	}
	// This test validates iterator-owned cleanup, not caller-retained public
	// output memory. Return the first published row before attempting handoff.
	// Releasing an owned row also releases the validator's transient schema
	// lookup cache. Capture that cache before release, then assert its token is
	// detached rather than incorrectly requiring it to remain retained.
	rootValidator, ok := iterator.(*validatingTableIterator)
	if !ok || rootValidator.indexReservation == nil {
		t.Fatalf("root iterator=%T has no schema-index reservation before row release", iterator)
	}
	rootIndexBytes := rootValidator.indexReservation.Bytes()
	if rootIndexBytes <= 0 {
		t.Fatalf("root schema-index bytes=%d, want positive reservation before row release", rootIndexBytes)
	}
	if err := releaseOwnedTableIteratorRow(iterator); err != nil {
		t.Fatalf("release first owned group row: %v", err)
	}
	if rootValidator.indexReservation != nil {
		t.Fatalf("root schema-index reservation survived owned-row release: bytes=%d",
			rootValidator.indexReservation.Bytes())
	}
	firstCharge = firstContext.BytesConsumed()
	if firstCharge <= 0 {
		t.Fatal("owned-row release removed all retained pipeline budget")
	}

	// A context too small to accept any retained state must fail atomically
	// for the live pipeline checkpoint. The transient root schema lookup cache
	// was already discarded with the published row and is not part of the
	// retained checkpoint balance.
	tooSmall := NewEvaluationContextWithLimits(nil, 100, 1)
	if _, ok, err := iterator.Next(tooSmall); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("undersized-context Next: ok=%t err=%v, want byte-budget error", ok, err)
	}
	logJoinDistinctGroupReservations(t, "after-failed-handoff", iterator, firstContext, nil, tooSmall, nil)
	if got := firstContext.BytesConsumed(); got != firstCharge {
		t.Fatalf("original context charge after failed transfer=%d, want retained checkpoint unchanged at %d (schema index %d was already released with the published row)",
			got, firstCharge, rootIndexBytes)
	}
	if got := tooSmall.BytesConsumed(); got != 0 {
		t.Fatalf("undersized context retained %d bytes after failed transfer, want 0", got)
	}

	retryContext := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	second, ok, err := invokeTableIteratorNextOwned(iterator, retryContext)
	if err != nil || !ok {
		t.Fatalf("retry with sufficient context: ok=%t err=%v", ok, err)
	}
	region, found = second.Field("region")
	count, foundCount = second.Field("rowCount")
	if !found || !foundCount || region.String() != `"South"` || count.String() != "1" {
		t.Fatalf("second group: region=%v found=%t rowCount=%v found=%t, want South/1",
			region, found, count, foundCount)
	}
	if err := releaseOwnedTableIteratorRow(iterator); err != nil {
		t.Fatalf("release second owned group row: %v", err)
	}

	logJoinDistinctGroupReservations(t, "after-second", iterator, firstContext, retryContext, tooSmall, nil)
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	logJoinDistinctGroupReservations(t, "after-close", iterator, firstContext, retryContext, tooSmall, nil)
	if got := firstContext.BytesConsumed(); got != 0 {
		t.Fatalf("first context retained %d bytes after Close, want 0", got)
	}
	if got := retryContext.BytesConsumed(); got != 0 {
		t.Fatalf("retry context retained %d bytes after Close, want 0", got)
	}
	if got := tooSmall.BytesConsumed(); got != 0 {
		t.Fatalf("undersized context retained %d bytes after Close, want 0", got)
	}
	if leftOpens != 1 || rightOpens != 1 || leftCloses != 1 || rightCloses != 1 {
		t.Fatalf("source lifecycle: opens=(%d,%d) closes=(%d,%d), want one each",
			leftOpens, rightOpens, leftCloses, rightCloses)
	}
}


// P10-1988: after a successful cross-context handoff, a failed refund in the
// receiving context must remain retryable. The outer Close still closes leaf
// iterators once, and a repaired ledger allows the retained state to drain.
func TestJoinDistinctGroupCloseRetriesRefundAfterContextHandoff(t *testing.T) {
	leftOpens, rightOpens, leftCloses, rightCloses := 0, 0, 0, 0
	left, right := joinDistinctGroupPipelineTables(t, &leftOpens, &rightOpens, &leftCloses, &rightCloses)
	joined, err := left.JoinLazy(right, []string{"dept_id"}, []string{"id"}, JoinKindInner)
	if err != nil { t.Fatalf("JoinLazy: %v", err) }
	distinct, err := joined.DistinctLazy()
	if err != nil { t.Fatalf("DistinctLazy: %v", err) }
	grouped, err := distinct.GroupLocalStreaming([]string{"region"}, []TableAggregation{joinGroupCountAggregation()})
	if err != nil { t.Fatalf("GroupLocalStreaming: %v", err) }
	iterator, err := grouped.Iterate()
	if err != nil { t.Fatalf("Iterate: %v", err) }

	origin := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	if _, ok, nextErr := invokeTableIteratorNextOwned(iterator, origin); nextErr != nil || !ok {
		t.Fatalf("first owned Next=(%t,%v), want first group", ok, nextErr)
	}
	originCharge := origin.BytesConsumed()
	logJoinDistinctGroupReservations(t, "origin-first", iterator, origin, nil, nil, nil)
	if originCharge <= 0 { t.Fatal("origin context retained no pipeline budget") }

	receiver := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	// The previous owned output is no longer needed; release it before the
	// next cursor demand so its row charge does not remain caller-owned.
	if err := releaseOwnedTableIteratorRow(iterator); err != nil {
		t.Fatalf("release first owned group row: %v", err)
	}
	if _, ok, nextErr := invokeTableIteratorNextOwned(iterator, receiver); nextErr != nil || !ok {
		t.Fatalf("second owned Next=(%t,%v), want second group after ownership transfer", ok, nextErr)
	}
	receiverCharge := receiver.BytesConsumed()
	logJoinDistinctGroupReservations(t, "receiver-second", iterator, origin, receiver, nil, nil)
	if receiverCharge <= 0 {
		t.Fatal("receiving context retained no budget after cross-context handoff")
	}
	rootValidator, ok := iterator.(*validatingTableIterator)
	if !ok {
		t.Fatalf("root iterator type=%T, want validatingTableIterator", iterator)
	}
	// Releasing the first owned row also releases the root validator's
	// transient schema-index cache. The second Next rebuilds that cache under
	// receiver, so the origin owns no bytes and receiver owns both the new
	// root index and the second published row.
	var rootIndexOwner *EvaluationContext
	if rootValidator.indexReservation != nil {
		rootIndexOwner = rootValidator.indexReservation.Context()
	}
	if rootIndexOwner != receiver {
		t.Fatalf("root cursor index owner=%p, want receiving context %p", rootIndexOwner, receiver)
	}
	if got := origin.BytesConsumed(); got != 0 {
		t.Fatalf("origin context after handoff=%d, want 0 after owned-row cache release", got)
	}
	wantReceiver := reservationBytes(rootValidator.indexReservation) + reservationBytes(rootValidator.publishedRowReservation)
	if got := receiver.BytesConsumed(); got != wantReceiver {
		t.Fatalf("receiver context after handoff=%d, want root index plus published row %d", got, wantReceiver)
	}

	// The receiving context now owns the retained reservations. Simulate a
	// ledger deficit and ensure Close keeps the reservation tokens reachable.
	if !receiver.releaseBytes(receiverCharge) {
		t.Fatal("failed to inject receiver ledger deficit")
	}
	logJoinDistinctGroupReservations(t, "before-injected-close", iterator, origin, receiver, nil, nil)
	firstCloseErr := iterator.Close()
	t.Logf("first Close after injected receiver deficit: err=%v origin-bytes=%d receiver-bytes=%d leaf-closes=(%d,%d)",
		firstCloseErr, origin.BytesConsumed(), receiver.BytesConsumed(), leftCloses, rightCloses)
	if firstCloseErr == nil {
		t.Fatal("Close unexpectedly succeeded with receiver ledger entries missing")
	}
	if leftCloses != 1 || rightCloses != 1 {
		t.Fatalf("leaf Close counts after failed refund=(%d,%d), want 1/1", leftCloses, rightCloses)
	}
	if err := receiver.consumeBytes(receiverCharge); err != nil {
		t.Fatalf("restore receiver ledger: %v", err)
	}
	logJoinDistinctGroupReservations(t, "after-failed-close", iterator, origin, receiver, nil, nil)
	secondCloseErr := iterator.Close()
	t.Logf("Close after receiver ledger repair: err=%v origin-bytes=%d receiver-bytes=%d leaf-closes=(%d,%d)",
		secondCloseErr, origin.BytesConsumed(), receiver.BytesConsumed(), leftCloses, rightCloses)
	if secondCloseErr != nil {
		t.Fatalf("Close after receiver ledger repair: %v", secondCloseErr)
	}
	logJoinDistinctGroupReservations(t, "after-repaired-close", iterator, origin, receiver, nil, nil)
	if got := receiver.BytesConsumed(); got != 0 {
		t.Fatalf("receiver context after cleanup retry=%d, want 0", got)
	}
	if got := origin.BytesConsumed(); got != 0 {
		t.Fatalf("origin context after cleanup retry=%d, want 0", got)
	}
	if leftCloses != 1 || rightCloses != 1 {
		t.Fatalf("leaf Close counts after retry=(%d,%d), want still 1/1", leftCloses, rightCloses)
	}
	// A completed refund retry must be terminal: another Close cannot
	// refund the same retained reservation twice or revisit leaf resources.
	if err := iterator.Close(); err != nil {
		t.Fatalf("repeated Close after successful refund retry: %v", err)
	}
	if got := receiver.BytesConsumed(); got != 0 {
		t.Fatalf("receiver context after repeated Close=%d, want 0", got)
	}
	if got := origin.BytesConsumed(); got != 0 {
		t.Fatalf("origin context after repeated Close=%d, want 0", got)
	}
	if leftCloses != 1 || rightCloses != 1 {
		t.Fatalf("leaf Close counts after repeated Close=(%d,%d), want still 1/1", leftCloses, rightCloses)
	}
	if leftOpens != 1 || rightOpens != 1 {
		t.Fatalf("leaf open counts=(%d,%d), want 1/1", leftOpens, rightOpens)
	}
}


// p10JoinGroupRetrySource makes the leaf Close obligation transient so the
// composed Join -> Distinct -> Group chain must retain it across root retries.
type p10JoinGroupRetrySource struct {
	rows              []Value
	index             int
	closeCalls        int
	failuresRemaining int
	pending           bool
}

func (it *p10JoinGroupRetrySource) Next(*EvaluationContext) (Value, bool, error) {
	if it.index >= len(it.rows) {
		return Value{}, false, nil
	}
	row := it.rows[it.index]
	it.index++
	return row, true, nil
}

func (it *p10JoinGroupRetrySource) Close() error {
	it.closeCalls++
	if it.failuresRemaining > 0 {
		it.failuresRemaining--
		it.pending = true
		return errors.New("Join-Distinct-Group leaf cleanup pending")
	}
	it.pending = false
	return nil
}

func (it *p10JoinGroupRetrySource) tableIteratorCleanupPending() bool {
	return it.pending
}

// P10-2360 combines a transient leaf Close with independent retained-budget
// refund failure after the Join -> Distinct -> streaming Group pipeline has
// retained state. Each retry must advance only the unfinished cleanup owners.
func TestJoinDistinctGroupRetriesLeafCloseAndBudgetRefundIndependently(t *testing.T) {
	source := &p10JoinGroupRetrySource{
		rows: []Value{
			mustRecord(t, RecordField{Name: "dept_id", Value: NumberFromInt64(1)}, RecordField{Name: "amount", Value: NumberFromInt64(10)}),
			mustRecord(t, RecordField{Name: "dept_id", Value: NumberFromInt64(2)}, RecordField{Name: "amount", Value: NumberFromInt64(20)}),
		},
		failuresRemaining: 1,
		pending: true,
	}
	left, err := NewLazyTable([]TableColumn{{Name: "dept_id"}, {Name: "amount"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatalf("NewLazyTable left: %v", err)
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "region", Value: TextValue("North")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "region", Value: TextValue("South")}),
	})
	if err != nil {
		t.Fatalf("TableFromRecords right: %v", err)
	}
	joined, err := left.JoinLazy(right, []string{"dept_id"}, []string{"id"}, JoinKindInner)
	if err != nil {
		t.Fatalf("JoinLazy: %v", err)
	}
	distinct, err := joined.DistinctLazy()
	if err != nil {
		t.Fatalf("DistinctLazy: %v", err)
	}
	grouped, err := distinct.GroupLocalStreaming([]string{"region"}, []TableAggregation{joinGroupCountAggregation()})
	if err != nil {
		t.Fatalf("GroupLocalStreaming: %v", err)
	}
	iterator, err := grouped.Iterate()
	if err != nil {
		t.Fatalf("Iterate: %v", err)
	}

	owner := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	// Keep the emitted group row iterator-owned: this regression asserts
	// that Close refunds the complete pipeline reservation set. Public Next
	// transfers the normalized output-row charge to the caller instead.
	first, ok, nextErr := invokeTableIteratorNextOwned(iterator, owner)
	if nextErr != nil || !ok {
		t.Fatalf("first owned Next=(%t,%v), want first group", ok, nextErr)
	}
	region, found := first.Field("region")
	if !found || region.String() != `"North"` {
		t.Fatalf("first group region=%v found=%t, want North", region, found)
	}
	retained := owner.BytesConsumed()
	logJoinDistinctGroupReservations(t, "leaf-retry-before-close", iterator, owner, nil, nil, nil)
	if retained <= 0 {
		t.Fatal("pipeline retained no budget before Close")
	}
	if source.closeCalls != 0 {
		t.Fatalf("leaf Close calls before root Close=%d, want 0", source.closeCalls)
	}

	// Force every retained reservation refund to fail while the leaf Close
	// independently reports a retryable error.
	if !owner.releaseBytes(retained) {
		t.Fatal("failed to inject aggregate ledger deficit")
	}
	firstCloseErr := iterator.Close()
	if firstCloseErr == nil ||
		!strings.Contains(firstCloseErr.Error(), "Join-Distinct-Group leaf cleanup pending") ||
		!errors.Is(firstCloseErr, ErrTableRetainedResourceCleanup) {
		t.Fatalf("first Close=%v, want both leaf and retained-resource failures", firstCloseErr)
	}
	if source.closeCalls != 1 {
		t.Fatalf("leaf Close calls after first attempt=%d, want 1", source.closeCalls)
	}

	// The leaf can now finish, but the reservation owner must remain reachable
	// until the aggregate ledger is repaired.
	logJoinDistinctGroupReservations(t, "leaf-retry-after-first-close", iterator, owner, nil, nil, nil)
	secondCloseErr := iterator.Close()
	if secondCloseErr == nil || !errors.Is(secondCloseErr, ErrTableRetainedResourceCleanup) ||
		strings.Contains(secondCloseErr.Error(), "Join-Distinct-Group leaf cleanup pending") {
		t.Fatalf("second Close=%v, want only the remaining refund failure", secondCloseErr)
	}
	if source.closeCalls != 2 {
		t.Fatalf("leaf Close calls after second attempt=%d, want exactly 2", source.closeCalls)
	}

	if err := owner.consumeBytes(retained); err != nil {
		t.Fatalf("restore aggregate ledger: %v", err)
	}
	logJoinDistinctGroupReservations(t, "leaf-retry-after-second-close", iterator, owner, nil, nil, nil)
	// Record the exact token-release order and context balance during recovery.
	// The ownership-tree snapshot above proves which tokens remain reachable;
	// this observer distinguishes an unexpected duplicate release from a
	// release attempted against an unexpectedly depleted aggregate balance.
	var releaseObservations []retainedByteReservationReleaseObservation
	restoreReleaseObserver := setRetainedByteReservationReleaseObserver(func(observation retainedByteReservationReleaseObservation) {
		releaseObservations = append(releaseObservations, observation)
		t.Logf("recovery token release: token=%p context=%p bytes=%d before=%d after=%d err=%v",
			observation.reservation, observation.context, observation.bytes,
			observation.before, observation.after, observation.err)
	})
	thirdCloseErr := func() error {
		defer restoreReleaseObserver()
		return iterator.Close()
	}()
	releaseSummary := make([]string, len(releaseObservations))
	for i, observation := range releaseObservations {
		releaseSummary[i] = fmt.Sprintf("%d:%p/%p bytes=%d balance=%d->%d err=%v",
			i, observation.reservation, observation.context, observation.bytes,
			observation.before, observation.after, observation.err)
	}
	// Keep the complete recovery outcome in one compact line so the decisive
	// evidence survives CI/log collectors that truncate verbose ownership dumps.
	t.Logf("recovery summary: closeErr=%v observations=%d ownerBalance=%d releases=[%s]",
		thirdCloseErr, len(releaseObservations), owner.BytesConsumed(), strings.Join(releaseSummary, "; "))
	if thirdCloseErr != nil {
		t.Fatalf("third Close after ledger repair=%v; recovery observations=%d ownerBalance=%d releases=[%s]", thirdCloseErr, len(releaseObservations), owner.BytesConsumed(), strings.Join(releaseSummary, "; "))
	}
	// The observer is installed only for the recovery Close. The preceding
	// Close attempts could not refund the root validator's 112-byte published-row
	// and 128-byte schema-index tokens while the aggregate ledger was depleted;
	// those tokens remain attached and are included in this full recovery trace.
	wantReleaseBytes := []int64{112, 128, 48, 112, 128, 176, 264, 298}
	if len(releaseObservations) != len(wantReleaseBytes) {
		t.Fatalf("recovery release observations=%d, want %d (%v); ownerBalance=%d releases=[%s]", len(releaseObservations), len(wantReleaseBytes), wantReleaseBytes, owner.BytesConsumed(), strings.Join(releaseSummary, "; "))
	}
	for i, wantBytes := range wantReleaseBytes {
		observation := releaseObservations[i]
		if observation.bytes != wantBytes || observation.err != nil || observation.context != owner {
			t.Errorf("recovery release[%d]=token:%p bytes:%d context:%p balance:%d->%d err:%v, want bytes:%d context:%p err:nil; all releases=[%s]",
				i, observation.reservation, observation.bytes, observation.context, observation.before, observation.after, observation.err, wantBytes, owner, strings.Join(releaseSummary, "; "))
		}
	}
	balance, reachable, untracked := logJoinDistinctGroupReservations(t, "leaf-retry-after-recovery", iterator, owner, nil, nil, nil)
	if balance != 0 {
		t.Fatalf("owner bytes after recovery=%d, want 0 (reachable reservation bytes=%d, untracked balance=%d)",
			balance, reachable, untracked)
	}
	if source.closeCalls != 2 {
		t.Fatalf("leaf Close calls after recovery=%d, want still 2", source.closeCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("fourth Close=%v, want idempotent success", err)
	}
	if source.closeCalls != 2 || owner.BytesConsumed() != 0 {
		t.Fatalf("idempotent Close replayed cleanup: leaf closes=%d bytes=%d", source.closeCalls, owner.BytesConsumed())
	}
}


// p10JoinGroupProbePanicSource models a leaf whose cleanup-state probe panics
// once after a failed Close. The panic must conservatively retain the leaf so
// the composed pipeline can retry it and cache the final diagnostic.
type p10JoinGroupProbePanicSource struct {
	rows        []Value
	index       int
	closeCalls  int
	probeCalls  int
	probePanicked bool
	closeError  error
	retryError  error
}

func (it *p10JoinGroupProbePanicSource) Next(*EvaluationContext) (Value, bool, error) {
	if it.index >= len(it.rows) {
		return Value{}, false, nil
	}
	row := it.rows[it.index]
	it.index++
	return row, true, nil
}

func (it *p10JoinGroupProbePanicSource) Close() error {
	it.closeCalls++
	if it.closeCalls == 1 {
		return it.closeError
	}
	return it.retryError
}

func (it *p10JoinGroupProbePanicSource) tableIteratorCleanupPending() bool {
	it.probeCalls++
	// This fixture targets a panic while deciding whether a failed Close
	// retained ownership. Earlier non-Close observations are legitimate and
	// must not consume the one-shot failure before the cleanup boundary.
	if it.closeCalls > 0 && !it.probePanicked {
		it.probePanicked = true
		panic("transient cleanup-state probe panic")
	}
	return false
}


func p10JoinGroupCloseState(iterator TableRowIterator) string {
	if iterator == nil { return "<nil>" }
	switch it := iterator.(type) {
	case *validatingTableIterator:
		return fmt.Sprintf("validating{close=%v pending=%v attempt=%v completed=%v inner=%s}", it.closeErr, it.pendingChildErr, tableIteratorPendingCloseAttemptDiagnostic(it), tableIteratorCompletedCloseDiagnostic(it), p10JoinGroupCloseState(it.inner))
	case *localGroupStreamingIterator:
		return fmt.Sprintf("localGroup{close=%v pending=%v attempt=%v completed=%v inner=%s}", it.closeErr, it.pendingChildErr, tableIteratorPendingCloseAttemptDiagnostic(it), tableIteratorCompletedCloseDiagnostic(it), p10JoinGroupCloseState(it.inner))
	case *streamJoinIterator:
		return fmt.Sprintf("join{close=%v cleanup=%v pending=%v attempt=%v completed=%v left=%s}", it.closeErr, it.closeCleanupErr, it.pendingChildErr, tableIteratorPendingCloseAttemptDiagnostic(it), tableIteratorCompletedCloseDiagnostic(it), p10JoinGroupCloseState(it.left))
	case *filterThenProjectDistinctTableIterator:
		return fmt.Sprintf("fusedDistinct{close=%v distinctClose=%v pending=%v attempt=%v completed=%v inner=%s}", it.closeErr, it.distinct.closeErr, it.pendingChildErr, tableIteratorPendingCloseAttemptDiagnostic(it), tableIteratorCompletedCloseDiagnostic(it), p10JoinGroupCloseState(it.inner))
	case *filterProjectDistinctTableIterator:
		return fmt.Sprintf("fusedDistinct2{close=%v distinctClose=%v pending=%v attempt=%v completed=%v inner=%s}", it.closeErr, it.distinct.closeErr, it.pendingChildErr, tableIteratorPendingCloseAttemptDiagnostic(it), tableIteratorCompletedCloseDiagnostic(it), p10JoinGroupCloseState(it.inner))
	case *distinctTableIterator:
		return fmt.Sprintf("distinct{close=%v pending=%v release=%v attempt=%v completed=%v inner=%s}", it.closeErr, it.pendingChildErr, it.resourceReleaseErr, tableIteratorPendingCloseAttemptDiagnostic(it), tableIteratorCompletedCloseDiagnostic(it), p10JoinGroupCloseState(it.inner))
	default:
		return fmt.Sprintf("%T", iterator)
	}
}

// P10-2361 verifies that a cleanup-state probe panic in the Join -> Distinct ->
// streaming Group leaf is treated as pending, then resolved by a later Close.
// The completed retry diagnostic remains stable without replaying cleanup.
func TestJoinDistinctGroupRetainsLeafAfterCleanupStateProbePanic(t *testing.T) {
	closeFailure := errors.New("Join-Distinct-Group leaf close failed")
	retryDiagnostic := errors.New("Join-Distinct-Group leaf close completed with diagnostic")
	source := &p10JoinGroupProbePanicSource{
		rows: []Value{
			mustRecord(t, RecordField{Name: "dept_id", Value: NumberFromInt64(1)}, RecordField{Name: "amount", Value: NumberFromInt64(10)}),
			mustRecord(t, RecordField{Name: "dept_id", Value: NumberFromInt64(2)}, RecordField{Name: "amount", Value: NumberFromInt64(20)}),
		},
		closeError: closeFailure,
		retryError: retryDiagnostic,
	}
	left, err := NewLazyTable([]TableColumn{{Name: "dept_id"}, {Name: "amount"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatalf("NewLazyTable left: %v", err)
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "region", Value: TextValue("North")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "region", Value: TextValue("South")}),
	})
	if err != nil {
		t.Fatalf("TableFromRecords right: %v", err)
	}
	joined, err := left.JoinLazy(right, []string{"dept_id"}, []string{"id"}, JoinKindInner)
	if err != nil {
		t.Fatalf("JoinLazy: %v", err)
	}
	distinct, err := joined.DistinctLazy()
	if err != nil {
		t.Fatalf("DistinctLazy: %v", err)
	}
	grouped, err := distinct.GroupLocalStreaming([]string{"region"}, []TableAggregation{joinGroupCountAggregation()})
	if err != nil {
		t.Fatalf("GroupLocalStreaming: %v", err)
	}
	iterator, err := grouped.Iterate()
	if err != nil {
		t.Fatalf("Iterate: %v", err)
	}
	owner := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	// Keep the emitted row iterator-owned because this test asserts that Close
	// refunds the complete pipeline reservation set.
	if _, ok, nextErr := invokeTableIteratorNextOwned(iterator, owner); nextErr != nil || !ok {
		t.Fatalf("first Next=(%t,%v), want first group", ok, nextErr)
	}
	if owner.BytesConsumed() <= 0 {
		t.Fatal("pipeline retained no budget before cleanup")
	}

	firstErr := iterator.Close()
	if !errors.Is(firstErr, closeFailure) ||
		!strings.Contains(firstErr.Error(), "cleanup-state query panicked") {
		t.Fatalf("first Close=%v, want leaf failure and probe panic (source Close=%d probe=%d); ownership state=%s",
			firstErr, source.closeCalls, source.probeCalls, p10JoinGroupCloseState(iterator))
	}
	if source.closeCalls != 1 || source.probeCalls != 1 {
		t.Fatalf("first cleanup calls: Close=%d probe=%d, want 1/1", source.closeCalls, source.probeCalls)
	}

	secondErr := iterator.Close()
	if !errors.Is(secondErr, retryDiagnostic) || errors.Is(secondErr, closeFailure) ||
		errors.Is(secondErr, ErrTableRetainedResourceCleanup) ||
		strings.Contains(secondErr.Error(), "cleanup-state query panicked") {
		t.Fatalf(
			"second Close=%v, want only completed retry diagnostic; ownership state=%s",
			secondErr, p10JoinGroupCloseState(iterator),
		)
	}
	if source.closeCalls != 2 || source.probeCalls != 2 {
		t.Fatalf("recovered cleanup calls: Close=%d probe=%d, want 2/2", source.closeCalls, source.probeCalls)
	}
	if owner.BytesConsumed() != 0 {
		t.Fatalf("owner bytes after recovery=%d, want 0", owner.BytesConsumed())
	}
	if got := secondErr.Error(); got != retryDiagnostic.Error() {
		t.Fatalf("second Close diagnostic=%q, want only %q", got, retryDiagnostic)
	}
	thirdErr := iterator.Close()
	if !errors.Is(thirdErr, retryDiagnostic) || source.closeCalls != 2 || source.probeCalls != 2 {
		t.Fatalf("terminal Close=%v calls=(%d/%d), want cached diagnostic without replay",
			thirdErr, source.closeCalls, source.probeCalls)
	}
}
