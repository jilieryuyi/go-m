package runtime

import (
	"errors"
	"strings"
	"testing"
)

// A Distinct wrapper owns two independent cleanup obligations: its upstream
// iterator and its retained-byte reservation. A failed reservation refund must
// remain retryable without repeating the upstream Close call.
func TestDistinctIteratorCloseJoinsAndRetriesIndependentCleanup(t *testing.T) {
	closeErr := errors.New("upstream close failed")
	for _, test := range []struct {
		name string
		make func(*countingTableIterator, *retainedByteReservation) TableRowIterator
	}{
		{
			name: "distinct",
			make: func(source *countingTableIterator, reservation *retainedByteReservation) TableRowIterator {
				return &distinctTableIterator{inner: source, resourceReservation: reservation}
			},
		},
		{
			name: "project distinct",
			make: func(source *countingTableIterator, reservation *retainedByteReservation) TableRowIterator {
				return &projectDistinctTableIterator{
					inner: source,
					distinct: distinctTableIterator{resourceReservation: reservation},
				}
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := NewEvaluationContext()
			const retainedBytes int64 = 64
			reservation := newRetainedByteReservation(ctx)
			if err := reservation.Reserve(retainedBytes); err != nil {
				t.Fatal(err)
			}
			if !ctx.releaseBytes(retainedBytes) {
				t.Fatal("failed to arrange aggregate-ledger mismatch")
			}

			source := &countingTableIterator{closeErr: closeErr}
			iterator := test.make(source, reservation)
			firstErr := iterator.Close()
			if !errors.Is(firstErr, closeErr) {
				t.Fatalf("first Close error = %v, want upstream close error", firstErr)
			}
			if firstErr == nil || !strings.Contains(firstErr.Error(), "release") {
				t.Fatalf("first Close error = %v, want joined reservation refund error", firstErr)
			}
			if source.closeCalls != 1 {
				t.Fatalf("upstream Close calls = %d, want 1", source.closeCalls)
			}
			if reservation.Bytes() != retainedBytes || reservation.Context() != ctx {
				t.Fatal("failed refund must retain the reservation owner token")
			}

			if err := ctx.consumeBytes(retainedBytes); err != nil {
				t.Fatalf("restore aggregate ledger for retry: %v", err)
			}
			retryErr := iterator.Close()
			if !errors.Is(retryErr, closeErr) {
				t.Fatalf("retry Close error = %v, want persistent upstream close error", retryErr)
			}
			if retryErr != nil && strings.Contains(retryErr.Error(), "retained resource release") {
				t.Fatalf("retry Close still reports a reservation refund failure: %v", retryErr)
			}
			if reservation.Bytes() != 0 || reservation.Context() != nil {
				t.Fatal("successful retry did not release the reservation")
			}
			if source.closeCalls != 1 {
				t.Fatalf("upstream Close calls after retry = %d, want still 1", source.closeCalls)
			}
		})
	}
}


