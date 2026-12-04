package runtime

import (
	"errors"
	"testing"
)

func TestStreamJoinCloseReleasesBuildSnapshotAndIndexReservations(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(99)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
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

	ctx := NewEvaluationContextWithLimits(nil, 100, 4096)
	if _, ok, err := iterator.Next(ctx); err != nil || ok {
		t.Fatalf("Next = (ok=%v, err=%v); want clean exhaustion", ok, err)
	}
	if got := ctx.BytesConsumed(); got == 0 {
		t.Fatal("Join did not retain its build snapshot/index reservations before Close")
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after Close = %d; want all Join-owned snapshot/index reservations released", got)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("repeated Close: %v", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after repeated Close = %d; want 0", got)
	}
}

func TestStreamJoinPermanentBuildKeyFailureReleasesSnapshotReservation(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	buildFailure := errors.New("build key evaluation failed")
	rightRow := lazyRecordValue([]LazyRecordField{
		{Name: "key", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return Value{}, buildFailure
		})},
	})
	right, err := TableFromRecords([]Value{rightRow})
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

	ctx := NewEvaluationContextWithLimits(nil, 100, 4096)
	if _, ok, got := iterator.Next(ctx); ok || !errors.Is(got, buildFailure) {
		t.Fatalf("Next = (ok=%v, err=%v); want permanent build-key error", ok, got)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after terminal build failure = %d; want snapshot/index reservations released", got)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close after terminal failure: %v", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after repeated cleanup = %d; want 0", got)
	}
}


func TestStreamJoinCloseErrorStillReleasesAllRetainedBuildState(t *testing.T) {
	closeFailure := errors.New("join probe source close failed")
	left, err := NewLazyTable([]TableColumn{{Name: "id", TypeName: "number"}}, func() (TableRowIterator, error) {
		return &lifecycleGroupIterator{closeErr: closeFailure}, nil
	})
	if err != nil { t.Fatal(err) }
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
	})
	if err != nil { t.Fatal(err) }
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil { t.Fatal(err) }
	iterator, err := joined.Iterate()
	if err != nil { t.Fatal(err) }

	ctx := NewEvaluationContextWithLimits(nil, 100, 4096)
	if _, ok, err := iterator.Next(ctx); err != nil || ok {
		t.Fatalf("Next = (ok=%v, err=%v), want clean exhaustion before explicit Close", ok, err)
	}
	if got := ctx.BytesConsumed(); got == 0 {
		t.Fatal("Join did not retain build snapshot/index reservations before Close")
	}

	for attempt := 1; attempt <= 2; attempt++ {
		if err := iterator.Close(); !errors.Is(err, closeFailure) {
			t.Fatalf("Close attempt %d = %v, want original probe-source close error", attempt, err)
		}
		if got := ctx.BytesConsumed(); got != 0 {
			t.Fatalf("bytes after Close attempt %d = %d, want all build/index reservations released", attempt, got)
		}
	}
}


func TestStreamJoinIndexReservationUsesOwnedToken(t *testing.T) {
	left, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(99)}),
	})
	if err != nil { t.Fatal(err) }
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
	})
	if err != nil { t.Fatal(err) }
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil { t.Fatal(err) }
	iterator, err := joined.Iterate()
	if err != nil { t.Fatal(err) }
	joinIterator, ok := iterator.(*streamJoinIterator)
	if !ok { t.Fatalf("iterator type = %T, want *streamJoinIterator", iterator) }

	ctx := NewEvaluationContextWithLimits(nil, 100, 4096)
	if _, hasRow, err := iterator.Next(ctx); err != nil || hasRow {
		t.Fatalf("Next = (hasRow=%v, err=%v), want exhausted join", hasRow, err)
	}
	if joinIterator.indexReservation == nil {
		t.Fatal("Join did not publish an owned index reservation")
	}
	if got := joinIterator.indexReservation.Context(); got != ctx {
		t.Fatalf("reservation context = %p, want execution context %p", got, ctx)
	}
	if got := joinIterator.indexReservation.Bytes(); got <= 0 {
		t.Fatalf("owned index reservation bytes = %d, want positive", got)
	}
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	if joinIterator.indexReservation != nil {
		t.Fatal("Close retained the Join index reservation token")
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after Close = %d, want 0", got)
	}
}
