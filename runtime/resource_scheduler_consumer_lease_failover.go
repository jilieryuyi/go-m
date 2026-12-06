package runtime

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// WaitForResourceRecoveryTaskEventConsumerLeaseSession waits until a consumer
// group lease becomes available, then starts its heartbeat-managed session.
// Only ErrResourceRecoveryConsumerLeaseHeld is retried; all other errors return.
func WaitForResourceRecoveryTaskEventConsumerLeaseSession(
	ctx context.Context,
	store ResourceRecoveryTaskEventConsumerLeaseStore,
	groupID, consumerID string,
	ttl, heartbeatInterval, retryInterval time.Duration,
) (*ResourceRecoveryTaskEventConsumerLeaseSession, error) {
	if ctx == nil {
		return nil, fmt.Errorf("nil consumer lease wait context")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if retryInterval <= 0 {
		return nil, fmt.Errorf("consumer lease retry interval must be positive")
	}
	for {
		session, err := StartResourceRecoveryTaskEventConsumerLeaseSession(
			ctx, store, groupID, consumerID, ttl, heartbeatInterval,
		)
		if err == nil {
			return session, nil
		}
		if !errors.Is(err, ErrResourceRecoveryConsumerLeaseHeld) {
			return nil, err
		}
		timer := time.NewTimer(retryInterval)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
}
