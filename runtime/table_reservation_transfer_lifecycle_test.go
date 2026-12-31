package runtime

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// P10-3396: a Join handoff moves all retained tokens charged to one source
// context as a single budget operation. A destination that cannot fit the
// aggregate must not leave a subset of the iterator's state migrated.
func TestTransferRetainedReservationsIsAtomicForSharedOwner(t *testing.T) {
	source := NewEvaluationContextWithLimits(nil, 100, 256)
	tooSmall := NewEvaluationContextWithLimits(nil, 100, 100)
	destination := NewEvaluationContextWithLimits(nil, 100, 256)
	first := newRetainedByteReservation(source)
	second := newRetainedByteReservation(source)
	if err := first.Reserve(60); err != nil {
		t.Fatalf("first Reserve: %v", err)
	}
	if err := second.Reserve(60); err != nil {
		t.Fatalf("second Reserve: %v", err)
	}

	if err := transferRetainedReservations([]*retainedByteReservation{first, second}, tooSmall); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("aggregate transfer error=%v, want byte-limit error", err)
	}
	if first.Context() != source || second.Context() != source ||
		first.Bytes() != 60 || second.Bytes() != 60 {
		t.Fatalf("failed aggregate transfer changed token owners/balances: first=%p/%d second=%p/%d",
			first.Context(), first.Bytes(), second.Context(), second.Bytes())
	}
	if source.BytesConsumed() != 120 || tooSmall.BytesConsumed() != 0 {
		t.Fatalf("balances after rejected aggregate transfer: source=%d destination=%d, want 120/0",
			source.BytesConsumed(), tooSmall.BytesConsumed())
	}

	if err := transferRetainedReservations([]*retainedByteReservation{first, second}, destination); err != nil {
		t.Fatalf("aggregate transfer retry: %v", err)
	}
	if first.Context() != destination || second.Context() != destination ||
		source.BytesConsumed() != 0 || destination.BytesConsumed() != 120 {
		t.Fatalf("successful aggregate transfer ownership/balances: first=%p second=%p source=%d destination=%d",
			first.Context(), second.Context(), source.BytesConsumed(), destination.BytesConsumed())
	}
	if err := first.Release(); err != nil {
		t.Fatalf("release first: %v", err)
	}
	if err := second.Release(); err != nil {
		t.Fatalf("release second: %v", err)
	}
	if destination.BytesConsumed() != 0 {
		t.Fatalf("destination retains %d bytes after token release, want 0", destination.BytesConsumed())
	}
}

// P10-3397: a lazy deferred child must remain visible to the subtree
// reservation handoff even when its parent is the only iterator resumed.
func TestTransferRetainedReservationsTraversesDeferredIterator(t *testing.T) {
	source := NewEvaluationContextWithLimits(nil, 100, 256)
	destination := NewEvaluationContextWithLimits(nil, 100, 256)
	callbackReservation := newRetainedByteReservation(source)
	if err := callbackReservation.Reserve(48); err != nil {
		t.Fatalf("callback reservation: %v", err)
	}
	deferred := &deferredTableIterator{
		inner: &filterTableIterator{
			callbackArgumentReservations: []*retainedByteReservation{callbackReservation},
		},
	}

	if err := transferTableIteratorRetainedReservations(deferred, destination); err != nil {
		t.Fatalf("deferred subtree transfer: %v", err)
	}
	if callbackReservation.Context() != destination ||
		callbackReservation.Bytes() != 48 ||
		source.BytesConsumed() != 0 ||
		destination.BytesConsumed() != 48 {
		t.Fatalf("deferred handoff owner=%p bytes=%d source=%d destination=%d, want destination/48/0/48",
			callbackReservation.Context(), callbackReservation.Bytes(), source.BytesConsumed(), destination.BytesConsumed())
	}
	if err := callbackReservation.Release(); err != nil {
		t.Fatalf("release callback reservation: %v", err)
	}
	if destination.BytesConsumed() != 0 {
		t.Fatalf("destination retains %d bytes after release, want 0", destination.BytesConsumed())
	}
}

// P10-3411: TransformColumns retains its working set and completed output
// token on the iterator itself. A parent retry can resume without calling the
// TransformColumns child first, so both tokens must be visible to subtree handoff.
func TestTransferRetainedReservationsTraversesTransformColumnsIterator(t *testing.T) {
	source := NewEvaluationContextWithLimits(nil, 100, 512)
	destination := NewEvaluationContextWithLimits(nil, 100, 512)
	workingSet := newTableWorkingSet(source)
	if err := workingSet.Reserve(64); err != nil {
		t.Fatalf("working-set Reserve: %v", err)
	}
	pendingResult := newRetainedByteReservation(source)
	if err := pendingResult.Reserve(96); err != nil {
		t.Fatalf("pending-result Reserve: %v", err)
	}
	iterator := &transformColumnsTableIterator{
		workingSet: workingSet,
		pendingResultReservation: pendingResult,
	}

	if err := transferTableIteratorRetainedReservations(iterator, destination); err != nil {
		t.Fatalf("TransformColumns subtree transfer: %v", err)
	}
	if workingSet.reservation.Context() != destination ||
		pendingResult.Context() != destination ||
		workingSet.reservation.Bytes() != 64 ||
		pendingResult.Bytes() != 96 ||
		source.BytesConsumed() != 0 ||
		destination.BytesConsumed() != 160 {
		t.Fatalf("after handoff: working=%p/%d pending=%p/%d source/destination=%d/%d; want destination-owned 64+96 and balances 0/160",
			workingSet.reservation.Context(), workingSet.reservation.Bytes(),
			pendingResult.Context(), pendingResult.Bytes(),
			source.BytesConsumed(), destination.BytesConsumed())
	}
	if err := workingSet.Release(); err != nil {
		t.Fatalf("working-set Release: %v", err)
	}
	if err := pendingResult.Release(); err != nil {
		t.Fatalf("pending-result Release: %v", err)
	}
	if got := destination.BytesConsumed(); got != 0 {
		t.Fatalf("destination retains %d bytes after token release, want 0", got)
	}
}

