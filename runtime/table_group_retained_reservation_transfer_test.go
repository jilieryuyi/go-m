package runtime

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestGroupLocalStreamingRetainedReservationTransfersAcrossRetry(t *testing.T) {
	nestedRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	leftIterator := &groupRetryKeyIterator{row: nestedRow, cancel: cancel}
	rightIterator := &groupRetryKeyIterator{row: nestedRow}
	leftKey, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return leftIterator, nil
	})
	if err != nil { t.Fatal(err) }
	rightKey, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return rightIterator, nil
	})
	if err != nil { t.Fatal(err) }

	firstRow := mustRecord(t, RecordField{Name: "key", Value: TableValue(leftKey)})
	secondRow := mustRecord(t, RecordField{Name: "key", Value: TableValue(rightKey)})
	source, err := NewTable([]TableColumn{{Name: "key"}}, []Value{firstRow, secondRow})
	if err != nil { t.Fatal(err) }
	grouped, err := source.GroupLocalStreaming([]string{"key"}, nil)
	if err != nil { t.Fatal(err) }
	iterator, err := grouped.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()

	first := NewEvaluationContextWithContext(host)
	if _, ok, err := iterator.Next(first); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next=(ok=%t, err=%v), want cancellation during key equality", ok, err)
	}
	inner := iterator.(*validatingTableIterator).inner.(*localGroupStreamingIterator)
	reservation := inner.retainedReservation
	if reservation == nil || reservation.Bytes() != 72 || reservation.Context() != first {
		t.Fatalf("retained reservation=%#v, want 72 bytes for retained row and key checkpoints owned by first context", reservation)
	}
	validator := iterator.(*validatingTableIterator)
	indexBytes := int64(0)
	if validator.indexReservation != nil {
		indexBytes = validator.indexReservation.Bytes()
		if validator.indexReservation.Context() != first {
			t.Fatalf("validator schema-index owner=%p, want first context %p (bytes=%d)", validator.indexReservation.Context(), first, indexBytes)
		}
	}
	wantFirstBytes := reservation.Bytes() + indexBytes
	if got := first.BytesConsumed(); got != wantFirstBytes {
		t.Fatalf("first context bytes=%d, want Group retained token %d + validator schema-index token %d = %d",
			got, reservation.Bytes(), indexBytes, wantFirstBytes)
	}

	tooSmall := NewEvaluationContextWithLimits(nil, 100, 71)
	if _, ok, err := iterator.Next(tooSmall); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("undersized retry=(ok=%t, err=%v), want byte-limit error", ok, err)
	}
	if reservation.Context() != first || reservation.Bytes() != 72 ||
		first.BytesConsumed() != wantFirstBytes || tooSmall.BytesConsumed() != 0 {
		t.Fatalf("failed transfer changed ownership/budget: Group owner=%p bytes=%d, first context=%d (want %d), retry context=%d",
			reservation.Context(), reservation.Bytes(), first.BytesConsumed(), wantFirstBytes, tooSmall.BytesConsumed())
	}

	retry := NewEvaluationContext()
	if _, ok, err := iterator.Next(retry); err != nil || !ok {
		t.Fatalf("healthy retry=(ok=%t, err=%v), want grouped row", ok, err)
	}
	// The Group checkpoint is released when its output is committed, but the
	// public validating iterator keeps its reusable output-schema index for
	// the iterator lifetime. That cache is owned by the context that built it.
	if validator.indexReservation == nil {
		t.Fatal("validator schema-index reservation was released after successful retry")
	}
	indexBytes = validator.indexReservation.Bytes()
	if validator.indexReservation.Context() != retry {
		t.Fatalf("validator schema-index owner=%p, want retry context %p", validator.indexReservation.Context(), retry)
	}
	publishedRowBytes := retry.BytesConsumed() - indexBytes
	if reservation.Bytes() != 0 || first.BytesConsumed() != 0 || publishedRowBytes <= 0 {
		t.Fatalf("after output Group reservation=%d old/new context bytes=%d/%d (validator index=%d published row=%d); want Group checkpoint released, index retained by retry, and public row charge detached",
			reservation.Bytes(), first.BytesConsumed(), retry.BytesConsumed(), indexBytes, publishedRowBytes)
	}
	if leftIterator.nextCalls != 2 || rightIterator.nextCalls != 3 {
		t.Fatalf("nested iterator Next calls left/right=%d/%d, want 2/3", leftIterator.nextCalls, rightIterator.nextCalls)
	}

	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if first.BytesConsumed() != 0 || retry.BytesConsumed() != publishedRowBytes {
		t.Fatalf("charges after Close old/new=%d/%d, want old context 0 and detached public row charge %d",
			first.BytesConsumed(), retry.BytesConsumed(), publishedRowBytes)
	}
}

