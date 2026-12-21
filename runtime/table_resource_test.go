package runtime

import (
	"errors"
	"sync"
	"testing"
)

func TestChargeTableResourceUpdatesBudgetAndStatsTogether(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 128)
	stats := newTableExecutionStats()
	if err := chargeTableResource(ctx, stats, "Distinct", tableResourceDistinctHashIndex, 64, 0); err != nil {
		t.Fatal(err)
	}
	if ctx.BytesConsumed() != 64 {
		t.Fatalf("budget consumed=%d, want 64", ctx.BytesConsumed())
	}
	got := stats.Snapshot().Operators["Distinct"]
	if got.DistinctHashIndexBytes != 64 {
		t.Fatalf("stats=%#v, want 64 distinct bytes", got)
	}
}

func TestChargeTableResourceDoesNotRecordFailedBudgetCharge(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 16)
	stats := newTableExecutionStats()
	err := chargeTableResource(ctx, stats, "Join", tableResourceJoinHashIndex, 32, 0)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("error=%v, want byte budget error", err)
	}
	if ctx.BytesConsumed() != 0 {
		t.Fatalf("failed charge consumed %d bytes", ctx.BytesConsumed())
	}
	if got := stats.Snapshot().Operators["Join"].JoinHashIndexBytes; got != 0 {
		t.Fatalf("failed charge recorded %d bytes", got)
	}
}

func TestChargeTableResourceTracksGroupRowsAndRejectsInvalidCharges(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 128)
	stats := newTableExecutionStats()
	if err := chargeTableResource(ctx, stats, "Group", tableResourceGroupRetained, 24, 1); err != nil {
		t.Fatal(err)
	}
	got := stats.Snapshot().Operators["Group"]
	if got.GroupRetainedRows != 1 || got.GroupRetainedBytes != 24 {
		t.Fatalf("group stats=%#v", got)
	}
	if err := chargeTableResource(ctx, stats, "Group", tableResourceGroupRetained, -1, 0); err == nil {
		t.Fatal("negative resource charge unexpectedly succeeded")
	}
	if err := chargeTableResource(ctx, stats, "Group", tableResourceKind(255), 8, 0); err == nil {
		t.Fatal("unknown resource kind unexpectedly succeeded")
	}
	if ctx.BytesConsumed() != 24 {
		t.Fatalf("invalid charges changed budget to %d", ctx.BytesConsumed())
	}
}


func TestTableWorkingSetReleasesReservationsOnSuccessAndFailure(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 128)
	working := newTableWorkingSet(ctx)
	if err := working.Reserve(32); err != nil { t.Fatal(err) }
	if err := working.Reserve(16); err != nil { t.Fatal(err) }
	if got := ctx.BytesConsumed(); got != 48 { t.Fatalf("reserved bytes=%d, want 48", got) }
	if err := working.Reserve(128); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("overflowing budget reservation error=%v, want byte limit", err)
	}
	if got := ctx.BytesConsumed(); got != 48 { t.Fatalf("failed reservation changed budget to %d", got) }
	working.Release()
	working.Release()
	if got := ctx.BytesConsumed(); got != 0 { t.Fatalf("bytes after idempotent release=%d, want 0", got) }
}

func TestTableWorkingSetRejectsNegativeReservation(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 128)
	working := newTableWorkingSet(ctx)
	if err := working.Reserve(-1); err == nil { t.Fatal("negative reservation unexpectedly succeeded") }
	if got := ctx.BytesConsumed(); got != 0 { t.Fatalf("negative reservation consumed %d bytes", got) }
}

func TestTableWorkingSetReserveItemsChecksMultiplicationOverflow(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	working := newTableWorkingSet(ctx)
	maxInt := int(^uint(0) >> 1)
	if err := working.ReserveItems(maxInt, 2); err == nil {
		t.Fatal("overflowing item reservation unexpectedly succeeded")
	}
	if got := ctx.BytesConsumed(); got != 0 { t.Fatalf("overflow consumed %d bytes, want 0", got) }
	if err := working.ReserveItems(3, 16); err != nil { t.Fatal(err) }
	if got := ctx.BytesConsumed(); got != 48 { t.Fatalf("reserved bytes=%d, want 48", got) }
	working.Release()
	if got := ctx.BytesConsumed(); got != 0 { t.Fatalf("bytes after release=%d, want 0", got) }
}