// P10-3412: Group iterators own retained reservations outside their child
// iterators. Parent-triggered subtree handoff must move those tokens too.
func TestTransferRetainedReservationsTraversesGroupIterators(t *testing.T) {
	source := NewEvaluationContextWithLimits(nil, 100, 1024)
	destination := NewEvaluationContextWithLimits(nil, 100, 1024)

	newToken := func(bytes int64) *retainedByteReservation {
		t.Helper()
		token := newRetainedByteReservation(source)
		if err := token.Reserve(bytes); err != nil {
			t.Fatalf("Reserve(%d): %v", bytes, err)
		}
		return token
	}
	lazySource := newToken(32)
	lazyMaterialized := newToken(48)
	lazyChild := newToken(16)
	lazy := &groupLazyIterator{
		sourceReservation: lazySource,
		materializedReservation: lazyMaterialized,
		sourceIterator: &filterTableIterator{
			callbackArgumentReservations: []*retainedByteReservation{lazyChild},
		},
		inner: &filterTableIterator{},
	}

	if err := transferTableIteratorRetainedReservations(lazy, destination); err != nil {
		t.Fatalf("lazy Group subtree transfer: %v", err)
	}
	if lazySource.Context() != destination ||
		lazyMaterialized.Context() != destination ||
		lazyChild.Context() != destination {
		t.Fatal("lazy Group or source-child reservation did not transfer to destination")
	}
	if got := source.BytesConsumed(); got != 0 {
		t.Fatalf("source bytes after lazy Group transfer=%d, want 0", got)
	}
	if got := destination.BytesConsumed(); got != 96 {
		t.Fatalf("destination bytes after lazy Group transfer=%d, want 96", got)
	}

	localRetained := newToken(64)
	localChild := newToken(24)
	local := &localGroupStreamingIterator{
		retainedReservation: localRetained,
		inner: &filterTableIterator{
			callbackArgumentReservations: []*retainedByteReservation{localChild},
		},
	}
	if err := transferTableIteratorRetainedReservations(local, destination); err != nil {
		t.Fatalf("local Group subtree transfer: %v", err)
	}
	if localRetained.Context() != destination || localChild.Context() != destination {
		t.Fatal("local Group checkpoint or child reservation did not transfer to destination")
	}
	if got := source.BytesConsumed(); got != 0 {
		t.Fatalf("source bytes after local Group transfer=%d, want 0", got)
	}
	if got := destination.BytesConsumed(); got != 184 {
		t.Fatalf("destination bytes after Group transfers=%d, want 184", got)
	}

	for _, token := range []*retainedByteReservation{lazySource, lazyMaterialized, lazyChild, localRetained, localChild} {
		if err := token.Release(); err != nil {
			t.Fatalf("release transferred Group reservation: %v", err)
		}
	}
	if got := destination.BytesConsumed(); got != 0 {
		t.Fatalf("destination retains %d bytes after releasing Group reservations, want 0", got)
	}
}

// P10-1053: Transfer and Release must linearize on the reservation token.
// Regardless of which operation wins, no context may retain the token's charge.
func TestRetainedByteReservationConcurrentTransferAndReleaseUnrelatedCharges(t *testing.T) {
	const rounds = 128
	const owned = int64(96)
	for round := 0; round < rounds; round++ {
		origin := NewEvaluationContextWithLimits(nil, 100, 512)
		destination := NewEvaluationContextWithLimits(nil, 100, 512)
		if err := origin.consumeBytes(13); err != nil {
			t.Fatal(err)
		}
		if err := destination.consumeBytes(17); err != nil {
			t.Fatal(err)
		}
		reservation := newRetainedByteReservation(origin)
		if err := reservation.Reserve(owned); err != nil {
			t.Fatalf("round %d initial Reserve: %v", round, err)
		}

		start := make(chan struct{})
		var wg sync.WaitGroup
		var transferErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			transferErr = reservation.Transfer(destination)
		}()
		go func() {
			defer wg.Done()
			<-start
			reservation.Release()
		}()
		close(start)
		wg.Wait()

		if got := reservation.Bytes(); got != 0 {
			t.Fatalf("round %d token balance after Transfer/Release race = %d, want 0", round, got)
		}
		if got := reservation.Context(); got != nil {
			t.Fatalf("round %d token context after Release = %p, want nil (transfer error: %v)", round, got, transferErr)
		}
		if got, want := origin.BytesConsumed(), int64(13); got != want {
			t.Fatalf("round %d origin bytes = %d, want unrelated %d", round, got, want)
		}
		if got, want := destination.BytesConsumed(), int64(17); got != want {
			t.Fatalf("round %d destination bytes = %d, want unrelated %d", round, got, want)
		}
		if transferErr == nil {
			// A successful Transfer may have linearized before Release. Its
			// destination charge must nevertheless have been refunded by Release.
			if got := destination.BytesConsumed(); got != 17 {
				t.Fatalf("round %d transferred charge survived Release: %d", round, got)
			}
		}
	}
}


