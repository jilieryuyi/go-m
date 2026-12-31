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
	if ctx == nil {
		return result, fmt.Errorf("outbox dispatcher requires a non-nil context")
	}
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
					// DispatchOnce cancels dispatchCtx after every worker has
					// completed. If the ticker and that shutdown race, the
					// renewal may observe the expected cancellation rather
					// than a lease-store failure. Do not turn normal shutdown
					// into a failed delivery result.
					if dispatchCtx.Err() != nil {
						return
					}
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
			case <-dispatchCtx.Done():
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
	processed := make(map[string]struct{}, len(records))
	for item := range outcomes {
		processed[item.record.ID] = struct{}{}
		if item.err == nil {
			successes[item.record.ID] = item.record.DeliveryGeneration
		} else {
			failures[item.record.ID] = item.record.DeliveryGeneration
			failureReasons = append(failureReasons, item.record.ID+": "+item.err.Error())
		}
	}
	// Release claims that the feeder did not hand to a worker before shutdown.
	for _, record := range records {
		if _, ok := processed[record.ID]; !ok {
			failures[record.ID] = record.DeliveryGeneration
			failureReasons = append(failureReasons, record.ID+": dispatch canceled before start")
		}
	}
	delay := time.Second
	if ctx.Err() != nil {
		delay = 0
	}
	if len(failures) > 0 && ctx.Err() == nil {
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
	finalizeCtx := ctx
	var finalizeCancel context.CancelFunc
	if ctx.Err() != nil {
		finalizeCtx, finalizeCancel = context.WithTimeout(context.Background(), 5*time.Second)
		defer finalizeCancel()
	}
	if len(successes) > 0 {
		if err := d.Store.AckOutboxBatch(finalizeCtx, d.WorkerID, successes); err != nil {
			return result, fmt.Errorf("acknowledge dispatched outbox batch: %w", err)
		}
		result.Delivered = len(successes)
	}
	if len(failures) > 0 {
		state, retryErr := d.Store.RetryOutboxBatch(
			finalizeCtx, d.WorkerID, failures, strings.Join(failureReasons, "; "),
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

// Run repeatedly dispatches batches until the caller cancels the context.
// Cancellation stops new claims, cancels in-flight callbacks, and lets
// DispatchOnce release unstarted/failed claims before Run returns. Dispatch
// callbacks must honor their context for shutdown to complete promptly.
func (d *ResourceRecoveryTaskConsumerOutboxDispatcherV2) Run(
	ctx context.Context, pollInterval time.Duration,
) error {
	if ctx == nil {
		return fmt.Errorf("outbox dispatcher requires a non-nil context")
	}
	if pollInterval <= 0 {
		return fmt.Errorf("outbox dispatcher poll interval must be positive")
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		result, err := d.DispatchOnce(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		}
		if result.Claimed > 0 {
			continue
		}
		timer := time.NewTimer(pollInterval)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			return ctx.Err()
		case <-timer.C:
		}
	}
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