func TestSharedHashIndexAccountingEstimates(t *testing.T) {
	if tableHashIndexBaseBytes != 64 {
		t.Fatalf("hash index base=%d, want 64", tableHashIndexBaseBytes)
	}
	if tableHashIndexRowSlotBytes != 8 {
		t.Fatalf("hash index row slot=%d, want 8", tableHashIndexRowSlotBytes)
	}
	for _, key := range []string{"", "a", "a moderately long encoded key"} {
		if got, want := tableHashIndexKeyEntryBytes(key), int64(len(key))+88; got != want {
			t.Errorf("shared hash entry bytes for %q = %d, want %d", key, got, want)
		}
		if got, want := distinctHashIndexKeyEntryBytes(key), int64(len(key))+96; got != want {
			t.Errorf("distinct hash entry bytes for %q = %d, want %d", key, got, want)
		}
	}
}


func TestTableSliceGrowthSlackUsesGeometricCapacity(t *testing.T) {
	tests := []struct {
		name string
		current, required int
		elementBytes int64
		wantCapacity int
		wantSlack int64
	}{
		{"first slot", 0, 1, 8, 1, 0},
		{"second slot", 1, 2, 8, 2, 0},
		{"third slot", 2, 3, 8, 4, 8},
		{"fifth slot", 4, 5, 8, 8, 24},
		{"already sufficient", 8, 7, 8, 8, 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			capacity, slack := tableSliceGrowthSlack(test.current, test.required, test.elementBytes)
			if capacity != test.wantCapacity || slack != test.wantSlack {
				t.Fatalf("growth(%d,%d)=(%d,%d), want (%d,%d)", test.current, test.required, capacity, slack, test.wantCapacity, test.wantSlack)
			}
		})
	}
}


func TestTableWorkingSetRejectsNilContextEvenForZeroReservation(t *testing.T) {
	working := newTableWorkingSet(nil)
	if err := working.Reserve(0); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("zero-byte reservation error = %v, want byte-limit error", err)
	}
	if err := working.Reserve(1); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("positive reservation error = %v, want byte-limit error", err)
	}
	working.Release()
}


func TestTableWorkingSetSupportsPartialRefundAndReuse(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 256)
	working := newTableWorkingSet(ctx)
	if err := working.Reserve(128); err != nil { t.Fatal(err) }
	if err := working.ReleaseBytes(96); err != nil { t.Fatal(err) }
	if got := ctx.BytesConsumed(); got != 32 { t.Fatalf("bytes after partial refund=%d, want 32", got) }
	if err := working.Reserve(64); err != nil { t.Fatal(err) }
	if got := ctx.BytesConsumed(); got != 96 { t.Fatalf("bytes after reuse=%d, want 96", got) }
	working.Release()
	if got := ctx.BytesConsumed(); got != 0 { t.Fatalf("bytes after final release=%d, want 0", got) }
}


func TestTableWorkingSetReserveItemsRespectsLifecycleForZeroCostRequests(t *testing.T) {
	if err := (*tableWorkingSet)(nil).ReserveItems(0, 8); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("nil working set zero-item request error = %v, want byte-limit error", err)
	}
	if err := newTableWorkingSet(nil).ReserveItems(0, 8); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("nil-context zero-item request error = %v, want byte-limit error", err)
	}

	ctx := NewEvaluationContextWithLimits(nil, 100, 256)
	working := newTableWorkingSet(ctx)
	if err := working.ReserveItems(0, 8); err != nil {
		t.Fatalf("active zero-item request: %v", err)
	}
	if err := working.ReserveItems(4, 0); err != nil {
		t.Fatalf("active zero-byte-per-item request: %v", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("zero-cost requests charged %d bytes, want 0", got)
	}
	working.Release()
	for _, request := range []struct {
		count int
		bytes int64
	}{{0, 8}, {4, 0}, {0, 0}} {
		if err := working.ReserveItems(request.count, request.bytes); err == nil {
			t.Errorf("released working set accepted ReserveItems(%d, %d)", request.count, request.bytes)
		}
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("released zero-cost requests changed budget to %d", got)
	}
}