func TestGroupLocalStreamingTransfersOnlyLookaheadAfterGroupCommit(t *testing.T) {
	firstRow := mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)})
	secondRow := mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)})
	source, err := NewTable([]TableColumn{{Name: "key"}}, []Value{firstRow, secondRow})
	if err != nil { t.Fatal(err) }
	grouped, err := source.GroupLocalStreaming([]string{"key"}, nil)
	if err != nil { t.Fatal(err) }
	iterator, err := grouped.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()

	firstContext := NewEvaluationContext()
	first, ok, err := iterator.Next(firstContext)
	if err != nil || !ok { t.Fatalf("first Next=(ok=%t, err=%v), want first group", ok, err) }
	if key, found := first.Field("key"); !found || key.String() != "1" {
		t.Fatalf("first group key=%v found=%t, want 1", key, found)
	}
	validator := iterator.(*validatingTableIterator)
	inner := validator.inner.(*localGroupStreamingIterator)
	if inner.retainedReservation == nil || inner.retainedReservation.Bytes() != 48 ||
		inner.retainedReservation.Context() != firstContext || len(inner.activeRows) != 0 ||
		!inner.candidateCharged || !inner.hasCandidate {
		groupBytes := int64(0)
		var groupOwner *EvaluationContext
		if inner.retainedReservation != nil {
			groupBytes = inner.retainedReservation.Bytes()
			groupOwner = inner.retainedReservation.Context()
		}
		t.Fatalf("Group retained checkpoint after commit: bytes=%d owner=%p resource context=%p active rows=%d candidate charged=%t has candidate=%t source done=%t pending source-row refund=%t; want only one lookahead row plus its key slot (48 bytes)",
			groupBytes, groupOwner, inner.resourceContext, len(inner.activeRows), inner.candidateCharged,
			inner.hasCandidate, inner.sourceDone, inner.candidateSourceRowPendingRelease)
	}

	secondContext := NewEvaluationContext()
	second, ok, err := iterator.Next(secondContext)
	if err != nil || !ok { t.Fatalf("second Next=(ok=%t, err=%v), want second group", ok, err) }
	if key, found := second.Field("key"); !found || key.String() != "2" {
		t.Fatalf("second group key=%v found=%t, want 2", key, found)
	}
	// The root validator's reusable output-schema index is not part of the
	// Group lookahead checkpoint. It remains charged to the context that
	// first built it, while the Group's retained rows/lookahead transfer.
	if validator.indexReservation == nil {
		t.Fatal("validator schema-index reservation missing after first group commit")
	}
	indexBytes := validator.indexReservation.Bytes()
	if validator.indexReservation.Context() != firstContext {
		t.Fatalf("validator schema-index owner=%p, want first context %p", validator.indexReservation.Context(), firstContext)
	}
	firstPublishedRowBytes := firstContext.BytesConsumed() - indexBytes
	secondPublishedRowBytes := secondContext.BytesConsumed()
	if firstPublishedRowBytes <= 0 {
		t.Fatalf("first context bytes=%d, validator index=%d; want detached first output-row charge",
			firstContext.BytesConsumed(), indexBytes)
	}
	if secondPublishedRowBytes <= 0 {
		t.Fatalf("second context bytes after final group commit=%d, want detached second output-row charge", secondPublishedRowBytes)
	}

	if _, ok, err := iterator.Next(secondContext); err != nil || ok {
		t.Fatalf("final Next=(ok=%t, err=%v), want EOF", ok, err)
	}
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	wantFirstBytes := indexBytes + firstPublishedRowBytes
	if firstContext.BytesConsumed() != wantFirstBytes || secondContext.BytesConsumed() != secondPublishedRowBytes {
		t.Fatalf("charges after Close first/second=%d/%d, want detached public charges %d/%d",
			firstContext.BytesConsumed(), secondContext.BytesConsumed(), wantFirstBytes, secondPublishedRowBytes)
	}
}


