package runtime

import (
	"context"
	"fmt"
)

// ResourceRecoveryTaskConsumerFencedExecution runs deterministic task work
// under a complete ownership token and commits its result through an atomic
// fenced-effect store. The callback must compute a result only: irreversible
// external effects must be represented by CommitFenced, not performed inside
// the callback.
type ResourceRecoveryTaskConsumerFencedExecution struct {
	groups ResourceRecoveryTaskConsumerGroupStateStore
	leases ResourceRecoveryTaskEventConsumerLeaseValidator
	activator ResourceRecoveryTaskConsumerOwnershipActivator
	effects ResourceRecoveryTaskConsumerFencedEffectStore
}

// The activator and effect store must share the same fencing authority. For
// lease/member/assignment expiry checked in the commit transaction, use the v2
// coordination ownership adapter for both dependencies.
func NewResourceRecoveryTaskConsumerFencedExecution(
	groups ResourceRecoveryTaskConsumerGroupStateStore,
	leases ResourceRecoveryTaskEventConsumerLeaseValidator,
	activator ResourceRecoveryTaskConsumerOwnershipActivator,
	effects ResourceRecoveryTaskConsumerFencedEffectStore,
) (*ResourceRecoveryTaskConsumerFencedExecution, error) {
	if groups == nil || leases == nil || activator == nil || effects == nil {
		return nil, fmt.Errorf("fenced execution requires group, lease, activation, and effect stores")
	}
	return &ResourceRecoveryTaskConsumerFencedExecution{
		groups: groups, leases: leases, activator: activator, effects: effects,
	}, nil
}

// Execute validates ownership before execution and again before committing.
// The final CommitFenced call is the authoritative race-free boundary: it
// atomically rejects a token superseded while the callback was running.
func (e *ResourceRecoveryTaskConsumerFencedExecution) Execute(
	ctx context.Context,
	token ResourceRecoveryTaskConsumerOwnershipToken,
	effectID string,
	compute func(context.Context) ([]byte, error),
) error {
	if e == nil || e.groups == nil || e.leases == nil || e.activator == nil || e.effects == nil {
		return fmt.Errorf("nil fenced execution coordinator")
	}
	if ctx == nil {
		return fmt.Errorf("nil fenced execution context")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := validateResourceRecoveryTaskConsumerOwnershipTokenShape(token); err != nil {
		return err
	}
	if effectID == "" {
		return fmt.Errorf("effect ID must not be empty")
	}
	if compute == nil {
		return fmt.Errorf("fenced execution compute callback must not be nil")
	}

	if err := ValidateResourceRecoveryTaskConsumerOwnershipToken(ctx, e.groups, e.leases, token); err != nil {
		return fmt.Errorf("validate ownership before execution: %w", err)
	}
	if err := e.activator.ActivateOwnership(ctx, token); err != nil {
		return fmt.Errorf("activate execution ownership: %w", err)
	}
	if err := ValidateResourceRecoveryTaskConsumerOwnershipToken(ctx, e.groups, e.leases, token); err != nil {
		return fmt.Errorf("revalidate ownership before execution: %w", err)
	}

	payload, err := compute(ctx)
	if err != nil {
		return fmt.Errorf("execute task computation: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := ValidateResourceRecoveryTaskConsumerOwnershipToken(ctx, e.groups, e.leases, token); err != nil {
		return fmt.Errorf("revalidate ownership before result commit: %w", err)
	}
	if err := e.effects.CommitFenced(ctx, token, effectID, payload); err != nil {
		return fmt.Errorf("commit fenced task result: %w", err)
	}
	return nil
}


// ExecuteWithOutbox computes a result and atomically commits both the fenced
// result and its durable delivery intent. The configured activator must also
// implement the outbox committer so both operations share one CAS authority.
func (e *ResourceRecoveryTaskConsumerFencedExecution) ExecuteWithOutbox(
	ctx context.Context,
	token ResourceRecoveryTaskConsumerOwnershipToken,
	effectID, outboxID string,
	compute func(context.Context) ([]byte, error),
) error {
	if e == nil || e.groups == nil || e.leases == nil || e.activator == nil {
		return fmt.Errorf("nil fenced execution coordinator")
	}
	committer, ok := e.activator.(ResourceRecoveryTaskConsumerFencedOutboxCommitter)
	if !ok {
		return fmt.Errorf("fenced ownership activator does not support atomic outbox commits")
	}
	if ctx == nil { return fmt.Errorf("nil fenced execution context") }
	if err := ctx.Err(); err != nil { return err }
	if err := validateResourceRecoveryTaskConsumerOwnershipTokenShape(token); err != nil { return err }
	if effectID == "" || outboxID == "" { return fmt.Errorf("effect and outbox IDs must not be empty") }
	if compute == nil { return fmt.Errorf("fenced execution compute callback must not be nil") }

	if err := ValidateResourceRecoveryTaskConsumerOwnershipToken(ctx, e.groups, e.leases, token); err != nil {
		return fmt.Errorf("validate ownership before execution: %w", err)
	}
	if err := e.activator.ActivateOwnership(ctx, token); err != nil {
		return fmt.Errorf("activate execution ownership: %w", err)
	}
	if err := ValidateResourceRecoveryTaskConsumerOwnershipToken(ctx, e.groups, e.leases, token); err != nil {
		return fmt.Errorf("revalidate ownership before execution: %w", err)
	}
	payload, err := compute(ctx)
	if err != nil { return fmt.Errorf("execute task computation: %w", err) }
	if err := ctx.Err(); err != nil { return err }
	if err := ValidateResourceRecoveryTaskConsumerOwnershipToken(ctx, e.groups, e.leases, token); err != nil {
		return fmt.Errorf("revalidate ownership before result commit: %w", err)
	}
	if err := committer.CommitFencedOutbox(ctx, token, effectID, outboxID, payload); err != nil {
		return fmt.Errorf("commit fenced result and outbox intent: %w", err)
	}
	return nil
}