func TestTableWorkingSetConcurrentReserveAndRefundSameOwner(t *testing.T) {
	const workers = 64
	const rounds = 32
	const charge = int64(3)
	const unrelated = int64(19)
	ctx := NewEvaluationContextWithLimits(nil, 100, workers*charge+unrelated)
	if err := ctx.consumeBytes(unrelated); err != nil {
		t.Fatal(err)
	}
	working := newTableWorkingSet(ctx)
	for round := 0; round < rounds; round++ {
		var reserveWG sync.WaitGroup
		reserveWG.Add(workers)
		errs := make(chan error, workers)
		for i := 0; i < workers; i++ {
			go func() {
				defer reserveWG.Done()
				errs <- working.Reserve(charge)
			}()
		}
		reserveWG.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Fatalf("round %d concurrent reserve: %v", round, err)
			}
		}
		wantOwned := int64(workers) * charge
		if got := working.reservation.Bytes(); got != wantOwned {
			t.Fatalf("round %d token balance after reserve = %d, want %d", round, got, wantOwned)
		}
		if got := ctx.BytesConsumed(); got != unrelated+wantOwned {
			t.Fatalf("round %d context bytes after reserve = %d, want %d", round, got, unrelated+wantOwned)
		}

		var refundWG sync.WaitGroup
		refundWG.Add(workers)
		refundErrs := make(chan error, workers)
		for i := 0; i < workers; i++ {
			go func() {
				defer refundWG.Done()
				refundErrs <- working.ReleaseBytes(charge)
			}()
		}
		refundWG.Wait()
		close(refundErrs)
		for err := range refundErrs {
			if err != nil {
				t.Fatalf("round %d concurrent refund: %v", round, err)
			}
		}
		if got := working.reservation.Bytes(); got != 0 {
			t.Fatalf("round %d token balance after refund = %d, want 0", round, got)
		}
		if got := ctx.BytesConsumed(); got != unrelated {
			t.Fatalf("round %d context bytes after refund = %d, want unrelated %d", round, got, unrelated)
		}
	}
	working.Release()
	ctx.releaseBytes(unrelated)
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("context bytes after cleanup = %d, want 0", got)
	}
}


func TestTableSliceGrowthSlackSaturatesOnByteOverflow(t *testing.T) {
	maxInt := int(^uint(0) >> 1)
	maxInt64 := int64(^uint64(0) >> 1)
	capacity, slack := tableSliceGrowthSlack(1, maxInt/4+1, maxInt64)
	if capacity <= maxInt/4+1 {
		t.Fatalf("capacity=%d, want geometric capacity above required length", capacity)
	}
	if slack != maxInt64 {
		t.Fatalf("overflowing slack=%d, want saturated MaxInt64", slack)
	}
	capacity, slack = tableSliceGrowthSlack(1, maxInt/4+1, -1)
	if capacity <= maxInt/4+1 || slack != maxInt64 {
		t.Fatalf("negative element estimate result=(%d,%d), want capacity above required and saturated MaxInt64", capacity, slack)
	}
	capacity, slack = tableSliceGrowthSlack(8, 4, -1)
	if capacity != 8 || slack != maxInt64 {
		t.Fatalf("negative element estimate without growth=(%d,%d), want (8, MaxInt64)", capacity, slack)
	}
	_, slack = tableSliceGrowthSlack(1, 2, 0)
	if slack != 0 {
		t.Fatalf("zero-size element slack=%d, want 0", slack)
	}
}

func TestTableResourceByteEstimatesRejectIntegerOverflow(t *testing.T) {
	maxInt64 := int64(^uint64(0) >> 1)
	if got := tableKeyEntryBytes(int(^uint(0)>>1), tableHashIndexKeyEntryOverheadBytes); got != maxInt64 { t.Fatalf("hash key estimate=%d, want MaxInt64", got) }
	if got := tableKeyEntryBytes(10, 20); got != 30 { t.Fatalf("normal key estimate=%d, want 30", got) }
	if got := tableKeyEntryBytes(-1, 20); got != maxInt64 { t.Fatalf("negative key length estimate=%d, want MaxInt64", got) }
	if got, err := tableRetainedRowBytes(int(^uint(0)>>1)); err == nil || got != 0 { t.Fatalf("overflowing retained rows=(%d,%v), want (0,error)", got, err) }
	if got, err := tableRetainedRowBytes(7); err != nil || got != 168 { t.Fatalf("normal retained rows=(%d,%v), want (168,nil)", got, err) }
	if got, err := tableRetainedRowBytes(-1); err == nil || got != 0 { t.Fatalf("negative retained rows=(%d,%v), want (0,error)", got, err) }
}