// P10-1959: temporary working-set refunds are independent from upstream
// Close errors. A failed refund remains visible through Next and can be
// retried without replaying the upstream Close call.
func TestWorkingSetIteratorCloseRetriesRefundWithoutCachingItAsCloseError(t *testing.T) {
	builders := []struct {
		name string
		build func(TableRowIterator, *tableWorkingSet) TableRowIterator
	}{
		{
			name: "project-filter",
			build: func(source TableRowIterator, workingSet *tableWorkingSet) TableRowIterator {
				return &projectFilterTableIterator{inner: source, workingSet: workingSet}
			},
		},
		{
			name: "filter-project",
			build: func(source TableRowIterator, workingSet *tableWorkingSet) TableRowIterator {
				return &filterProjectTableIterator{inner: source, workingSet: workingSet}
			},
		},
		{
			name: "transform",
			build: func(source TableRowIterator, workingSet *tableWorkingSet) TableRowIterator {
				return &transformTableIterator{inner: source, label: "test transform", workingSet: workingSet}
			},
		},
	}
	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			ctx := NewEvaluationContext()
			workingSet := newTableWorkingSet(ctx)
			if err := workingSet.Reserve(64); err != nil { t.Fatal(err) }
			if !ctx.releaseBytes(1) { t.Fatal("failed to arrange aggregate-ledger mismatch") }

			source := &countingTableIterator{}
			iterator := builder.build(source, workingSet)
			firstErr := iterator.Close()
			if firstErr == nil || !strings.Contains(firstErr.Error(), "working set close cleanup") {
				t.Fatalf("first Close = %v, want working-set refund failure", firstErr)
			}
			if workingSet.reservation.Bytes() != 64 {
				t.Fatalf("failed refund changed reservation bytes to %d", workingSet.reservation.Bytes())
			}
			if _, ok, nextErr := iterator.Next(NewEvaluationContext()); ok || nextErr == nil {
				t.Fatalf("Next after failed Close = (ok=%t, err=%v), want cleanup error", ok, nextErr)
			}
			if retryErr := iterator.Close(); retryErr == nil {
				t.Fatal("repeated Close with damaged ledger unexpectedly succeeded")
			}
			if source.closeCalls != 1 {
				t.Fatalf("upstream Close calls after failed retries = %d, want 1", source.closeCalls)
			}

			if err := ctx.consumeBytes(1); err != nil { t.Fatal(err) }
			if err := iterator.Close(); err != nil {
				t.Fatalf("Close after ledger repair = %v, want successful refund", err)
			}
			if workingSet.reservation.Bytes() != 0 || workingSet.reservation.Context() != nil {
				t.Fatal("successful retry did not release working-set reservation")
			}
			if source.closeCalls != 1 {
				t.Fatalf("upstream Close calls after retry = %d, want 1", source.closeCalls)
			}
			if _, ok, nextErr := iterator.Next(NewEvaluationContext()); ok || nextErr != nil {
				t.Fatalf("Next after successful cleanup retry = (ok=%t, err=%v), want EOF", ok, nextErr)
			}
		})
	}
}


// P10-1959 also keeps an independent upstream Close failure after the local
// working-set refund has been repaired.
func TestWorkingSetIteratorCloseRetryPreservesUpstreamCloseError(t *testing.T) {
	closeErr := errors.New("upstream close failed")
	builders := []struct {
		name string
		build func(TableRowIterator, *tableWorkingSet) TableRowIterator
	}{
		{"project-filter", func(source TableRowIterator, ws *tableWorkingSet) TableRowIterator {
			return &projectFilterTableIterator{inner: source, workingSet: ws}
		}},
		{"filter-project", func(source TableRowIterator, ws *tableWorkingSet) TableRowIterator {
			return &filterProjectTableIterator{inner: source, workingSet: ws}
		}},
		{"transform", func(source TableRowIterator, ws *tableWorkingSet) TableRowIterator {
			return &transformTableIterator{inner: source, label: "test transform", workingSet: ws}
		}},
	}
	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			ctx := NewEvaluationContext()
			ws := newTableWorkingSet(ctx)
			if err := ws.Reserve(64); err != nil { t.Fatal(err) }
			if !ctx.releaseBytes(1) { t.Fatal("failed to arrange aggregate-ledger mismatch") }
			source := &countingTableIterator{closeErr: closeErr}
			iterator := builder.build(source, ws)
			if err := iterator.Close(); !errors.Is(err, closeErr) || !strings.Contains(err.Error(), "working set close cleanup") {
				t.Fatalf("first Close = %v, want both upstream and refund errors", err)
			}
			if err := ctx.consumeBytes(1); err != nil { t.Fatal(err) }
			if err := iterator.Close(); !errors.Is(err, closeErr) || strings.Contains(err.Error(), "working set close cleanup") {
				t.Fatalf("retry Close = %v, want only persistent upstream error", err)
			}
			if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, closeErr) {
				t.Fatalf("Next after successful refund retry = (ok=%t, err=%v), want upstream close error", ok, err)
			}
			if source.closeCalls != 1 { t.Fatalf("upstream Close calls=%d, want 1", source.closeCalls) }
		})
	}
}


type p1976RetryCloseIterator struct {
	closeCalls int
}

func (*p1976RetryCloseIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *p1976RetryCloseIterator) Close() error {
	it.closeCalls++
	if it.closeCalls == 1 { return errors.New("temporary child cleanup failure") }
	return nil
}