// P10-1963: simultaneous handoffs from one retained token must serialize as
// a chain of ownership moves. The final token owner is the only context that
// may carry the retained balance, regardless of goroutine scheduling.
func TestRetainedByteReservationConcurrentMultiContextHandoffs(t *testing.T) {
	const destinations = 32
	const owned = int64(192)
	origin := NewEvaluationContextWithLimits(nil, 100, 1024)
	contexts := make([]*EvaluationContext, destinations)
	for i := range contexts {
		contexts[i] = NewEvaluationContextWithLimits(nil, 100, 1024)
	}
	reservation := newRetainedByteReservation(origin)
	if err := reservation.Reserve(owned); err != nil {
		t.Fatalf("initial Reserve: %v", err)
	}

	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make([]error, destinations)
	for i := range contexts {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			errs[i] = reservation.Transfer(contexts[i])
		}(i)
	}
	close(start)
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("Transfer to context %d: %v", i, err)
		}
	}

	owner := reservation.Context()
	if owner == nil {
		t.Fatal("reservation lost its owner after successful concurrent handoffs")
	}
	charged := 0
	for i, ctx := range contexts {
		got := ctx.BytesConsumed()
		if ctx == owner {
			charged++
			if got != owned {
				t.Fatalf("final owner context %d has %d bytes, want %d", i, got, owned)
			}
			continue
		}
		if got != 0 {
			t.Fatalf("non-owner context %d retains %d bytes after handoffs", i, got)
		}
	}
	if charged != 1 {
		t.Fatalf("number of charged owners=%d, want exactly one", charged)
	}
	if origin.BytesConsumed() != 0 || reservation.Bytes() != owned {
		t.Fatalf("origin=%d reservation=%d, want 0/%d", origin.BytesConsumed(), reservation.Bytes(), owned)
	}
	if err := reservation.Release(); err != nil {
		t.Fatalf("Release final owner: %v", err)
	}
	for i, ctx := range contexts {
		if got := ctx.BytesConsumed(); got != 0 {
			t.Fatalf("context %d retains %d bytes after Release", i, got)
		}
	}
	if reservation.Context() != nil || reservation.Bytes() != 0 {
		t.Fatal("released token retained context or bytes")
	}
}


// P10-1964: a capacity-rejected handoff racing a valid handoff must not
// partially debit the current owner or leave a speculative destination charge.
func TestRetainedByteReservationConcurrentRejectedAndValidHandoffs(t *testing.T) {
	const rounds = 64
	const owned = int64(128)
	for round := 0; round < rounds; round++ {
		origin := NewEvaluationContextWithLimits(nil, 100, 512)
		valid := NewEvaluationContextWithLimits(nil, 100, 512)
		rejected := NewEvaluationContextWithLimits(nil, 100, owned-1)
		reservation := newRetainedByteReservation(origin)
		if err := reservation.Reserve(owned); err != nil {
			t.Fatalf("round %d Reserve: %v", round, err)
		}

		start := make(chan struct{})
		var wg sync.WaitGroup
		var validErr, rejectedErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			validErr = reservation.Transfer(valid)
		}()
		go func() {
			defer wg.Done()
			<-start
			rejectedErr = reservation.Transfer(rejected)
		}()
		close(start)
		wg.Wait()

		if validErr != nil {
			t.Fatalf("round %d valid handoff failed: %v", round, validErr)
		}
		if !errors.Is(rejectedErr, ErrEvaluationByteLimit) {
			t.Fatalf("round %d rejected handoff error=%v, want byte-limit error", round, rejectedErr)
		}
		if reservation.Context() != valid || reservation.Bytes() != owned {
			t.Fatalf("round %d token owner=%p bytes=%d, want valid=%p bytes=%d",
				round, reservation.Context(), reservation.Bytes(), valid, owned)
		}
		if origin.BytesConsumed() != 0 || valid.BytesConsumed() != owned || rejected.BytesConsumed() != 0 {
			t.Fatalf("round %d balances origin=%d valid=%d rejected=%d, want 0/%d/0",
				round, origin.BytesConsumed(), valid.BytesConsumed(), rejected.BytesConsumed(), owned)
		}
		if err := reservation.Release(); err != nil {
			t.Fatalf("round %d Release: %v", round, err)
		}
		if valid.BytesConsumed() != 0 || rejected.BytesConsumed() != 0 || origin.BytesConsumed() != 0 {
			t.Fatalf("round %d leaked balances after Release: origin=%d valid=%d rejected=%d",
				round, origin.BytesConsumed(), valid.BytesConsumed(), rejected.BytesConsumed())
		}
	}
}


