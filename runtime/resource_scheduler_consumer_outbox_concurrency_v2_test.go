package runtime

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestOutboxDispatcherConcurrentWorkersDoNotDoubleClaim(t *testing.T) {
	ctx := context.Background()
	_, store, token := newOutboxFixture(t)
	const total = 96
	for i := 0; i < total; i++ {
		id := fmt.Sprintf("stress-outbox-%03d", i)
		if err := store.CommitFencedOutbox(ctx, token, "stress-effect-"+id, id, []byte(id)); err != nil {
			t.Fatal(err)
		}
	}

	var mu sync.Mutex
	deliveries := make(map[string]int, total)
	const workers = 8
	var group sync.WaitGroup
	errs := make(chan error, workers)
	for worker := 0; worker < workers; worker++ {
		group.Add(1)
		go func(worker int) {
			defer group.Done()
			dispatcher := &ResourceRecoveryTaskConsumerOutboxDispatcherV2{
				Store: store, WorkerID: fmt.Sprintf("stress-worker-%02d", worker),
				Lease: 2 * time.Second, BatchSize: 8, Concurrency: 4,
				Dispatch: func(_ context.Context, record ResourceRecoveryTaskConsumerOutboxRecord) error {
					mu.Lock()
					deliveries[record.ID]++
					mu.Unlock()
					time.Sleep(time.Millisecond)
					return nil
				},
			}
			for rounds := 0; rounds < total; rounds++ {
				result, err := dispatcher.DispatchOnce(ctx)
				if err != nil {
					errs <- err
					return
				}
				if result.Claimed == 0 {
					return
				}
			}
			errs <- fmt.Errorf("worker %d exceeded dispatch round limit", worker)
		}(worker)
	}
	group.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(deliveries) != total {
		t.Fatalf("delivered distinct records = %d, want %d", len(deliveries), total)
	}
	for id, count := range deliveries {
		if count != 1 {
			t.Errorf("record %q dispatched %d times in stress run", id, count)
		}
	}
	records, err := store.ListOutbox(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, record := range records {
		if record.State != ResourceRecoveryTaskConsumerOutboxDelivered {
			t.Errorf("record %q ended in state %q", record.ID, record.State)
		}
	}
}