// P10-1976: wrappers must retain a child after failed Close and retry it when
// Close is called again. The original error remains observable, but ownership
// is released once the child confirms cleanup.
func TestIteratorWrappersRetainAndRetryFailedChildClose(t *testing.T) {
	builders := []struct {
		name string
		wrap func(TableRowIterator) TableRowIterator
	}{
		{"filter", func(inner TableRowIterator) TableRowIterator { return &filterTableIterator{inner: inner} }},
		{"fused-filter", func(inner TableRowIterator) TableRowIterator { return &fusedFilterTableIterator{inner: inner} }},
		{"validating", func(inner TableRowIterator) TableRowIterator { return &validatingTableIterator{inner: inner} }},
		{"project-filter", func(inner TableRowIterator) TableRowIterator { return &projectFilterTableIterator{inner: inner} }},
		{"filter-project", func(inner TableRowIterator) TableRowIterator { return &filterProjectTableIterator{inner: inner} }},
		{"transform", func(inner TableRowIterator) TableRowIterator { return &transformTableIterator{inner: inner} }},
	}
	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			child := &p1976RetryCloseIterator{}
			wrapper := builder.wrap(child)
			if err := wrapper.Close(); err == nil || !strings.Contains(err.Error(), "temporary child cleanup failure") {
				t.Fatalf("first Close=%v, want injected child failure", err)
			}
			var retained TableRowIterator
			switch it := wrapper.(type) {
			case *filterTableIterator: retained = it.inner
			case *fusedFilterTableIterator: retained = it.inner
			case *validatingTableIterator: retained = it.inner
			case *projectFilterTableIterator: retained = it.inner
			case *filterProjectTableIterator: retained = it.inner
			case *transformTableIterator: retained = it.inner
			}
			if retained == nil { t.Fatal("wrapper discarded child after failed Close") }
			_ = wrapper.Close()
			if child.closeCalls != 2 { t.Fatalf("child Close calls=%d, want 2", child.closeCalls) }
			switch it := wrapper.(type) {
			case *filterTableIterator: retained = it.inner
			case *fusedFilterTableIterator: retained = it.inner
			case *validatingTableIterator: retained = it.inner
			case *projectFilterTableIterator: retained = it.inner
			case *filterProjectTableIterator: retained = it.inner
			case *transformTableIterator: retained = it.inner
			}
			if retained != nil { t.Fatal("wrapper retained child after successful retry") }
		})
	}
}


// A retry initiated at the outermost wrapper must propagate through every
// layer, not merely retry a directly-owned child.
func TestNestedIteratorWrappersRetryChildCloseFromOutermostLayer(t *testing.T) {
	leaf := &p1976RetryCloseIterator{}
	var chain TableRowIterator = leaf
	chain = &filterTableIterator{inner: chain}
	chain = &transformTableIterator{inner: chain, label: "nested"}
	chain = &validatingTableIterator{inner: chain}
	chain = &fusedFilterTableIterator{inner: chain}
	if err := chain.Close(); err == nil || !strings.Contains(err.Error(), "temporary child cleanup failure") {
		t.Fatalf("first outer Close=%v, want leaf cleanup failure", err)
	}
	if leaf.closeCalls != 1 { t.Fatalf("leaf Close calls after first attempt=%d, want 1", leaf.closeCalls) }
	if err := chain.Close(); err == nil || !strings.Contains(err.Error(), "temporary child cleanup failure") {
		t.Fatalf("retry outer Close=%v, want preserved historical cleanup diagnostic", err)
	}
	if leaf.closeCalls != 2 { t.Fatalf("leaf Close calls after retry=%d, want 2", leaf.closeCalls) }
	if err := chain.Close(); err == nil || !strings.Contains(err.Error(), "temporary child cleanup failure") {
		t.Fatalf("third outer Close=%v, want stable historical diagnostic", err)
	}
	if leaf.closeCalls != 2 { t.Fatalf("leaf Close calls after completed cleanup=%d, want still 2", leaf.closeCalls) }
}