// P10-3413: A Local Group may retain a nested equality checkpoint while
// comparing a lookahead key. Parent-driven subtree handoff must move it too.
func TestTransferRetainedReservationsTraversesLocalGroupEqualityCheckpoint(t *testing.T) {
	source := NewEvaluationContextWithLimits(nil, 100, 1024)
	destination := NewEvaluationContextWithLimits(nil, 100, 1024)
	groupToken := newRetainedByteReservation(source)
	equalityToken := newRetainedByteReservation(source)
	if err := groupToken.Reserve(64); err != nil {
		t.Fatalf("Group reservation Reserve: %v", err)
	}
	if err := equalityToken.Reserve(40); err != nil {
		t.Fatalf("equality reservation Reserve: %v", err)
	}
	iterator := &localGroupStreamingIterator{
		retainedReservation: groupToken,
		candidateEquality: &valueEqualityState{
			pendingReservation: equalityToken,
		},
	}

	if err := transferTableIteratorRetainedReservations(iterator, destination); err != nil {
		t.Fatalf("Local Group equality checkpoint transfer: %v", err)
	}
	if groupToken.Context() != destination || equalityToken.Context() != destination {
		t.Fatal("Local Group retained or nested equality reservation did not transfer")
	}
	if got := source.BytesConsumed(); got != 0 {
		t.Fatalf("source bytes after transfer=%d, want 0", got)
	}
	if got := destination.BytesConsumed(); got != 104 {
		t.Fatalf("destination bytes after transfer=%d, want 104", got)
	}
	if err := equalityToken.Release(); err != nil {
		t.Fatalf("release equality reservation: %v", err)
	}
	if err := groupToken.Release(); err != nil {
		t.Fatalf("release Group reservation: %v", err)
	}
	if got := destination.BytesConsumed(); got != 0 {
		t.Fatalf("destination bytes after release=%d, want 0", got)
	}
}

// P10-3414: a validator's schema index remains owned by its creating
// context during a parent-driven row handoff; row and child checkpoints move.
func TestTransferRetainedReservationsMovesRootAndNestedValidatorIndexes(t *testing.T) {
	source := NewEvaluationContextWithLimits(nil, 100, 1024)
	destination := NewEvaluationContextWithLimits(nil, 100, 1024)
	rootIndex := newRetainedByteReservation(source)
	nestedIndex := newRetainedByteReservation(source)
	pendingRow := newRetainedByteReservation(source)
	childCallback := newRetainedByteReservation(source)
	for token, size := range map[*retainedByteReservation]int64{
		rootIndex: 64, nestedIndex: 192, pendingRow: 32, childCallback: 16,
	} {
		if err := token.Reserve(size); err != nil { t.Fatalf("Reserve(%d): %v", size, err) }
	}
	iterator := &validatingTableIterator{
		indexReservation: rootIndex,
		inner: &filterTableIterator{
			callbackArgumentReservations: []*retainedByteReservation{childCallback},
			inner: &validatingTableIterator{
				indexReservation: nestedIndex,
				pendingRowReservation: pendingRow,
			},
		},
	}
	if err := transferTableIteratorRetainedReservations(iterator, destination); err != nil {
		t.Fatalf("validator subtree transfer: %v", err)
	}
	for name, token := range map[string]*retainedByteReservation{
		"root schema index": rootIndex,
		"nested schema index": nestedIndex,
		"pending normalized row": pendingRow,
		"child callback": childCallback,
	} {
		if token.Context() != destination {
			t.Fatalf("%s owner=%p, want destination context", name, token.Context())
		}
	}
	if source.BytesConsumed() != 0 || destination.BytesConsumed() != 304 {
		t.Fatalf("balances after transfer: source=%d destination=%d, want 0/304", source.BytesConsumed(), destination.BytesConsumed())
	}
	for _, token := range []*retainedByteReservation{rootIndex, nestedIndex, pendingRow, childCallback} {
		if err := token.Release(); err != nil { t.Fatalf("release reservation: %v", err) }
	}
	if source.BytesConsumed() != 0 || destination.BytesConsumed() != 0 {
		t.Fatalf("balances after release: source=%d destination=%d, want 0/0", source.BytesConsumed(), destination.BytesConsumed())
	}
}

// P10-1965: Reserve and Transfer must linearize against one another. A Reserve
// racing a handoff is charged to whichever context owns the token at the
// operation's linearization point, and the final token owner must hold the
// complete aggregate balance.
func TestRetainedByteReservationConcurrentReserveAndTransfer(t *testing.T) {
	const transferCount = 24
	const reserveCount = 48
	const initial = int64(128)
	const increment = int64(8)
	origin := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	reservation := newRetainedByteReservation(origin)
	if err := reservation.Reserve(initial); err != nil {
		t.Fatalf("initial Reserve: %v", err)
	}

	destinations := make([]*EvaluationContext, transferCount)
	for i := range destinations {
		destinations[i] = NewEvaluationContextWithLimits(nil, 100, 1<<20)
	}
	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make(chan error, transferCount+reserveCount)
	for i := range destinations {
		destination := destinations[i]
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs <- reservation.Transfer(destination)
		}()
	}
	for i := 0; i < reserveCount; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs <- reservation.Reserve(increment)
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent reservation operation: %v", err)
		}
	}

	wantBytes := initial + reserveCount*increment
	if got := reservation.Bytes(); got != wantBytes {
		t.Fatalf("reservation bytes=%d, want %d", got, wantBytes)
	}
	owner := reservation.Context()
	if owner == nil {
		t.Fatal("reservation lost owner after concurrent Reserve/Transfer")
	}
	chargedOwners := 0
	allContexts := append([]*EvaluationContext{origin}, destinations...)
	for i, ctx := range allContexts {
		got := ctx.BytesConsumed()
		if ctx == owner {
			chargedOwners++
			if got != wantBytes {
				t.Fatalf("owner context %d bytes=%d, want %d", i, got, wantBytes)
			}
		} else if got != 0 {
			t.Fatalf("non-owner context %d retains %d bytes, want 0", i, got)
		}
	}
	if chargedOwners != 1 {
		t.Fatalf("charged owner count=%d, want exactly one", chargedOwners)
	}
	if err := reservation.Release(); err != nil {
		t.Fatalf("Release: %v", err)
	}
	for i, ctx := range allContexts {
		if got := ctx.BytesConsumed(); got != 0 {
			t.Fatalf("context %d retains %d bytes after Release", i, got)
		}
	}
}


