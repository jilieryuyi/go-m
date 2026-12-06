package runtime

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestMemoryResourceRecoveryTaskEventCheckpointMonotonic(t *testing.T) {
	store := NewMemoryResourceRecoveryTaskEventCheckpointStore()
	ctx := context.Background()
	if err := store.Save(ctx, ResourceRecoveryTaskEventCheckpoint{ConsumerID:"worker-a", Sequence:12}); err != nil { t.Fatal(err) }
	if err := store.Save(ctx, ResourceRecoveryTaskEventCheckpoint{ConsumerID:"worker-a", Sequence:8}); err == nil { t.Fatal("expected backward checkpoint update to fail") }
	got, ok, err := store.Get(ctx, "worker-a")
	if err != nil || !ok || got.Sequence != 12 { t.Fatalf("Get = (%+v, %v, %v), want sequence 12", got, ok, err) }
}

func TestMemoryResourceRecoveryTaskEventCheckpointConcurrentAdvances(t *testing.T) {
	store := NewMemoryResourceRecoveryTaskEventCheckpointStore()
	ctx := context.Background()
	const writers = 32
	var wg sync.WaitGroup
	errs := make(chan error, writers)
	for i := 1; i <= writers; i++ {
		wg.Add(1)
		go func(sequence uint64) {
			defer wg.Done()
			errs <- store.Save(ctx, ResourceRecoveryTaskEventCheckpoint{ConsumerID:"parallel", Sequence:sequence})
		}(uint64(i))
	}
	wg.Wait()
	close(errs)
	for range errs { /* lower concurrent advances may correctly lose the monotonic race */ }
	got, ok, err := store.Get(ctx, "parallel")
	if err != nil || !ok || got.Sequence != writers { t.Fatalf("final checkpoint = (%+v, %v, %v), want sequence %d", got, ok, err, writers) }
}

func TestFileResourceRecoveryTaskEventCheckpointPersistsAndRejectsRollback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "checkpoints.json")
	store, err := NewFileResourceRecoveryTaskEventCheckpointStore(path)
	if err != nil { t.Fatal(err) }
	ctx := context.Background()
	if err := store.Save(ctx, ResourceRecoveryTaskEventCheckpoint{ConsumerID:"consumer-1", Sequence:42}); err != nil { t.Fatal(err) }
	if err := store.Save(ctx, ResourceRecoveryTaskEventCheckpoint{ConsumerID:"consumer-1", Sequence:41}); err == nil { t.Fatal("expected rollback to fail") }
	reopened, err := NewFileResourceRecoveryTaskEventCheckpointStore(path)
	if err != nil { t.Fatal(err) }
	got, ok, err := reopened.Get(ctx, "consumer-1")
	if err != nil || !ok || got.Sequence != 42 { t.Fatalf("reopened Get = (%+v, %v, %v), want sequence 42", got, ok, err) }
}

func TestResourceRecoveryTaskEventCheckpointValidation(t *testing.T) {
	store := NewMemoryResourceRecoveryTaskEventCheckpointStore()
	if err := store.Save(context.Background(), ResourceRecoveryTaskEventCheckpoint{}); err == nil { t.Fatal("expected empty consumer ID to fail") }
	if _, _, err := store.Get(context.Background(), ""); err == nil { t.Fatal("expected empty consumer ID lookup to fail") }
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := store.Save(ctx, ResourceRecoveryTaskEventCheckpoint{ConsumerID:"c", Sequence:1}); !errors.Is(err, context.Canceled) { t.Fatalf("Save error = %v, want context.Canceled", err) }
}