func TestDistinctFamiliesExposeCompletedNestedCleanup(t *testing.T) {
	builders := []struct {
		name string
		build func(TableRowIterator) TableRowIterator
		child func(TableRowIterator) TableRowIterator
	}{
		{"distinct", func(inner TableRowIterator) TableRowIterator {
			return &distinctTableIterator{inner: inner, seen: make(map[string]struct{})}
		}, func(it TableRowIterator) TableRowIterator { return it.(*distinctTableIterator).inner }},
		{"project-distinct", func(inner TableRowIterator) TableRowIterator {
			return &projectDistinctTableIterator{inner: inner, distinct: distinctTableIterator{seen: make(map[string]struct{})}}
		}, func(it TableRowIterator) TableRowIterator { return it.(*projectDistinctTableIterator).inner }},
	}
	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			leaf := &p1976RetryCloseIterator{}
			wrapper := builder.build(leaf)
			if err := wrapper.Close(); err == nil { t.Fatal("first Close unexpectedly succeeded") }
			if builder.child(wrapper) == nil { t.Fatal("failed child Close lost ownership reference") }
			_ = wrapper.Close()
			if leaf.closeCalls != 2 { t.Fatalf("leaf Close calls=%d, want 2", leaf.closeCalls) }
			if builder.child(wrapper) != nil { t.Fatal("completed child cleanup retained reference") }
			state := wrapper.(tableIteratorCleanupState)
			if state.tableIteratorCleanupPending() { t.Fatal("cleanup state still pending after successful retry") }
		})
	}
}


func TestStreamJoinRetainsAndRetriesFailedLeftClose(t *testing.T) {
	left := &p1976RetryCloseIterator{}
	join := &streamJoinIterator{left: left}
	firstErr := join.Close()
	if firstErr == nil || !strings.Contains(firstErr.Error(), "temporary child cleanup failure") {
		t.Fatalf("first Join Close=%v, want injected left cleanup failure", firstErr)
	}
	if join.left == nil { t.Fatal("Join discarded left iterator after failed Close") }
	if !join.tableIteratorCleanupPending() { t.Fatal("Join should report pending child cleanup") }

	secondErr := join.Close()
	if secondErr == nil || !strings.Contains(secondErr.Error(), "temporary child cleanup failure") {
		t.Fatalf("second Join Close=%v, want stable historical diagnostic", secondErr)
	}
	if left.closeCalls != 2 { t.Fatalf("left Close calls=%d, want 2", left.closeCalls) }
	if join.left != nil { t.Fatal("Join retained left iterator after successful retry") }
	if join.tableIteratorCleanupPending() { t.Fatal("Join reports pending cleanup after successful retry") }

	_ = join.Close()
	if left.closeCalls != 2 { t.Fatalf("left Close calls after terminal retry=%d, want 2", left.closeCalls) }
}


// P10-1980: Join owns several independent reservation tokens. A failed
// aggregate-ledger refund must not prevent later tokens from being attempted,
// and each failed token must remain available for a subsequent Close retry.
func TestStreamJoinCloseRetriesMultipleReservationRefundsIndependently(t *testing.T) {
	ctx := NewEvaluationContext()
	const each int64 = 32
	reservations := make([]*retainedByteReservation, 5)
	for i := range reservations {
		reservations[i] = newRetainedByteReservation(ctx)
		if err := reservations[i].Reserve(each); err != nil {
			t.Fatalf("reserve token %d: %v", i, err)
		}
	}
	owners := &streamJoinIterator{
		materializedRightReservation: reservations[0],
		fallbackLeftKeyValuesReservation: reservations[1],
		outputReservation: reservations[2],
		indexReservation: reservations[3],
		matchTrackingReservation: reservations[4],
	}
	total := each * int64(len(reservations))
	if !ctx.releaseBytes(total) {
		t.Fatal("failed to arrange aggregate-ledger mismatch")
	}

	firstErr := owners.Close()
	if firstErr == nil {
		t.Fatal("Close unexpectedly succeeded with a damaged aggregate ledger")
	}
	for i, reservation := range reservations {
		if reservation.Bytes() != each || reservation.Context() != ctx {
			t.Fatalf("reservation %d lost ownership after failed refund: bytes=%d context=%p", i, reservation.Bytes(), reservation.Context())
		}
	}
	if !owners.tableIteratorCleanupPending() {
		t.Fatal("Join reports no pending cleanup while reservation tokens remain")
	}

	if err := ctx.consumeBytes(total); err != nil {
		t.Fatalf("restore aggregate ledger for retry: %v", err)
	}
	if err := owners.Close(); err != nil {
		t.Fatalf("Close after ledger repair: %v", err)
	}
	for i, reservation := range reservations {
		if reservation.Bytes() != 0 || reservation.Context() != nil {
			t.Fatalf("reservation %d still owns resources after retry", i)
		}
	}
	if owners.tableIteratorCleanupPending() {
		t.Fatal("Join reports pending cleanup after all reservation refunds succeeded")
	}
}