// P10-1966: Reserve racing Release either grows a live token before Release
// refunds the complete balance, or observes the released token and fails.
// A released token must never be resurrected and no context may leak bytes.
func TestRetainedByteReservationConcurrentReserveAndRelease(t *testing.T) {
	const rounds = 128
	const initial = int64(64)
	const increment = int64(16)
	for round := 0; round < rounds; round++ {
		ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
		reservation := newRetainedByteReservation(ctx)
		if err := reservation.Reserve(initial); err != nil {
			t.Fatalf("round %d initial Reserve: %v", round, err)
		}

		start := make(chan struct{})
		var wg sync.WaitGroup
		var reserveErr error
		var releaseErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			reserveErr = reservation.Reserve(increment)
		}()
		go func() {
			defer wg.Done()
			<-start
			releaseErr = reservation.Release()
		}()
		close(start)
		wg.Wait()

		if releaseErr != nil {
			t.Fatalf("round %d Release: %v", round, releaseErr)
		}
		if reserveErr != nil && !errors.Is(reserveErr, ErrEvaluationByteLimit) &&
			!strings.Contains(reserveErr.Error(), "already released") {
			t.Fatalf("round %d Reserve error=%v, want success or released-token error", round, reserveErr)
		}
		if reservation.Bytes() != 0 || reservation.Context() != nil {
			t.Fatalf("round %d released token state: bytes=%d context=%p, want 0/nil",
				round, reservation.Bytes(), reservation.Context())
		}
		if got := ctx.BytesConsumed(); got != 0 {
			t.Fatalf("round %d context retains %d bytes after concurrent Reserve/Release", round, got)
		}
		if err := reservation.Reserve(increment); err == nil {
			t.Fatalf("round %d released token accepted a later Reserve", round)
		}
		if got := ctx.BytesConsumed(); got != 0 {
			t.Fatalf("round %d context charged %d bytes after rejected post-release Reserve", round, got)
		}
	}
}


// P10-1967: retained reservations are independent ownership tokens. If a
// multi-resource handoff cannot move every token, each token must still have
// one exact owner and remain independently releasable; a failed token must not
// undo or corrupt a prior successful transfer.
func TestRetainedByteReservationsPartialHandoffFailurePreservesTokenOwnership(t *testing.T) {
	firstSource := NewEvaluationContextWithLimits(nil, 100, 256)
	secondSource := NewEvaluationContextWithLimits(nil, 100, 256)
	destination := NewEvaluationContextWithLimits(nil, 100, 100)
	first := newRetainedByteReservation(firstSource)
	second := newRetainedByteReservation(secondSource)
	if err := first.Reserve(60); err != nil {
		t.Fatalf("first Reserve: %v", err)
	}
	if err := second.Reserve(60); err != nil {
		t.Fatalf("second Reserve: %v", err)
	}

	if err := first.Transfer(destination); err != nil {
		t.Fatalf("first Transfer: %v", err)
	}
	if err := second.Transfer(destination); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("second Transfer error=%v, want byte-limit error", err)
	}
	if first.Context() != destination || first.Bytes() != 60 {
		t.Fatalf("first token owner=%p bytes=%d, want destination/60", first.Context(), first.Bytes())
	}
	if second.Context() != secondSource || second.Bytes() != 60 {
		t.Fatalf("second token owner=%p bytes=%d, want original source/60", second.Context(), second.Bytes())
	}
	if firstSource.BytesConsumed() != 0 || secondSource.BytesConsumed() != 60 || destination.BytesConsumed() != 60 {
		t.Fatalf("balances after partial handoff: firstSource=%d secondSource=%d destination=%d, want 0/60/60",
			firstSource.BytesConsumed(), secondSource.BytesConsumed(), destination.BytesConsumed())
	}

	// The successful token can be released without touching the token whose
	// transfer failed; after capacity is available, that token can retry.
	if err := first.Release(); err != nil {
		t.Fatalf("release first token: %v", err)
	}
	if destination.BytesConsumed() != 0 || secondSource.BytesConsumed() != 60 {
		t.Fatalf("balances after first release: destination=%d secondSource=%d, want 0/60",
			destination.BytesConsumed(), secondSource.BytesConsumed())
	}
	if err := second.Transfer(destination); err != nil {
		t.Fatalf("retry second Transfer after capacity refund: %v", err)
	}
	if second.Context() != destination || secondSource.BytesConsumed() != 0 || destination.BytesConsumed() != 60 {
		t.Fatalf("second token retry ownership/balances inconsistent: owner=%p source=%d destination=%d",
			second.Context(), secondSource.BytesConsumed(), destination.BytesConsumed())
	}
	if err := second.Release(); err != nil {
		t.Fatalf("release second token: %v", err)
	}
	if destination.BytesConsumed() != 0 || firstSource.BytesConsumed() != 0 || secondSource.BytesConsumed() != 0 {
		t.Fatalf("final leaked balances: firstSource=%d secondSource=%d destination=%d",
			firstSource.BytesConsumed(), secondSource.BytesConsumed(), destination.BytesConsumed())
	}
}


