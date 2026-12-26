package runtime

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

type p1896SequenceCloseSource struct {
	rows       []Value
	nextIndex  int
	closeCalls int
	cancel     context.CancelFunc
}

func (it *p1896SequenceCloseSource) Next(*EvaluationContext) (Value, bool, error) {
	if it.nextIndex >= len(it.rows) {
		return Value{}, false, nil
	}
	row := it.rows[it.nextIndex]
	it.nextIndex++
	if it.nextIndex == 1 && it.cancel != nil {
		it.cancel()
	}
	return row, true, nil
}

func (it *p1896SequenceCloseSource) Close() error {
	it.closeCalls++
	return nil
}

func (it *p1896SequenceCloseSource) tableIteratorCleanupPending() bool { return false }

func TestThreeNestedLocalGroupsCloseSourceExactlyOnceBeforeEOF(t *testing.T) {
	rows := make([]Value, 12)
	for i := range rows {
		rows[i] = mustRecord(t, RecordField{Name: "key", Value: TextValue(fmt.Sprintf("K%02d", i))})
	}
	source := &p1896SequenceCloseSource{rows: rows}
	input, err := NewLazyTable([]TableColumn{{Name: "key", TypeName: "text"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	level1, err := input.GroupLocalStreaming([]string{"key"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	level2, err := level1.GroupLocalStreaming([]string{"key"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	level3, err := level2.GroupLocalStreaming([]string{"key"}, nil)
	if err != nil {
		t.Fatal(err)
	}

	iterator, err := level3.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("first outer Next=(ok=%t, err=%v), want first grouped row", ok, err)
	}
	key, found := row.Field("key")
	if !found || key.String() != `"K00"` {
		t.Fatalf("first outer key=%v found=%t, want K00", key, found)
	}
	if source.nextIndex >= len(rows) {
		t.Fatalf("source consumed all %d rows before outer Close; want early-close checkpoint", len(rows))
	}
	if source.closeCalls != 0 {
		t.Fatalf("source Close calls before outer Close=%d, want 0", source.closeCalls)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("outer Close()=%v", err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("repeated outer Close()=%v", err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d after nested cleanup, want exactly 1", source.closeCalls)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || err != nil {
		t.Fatalf("Next after outer Close=(ok=%t, err=%v), want clean closed state", ok, err)
	}
}


// P10-1897 verifies that a cancellation checkpoint in the source can be
// discarded safely by closing the outermost iterator without retrying.
func TestThreeNestedLocalGroupsCloseAfterSourceCancellation(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	rows := []Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("A")}),
		mustRecord(t, RecordField{Name: "key", Value: TextValue("B")}),
		mustRecord(t, RecordField{Name: "key", Value: TextValue("C")}),
	}
	source := &p1896SequenceCloseSource{rows: rows, cancel: cancel}
	input, err := NewLazyTable([]TableColumn{{Name: "key", TypeName: "text"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	level1, err := input.GroupLocalStreaming([]string{"key"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	level2, err := level1.GroupLocalStreaming([]string{"key"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	level3, err := level2.GroupLocalStreaming([]string{"key"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := level3.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	if _, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(host)); ok ||
		!errors.Is(nextErr, context.Canceled) {
		t.Fatalf("Next after source cancellation=(%t,%v), want context.Canceled", ok, nextErr)
	}
	if source.nextIndex != 1 {
		t.Fatalf("source rows consumed=%d, want exactly one retained checkpoint", source.nextIndex)
	}
	if source.closeCalls != 0 {
		t.Fatalf("source Close calls before outer Close=%d, want 0", source.closeCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("outer Close after cancellation: %v", err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("repeated outer Close after cancellation: %v", err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want exactly one", source.closeCalls)
	}
	if _, ok, nextErr := iterator.Next(NewEvaluationContext()); ok || nextErr != nil {
		t.Fatalf("Next after canceled iterator Close=(%t,%v), want clean closed state", ok, nextErr)
	}
}


// P10-1898 checks retained-byte ownership across three nested streaming
// Group iterators when the consumer switches evaluation contexts. A rejected
// transfer must preserve the previous owner's charge; a later retry must
// transfer the checkpoint and Close must refund the final owner.
func TestThreeNestedLocalGroupsTransferRetainedBudgetAcrossRetries(t *testing.T) {
	rows := make([]Value, 8)
	for i := range rows {
		rows[i] = mustRecord(t, RecordField{Name: "key", Value: TextValue(fmt.Sprintf("K%02d", i))})
	}
	source := &p1896SequenceCloseSource{rows: rows}
	input, err := NewLazyTable([]TableColumn{{Name: "key", TypeName: "text"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	level1, err := input.GroupLocalStreaming([]string{"key"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	level2, err := level1.GroupLocalStreaming([]string{"key"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	level3, err := level2.GroupLocalStreaming([]string{"key"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := level3.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	firstContext := NewEvaluationContext()
	first, ok, err := iterator.Next(firstContext)
	if err != nil || !ok {
		t.Fatalf("first Next=(%t,%v), want first group", ok, err)
	}
	if key, found := first.Field("key"); !found {
		t.Fatalf("first group key=%v found=%t, want K00", key, found)
	} else if text, isText := key.Text(); !isText || text != "K00" {
		t.Fatalf("first group key=%v text=%q isText=%t, want K00", key, text, isText)
	}
	firstCharge := firstContext.BytesConsumed()
	if firstCharge <= 0 {
		t.Fatalf("first context retained bytes=%d, want a retained lookahead checkpoint", firstCharge)
	}

	// Only iterator-owned checkpoints transfer to the next EvaluationContext.
	// Non-reservation allocations associated with the already-published first
	// result remain charged to their original owner; they are not transferable
	// iterator tokens and must not be mistaken for leaked reservations.
	outer := iterator.(*validatingTableIterator).inner.(*localGroupStreamingIterator)
	middleValidator := outer.inner.(*validatingTableIterator)
	middle := middleValidator.inner.(*localGroupStreamingIterator)
	innerValidator := middle.inner.(*validatingTableIterator)
	inner := innerValidator.inner.(*localGroupStreamingIterator)
	validators := []*validatingTableIterator{
		iterator.(*validatingTableIterator), middleValidator, innerValidator,
		inner.inner.(*validatingTableIterator),
	}
	reservations := []*retainedByteReservation{
		outer.retainedReservation, middle.retainedReservation, inner.retainedReservation,
	}
	for i, validator := range validators {
		if validator.indexReservation == nil {
			continue
		}
		_, isLocalGroupRoot := validator.inner.(*localGroupStreamingIterator)
		transferable := !isLocalGroupRoot && !validator.schemaReservationTransferRejected &&
			!(validator.hasPendingRow && validator.pendingRowNormalized)
		if transferable {
			reservations = append(reservations, validator.indexReservation)
			continue
		}
		if validator.indexReservation.Context() != firstContext {
			t.Fatalf("non-transferable validation layer %d schema owner=%p, want original context %p", i, validator.indexReservation.Context(), firstContext)
		}
	}
	var transferableBytes int64
	var retainedSchemaBytes int64
	for _, validator := range validators {
		if validator.indexReservation != nil {
			_, isLocalGroupRoot := validator.inner.(*localGroupStreamingIterator)
			transferable := !isLocalGroupRoot && !validator.schemaReservationTransferRejected &&
				!(validator.hasPendingRow && validator.pendingRowNormalized)
			if !transferable {
				retainedSchemaBytes += validator.indexReservation.Bytes()
			}
		}
	}
	for i, reservation := range reservations {
		if reservation == nil || reservation.Context() != firstContext {
			t.Fatalf("transfer reservation %d is nil or not owned by first context", i)
		}
		transferableBytes += reservation.Bytes()
	}
	if transferableBytes > firstCharge {
		t.Fatalf("transferable reservation bytes=%d exceed first context charge=%d", transferableBytes, firstCharge)
	}
	publishedBaseline := firstCharge - transferableBytes

	tooSmall := NewEvaluationContextWithLimits(nil, 100, 0)
	if _, ok, err := iterator.Next(tooSmall); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("undersized transfer Next=(%t,%v), want byte-limit error", ok, err)
	}
	if got := firstContext.BytesConsumed(); got != firstCharge {
		t.Fatalf("old owner after rejected transfer=%d, want unchanged %d", got, firstCharge)
	}
	if got := tooSmall.BytesConsumed(); got != 0 {
		t.Fatalf("undersized context after rejected transfer=%d, want 0", got)
	}

	retryContext := NewEvaluationContext()
	second, ok, err := iterator.Next(retryContext)
	if err != nil || !ok {
		t.Fatalf("healthy transfer retry=(%t,%v), want second group", ok, err)
	}
	if key, found := second.Field("key"); !found {
		t.Fatalf("second group key=%v found=%t, want K01", key, found)
	} else if text, isText := key.Text(); !isText || text != "K01" {
		t.Fatalf("second group key=%v text=%q isText=%t, want K01", key, text, isText)
	}
	if got := firstContext.BytesConsumed(); got != publishedBaseline {
		t.Fatalf("old context after successful transfer=%d, want published-value baseline %d after transferring %d iterator-owned bytes", got, publishedBaseline, transferableBytes)
	}
	for i, reservation := range reservations {
		if reservation.Context() != retryContext {
			t.Fatalf("reservation %d owner after successful transfer=%p, want retry context %p", i, reservation.Context(), retryContext)
		}
	}
	for i, validator := range validators {
		if validator.indexReservation == nil {
			continue
		}
		_, isLocalGroupRoot := validator.inner.(*localGroupStreamingIterator)
		transferable := !isLocalGroupRoot && !validator.schemaReservationTransferRejected &&
			!(validator.hasPendingRow && validator.pendingRowNormalized)
		if !transferable && validator.indexReservation.Context() != firstContext {
			t.Fatalf("non-transferable validation layer %d schema owner=%p, want original context %p", i, validator.indexReservation.Context(), firstContext)
		}
	}
	if got := retryContext.BytesConsumed(); got <= 0 {
		t.Fatalf("retry context retained bytes=%d, want next lookahead checkpoint and published result", got)
	}
	// The second result has crossed the public iterator boundary. Its charge
	// belongs to the caller and must survive Close; subtract only reservations
	// that the iterator still owns to derive that published-value baseline.
	retryPublishedBaseline := retryContext.BytesConsumed()
	countedReservations := make(map[*retainedByteReservation]struct{})
	subtractOwned := func(reservation *retainedByteReservation) {
		if reservation == nil {
			return
		}
		if _, seen := countedReservations[reservation]; seen {
			return
		}
		countedReservations[reservation] = struct{}{}
		if reservation.Context() == retryContext {
			retryPublishedBaseline -= reservation.Bytes()
		}
	}
	for _, reservation := range reservations {
		subtractOwned(reservation)
	}
	for _, validator := range validators {
		subtractOwned(validator.indexReservation)
		subtractOwned(validator.pendingRowReservation)
		subtractOwned(validator.publishedRowReservation)
		subtractOwned(validator.returnedRowReservation)
	}
	if retryPublishedBaseline < 0 {
		t.Fatalf("retry context owned reservations exceed total charge: baseline=%d total=%d", retryPublishedBaseline, retryContext.BytesConsumed())
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("Close after budget transfer: %v", err)
	}
	if got := firstContext.BytesConsumed(); got != publishedBaseline-retainedSchemaBytes {
		t.Fatalf("first context after Close=%d, want published-value baseline %d after refunding retained schema cache %d", got, publishedBaseline-retainedSchemaBytes, retainedSchemaBytes)
	}
	if got := retryContext.BytesConsumed(); got != retryPublishedBaseline {
		t.Fatalf("retry context after Close=%d, want published-value baseline %d", got, retryPublishedBaseline)
	}
	if got := tooSmall.BytesConsumed(); got != 0 {
		t.Fatalf("undersized context after Close=%d, want 0", got)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want exactly one", source.closeCalls)
	}
}


// P10-1899 exercises an undersized subtree ownership handoff. All retained
// reservations owned by the original EvaluationContext are admitted atomically:
// a destination that cannot fit the complete set must leave every token with
// its original owner so a later context can retry the complete transfer.
func TestThreeNestedLocalGroupsRecoverFromPartialBudgetTransfer(t *testing.T) {
	rows := make([]Value, 8)
	for i := range rows {
		rows[i] = mustRecord(t, RecordField{Name: "key", Value: TextValue(fmt.Sprintf("P%02d", i))})
	}
	source := &p1896SequenceCloseSource{rows: rows}
	input, err := NewLazyTable([]TableColumn{{Name: "key", TypeName: "text"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	level1, err := input.GroupLocalStreaming([]string{"key"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	level2, err := level1.GroupLocalStreaming([]string{"key"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	level3, err := level2.GroupLocalStreaming([]string{"key"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := level3.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	outerValidator := iterator.(*validatingTableIterator)
	outer := outerValidator.inner.(*localGroupStreamingIterator)
	middleValidator := outer.inner.(*validatingTableIterator)
	middle := middleValidator.inner.(*localGroupStreamingIterator)
	innerValidator := middle.inner.(*validatingTableIterator)
	inner := innerValidator.inner.(*localGroupStreamingIterator)
	validators := []*validatingTableIterator{
		outerValidator, middleValidator, innerValidator,
		inner.inner.(*validatingTableIterator),
	}

	origin := NewEvaluationContext()
	if _, ok, err := iterator.Next(origin); err != nil || !ok {
		t.Fatalf("initial Next=(%t,%v), want first grouped row", ok, err)
	}
	reservations := []*retainedByteReservation{
		outer.retainedReservation, middle.retainedReservation, inner.retainedReservation,
	}
	var total int64
	for i, reservation := range reservations {
		if reservation == nil || reservation.Bytes() <= 0 {
			t.Fatalf("layer %d reservation=%#v, want positive retained checkpoint", i, reservation)
		}
		if reservation.Context() != origin {
			t.Fatalf("layer %d owner=%p, want origin context %p", i, reservation.Context(), origin)
		}
		total += reservation.Bytes()
	}
	outerBytes := outer.retainedReservation.Bytes()
	outerSchemaBytes := int64(0)
	if outerValidator.indexReservation != nil {
		outerSchemaBytes = outerValidator.indexReservation.Bytes()
	}
	middleSchemaBytes := int64(0)
	if middleValidator.indexReservation != nil {
		middleSchemaBytes = middleValidator.indexReservation.Bytes()
	}
	innerSchemaBytes := int64(0)
	if innerValidator.indexReservation != nil {
		innerSchemaBytes = innerValidator.indexReservation.Bytes()
	}
	// The leaf source validator is below the innermost Group and its schema
	// reservation participates in the same-owner subtree handoff.
	var sourceSchemaBytes int64
	if sourceValidator := validators[3]; sourceValidator.indexReservation != nil {
		sourceSchemaBytes = sourceValidator.indexReservation.Bytes()
	}
	schemaBytes := outerSchemaBytes + middleSchemaBytes + innerSchemaBytes + sourceSchemaBytes
	nonTransferableSchemaBytes := outerSchemaBytes + middleSchemaBytes + innerSchemaBytes
	// Exclude every iterator-owned Group/schema token. The remaining bytes
	// belong to the already-published first result and unrelated caller state.
	originBaseline := origin.BytesConsumed() - total - schemaBytes
	if originBaseline < 0 {
		t.Fatalf("origin total charge=%d is smaller than retained group/schema reservations=%d", origin.BytesConsumed(), total+schemaBytes)
	}
	if total <= outerBytes {
		t.Fatalf("nested reservation total=%d, outer-only=%d; need inner reservations", total, outerBytes)
	}
	for i, validator := range validators[:3] {
		if !validator.normalizeRows {
			if validator.columnIndexes != nil || validator.indexReservation != nil {
				t.Fatalf("validation layer %d skips normalization but retains schema cache/token", i)
			}
			continue
		}
		if validator.columnIndexes == nil {
			if validator.indexReservation != nil {
				t.Fatalf("validation layer %d has schema reservation without a live cache", i)
			}
			continue
		}
		if validator.indexReservation == nil || validator.indexReservation.Bytes() <= 0 {
			t.Fatalf("validation layer %d has an uncharged live schema cache", i)
		}
		if validator.indexReservation.Context() != origin {
			t.Fatalf("validation layer %d schema owner=%p, want origin context %p", i, validator.indexReservation.Context(), origin)
		}
	}

	// The iterator-subtree handoff groups all reservations owned by origin
	// into one atomic transfer. A destination that can admit only the outer
	// Group token is insufficient, so no token may change owner.
	partialBytes := outerBytes
	originBeforePartial := origin.BytesConsumed()
	partial := NewEvaluationContextWithLimits(nil, 100, partialBytes)
	if _, ok, err := iterator.Next(partial); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("partial transfer Next=(%t,%v), want byte-limit error", ok, err)
	}
	for i, reservation := range reservations {
		if reservation.Context() != origin {
			t.Fatalf("layer %d reservation owner after rejected atomic transfer=%p, want origin %p", i, reservation.Context(), origin)
		}
	}
	if got := partial.BytesConsumed(); got != 0 {
		t.Fatalf("partial context after rejected atomic transfer=%d, want 0", got)
	}
	if got := origin.BytesConsumed(); got != originBeforePartial {
		t.Fatalf("origin charge after rejected atomic transfer=%d, want unchanged %d", got, originBeforePartial)
	}

	retry := NewEvaluationContext()
	if _, ok, err := iterator.Next(retry); err != nil || !ok {
		t.Fatalf("recovery retry=(%t,%v), want second grouped row", ok, err)
	}
	for i, reservation := range reservations {
		if reservation == nil {
			t.Fatalf("layer %d reservation disappeared during recovery", i)
		}
		if reservation.Context() != retry {
			t.Fatalf("layer %d owner after recovery=%p, want retry context %p", i, reservation.Context(), retry)
		}
	}
	if got := origin.BytesConsumed(); got != originBaseline+nonTransferableSchemaBytes {
		t.Fatalf("origin context after recovery=%d, want unrelated baseline plus LocalGroup schema caches %d", got, originBaseline+nonTransferableSchemaBytes)
	}
	if got := partial.BytesConsumed(); got != 0 {
		t.Fatalf("partial context after recovery=%d, want 0", got)
	}

	// The second group is now public output. Its detached charge remains with
	// retry even after Close; subtract live iterator-owned tokens to measure it.
	retryPublishedBaseline := retry.BytesConsumed()
	countedReservations := make(map[*retainedByteReservation]struct{})
	subtractOwned := func(reservation *retainedByteReservation) {
		if reservation == nil {
			return
		}
		if _, seen := countedReservations[reservation]; seen {
			return
		}
		countedReservations[reservation] = struct{}{}
		if reservation.Context() == retry {
			retryPublishedBaseline -= reservation.Bytes()
		}
	}
	for _, reservation := range reservations {
		subtractOwned(reservation)
	}
	for _, validator := range validators {
		subtractOwned(validator.indexReservation)
		subtractOwned(validator.pendingRowReservation)
		subtractOwned(validator.publishedRowReservation)
		subtractOwned(validator.returnedRowReservation)
	}
	if retryPublishedBaseline < 0 {
		t.Fatalf("retry context owned reservations exceed total charge: baseline=%d total=%d", retryPublishedBaseline, retry.BytesConsumed())
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("Close after recovered partial transfer: %v", err)
	}
	if got := retry.BytesConsumed(); got != retryPublishedBaseline {
		t.Fatalf("retry context after Close=%d, want published-value baseline %d", got, retryPublishedBaseline)
	}
	if got := origin.BytesConsumed(); got != originBaseline {
		t.Fatalf("origin context after Close=%d, want unrelated baseline after schema-cache cleanup %d", got, originBaseline)
	}
	if got := partial.BytesConsumed(); got != 0 {
		t.Fatalf("partial context after Close=%d, want 0", got)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want exactly one", source.closeCalls)
	}
}


// P10-1975 verifies that a failed Close at any nested Group layer does not
// sever the iterator ownership chain. A later outer Close must reach every
// child and retry every retained reservation while closing the leaf source
// exactly once.
func TestThreeNestedLocalGroupsRetryAllReservationsAfterCloseFailure(t *testing.T) {
	rows := make([]Value, 8)
	for i := range rows {
		rows[i] = mustRecord(t, RecordField{Name: "key", Value: TextValue(fmt.Sprintf("R%02d", i))})
	}
	source := &p1896SequenceCloseSource{rows: rows}
	input, err := NewLazyTable([]TableColumn{{Name: "key", TypeName: "text"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil { t.Fatal(err) }
	level1, err := input.GroupLocalStreaming([]string{"key"}, nil)
	if err != nil { t.Fatal(err) }
	level2, err := level1.GroupLocalStreaming([]string{"key"}, nil)
	if err != nil { t.Fatal(err) }
	level3, err := level2.GroupLocalStreaming([]string{"key"}, nil)
	if err != nil { t.Fatal(err) }
	iterator, err := level3.Iterate()
	if err != nil { t.Fatal(err) }

	owner := NewEvaluationContext()
	if _, ok, err := iterator.Next(owner); err != nil || !ok {
		t.Fatalf("initial Next=(%t,%v), want first grouped row", ok, err)
	}
	outer := iterator.(*validatingTableIterator).inner.(*localGroupStreamingIterator)
	middle := outer.inner.(*validatingTableIterator).inner.(*localGroupStreamingIterator)
	inner := middle.inner.(*validatingTableIterator).inner.(*localGroupStreamingIterator)
	reservations := []*retainedByteReservation{
		outer.retainedReservation, middle.retainedReservation, inner.retainedReservation,
	}
	var total int64
	for i, reservation := range reservations {
		if reservation == nil || reservation.Bytes() <= 0 {
			t.Fatalf("layer %d has no retained reservation: %#v", i, reservation)
		}
		if reservation.Context() != owner {
			t.Fatalf("layer %d owner=%p, want shared owner %p", i, reservation.Context(), owner)
		}
		total += reservation.Bytes()
	}
	baseline := owner.BytesConsumed() - total
	if baseline < 0 {
		t.Fatalf("owner usage=%d smaller than retained total=%d", owner.BytesConsumed(), total)
	}
	// A live normalized-row schema cache owns a matching reservation. A cache
	// already released after its parent consumed the published row owns neither;
	// normalizeRows describes capability, not whether the cache is currently live.
	validators := []*validatingTableIterator{
		iterator.(*validatingTableIterator),
		outer.inner.(*validatingTableIterator),
		middle.inner.(*validatingTableIterator),
		inner.inner.(*validatingTableIterator),
	}
	var schemaTotal int64
	for i, validator := range validators {
		if !validator.normalizeRows {
			if validator.columnIndexes != nil || validator.indexReservation != nil {
				t.Fatalf("validation layer %d skips normalization but retains schema cache/token", i)
			}
			continue
		}
		// A parent may already have consumed this layer's published row and
		// released its transient schema cache. Only a live cache must retain a
		// matching reservation; normalizeRows alone does not imply a cache is live.
		if validator.columnIndexes == nil {
			if validator.indexReservation != nil {
				t.Fatalf("validation layer %d has schema reservation without a live cache", i)
			}
			continue
		}
		if validator.indexReservation == nil || validator.indexReservation.Bytes() <= 0 {
			t.Fatalf("normalizing validation layer %d has an uncharged live schema cache", i)
		}
		if validator.indexReservation.Context() != owner {
			t.Fatalf("validation layer %d schema owner=%p, want shared owner %p", i, validator.indexReservation.Context(), owner)
		}
		schemaTotal += validator.indexReservation.Bytes()
	}
	if schemaTotal > baseline {
		t.Fatalf("schema reservation total=%d exceeds non-Group baseline=%d", schemaTotal, baseline)
	}
	unrelatedBaseline := baseline - schemaTotal

	// Make every token's refund fail without mutating token ownership.
	if !owner.releaseBytes(owner.BytesConsumed()) {
		t.Fatal("failed to inject aggregate-ledger deficit")
	}
	firstCloseErr := iterator.Close()
	if firstCloseErr == nil {
		t.Fatal("first Close unexpectedly succeeded with every reservation ledger entry missing")
	}
	if outer.inner == nil || middle.inner == nil {
		t.Fatal("failed nested Close severed a child iterator ownership link")
	}
	for i, reservation := range reservations {
		if reservation.Bytes() <= 0 || reservation.Context() != owner {
			t.Fatalf("layer %d lost reservation ownership after failed Close", i)
		}
	}
	if source.closeCalls != 1 {
		t.Fatalf("leaf source Close calls after first attempt=%d, want 1", source.closeCalls)
	}

	if err := owner.consumeBytes(baseline + total); err != nil {
		t.Fatalf("restore aggregate ledger for all nested tokens: %v", err)
	}
	// closeErr remains diagnostic/sticky, but the repeated call must still
	// traverse the retained child chain and finish every actual refund.
	_ = iterator.Close()
	for i, group := range []*localGroupStreamingIterator{outer, middle, inner} {
		if group.retainedReservation != nil {
			t.Fatalf("layer %d retained a token after successful retry", i)
		}
	}
	if got := owner.BytesConsumed(); got != unrelatedBaseline {
		t.Fatalf("owner usage after nested cleanup retry=%d, want unrelated baseline after releasing %d schema bytes: %d", got, schemaTotal, unrelatedBaseline)
	}
	for i, validator := range validators {
		if validator.indexReservation != nil {
			t.Fatalf("validation layer %d retained schema reservation after successful nested cleanup", i)
		}
	}
	if source.closeCalls != 1 {
		t.Fatalf("leaf source Close calls after retry=%d, want exactly 1", source.closeCalls)
	}
	if _, ok, nextErr := iterator.Next(NewEvaluationContext()); ok || errors.Is(nextErr, ErrTableRetainedResourceCleanup) {
		t.Fatalf("closed Next after nested refund recovery=(%t,%v), want no stale retained-resource cleanup error", ok, nextErr)
	}
}


// P10-1990 gives each nested Group layer a distinct EvaluationContext owner.
// A refund failure in the middle layer must not block the outer and inner
// layers from releasing their independent reservations.
func TestThreeNestedLocalGroupsReleaseIndependentOwnersAroundRefundFailure(t *testing.T) {
	rows := make([]Value, 8)
	for i := range rows {
		rows[i] = mustRecord(t, RecordField{Name: "key", Value: TextValue(fmt.Sprintf("I%02d", i))})
	}
	source := &p1896SequenceCloseSource{rows: rows}
	input, err := NewLazyTable([]TableColumn{{Name: "key", TypeName: "text"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil { t.Fatal(err) }
	level1, err := input.GroupLocalStreaming([]string{"key"}, nil)
	if err != nil { t.Fatal(err) }
	level2, err := level1.GroupLocalStreaming([]string{"key"}, nil)
	if err != nil { t.Fatal(err) }
	level3, err := level2.GroupLocalStreaming([]string{"key"}, nil)
	if err != nil { t.Fatal(err) }
	iterator, err := level3.Iterate()
	if err != nil { t.Fatal(err) }

	initial := NewEvaluationContext()
	if _, ok, nextErr := iterator.Next(initial); nextErr != nil || !ok {
		t.Fatalf("initial Next=(%t,%v), want first grouped row", ok, nextErr)
	}
	outer := iterator.(*validatingTableIterator).inner.(*localGroupStreamingIterator)
	middle := outer.inner.(*validatingTableIterator).inner.(*localGroupStreamingIterator)
	inner := middle.inner.(*validatingTableIterator).inner.(*localGroupStreamingIterator)
	groups := []*localGroupStreamingIterator{outer, middle, inner}

	owners := []*EvaluationContext{
		NewEvaluationContextWithLimits(nil, 100, 1<<20),
		NewEvaluationContextWithLimits(nil, 100, 1<<20),
		NewEvaluationContextWithLimits(nil, 100, 1<<20),
	}
	var retainedTotal int64
	for i, group := range groups {
		if group.retainedReservation == nil || group.retainedReservation.Bytes() <= 0 {
			t.Fatalf("group layer %d has no retained reservation", i)
		}
		retainedTotal += group.retainedReservation.Bytes()
	}
	baseline := initial.BytesConsumed() - retainedTotal
	if baseline < 0 { t.Fatalf("initial usage=%d smaller than retained reservations=%d", initial.BytesConsumed(), retainedTotal) }
	for i, group := range groups {
		if err := group.retainedReservation.Transfer(owners[i]); err != nil {
			t.Fatalf("transfer layer %d reservation: %v", i, err)
		}
		if group.retainedReservation.Context() != owners[i] {
			t.Fatalf("layer %d reservation owner=%p, want %p", i, group.retainedReservation.Context(), owners[i])
		}
	}
	if got := initial.BytesConsumed(); got != baseline {
		t.Fatalf("initial context after independent transfers=%d, want unrelated baseline %d", got, baseline)
	}

	// Corrupt exactly the middle token's owned bytes, not the owner's
	// aggregate usage: the context may also carry unrelated charges, and a
	// cleanup fault must not refund resources owned by another allocation.
	middleCharge := middle.retainedReservation.Bytes()
	if middleCharge <= 0 { t.Fatal("middle reservation has no retained charge") }
	if got := owners[1].BytesConsumed(); got != middleCharge {
		t.Fatalf("middle owner usage=%d, want only its independently transferred token charge=%d", got, middleCharge)
	}
	if !owners[1].releaseBytes(middleCharge) {
		t.Fatal("failed to inject middle owner ledger deficit")
	}
	firstCloseErr := iterator.Close()
	if firstCloseErr == nil {
		t.Fatal("Close unexpectedly succeeded with middle reservation refund damaged")
	}
	if outer.retainedReservation != nil || inner.retainedReservation != nil {
		t.Fatal("independent outer/inner reservations were not released despite middle failure")
	}
	if middle.retainedReservation == nil || middle.retainedReservation.Bytes() != middleCharge {
		t.Fatal("failed middle reservation was not retained for retry")
	}
	if owners[0].BytesConsumed() != 0 || owners[2].BytesConsumed() != 0 {
		t.Fatalf("successful owner balances=(%d,%d), want 0/0", owners[0].BytesConsumed(), owners[2].BytesConsumed())
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls after first attempt=%d, want one", source.closeCalls)
	}

	if err := owners[1].consumeBytes(middleCharge); err != nil {
		t.Fatalf("restore middle owner ledger: %v", err)
	}
	if got := owners[1].BytesConsumed(); got != middle.retainedReservation.Bytes() {
		t.Fatalf("middle owner ledger after repair=%d, reservation still owns %d bytes", got, middle.retainedReservation.Bytes())
	}
	if middle.retainedReservation.Context() != owners[1] {
		t.Fatal("middle reservation changed owner while its refund was pending")
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close after middle ledger repair: %v", err)
	}
	if middle.retainedReservation != nil || owners[1].BytesConsumed() != 0 {
		t.Fatal("middle reservation was not released after retry")
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls after retry=%d, want still one", source.closeCalls)
	}
}