// P10-1981: reservation refunds are independent even when Join retains tokens
// charged to different EvaluationContexts after a partial context handoff.
func TestStreamJoinCloseRetriesOnlyFailedReservationRefund(t *testing.T) {
	const each int64 = 32
	contexts := make([]*EvaluationContext, 5)
	reservations := make([]*retainedByteReservation, len(contexts))
	for i := range contexts {
		contexts[i] = NewEvaluationContext()
		reservations[i] = newRetainedByteReservation(contexts[i])
		if err := reservations[i].Reserve(each); err != nil {
			t.Fatalf("reserve token %d: %v", i, err)
		}
	}
	owners := &streamJoinIterator{
		materializedRightReservation: reservations[0],
		fallbackLeftKeyValuesReservation: reservations[1],
		outputReservation: reservations[2],
		indexReservation: reservations[3],
		matchTrackingReservation: reservations[4],
	}

	// Damage only one ledger. Close must still refund every independent token
	// whose owner can complete, rather than short-circuiting after the failure.
	if !contexts[2].releaseBytes(each) {
		t.Fatal("failed to arrange one-context ledger mismatch")
	}
	firstErr := owners.Close()
	if firstErr == nil {
		t.Fatal("Close unexpectedly succeeded with one damaged reservation ledger")
	}
	for i, reservation := range reservations {
		if i == 2 {
			if reservation.Bytes() != each || reservation.Context() != contexts[i] {
				t.Fatalf("failed token lost ownership: bytes=%d context=%p", reservation.Bytes(), reservation.Context())
			}
			continue
		}
		if reservation.Bytes() != 0 || reservation.Context() != nil {
			t.Fatalf("independent token %d was not refunded: bytes=%d context=%p", i, reservation.Bytes(), reservation.Context())
		}
	}
	if !owners.tableIteratorCleanupPending() {
		t.Fatal("Join reports no pending cleanup while one reservation remains")
	}

	if err := contexts[2].consumeBytes(each); err != nil {
		t.Fatalf("repair damaged reservation ledger: %v", err)
	}
	if err := owners.Close(); err != nil {
		t.Fatalf("Close after repairing the one failed ledger: %v", err)
	}
	for i, reservation := range reservations {
		if reservation.Bytes() != 0 || reservation.Context() != nil {
			t.Fatalf("token %d still owns resources after retry", i)
		}
	}
	if owners.tableIteratorCleanupPending() {
		t.Fatal("Join reports pending cleanup after the final refund retry")
	}
}


