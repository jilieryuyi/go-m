package runtime

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestOutboxDispatcherCancellationReleasesUnstartedAndFailedClaims(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, store, token := newOutboxFixture(t)
	for _, id := range []string{"shutdown-a", "shutdown-b"} {
		if err := store.CommitFencedOutbox(context.Background(), token, "effect-"+id, id, []byte(id)); err != nil {
			t.Fatal(err)
		}
	}
	started := make(chan struct{})
	dispatcher := &ResourceRecoveryTaskConsumerOutboxDispatcherV2{
		Store: store, WorkerID: "shutdown-worker", Lease: time.Minute,
		BatchSize: 2, Concurrency: 1,
		Dispatch: func(ctx context.Context, _ ResourceRecoveryTaskConsumerOutboxRecord) error {
			close(started)
			<-ctx.Done()
			return ctx.Err()
		},
	}
	done := make(chan error, 1)
	go func() {
		_, err := dispatcher.DispatchOnce(ctx)
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("dispatch callback did not start")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("DispatchOnce error = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("DispatchOnce did not finish graceful cancellation")
	}

	records, err := store.ListOutbox(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 {
		t.Fatalf("outbox record count = %d, want 2", len(records))
	}
	for _, record := range records {
		if record.State != ResourceRecoveryTaskConsumerOutboxRetryable {
			t.Errorf("record %q state = %q, want retryable", record.ID, record.State)
		}
		if record.DeliveryOwner != "" || !record.DeliveryLeaseUntil.IsZero() {
			t.Errorf("record %q retained delivery lease after shutdown: %+v", record.ID, record)
		}
		if record.AvailableAt.After(time.Now().Add(100 * time.Millisecond)) {
			t.Errorf("record %q was not released immediately: available at %s", record.ID, record.AvailableAt)
		}
	}
}

func TestOutboxDispatcherRunStopsOnCancellation(t *testing.T) {
	_, store, _ := newOutboxFixture(t)
	dispatcher := &ResourceRecoveryTaskConsumerOutboxDispatcherV2{
		Store: store, WorkerID: "run-worker", Lease: time.Minute,
		BatchSize: 1, Concurrency: 1,
		Dispatch: func(context.Context, ResourceRecoveryTaskConsumerOutboxRecord) error { return nil },
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- dispatcher.Run(ctx, 10*time.Millisecond) }()
	time.Sleep(30 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Run error = %v, want context.Canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Run did not stop after cancellation")
	}
}

func TestOutboxDispatcherRejectsNilContext(t *testing.T) {
	_, store, _ := newOutboxFixture(t)
	dispatcher := &ResourceRecoveryTaskConsumerOutboxDispatcherV2{
		Store: store, WorkerID: "nil-context-worker", Lease: time.Minute,
		BatchSize: 1, Concurrency: 1,
		Dispatch: func(context.Context, ResourceRecoveryTaskConsumerOutboxRecord) error { return nil },
	}
	if _, err := dispatcher.DispatchOnce(nil); err == nil {
		t.Fatal("DispatchOnce accepted nil context")
	}
	if err := dispatcher.Run(nil, time.Second); err == nil {
		t.Fatal("Run accepted nil context")
	}
}