// P10-3473: parent-driven reservation handoff must descend through expansion
// adapters. They own child cursors directly rather than exposing them through
// the common single-child iterator wrappers.
func TestTransferRetainedReservationsTraversesExpandAdapters(t *testing.T) {
	source := NewEvaluationContextWithLimits(nil, 100, 4096)
	destination := NewEvaluationContextWithLimits(nil, 100, 4096)
	newIndex := func(bytes int64) *retainedByteReservation {
		t.Helper()
		token := newRetainedByteReservation(source)
		if err := token.Reserve(bytes); err != nil {
			t.Fatalf("Reserve(%d): %v", bytes, err)
		}
		return token
	}

	rootListIndex := newIndex(64)
	listChildIndex := newIndex(128)
	listRoot := &validatingTableIterator{
		indexReservation: rootListIndex,
		inner: &expandListColumnIterator{
			inner: &validatingTableIterator{indexReservation: listChildIndex},
		},
	}
	if err := transferTableIteratorRetainedReservations(listRoot, destination); err != nil {
		t.Fatalf("ExpandList subtree transfer: %v", err)
	}
	if rootListIndex.Context() != destination {
		t.Fatalf("ExpandList root schema index owner=%p, want destination=%p; source=%d destinationBytes=%d tokenBytes=%d", rootListIndex.Context(), destination, source.BytesConsumed(), destination.BytesConsumed(), rootListIndex.Bytes())
	}
	if listChildIndex.Context() != destination {
		t.Fatalf("ExpandList child schema index owner=%p, want destination=%p; source=%d destinationBytes=%d tokenBytes=%d", listChildIndex.Context(), destination, source.BytesConsumed(), destination.BytesConsumed(), listChildIndex.Bytes())
	}

	rootTableIndex := newIndex(64)
	outerIndex := newIndex(128)
	nestedIndex := newIndex(192)
	tableRoot := &validatingTableIterator{
		indexReservation: rootTableIndex,
		inner: &expandTableColumnIterator{
			outer:  &validatingTableIterator{indexReservation: outerIndex},
			nested: &validatingTableIterator{indexReservation: nestedIndex},
		},
	}
	if err := transferTableIteratorRetainedReservations(tableRoot, destination); err != nil {
		t.Fatalf("ExpandTable subtree transfer: %v", err)
	}
	if rootTableIndex.Context() != destination || outerIndex.Context() != destination || nestedIndex.Context() != destination {
		t.Fatal("ExpandTable transfer did not move the root and both child schema indexes")
	}

	for _, token := range []*retainedByteReservation{rootListIndex, listChildIndex, rootTableIndex, outerIndex, nestedIndex} {
		if err := token.Release(); err != nil {
			t.Fatalf("release reservation: %v", err)
		}
	}
	if source.BytesConsumed() != 0 || destination.BytesConsumed() != 0 {
		t.Fatalf("balances after release: source=%d destination=%d, want 0/0", source.BytesConsumed(), destination.BytesConsumed())
	}
}