// P10-1982: Join must recover a failed child Close and a failed reservation
// refund independently. Repairing one owner must not cause the other owner
// to be retried unnecessarily or discarded prematurely.
func TestStreamJoinCloseRecoversChildAndReservationIndependently(t *testing.T) {
	ctx := NewEvaluationContext()
	const retained int64 = 64
	reservation := newRetainedByteReservation(ctx)
	if err := reservation.Reserve(retained); err != nil {
		t.Fatalf("reserve Join resource: %v", err)
	}
	if !ctx.releaseBytes(retained) {
		t.Fatal("failed to arrange reservation ledger mismatch")
	}

	left := &p1976RetryCloseIterator{}
	join := &streamJoinIterator{
		left: left,
		indexReservation: reservation,
	}

	firstErr := join.Close()
	if firstErr == nil ||
		!strings.Contains(firstErr.Error(), "temporary child cleanup failure") ||
		!strings.Contains(firstErr.Error(), "join hash index reservation release") {
		t.Fatalf("first Close=%v, want both child and reservation cleanup failures", firstErr)
	}
	if left.closeCalls != 1 {
		t.Fatalf("child Close calls after first attempt=%d, want 1", left.closeCalls)
	}
	if join.left == nil {
		t.Fatal("Join discarded child after failed child Close")
	}
	if reservation.Bytes() != retained || reservation.Context() != ctx {
		t.Fatalf("failed reservation lost ownership: bytes=%d context=%p", reservation.Bytes(), reservation.Context())
	}
	if !join.tableIteratorCleanupPending() {
		t.Fatal("Join reports no pending cleanup after two independent failures")
	}

	// Repair only the reservation ledger. The next outer Close must retry both
	// owners: the child gets its second Close attempt and the token is refunded.
	if err := ctx.consumeBytes(retained); err != nil {
		t.Fatalf("repair reservation ledger: %v", err)
	}
	secondErr := join.Close()
	if secondErr == nil || !strings.Contains(secondErr.Error(), "temporary child cleanup failure") {
		t.Fatalf("second Close=%v, want preserved historical child diagnostic", secondErr)
	}
	if strings.Contains(secondErr.Error(), "join hash index reservation release") {
		t.Fatalf("second Close retained resolved reservation failure: %v", secondErr)
	}
	if left.closeCalls != 2 {
		t.Fatalf("child Close calls after recovery=%d, want 2", left.closeCalls)
	}
	if join.left != nil {
		t.Fatal("Join retained child after successful retry")
	}
	if reservation.Bytes() != 0 || reservation.Context() != nil {
		t.Fatalf("reservation still owned after recovery: bytes=%d context=%p", reservation.Bytes(), reservation.Context())
	}
	if join.tableIteratorCleanupPending() {
		t.Fatal("Join reports pending cleanup after both owners recovered")
	}

	// A third Close preserves the historical diagnostic but must not invoke
	// the child again or attempt another refund.
	_ = join.Close()
	if left.closeCalls != 2 {
		t.Fatalf("child Close calls after terminal retry=%d, want 2", left.closeCalls)
	}
	if reservation.Bytes() != 0 || reservation.Context() != nil {
		t.Fatal("terminal Close changed the already-released reservation")
	}
}



// P10-2016 guards the failure path shared by non-fused iterator wrappers:
// finish must return a retryable child cleanup error from the first Close
// attempt, while a later successful Close must clear that transient cause.
func TestIteratorFinishPreservesRetryableChildCleanupErrors(t *testing.T) {
	operationErr := errors.New("P10-2016 operation failure")
	childErr := errors.New("P10-2016 child cleanup failure")
	builders := []struct {
		name string
		build func(TableRowIterator) TableRowIterator
		finish func(TableRowIterator, error) error
	}{
		{
			name: "filter-project",
			build: func(child TableRowIterator) TableRowIterator {
				return &filterProjectTableIterator{inner: child}
			},
			finish: func(iterator TableRowIterator, err error) error {
				return iterator.(*filterProjectTableIterator).finish(err)
			},
		},
		{
			name: "transform",
			build: func(child TableRowIterator) TableRowIterator {
				return &transformTableIterator{inner: child, label: "P10-2016"}
			},
			finish: func(iterator TableRowIterator, err error) error {
				return iterator.(*transformTableIterator).finish(err)
			},
		},
		{
			name: "distinct",
			build: func(child TableRowIterator) TableRowIterator {
				return &distinctTableIterator{inner: child}
			},
			finish: func(iterator TableRowIterator, err error) error {
				return iterator.(*distinctTableIterator).finish(err)
			},
		},
	}
	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			child := &p1988FusionRetryCloseIterator{failures: 1, cause: childErr}
			iterator := builder.build(child)
			got := builder.finish(iterator, operationErr)
			for _, cause := range []error{operationErr, childErr} {
				if !errors.Is(got, cause) {
					t.Fatalf("finish=%v, missing cause %v", got, cause)
				}
				if count := strings.Count(got.Error(), cause.Error()); count != 1 {
					t.Fatalf("cause %q appears %d times: %v", cause, count, got)
				}
			}
			state := iterator.(tableIteratorCleanupState)
			if !state.tableIteratorCleanupPending() {
				t.Fatal("failed cleanup lost child ownership")
			}
			retryErr := iterator.Close()
			if !errors.Is(retryErr, operationErr) {
				t.Fatalf("retry Close=%v, want operation error", retryErr)
			}
			if errors.Is(retryErr, childErr) {
				t.Fatalf("successful retry retained transient child error: %v", retryErr)
			}
			if state.tableIteratorCleanupPending() {
				t.Fatal("successful retry retained child ownership")
			}
			if child.calls != 2 {
				t.Fatalf("child Close calls=%d, want 2", child.calls)
			}
		})
	}
}