func TestResourceRecoveryTaskEventConsumerResumesFromAcknowledgedSequence(t *testing.T) {
	ctx := context.Background()
	store := &MemoryResourceRecoveryTaskStore{}
	record := ResourceRecoveryTaskRecord{
		ID: recoveryTaskID("consumer", "task"), Pool: "consumer", Key: "task",
		State: ResourceRecoveryTaskPending, CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	if err := store.Save(ctx, record); err != nil { t.Fatal(err) }
	record.State = ResourceRecoveryTaskRunning
	if err := store.Save(ctx, record); err != nil { t.Fatal(err) }

	checkpoints := NewMemoryResourceRecoveryTaskEventCheckpointStore()
	consumer, err := OpenResourceRecoveryTaskEventConsumer(ctx, "consumer-a", ResourceRecoveryTaskEventFilter{TaskID:record.ID}, 4, store, checkpoints)
	if err != nil { t.Fatal(err) }
	event, ok, err := consumer.Next(ctx)
	if err != nil || !ok || event.Sequence != 1 { t.Fatalf("first Next = (%+v, %v, %v)", event, ok, err) }
	if err := consumer.Acknowledge(ctx, event.Sequence); err != nil { t.Fatal(err) }
	if err := consumer.Acknowledge(ctx, 2); err == nil { t.Fatal("acknowledging an undelivered event should fail") }
	consumer.Close()

	record.State = ResourceRecoveryTaskSucceeded
	if err := store.Save(ctx, record); err != nil { t.Fatal(err) }
	resumed, err := OpenResourceRecoveryTaskEventConsumer(ctx, "consumer-a", ResourceRecoveryTaskEventFilter{TaskID:record.ID}, 4, store, checkpoints)
	if err != nil { t.Fatal(err) }
	defer resumed.Close()
	for _, want := range []uint64{2, 3} {
		got, ok, err := resumed.Next(ctx)
		if err != nil || !ok || got.Sequence != want { t.Fatalf("resumed Next = (%+v, %v, %v), want sequence %d", got, ok, err, want) }
	}
}

func TestResourceRecoveryTaskEventConsumerDoesNotAdvanceCheckpointOnSaveFailure(t *testing.T) {
	ctx := context.Background()
	store := &MemoryResourceRecoveryTaskStore{}
	record := ResourceRecoveryTaskRecord{
		ID: recoveryTaskID("consumer-fail", "task"), Pool: "consumer-fail", Key: "task",
		State: ResourceRecoveryTaskPending, CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	if err := store.Save(ctx, record); err != nil { t.Fatal(err) }
	checkpoints := NewMemoryResourceRecoveryTaskEventCheckpointStore()
	consumer, err := OpenResourceRecoveryTaskEventConsumer(ctx, "consumer-fail", ResourceRecoveryTaskEventFilter{}, 2, store, checkpoints)
	if err != nil { t.Fatal(err) }
	defer consumer.Close()
	event, ok, err := consumer.Next(ctx)
	if err != nil || !ok { t.Fatalf("Next = (%+v, %v, %v)", event, ok, err) }
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := consumer.Acknowledge(canceled, event.Sequence); !errors.Is(err, context.Canceled) { t.Fatalf("Acknowledge error = %v, want context.Canceled", err) }
	checkpoint, exists, err := checkpoints.Get(ctx, "consumer-fail")
	if err != nil || exists { t.Fatalf("checkpoint after failed ack = (%+v, %v, %v), want absent", checkpoint, exists, err) }
}

func TestResourceRecoveryTaskEventConsumerReplaysAfterLiveBufferOverflow(t *testing.T) {
	ctx:=context.Background()
	store:=&MemoryResourceRecoveryTaskStore{}
	record:=ResourceRecoveryTaskRecord{
		ID:recoveryTaskID("overflow","task"), Pool:"overflow", Key:"task",
		State:ResourceRecoveryTaskPending, CreatedAt:time.Now(), UpdatedAt:time.Now(),
	}
	if err:=store.Save(ctx,record); err!=nil { t.Fatal(err) }
	checkpoints:=NewMemoryResourceRecoveryTaskEventCheckpointStore()
	consumer,err:=OpenResourceRecoveryTaskEventConsumer(ctx,"overflow-consumer",ResourceRecoveryTaskEventFilter{TaskID:record.ID},1,store,checkpoints)
	if err!=nil { t.Fatal(err) }
	defer consumer.Close()

	record.State=ResourceRecoveryTaskRunning
	if err:=store.Save(ctx,record); err!=nil { t.Fatal(err) }
	record.State=ResourceRecoveryTaskSucceeded
	if err:=store.Save(ctx,record); err!=nil { t.Fatal(err) }
	record.State=ResourceRecoveryTaskPending
	if err:=store.Save(ctx,record); err!=nil { t.Fatal(err) }

	for want:=uint64(1); want<=4; want++ {
		event,ok,err:=consumer.Next(ctx)
		if err!=nil || !ok { t.Fatalf("Next(%d)=(%+v,%v,%v)",want,event,ok,err) }
		if event.Sequence!=want { t.Fatalf("Next(%d) sequence=%d, want %d",want,event.Sequence,want) }
	}
}

func TestResourceRecoveryTaskEventConsumerReplaysUnacknowledgedDeliveryAfterRestart(t *testing.T) {
	ctx:=context.Background()
	store:=&MemoryResourceRecoveryTaskStore{}
	record:=ResourceRecoveryTaskRecord{
		ID:recoveryTaskID("crash-window","task"), Pool:"crash-window", Key:"task",
		State:ResourceRecoveryTaskPending, CreatedAt:time.Now(), UpdatedAt:time.Now(),
	}
	if err:=store.Save(ctx,record); err!=nil { t.Fatal(err) }
	record.State=ResourceRecoveryTaskRunning
	if err:=store.Save(ctx,record); err!=nil { t.Fatal(err) }
	checkpoints:=NewMemoryResourceRecoveryTaskEventCheckpointStore()

	first,err:=OpenResourceRecoveryTaskEventConsumer(ctx,"crash-consumer",ResourceRecoveryTaskEventFilter{TaskID:record.ID},4,store,checkpoints)
	if err!=nil { t.Fatal(err) }
	delivered,ok,err:=first.Next(ctx)
	if err!=nil || !ok { t.Fatalf("first Next=(%+v,%v,%v)",delivered,ok,err) }
	first.Close() // Simulate process death after delivery but before acknowledgement.

	restarted,err:=OpenResourceRecoveryTaskEventConsumer(ctx,"crash-consumer",ResourceRecoveryTaskEventFilter{TaskID:record.ID},4,store,checkpoints)
	if err!=nil { t.Fatal(err) }
	defer restarted.Close()
	replayed,ok,err:=restarted.Next(ctx)
	if err!=nil || !ok { t.Fatalf("restarted Next=(%+v,%v,%v)",replayed,ok,err) }
	if replayed.Sequence!=delivered.Sequence { t.Fatalf("replayed sequence=%d, delivered before crash=%d",replayed.Sequence,delivered.Sequence) }
}

func TestResourceRecoveryTaskEventConsumerCloseUnblocksNext(t *testing.T) {
	ctx:=context.Background()
	store:=&MemoryResourceRecoveryTaskStore{}
	record:=ResourceRecoveryTaskRecord{
		ID:recoveryTaskID("close-next","task"), Pool:"close-next", Key:"task",
		State:ResourceRecoveryTaskPending, CreatedAt:time.Now(), UpdatedAt:time.Now(),
	}
	if err:=store.Save(ctx,record); err!=nil { t.Fatal(err) }
	consumer,err:=OpenResourceRecoveryTaskEventConsumer(ctx,"close-next-consumer",ResourceRecoveryTaskEventFilter{TaskID:record.ID},1,store,NewMemoryResourceRecoveryTaskEventCheckpointStore())
	if err!=nil { t.Fatal(err) }
	if _,ok,err:=consumer.Next(ctx); err!=nil || !ok { t.Fatalf("initial Next: ok=%v err=%v",ok,err) }
	result:=make(chan error,1)
	go func() {
		_,ok,err:=consumer.Next(ctx)
		if err==nil && ok { result<-fmt.Errorf("Next unexpectedly delivered an event") } else { result<-err }
	}()
	consumer.Close()
	select {
	case err:=<-result:
		if err!=nil { t.Fatalf("Next after Close: %v",err) }
	case <-time.After(time.Second):
		t.Fatal("Close did not unblock pending Next")
	}
}


func TestResourceRecoveryTaskEventConsumerCloseDiscardsPendingReplay(t *testing.T) {
	ctx := context.Background()
	store := &MemoryResourceRecoveryTaskStore{}
	record := ResourceRecoveryTaskRecord{
		ID: recoveryTaskID("close-replay", "task"), Pool: "close-replay", Key: "task",
		State: ResourceRecoveryTaskPending, CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	if err := store.Save(ctx, record); err != nil {
		t.Fatal(err)
	}
	consumer, err := OpenResourceRecoveryTaskEventConsumer(ctx, "close-replay-consumer", ResourceRecoveryTaskEventFilter{TaskID: record.ID}, 1, store, NewMemoryResourceRecoveryTaskEventCheckpointStore())
	if err != nil {
		t.Fatal(err)
	}
	consumer.Close()
	if event, ok, err := consumer.Next(ctx); err != nil || ok {
		t.Fatalf("Next after Close = (%+v, %v, %v), want no event and no error", event, ok, err)
	}
}
