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
	heartbeatInterval, err := normalizeResourceRecoveryConsumerHeartbeat(ttl, heartbeatInterval)
	if err != nil { return nil, err }
	lease, err := waitForResourceRecoveryTaskEventConsumerLease(ctx, store, groupID, consumerID, ttl, retryInterval)
	if err != nil { return nil, err }
	return startResourceRecoveryTaskEventConsumerLeaseSessionFromLease(ctx, store, lease, ttl, heartbeatInterval)
}

// waitForResourceRecoveryTaskEventConsumerLease waits for lease ownership
// without starting a heartbeat, allowing lifecycle managers to choose a
// separate parent context for the resulting session.
func waitForResourceRecoveryTaskEventConsumerLease(
	ctx context.Context,
	store ResourceRecoveryTaskEventConsumerLeaseStore,
	groupID, consumerID string,
	ttl, retryInterval time.Duration,
) (ResourceRecoveryTaskEventConsumerLease, error) {
	if ctx == nil { return ResourceRecoveryTaskEventConsumerLease{}, fmt.Errorf("nil consumer lease wait context") }
	if store == nil { return ResourceRecoveryTaskEventConsumerLease{}, fmt.Errorf("nil consumer lease store") }
	if retryInterval <= 0 { return ResourceRecoveryTaskEventConsumerLease{}, fmt.Errorf("consumer lease retry interval must be positive") }
	for {
		lease, err := store.Acquire(ctx, groupID, consumerID, ttl)
		if err == nil { return lease, nil }
		if !errors.Is(err, ErrResourceRecoveryConsumerLeaseHeld) { return ResourceRecoveryTaskEventConsumerLease{}, err }
		timer := time.NewTimer(retryInterval)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				select { case <-timer.C: default: }
			}
			return ResourceRecoveryTaskEventConsumerLease{}, ctx.Err()
		case <-timer.C:
		}
	}
}

func normalizeResourceRecoveryConsumerHeartbeat(ttl, heartbeatInterval time.Duration) (time.Duration, error) {
	if ttl <= 0 { return 0, fmt.Errorf("consumer lease TTL must be positive") }
	if heartbeatInterval == 0 {
		heartbeatInterval = ttl / 3
		if heartbeatInterval <= 0 { heartbeatInterval = time.Nanosecond }
	}
	if heartbeatInterval <= 0 || heartbeatInterval >= ttl {
		return 0, fmt.Errorf("heartbeat interval must be positive and shorter than lease TTL")
	}
	return heartbeatInterval, nil
}