// P10-2017 extends retryable cleanup error propagation coverage to the two
// remaining non-fused/fused wrappers whose fail paths previously discarded
// the attempt-local result returned by Close.
func TestRemainingIteratorFailuresPreserveRetryableChildCleanupErrors(t *testing.T) {
	operationErr := errors.New("P10-2017 operation failure")
	childErr := errors.New("P10-2017 child cleanup failure")
	builders := []struct {
		name string
		build func(TableRowIterator) TableRowIterator
		fail func(TableRowIterator, error) error
	}{
		{
			name: "project-filter",
			build: func(child TableRowIterator) TableRowIterator {
				return &projectFilterTableIterator{inner: child}
			},
			fail: func(iterator TableRowIterator, err error) error {
				return iterator.(*projectFilterTableIterator).fail(err)
			},
		},
		{
			name: "project-distinct",
			build: func(child TableRowIterator) TableRowIterator {
				return &projectDistinctTableIterator{inner: child}
			},
			fail: func(iterator TableRowIterator, err error) error {
				return iterator.(*projectDistinctTableIterator).fail(err)
			},
		},
	}
	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			child := &p1988FusionRetryCloseIterator{failures: 1, cause: childErr}
			iterator := builder.build(child)
			got := builder.fail(iterator, operationErr)
			for _, cause := range []error{operationErr, childErr} {
				if !errors.Is(got, cause) {
					t.Fatalf("fail=%v, missing cause %v", got, cause)
				}
				if count := strings.Count(got.Error(), cause.Error()); count != 1 {
					t.Fatalf("cause %q appears %d times: %v", cause, count, got)
				}
			}
			state := iterator.(tableIteratorCleanupState)
			if !state.tableIteratorCleanupPending() {
				t.Fatal("failed cleanup lost child ownership")
			}
			retryErr := iterator.Close()
			if !errors.Is(retryErr, operationErr) {
				t.Fatalf("retry Close=%v, want operation error", retryErr)
			}
			if errors.Is(retryErr, childErr) {
				t.Fatalf("successful retry retained transient child error: %v", retryErr)
			}
			if state.tableIteratorCleanupPending() {
				t.Fatal("successful retry retained child ownership")
			}
			if child.calls != 2 {
				t.Fatalf("child Close calls=%d, want 2", child.calls)
			}
		})
	}
}