func TestTableWorkingSetConcurrentReserveItemsAndReleaseLifecycle(t *testing.T) {
	const rounds = 128
	for round := 0; round < rounds; round++ {
		ctx := NewEvaluationContextWithLimits(nil, 100, 256)
		working := newTableWorkingSet(ctx)
		start := make(chan struct{})
		var wg sync.WaitGroup
		var reserveErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			reserveErr = working.ReserveItems(4, 8)
		}()
		go func() {
			defer wg.Done()
			<-start
			working.Release()
		}()
		close(start)
		wg.Wait()

		if got := working.reservation.Bytes(); got != 0 {
			t.Fatalf("round %d working-set balance after ReserveItems/Release race = %d, want 0 (ReserveItems error: %v)", round, got, reserveErr)
		}
		if got := ctx.BytesConsumed(); got != 0 {
			t.Fatalf("round %d context bytes after ReserveItems/Release race = %d, want 0", round, got)
		}
		if err := working.ReserveItems(1, 1); err == nil {
			t.Fatalf("round %d released working set accepted a later reservation", round)
		}
	}
}

func TestTableWorkingSetRejectsNegativeItemEstimatesWithoutCharging(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 256)
	working := newTableWorkingSet(ctx)
	for _, request := range []struct {
		count int
		bytes int64
	}{
		{-1, 8},
		{1, -8},
		{-1, -8},
	} {
		if err := working.ReserveItems(request.count, request.bytes); err == nil {
			t.Errorf("ReserveItems(%d, %d) unexpectedly succeeded", request.count, request.bytes)
		}
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("invalid item estimates charged %d bytes, want 0", got)
	}
	working.Release()
}


func TestTableIndexAppendReservationIncludesGeometricCapacitySlack(t *testing.T) {
	tests := []struct {
		name string
		length, capacity int
		elementBytes int64
		wantCapacity int
		wantCharge int64
	}{
		{"first entry", 0, 0, 8, 1, 8},
		{"second entry", 1, 1, 8, 2, 8},
		{"third entry grows to four", 2, 2, 8, 4, 16},
		{"append within capacity", 2, 4, 8, 4, 8},
		{"fifth entry grows to eight", 4, 4, 8, 8, 32},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			capacity, charge, err := tableIndexAppendReservation(test.length, test.capacity, test.elementBytes)
			if err != nil { t.Fatal(err) }
			if capacity != test.wantCapacity || charge != test.wantCharge {
				t.Fatalf("reservation=(capacity %d, charge %d), want (%d, %d)", capacity, charge, test.wantCapacity, test.wantCharge)
			}
		})
	}
}

func TestTableIndexAppendReservationRejectsInvalidAndOverflowingInputs(t *testing.T) {
	for _, test := range []struct {
		name string
		length, capacity int
		elementBytes int64
	}{
		{"negative length", -1, 0, 8},
		{"negative capacity", 0, -1, 8},
		{"length exceeds capacity", 2, 1, 8},
		{"negative element size", 0, 0, -1},
		{"length increment overflow", int(^uint(0)>>1), int(^uint(0)>>1), 8},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, _, err := tableIndexAppendReservation(test.length, test.capacity, test.elementBytes); err == nil {
				t.Fatal("invalid append estimate unexpectedly succeeded")
			}
		})
	}
	_, charge, err := tableIndexAppendReservation(0, 0, int64(^uint64(0)>>1))
	if err != nil { t.Fatalf("saturating charge: %v", err) }
	if charge != int64(^uint64(0)>>1) { t.Fatalf("overflowing charge=%d, want MaxInt64", charge) }
}


func TestTableWorkingSetReserveItemsOverflowPreservesExistingBalance(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	working := newTableWorkingSet(ctx)
	if err := working.Reserve(32); err != nil { t.Fatal(err) }
	maxInt := int(^uint(0) >> 1)
	if err := working.ReserveItems(maxInt, 24); err == nil {
		t.Fatal("overflowing item reservation unexpectedly succeeded")
	}
	if got := ctx.BytesConsumed(); got != 32 {
		t.Fatalf("overflow changed existing reservation: got %d bytes, want 32", got)
	}
	if err := working.ReserveItems(2, 24); err != nil {
		t.Fatalf("valid reservation after rejected overflow: %v", err)
	}
	if got := ctx.BytesConsumed(); got != 80 {
		t.Fatalf("bytes after valid retry = %d, want 80", got)
	}
	working.Release()
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after release = %d, want 0", got)
	}
}

func TestTableSliceGrowthSlackHandlesNearMaxIntCapacity(t *testing.T) {
	maxInt := int(^uint(0) >> 1)
	current := maxInt/2 + 1
	capacity, slack := tableSliceGrowthSlack(current, current+1, 24)
	if capacity != current+1 || slack != 0 {
		t.Fatalf("near-limit growth = (%d, %d), want (%d, 0)", capacity, slack, current+1)
	}
}