// P10-3578: overlapping multi-token handoffs can be reached through
// different iterator roots. Opposite traversal order must not deadlock.
func TestTransferRetainedReservationsConcurrentOppositeOrder(t *testing.T) {
	const rounds = 64
	for round := 0; round < rounds; round++ {
		source := NewEvaluationContextWithLimits(nil, 100, 1024)
		left := NewEvaluationContextWithLimits(nil, 100, 1024)
		right := NewEvaluationContextWithLimits(nil, 100, 1024)
		first := newRetainedByteReservation(source)
		second := newRetainedByteReservation(source)
		if err := first.Reserve(32); err != nil {
			t.Fatalf("round %d first Reserve: %v", round, err)
		}
		if err := second.Reserve(48); err != nil {
			t.Fatalf("round %d second Reserve: %v", round, err)
		}

		start := make(chan struct{})
		done := make(chan []error, 1)
		go func() {
			var wg sync.WaitGroup
			errs := make([]error, 2)
			wg.Add(2)
			go func() {
				defer wg.Done()
				<-start
				errs[0] = transferRetainedReservations([]*retainedByteReservation{first, second}, left)
			}()
			go func() {
				defer wg.Done()
				<-start
				errs[1] = transferRetainedReservations([]*retainedByteReservation{second, first}, right)
			}()
			wg.Wait()
			done <- errs
		}()
		close(start)
		select {
		case errs := <-done:
			for i, err := range errs {
				if err != nil {
					t.Fatalf("round %d handoff %d: %v", round, i, err)
				}
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("round %d opposite-order retained handoffs deadlocked", round)
		}

		owner := first.Context()
		if owner == nil || second.Context() != owner {
			t.Fatalf("round %d tokens have split owners: first=%p second=%p", round, first.Context(), second.Context())
		}
		if first.Bytes() != 32 || second.Bytes() != 48 {
			t.Fatalf("round %d token balances=%d/%d, want 32/48", round, first.Bytes(), second.Bytes())
		}
		if source.BytesConsumed() != 0 {
			t.Fatalf("round %d source retains %d bytes", round, source.BytesConsumed())
		}
		if owner.BytesConsumed() != 80 {
			t.Fatalf("round %d final owner balance=%d, want 80", round, owner.BytesConsumed())
		}
		other := left
		if owner == left {
			other = right
		}
		if other.BytesConsumed() != 0 {
			t.Fatalf("round %d non-owner context retains %d bytes", round, other.BytesConsumed())
		}
		if err := first.Release(); err != nil {
			t.Fatalf("round %d release first: %v", round, err)
		}
		if err := second.Release(); err != nil {
			t.Fatalf("round %d release second: %v", round, err)
		}
		if owner.BytesConsumed() != 0 {
			t.Fatalf("round %d owner retains %d bytes after release", round, owner.BytesConsumed())
		}
	}
}


// P10-3579: mixed token sets must remain idempotent across nils, duplicates,
// released tokens, zero-byte tokens, and tokens already owned by the target.
func TestTransferRetainedReservationsMixedTokenSetIsIdempotent(t *testing.T) {
	source := NewEvaluationContextWithLimits(nil, 100, 512)
	destination := NewEvaluationContextWithLimits(nil, 100, 512)

	liveSource := newRetainedByteReservation(source)
	if err := liveSource.Reserve(32); err != nil {
		t.Fatalf("live source Reserve: %v", err)
	}
	liveDestination := newRetainedByteReservation(destination)
	if err := liveDestination.Reserve(16); err != nil {
		t.Fatalf("live destination Reserve: %v", err)
	}
	zeroByte := newRetainedByteReservation(source)
	released := newRetainedByteReservation(source)
	if err := released.Reserve(8); err != nil {
		t.Fatalf("released Reserve: %v", err)
	}
	if err := released.Release(); err != nil {
		t.Fatalf("released token Release: %v", err)
	}

	if err := transferRetainedReservations([]*retainedByteReservation{
		nil,
		liveSource,
		liveSource,
		liveDestination,
		zeroByte,
		released,
		nil,
	}, destination); err != nil {
		t.Fatalf("mixed token transfer: %v", err)
	}

	if liveSource.Context() != destination || liveSource.Bytes() != 32 {
		t.Fatalf("source token owner=%p bytes=%d, want destination/32", liveSource.Context(), liveSource.Bytes())
	}
	if liveDestination.Context() != destination || liveDestination.Bytes() != 16 {
		t.Fatalf("destination token owner=%p bytes=%d, want destination/16", liveDestination.Context(), liveDestination.Bytes())
	}
	if zeroByte.Context() != destination || zeroByte.Bytes() != 0 {
		t.Fatalf("zero-byte token owner=%p bytes=%d, want destination/0", zeroByte.Context(), zeroByte.Bytes())
	}
	if released.Context() != nil || released.Bytes() != 0 {
		t.Fatalf("released token was resurrected: owner=%p bytes=%d", released.Context(), released.Bytes())
	}
	if got := source.BytesConsumed(); got != 0 {
		t.Fatalf("source balance after transfer=%d, want 0", got)
	}
	if got := destination.BytesConsumed(); got != 48 {
		t.Fatalf("destination balance after transfer=%d, want 48 (no duplicate charge)", got)
	}

	for name, token := range map[string]*retainedByteReservation{
		"live source": liveSource, "live destination": liveDestination, "zero byte": zeroByte,
	} {
		if err := token.Release(); err != nil {
			t.Fatalf("release %s token: %v", name, err)
		}
	}
	if got := destination.BytesConsumed(); got != 0 {
		t.Fatalf("destination balance after releases=%d, want 0", got)
	}
	if got := source.BytesConsumed(); got != 0 {
		t.Fatalf("source balance after releases=%d, want 0", got)
	}
	if released.Context() != nil || released.Bytes() != 0 {
		t.Fatalf("released token changed after batch cleanup: owner=%p bytes=%d", released.Context(), released.Bytes())
	}
}

// P10-3608 follow-up 22: parent-driven handoff must traverse the complete
// Join -> Group -> Distinct chain, including each operator's independent
// retained token and the nested comparer checkpoint.
func TestTransferRetainedReservationsTraversesJoinGroupDistinctChain(t *testing.T) {
	source := NewEvaluationContextWithLimits(nil, 100, 1024)
	destination := NewEvaluationContextWithLimits(nil, 100, 1024)
	newToken := func(bytes int64) *retainedByteReservation {
		t.Helper()
		token := newRetainedByteReservation(source)
		if err := token.Reserve(bytes); err != nil {
			t.Fatalf("Reserve(%d): %v", bytes, err)
		}
		return token
	}

	joinIndex := newToken(64)
	joinMatchTracking := newToken(16)
	joinFallbackKeys := newToken(24)
	joinOutput := newToken(32)
	joinPublishedOutput := newToken(20)
	groupRetained := newToken(48)
	distinctIndex := newToken(56)
	distinctComparer := newToken(40)
	distinctCallback := newToken(8)
	leafCallback := newToken(12)

	leaf := &filterTableIterator{
		callbackArgumentReservations: []*retainedByteReservation{leafCallback},
	}
	distinct := &distinctTableIterator{
		inner:                       leaf,
		seen:                        make(map[string]struct{}),
		resourceReservation:         distinctIndex,
		pendingEquality:             &valueEqualityState{pendingReservation: distinctComparer},
		callbackArgumentReservations: []*retainedByteReservation{distinctCallback},
	}
	group := &localGroupStreamingIterator{
		inner:               distinct,
		retainedReservation: groupRetained,
	}
	join := &streamJoinIterator{
		left:                             group,
		indexReservation:                 joinIndex,
		matchTrackingReservation:         joinMatchTracking,
		fallbackLeftKeyValuesReservation: joinFallbackKeys,
		outputReservation:                joinOutput,
		publishedOutputReservation:       joinPublishedOutput,
	}

	if err := transferTableIteratorRetainedReservations(join, destination); err != nil {
		t.Fatalf("Join -> Group -> Distinct subtree transfer: %v", err)
	}
	tokens := map[string]*retainedByteReservation{
		"Join index":                    joinIndex,
		"Join match tracking":            joinMatchTracking,
		"Join fallback keys":             joinFallbackKeys,
		"Join output":                    joinOutput,
		"Join parent-held published row": joinPublishedOutput,
		"Group retained checkpoint":      groupRetained,
		"Distinct index":                 distinctIndex,
		"Distinct comparer":              distinctComparer,
		"leaf callback":                  leafCallback,
	}
	var wantBytes int64
	for name, token := range tokens {
		if token.Context() != destination {
			t.Fatalf("%s owner=%p, want destination context", name, token.Context())
		}
		wantBytes += token.Bytes()
	}
	// Distinct comparer callback charges are cumulative work owned by the
	// EvaluationContext that invoked them; unlike retained index/equality
	// state, this synthetic callback token must remain with the source owner.
	if distinctCallback.Context() != source || source.BytesConsumed() != distinctCallback.Bytes() {
		t.Fatalf("Distinct callback owner/balance=%p/%d, want source/%d",
			distinctCallback.Context(), source.BytesConsumed(), distinctCallback.Bytes())
	}
	if got := destination.BytesConsumed(); got != wantBytes {
		t.Fatalf("destination bytes after nested handoff=%d, want %d", got, wantBytes)
	}
	// The parent now finishes consuming the retained Join row. Its published
	// output token must be releasable from the new owner exactly once.
	publishedOutputBytes := joinPublishedOutput.Bytes()
	if err := releaseOwnedTableIteratorRow(join); err != nil {
		t.Fatalf("release parent-held Join row: %v", err)
	}
	if join.publishedOutputReservation != nil {
		t.Fatal("Join kept published output reservation after parent released its row")
	}
	if got, want := destination.BytesConsumed(), wantBytes-publishedOutputBytes; got != want {
		t.Fatalf("destination bytes after published-row release=%d, want %d", got, want)
	}
	delete(tokens, "Join parent-held published row")

	for name, token := range tokens {
		if err := token.Release(); err != nil {
			t.Fatalf("release %s: %v", name, err)
		}
	}
	if source.BytesConsumed() != distinctCallback.Bytes() {
		t.Fatalf("source balance after retained releases=%d, want invocation-owned callback bytes %d",
			source.BytesConsumed(), distinctCallback.Bytes())
	}
	if err := distinctCallback.Release(); err != nil {
		t.Fatalf("release invocation-owned Distinct callback token: %v", err)
	}
	if source.BytesConsumed() != 0 || destination.BytesConsumed() != 0 {
		t.Fatalf("balances after nested release: source=%d destination=%d, want 0/0",
			source.BytesConsumed(), destination.BytesConsumed())
	}
}


// Equality frames own nested table iterators as well as their own frame token.
// A parent subtree handoff must include both sides in one atomic admission.
func TestTransferRetainedReservationsTraversesNestedEqualityIteratorsAtomically(t *testing.T) {
	for _, test := range []struct {
		name string
		root func(*valueEqualityState) TableRowIterator
	}{
		{name: "local Group", root: func(state *valueEqualityState) TableRowIterator {
			return &localGroupStreamingIterator{candidateEquality: state}
		}},
		{name: "Distinct", root: func(state *valueEqualityState) TableRowIterator {
			return &distinctTableIterator{pendingEquality: state}
		}},
		{name: "Join", root: func(state *valueEqualityState) TableRowIterator {
			return &streamJoinIterator{pendingEquality: state}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			source := NewEvaluationContextWithLimits(nil, 100, 256)
			tooSmall := NewEvaluationContextWithLimits(nil, 100, 64)
			destination := NewEvaluationContextWithLimits(nil, 100, 80)

			frame := newRetainedByteReservation(source)
			if err := frame.Reserve(32); err != nil { t.Fatalf("frame Reserve: %v", err) }
			child := newRetainedByteReservation(source)
			if err := child.Reserve(48); err != nil { t.Fatalf("child Reserve: %v", err) }
			nested := &validatingTableIterator{
				inner: &filterTableIterator{
					callbackArgumentReservations: []*retainedByteReservation{child},
				},
			}
			state := &valueEqualityState{
				pendingReservation: frame,
				pending: []valueEqualityPair{{leftTableIterator: nested}},
			}
			root := test.root(state)

			if err := transferTableIteratorRetainedReservations(root, tooSmall); !errors.Is(err, ErrEvaluationByteLimit) {
				t.Fatalf("undersized nested equality handoff = %v, want byte-limit failure", err)
			}
			if frame.Context() != source || child.Context() != source ||
				frame.Bytes() != 32 || child.Bytes() != 48 ||
				source.BytesConsumed() != 80 || tooSmall.BytesConsumed() != 0 {
				t.Fatalf("rejected handoff partially moved equality resources: frame=%p/%d child=%p/%d balances=%d/%d",
					frame.Context(), frame.Bytes(), child.Context(), child.Bytes(),
					source.BytesConsumed(), tooSmall.BytesConsumed())
			}

			if err := transferTableIteratorRetainedReservations(root, destination); err != nil {
				t.Fatalf("nested equality handoff retry: %v", err)
			}
			if frame.Context() != destination || child.Context() != destination ||
				source.BytesConsumed() != 0 || destination.BytesConsumed() != 80 {
				t.Fatalf("successful handoff did not move complete equality subtree: frame=%p child=%p balances=%d/%d",
					frame.Context(), child.Context(), source.BytesConsumed(), destination.BytesConsumed())
			}
			if err := frame.Release(); err != nil { t.Fatalf("release equality frame: %v", err) }
			if err := child.Release(); err != nil { t.Fatalf("release nested child: %v", err) }
			if destination.BytesConsumed() != 0 { t.Fatalf("destination retains %d bytes after cleanup", destination.BytesConsumed()) }
		})
	}
}