// P10-2018 exercises two independent retryable cleanup obligations failing
// in the same Close attempt: a child iterator and a local reservation.
func TestIteratorCloseRetriesChildAndLocalResourceIndependently(t *testing.T) {
	childErr := errors.New("P10-2018 temporary child cleanup failure")
	for _, test := range []struct {
		name string
		build func(*EvaluationContext, TableRowIterator) (TableRowIterator, func() int64)
		repair func(*EvaluationContext) error
		resourceErr error
		damageLedger func(*EvaluationContext) bool
	}{
		{
			name: "project-filter-working-set",
			build: func(ctx *EvaluationContext, child TableRowIterator) (TableRowIterator, func() int64) {
				workingSet := newTableWorkingSet(ctx)
				if err := workingSet.Reserve(64); err != nil { t.Fatal(err) }
				return &projectFilterTableIterator{inner: child, workingSet: workingSet},
					func() int64 { return workingSet.reservation.Bytes() }
			},
			repair: func(ctx *EvaluationContext) error {
				if err := ctx.consumeBytes(1); err != nil { return errors.New("failed to repair working-set aggregate ledger") }
				return nil
			},
			resourceErr: ErrTableWorkingSetCleanup,
			damageLedger: func(ctx *EvaluationContext) bool { return ctx.releaseBytes(1) },
		},
		{
			name: "project-distinct-reservation",
			build: func(ctx *EvaluationContext, child TableRowIterator) (TableRowIterator, func() int64) {
				reservation := newRetainedByteReservation(ctx)
				if err := reservation.Reserve(64); err != nil { t.Fatal(err) }
				return &projectDistinctTableIterator{inner: child, distinct: distinctTableIterator{resourceReservation: reservation}},
					func() int64 { return reservation.Bytes() }
			},
			repair: func(ctx *EvaluationContext) error {
				if err := ctx.consumeBytes(64); err != nil { return errors.New("failed to repair distinct aggregate ledger") }
				return nil
			},
			resourceErr: ErrTableRetainedResourceCleanup,
			damageLedger: func(ctx *EvaluationContext) bool { return ctx.releaseBytes(64) },
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := NewEvaluationContext()
			child := &p1988FusionRetryCloseIterator{failures: 1, cause: childErr}
			iterator, bytes := test.build(ctx, child)
			if !test.damageLedger(ctx) { t.Fatal("failed to damage aggregate resource ledger") }

			firstErr := iterator.Close()
			if !errors.Is(firstErr, childErr) {
				t.Fatalf("first Close=%v, want child cleanup cause", firstErr)
			}
			if !errors.Is(firstErr, test.resourceErr) {
				t.Fatalf("first Close=%v, want resource cleanup cause %v", firstErr, test.resourceErr)
			}
			if bytes() != 64 {
				t.Fatalf("failed local refund changed retained bytes to %d", bytes())
			}
			if child.calls != 1 { t.Fatalf("child Close calls=%d, want 1", child.calls) }

			// Let the child recover while the local refund is still damaged.
			// The second Close must finish only the child obligation and keep
			// the reservation token for a later independent retry.
			partialErr := iterator.Close()
			if !errors.Is(partialErr, test.resourceErr) {
				t.Fatalf("partial recovery Close=%v, want remaining resource error %v", partialErr, test.resourceErr)
			}
			if errors.Is(partialErr, childErr) {
				t.Fatalf("partial recovery retained resolved child error: %v", partialErr)
			}
			if bytes() != 64 { t.Fatalf("partial recovery lost retained bytes: %d", bytes()) }
			if child.calls != 2 { t.Fatalf("child Close calls after partial recovery=%d, want 2", child.calls) }

			if err := test.repair(ctx); err != nil { t.Fatal(err) }
			if retryErr := iterator.Close(); retryErr != nil {
				t.Fatalf("Close after resource repair=%v, want success", retryErr)
			}
			if bytes() != 0 { t.Fatalf("retained bytes after retry=%d, want 0", bytes()) }
			if child.calls != 2 { t.Fatalf("child Close calls after resource retry=%d, want still 2", child.calls) }
			if state := iterator.(tableIteratorCleanupState); state.tableIteratorCleanupPending() {
				t.Fatal("iterator reports pending cleanup after both owners recovered")
			}
		})
	}
}


type panickingIteratorCleanupProbe struct {
	closeCalls int
	closeErr error
}

func (*panickingIteratorCleanupProbe) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *panickingIteratorCleanupProbe) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (*panickingIteratorCleanupProbe) tableIteratorCleanupPending() bool {
	panic("cleanup-state probe failed")
}

// All iterator wrappers share closeTableIteratorOnce. A panic from the
// optional cleanup-state contract must not escape that common Close boundary.
func TestIteratorCloseContainsCleanupStateProbePanic(t *testing.T) {
	closeErr := errors.New("child Close failed")
	child := &panickingIteratorCleanupProbe{closeErr: closeErr}
	iterator := &filterTableIterator{inner: child}

	firstErr := iterator.Close()
	if !errors.Is(firstErr, closeErr) {
		t.Fatalf("first Close error = %v, want child Close cause", firstErr)
	}
	if firstErr == nil || !strings.Contains(firstErr.Error(), "cleanup-state query panicked") {
		t.Fatalf("first Close error = %v, want contained probe panic", firstErr)
	}
	if child.closeCalls != 1 {
		t.Fatalf("child Close calls = %d, want 1", child.closeCalls)
	}
	if iterator.inner == nil || !iterator.tableIteratorCleanupPending() {
		t.Fatal("wrapper dropped child ownership after an unknown cleanup-state result")
	}

	secondErr := iterator.Close()
	if secondErr == nil || !strings.Contains(secondErr.Error(), "cleanup-state query panicked") {
		t.Fatalf("second Close error = %v, want contained probe panic", secondErr)
	}
	if child.closeCalls != 2 {
		t.Fatalf("child Close calls after retry = %d, want 2", child.closeCalls)
	}
	if iterator.inner == nil {
		t.Fatal("retry detached child while cleanup state remained unknown")
	}
}
