package runtime

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestOutboxDispatcherRunsBoundedConcurrentBatch(t *testing.T) {
	ctx := context.Background()
	_, store, token := newOutboxFixture(t)
	for _, id := range []string{"dispatch-a", "dispatch-b", "dispatch-c", "dispatch-d"} {
		if err := store.CommitFencedOutbox(ctx, token, "effect-"+id, id, []byte(id)); err != nil {
			t.Fatal(err)
		}
	}
	var calls atomic.Int32
	dispatcher := &ResourceRecoveryTaskConsumerOutboxDispatcherV2{
		Store: store, WorkerID: "dispatcher", Lease: time.Minute,
		BatchSize: 4, Concurrency: 2,
		Dispatch: func(_ context.Context, _ ResourceRecoveryTaskConsumerOutboxRecord) error {
			calls.Add(1)
			return nil
		},
	}
	result, err := dispatcher.DispatchOnce(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if result.Claimed != 4 || result.Delivered != 4 || result.Retried != 0 || calls.Load() != 4 {
		t.Fatalf("dispatch result = %+v calls=%d", result, calls.Load())
	}
}

func TestOutboxDispatcherRetriesErrorsAndDeadLettersPanics(t *testing.T) {
	ctx := context.Background()
	_, store, token := newOutboxFixture(t)
	for _, id := range []string{"dispatch-fail", "dispatch-panic"} {
		if err := store.CommitFencedOutbox(ctx, token, "effect-"+id, id, []byte(id)); err != nil {
			t.Fatal(err)
		}
	}
	dispatcher := &ResourceRecoveryTaskConsumerOutboxDispatcherV2{
		Store: store, WorkerID: "dispatcher", Lease: time.Minute,
		BatchSize: 2, Concurrency: 2, MaxAttempts: 1,
		Dispatch: func(_ context.Context, record ResourceRecoveryTaskConsumerOutboxRecord) error {
			if record.ID == "dispatch-panic" {
				panic("synthetic dispatch panic")
			}
			return errors.New("downstream unavailable")
		},
	}
	result, err := dispatcher.DispatchOnce(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if result.Claimed != 2 || result.Retried != 2 || result.DeadLettered != 2 {
		t.Fatalf("dispatch result = %+v", result)
	}
	records, err := store.ListOutbox(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, record := range records {
		if record.State != ResourceRecoveryTaskConsumerOutboxDeadLetter || record.LastError == "" {
			t.Fatalf("record not dead-lettered: %+v", record)
		}
	}
}

func TestOutboxDispatcherRejectsInvalidConfiguration(t *testing.T) {
	_, store, _ := newOutboxFixture(t)
	dispatcher := &ResourceRecoveryTaskConsumerOutboxDispatcherV2{
		Store: store, WorkerID: "worker", Lease: time.Minute,
		BatchSize: 2, Concurrency: 3,
		Dispatch: func(context.Context, ResourceRecoveryTaskConsumerOutboxRecord) error { return nil },
	}
	if _, err := dispatcher.DispatchOnce(context.Background()); err == nil {
		t.Fatal("accepted concurrency greater than batch size")
	}
}
