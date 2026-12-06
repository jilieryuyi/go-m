package runtime

import (
	"context"
	"fmt"
	"runtime/debug"
	"strings"
	"sync"
	"time"
)

// ResourceRecoveryTaskConsumerOutboxDispatcherV2 runs a bounded worker pool
// over durable Outbox claims. Dispatch must be idempotent at the destination:
// delivery is at-least-once across crashes and lease expiry.
type ResourceRecoveryTaskConsumerOutboxDispatcherV2 struct {
	Store        *ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2
	WorkerID     string
	Lease        time.Duration
	BatchSize    int
	Concurrency  int
	MaxAttempts  uint64
	RetryDelay   func(attempt uint64) time.Duration
	Dispatch     func(context.Context, ResourceRecoveryTaskConsumerOutboxRecord) error
}

type ResourceRecoveryTaskConsumerOutboxDispatchResultV2 struct {
	Claimed  int
	Delivered int
	Retried  int
	DeadLettered int
}

// DispatchOnce claims a batch, dispatches records concurrently, then commits
// successful ACKs and failed retries in separate atomic batches.
func (d *ResourceRecoveryTaskConsumerOutboxDispatcherV2) DispatchOnce(
	ctx context.Context,
) (ResourceRecoveryTaskConsumerOutboxDispatchResultV2, error) {
	var result ResourceRecoveryTaskConsumerOutboxDispatchResultV2
	if d == nil || d.Store == nil || d.Dispatch == nil {
		return result, fmt.Errorf("outbox dispatcher requires a store and dispatch function")
	}
	if d.WorkerID == "" || d.Lease <= 0 {
		return result, fmt.Errorf("outbox dispatcher requires worker ID and positive lease")
	}
	if d.BatchSize <= 0 || d.BatchSize > 1000 || d.Concurrency <= 0 || d.Concurrency > d.BatchSize {
		return result, fmt.Errorf("outbox dispatcher requires batch size 1–1000 and concurrency 1–batch size")
	}
	records, err := d.Store.ClaimOutboxBatch(ctx, d.WorkerID, d.Lease, d.BatchSize)
	if err != nil {
		return result, err
	}
	result.Claimed = len(records)
	if len(records) == 0 {
		return result, nil
	}

	type outcome struct {
		record ResourceRecoveryTaskConsumerOutboxRecord
		err error
	}
	jobs := make(chan ResourceRecoveryTaskConsumerOutboxRecord)
	outcomes := make(chan outcome, len(records))
	generations := make(map[string]uint64, len(records))
	for _, record := range records {
		generations[record.ID] = record.DeliveryGeneration
	}
	dispatchCtx, cancelDispatch := context.WithCancel(ctx)
	defer cancelDispatch()
	heartbeatDone := make(chan struct{})
	heartbeatErr := make(chan error, 1)
	go func() {
		defer close(heartbeatDone)
		interval := d.Lease / 3
		if interval <= 0 {
			interval = d.Lease
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-dispatchCtx.Done():
				return
			case <-ticker.C:
				if err := d.Store.RenewOutboxBatch(dispatchCtx, d.WorkerID, generations, d.Lease); err != nil {
					select {
					case heartbeatErr <- fmt.Errorf("renew outbox delivery leases: %w", err):
					default:
					}
					cancelDispatch()
					return
				}
			}
		}
	}()
	var workers sync.WaitGroup
	for i := 0; i < d.Concurrency; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for record := range jobs {
				outcomes <- outcome{record: record, err: dispatchOutboxSafely(dispatchCtx, d.Dispatch, record)}
			}
		}()
	}
	go func() {
		defer close(jobs)
		for _, record := range records {
			select {
			case jobs <- record:
			case <-ctx.Done():
				return
			}
		}
	}()
	go func() {
		workers.Wait()
		close(outcomes)
	}()

	successes := make(map[string]uint64, len(records))
	failures := make(map[string]uint64, len(records))
	failureReasons := make([]string, 0)
	for item := range outcomes {
		if item.err == nil {
			successes[item.record.ID] = item.record.DeliveryGeneration
		} else {
			failures[item.record.ID] = item.record.DeliveryGeneration
			failureReasons = append(failureReasons, item.record.ID+": "+item.err.Error())
		}
	}
	delay := time.Second
	if len(failures) > 0 {
		for _, record := range records {
			if _, failed := failures[record.ID]; !failed {
				continue
			}
			if d.RetryDelay != nil {
				delay = d.RetryDelay(record.Attempts)
			}
			if delay < 0 {
				return result, fmt.Errorf("retry delay must not be negative")
			}
			break
		}
	}
	cancelDispatch()
	<-heartbeatDone
	select {
	case err := <-heartbeatErr:
		return result, err
	default:
	}
	if len(successes) > 0 {
		if err := d.Store.AckOutboxBatch(ctx, d.WorkerID, successes); err != nil {
			return result, fmt.Errorf("acknowledge dispatched outbox batch: %w", err)
		}
		result.Delivered = len(successes)
	}
	if len(failures) > 0 {
		state, retryErr := d.Store.RetryOutboxBatch(
			ctx, d.WorkerID, failures, strings.Join(failureReasons, "; "),
			time.Now().Add(delay), d.MaxAttempts,
		)
		if retryErr != nil {
			return result, fmt.Errorf("schedule failed outbox deliveries: %w", retryErr)
		}
		result.Retried = len(failures)
		for _, status := range state {
			if status == ResourceRecoveryTaskConsumerOutboxDeadLetter {
				result.DeadLettered++
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	return result, nil
}

func dispatchOutboxSafely(
	ctx context.Context,
	dispatch func(context.Context, ResourceRecoveryTaskConsumerOutboxRecord) error,
	record ResourceRecoveryTaskConsumerOutboxRecord,
) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("outbox dispatch panic: %v\n%s", recovered, debug.Stack())
		}
	}()
	return dispatch(ctx, record)
}