func TestGroupLocalStreamingTransferRetriesAfterSourceLedgerMismatch(t *testing.T) {
	oldContext := NewEvaluationContextWithLimits(nil, 10, 256)
	reservation := newRetainedByteReservation(oldContext)
	const retainedBytes int64 = 64
	if err := reservation.Reserve(retainedBytes); err != nil {
		t.Fatalf("Reserve: %v", err)
	}
	if !oldContext.releaseBytes(retainedBytes) {
		t.Fatal("failed to inject source-context ledger mismatch")
	}

	source := &p2004GroupCandidateSource{}
	iterator := &localGroupStreamingIterator{
		inner: source,
		activeRows: []Value{NullValue()},
		retainedReservation: reservation,
		resourceContext: oldContext,
	}
	newContext := NewEvaluationContextWithLimits(nil, 10, 256)

	if _, ok, err := iterator.Next(newContext); ok || !errors.Is(err, ErrTableRetainedResourceCleanup) ||
		!strings.Contains(err.Error(), "transfer retained byte reservation") {
		t.Fatalf("Next with inconsistent source ledger = (ok=%t, err=%v), want transfer failure", ok, err)
	}
	if reservation.Context() != oldContext || reservation.Bytes() != retainedBytes ||
		oldContext.BytesConsumed() != 0 || newContext.BytesConsumed() != 0 {
		t.Fatalf("failed transfer mutated ownership: owner=%p bytes=%d old/new=%d/%d",
			reservation.Context(), reservation.Bytes(), oldContext.BytesConsumed(), newContext.BytesConsumed())
	}
	if source.nextCalls != 0 || source.closeCalls != 0 {
		t.Fatalf("source advanced or closed during failed transfer: Next=%d Close=%d",
			source.nextCalls, source.closeCalls)
	}

	// Re-admit through the combined resource primitive used by retained
	// reservations. consumeBytes only exercises the aggregate budget path and
	// does not reconstruct the source reservation ledger used by transfer.
	if err := oldContext.consumeResources(0, retainedBytes); err != nil {
		t.Fatalf("repair source-context retained ledger: %v", err)
	}
	if got := oldContext.BytesConsumed(); got != retainedBytes {
		t.Fatalf("source-context ledger repair balance=%d, want %d before retry", got, retainedBytes)
	}
	if got := reservation.Context(); got != oldContext {
		t.Fatalf("reservation owner changed before retry: got %p, want original context %p", got, oldContext)
	}
	if _, ok, err := iterator.Next(newContext); err != nil || ok {
		t.Fatalf("Next after ledger repair = (ok=%t, err=%v), want clean EOF", ok, err)
	}
	if reservation.Bytes() != 0 || reservation.Context() != nil ||
		oldContext.BytesConsumed() != 0 || newContext.BytesConsumed() != 0 {
		t.Fatalf("reservation after successful retry: bytes=%d owner=%p old/new=%d/%d",
			reservation.Bytes(), reservation.Context(), oldContext.BytesConsumed(), newContext.BytesConsumed())
	}
	if iterator.pendingTransferErr != nil || iterator.closeErr != nil {
		t.Fatalf("successful handoff retry retained stale diagnostics: pending=%v close=%v", iterator.pendingTransferErr, iterator.closeErr)
	}
	if source.nextCalls != 1 || source.closeCalls != 1 {
		t.Fatalf("source lifecycle after retry: Next=%d Close=%d, want 1/1",
			source.nextCalls, source.closeCalls)
	}
}


func TestGroupLocalStreamingCloseRetriesReservationAfterTransferFailure(t *testing.T) {
	oldContext := NewEvaluationContextWithLimits(nil, 10, 256)
	reservation := newRetainedByteReservation(oldContext)
	const retainedBytes int64 = 64
	if err := reservation.Reserve(retainedBytes); err != nil {
		t.Fatalf("Reserve: %v", err)
	}
	if !oldContext.releaseBytes(retainedBytes) {
		t.Fatal("failed to inject source-context ledger mismatch")
	}

	source := &p2004GroupCandidateSource{}
	iterator := &localGroupStreamingIterator{
		inner:               source,
		activeRows:          []Value{NullValue()},
		retainedReservation: reservation,
		resourceContext:     oldContext,
	}
	newContext := NewEvaluationContextWithLimits(nil, 10, 256)

	if _, ok, err := iterator.Next(newContext); ok || !errors.Is(err, ErrTableRetainedResourceCleanup) {
		t.Fatalf("Next with inconsistent source ledger = (ok=%t, err=%v), want retryable transfer failure", ok, err)
	}

	firstCloseErr := iterator.Close()
	if !errors.Is(firstCloseErr, ErrTableRetainedResourceCleanup) {
		t.Fatalf("first Close = %v, want retained-reservation cleanup failure", firstCloseErr)
	}
	if iterator.retainedReservation != reservation || reservation.Context() != oldContext ||
		reservation.Bytes() != retainedBytes || source.closeCalls != 1 {
		t.Fatalf("after failed Close: token=%p owner=%p bytes=%d source closes=%d",
			iterator.retainedReservation, reservation.Context(), reservation.Bytes(), source.closeCalls)
	}

	if err := oldContext.consumeBytes(retainedBytes); err != nil {
		t.Fatalf("repair source-context ledger: %v", err)
	}
	if err := iterator.Close(); !errors.Is(err, ErrTableRetainedResourceCleanup) {
		t.Fatalf("recovered Close = %v, want stable historical cleanup diagnostic", err)
	}
	if iterator.retainedReservation != nil || reservation.Context() != nil ||
		reservation.Bytes() != 0 || oldContext.BytesConsumed() != 0 || source.closeCalls != 1 {
		t.Fatalf("after recovery: token=%p owner=%p bytes=%d context bytes=%d source closes=%d",
			iterator.retainedReservation, reservation.Context(), reservation.Bytes(),
			oldContext.BytesConsumed(), source.closeCalls)
	}
	if err := iterator.Close(); !errors.Is(err, ErrTableRetainedResourceCleanup) {
		t.Fatalf("repeated Close = %v, want stable historical cleanup diagnostic", err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("repeated Close replayed source cleanup: calls=%d, want 1", source.closeCalls)
	}
}
