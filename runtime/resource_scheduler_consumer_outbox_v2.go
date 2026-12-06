package runtime

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"time"
)

type ResourceRecoveryTaskConsumerOutboxState string

const (
	ResourceRecoveryTaskConsumerOutboxPending ResourceRecoveryTaskConsumerOutboxState = "pending"
	ResourceRecoveryTaskConsumerOutboxDelivering ResourceRecoveryTaskConsumerOutboxState = "delivering"
	ResourceRecoveryTaskConsumerOutboxDelivered ResourceRecoveryTaskConsumerOutboxState = "delivered"
	ResourceRecoveryTaskConsumerOutboxRetryable ResourceRecoveryTaskConsumerOutboxState = "retryable"
	ResourceRecoveryTaskConsumerOutboxDeadLetter ResourceRecoveryTaskConsumerOutboxState = "dead_letter"
)

// ResourceRecoveryTaskConsumerOutboxRecord is a durable, idempotently keyed
// delivery intent committed atomically with its fenced task result.
type ResourceRecoveryTaskConsumerOutboxRecord struct {
	ID string `json:"id"`
	GroupID string `json:"group_id"`
	TaskID string `json:"task_id"`
	EffectID string `json:"effect_id"`
	AssignmentEpoch uint64 `json:"assignment_epoch"`
	ConsumerID string `json:"consumer_id"`
	MemberGeneration uint64 `json:"member_generation"`
	LeaseGeneration uint64 `json:"lease_generation"`
	Payload []byte `json:"payload"`
	PayloadHash [32]byte `json:"payload_hash"`
	State ResourceRecoveryTaskConsumerOutboxState `json:"state"`
	Attempts uint64 `json:"attempts"`
	AvailableAt time.Time `json:"available_at"`
	DeliveryOwner string `json:"delivery_owner,omitempty"`
	DeliveryGeneration uint64 `json:"delivery_generation"`
	DeliveryLeaseUntil time.Time `json:"delivery_lease_until,omitempty"`
	LastError string `json:"last_error,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func cloneResourceRecoveryTaskConsumerOutboxRecord(in ResourceRecoveryTaskConsumerOutboxRecord) ResourceRecoveryTaskConsumerOutboxRecord {
	in.Payload = append([]byte(nil), in.Payload...)
	return in
}

func validateResourceRecoveryTaskConsumerOutboxRecord(record ResourceRecoveryTaskConsumerOutboxRecord) error {
	if record.ID == "" || record.GroupID == "" || record.TaskID == "" || record.EffectID == "" ||
		record.ConsumerID == "" || record.AssignmentEpoch == 0 || record.MemberGeneration == 0 ||
		record.LeaseGeneration == 0 {
		return fmt.Errorf("outbox identity must be complete")
	}
	if sha256.Sum256(record.Payload) != record.PayloadHash {
		return fmt.Errorf("outbox payload hash mismatch")
	}
	switch record.State {
	case ResourceRecoveryTaskConsumerOutboxPending, ResourceRecoveryTaskConsumerOutboxRetryable:
		if record.DeliveryOwner != "" || !record.DeliveryLeaseUntil.IsZero() {
			return fmt.Errorf("non-delivering outbox record retains delivery lease")
		}
	case ResourceRecoveryTaskConsumerOutboxDelivering:
		if record.DeliveryOwner == "" || record.DeliveryGeneration == 0 || record.DeliveryLeaseUntil.IsZero() {
			return fmt.Errorf("delivering outbox record has no active delivery lease")
		}
	case ResourceRecoveryTaskConsumerOutboxDelivered, ResourceRecoveryTaskConsumerOutboxDeadLetter:
		if record.DeliveryOwner != "" || !record.DeliveryLeaseUntil.IsZero() {
			return fmt.Errorf("terminal outbox record retains delivery lease")
		}
	default:
		return fmt.Errorf("unknown outbox state %q", record.State)
	}
	return nil
}

// CommitFencedOutbox persists the immutable task result and its delivery intent
// in one coordination CAS. Repeating the same IDs and payload is idempotent.
func (s *ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2) CommitFencedOutbox(
	ctx context.Context, token ResourceRecoveryTaskConsumerOwnershipToken,
	effectID, outboxID string, payload []byte,
) error {
	if err := validateResourceRecoveryTaskConsumerOwnershipTokenShape(token); err != nil { return err }
	if effectID == "" || outboxID == "" { return fmt.Errorf("effect and outbox IDs must not be empty") }
	hash := sha256.Sum256(payload)
	return s.update(ctx, func(snapshot *ResourceRecoveryTaskConsumerCoordinationSnapshotV2) (bool, error) {
		now := time.Now()
		if err := validateResourceRecoveryTaskConsumerOwnerAgainstSnapshotV2(*snapshot, token, now); err != nil { return false, err }
		ownerIndex, exists := findResourceRecoveryTaskConsumerOwnerV2(snapshot, resourceRecoveryTaskConsumerTaskKey{groupID:token.GroupID, taskID:token.TaskID})
		if !exists || snapshot.Owners[ownerIndex] != token { return false, fmt.Errorf("stale task ownership token") }

		effectFound := false
		for _, previous := range snapshot.Effects {
			if previous.GroupID == token.GroupID && previous.TaskID == token.TaskID && previous.EffectID == effectID {
				if previous.PayloadHash != hash || !bytes.Equal(previous.Payload, payload) { return false, fmt.Errorf("effect ID %q was already committed with different payload", effectID) }
				effectFound = true
				break
			}
		}
		outboxFound := false
		for _, previous := range snapshot.Outbox {
			if previous.ID == outboxID {
				if previous.GroupID != token.GroupID || previous.TaskID != token.TaskID || previous.EffectID != effectID ||
					previous.PayloadHash != hash || !bytes.Equal(previous.Payload, payload) {
					return false, fmt.Errorf("outbox ID %q was already used for different content", outboxID)
				}
				outboxFound = true
			}
		}
		if effectFound != outboxFound {
			return false, fmt.Errorf("effect/outbox pair is incomplete; refusing non-atomic replay")
		}
		if effectFound { return false, nil }
		snapshot.Effects = append(snapshot.Effects, ResourceRecoveryTaskConsumerFencedEffect{
			GroupID:token.GroupID, TaskID:token.TaskID, EffectID:effectID, ConsumerID:token.ConsumerID,
			AssignmentEpoch:token.AssignmentEpoch, MemberGeneration:token.MemberGeneration,
			LeaseGeneration:token.LeaseGeneration, Payload:append([]byte(nil), payload...),
			PayloadHash:hash, CommittedAt:now,
		})
		snapshot.Outbox = append(snapshot.Outbox, ResourceRecoveryTaskConsumerOutboxRecord{
			ID:outboxID, GroupID:token.GroupID, TaskID:token.TaskID, EffectID:effectID,
			AssignmentEpoch:token.AssignmentEpoch, ConsumerID:token.ConsumerID,
			MemberGeneration:token.MemberGeneration, LeaseGeneration:token.LeaseGeneration,
			Payload:append([]byte(nil), payload...), PayloadHash:hash,
			State:ResourceRecoveryTaskConsumerOutboxPending, Attempts:0,
			AvailableAt:now, CreatedAt:now, UpdatedAt:now,
		})
		rebuildResourceRecoveryTaskConsumerOutboxIndexV1(snapshot)
		return true, nil
	})
}

// ClaimOutbox atomically claims the earliest eligible record. An expired
// delivery lease can be reclaimed after a worker crashes.
func (s *ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2) ClaimOutbox(
	ctx context.Context, workerID string, lease time.Duration,
) (ResourceRecoveryTaskConsumerOutboxRecord, bool, error) {
	if workerID == "" || lease <= 0 { return ResourceRecoveryTaskConsumerOutboxRecord{}, false, fmt.Errorf("worker ID and positive delivery lease are required") }
	var claimed ResourceRecoveryTaskConsumerOutboxRecord
	found := false
	err := s.update(ctx, func(snapshot *ResourceRecoveryTaskConsumerCoordinationSnapshotV2) (bool, error) {
		now := time.Now()
		for i := range snapshot.Outbox {
			record := &snapshot.Outbox[i]
			eligible := (record.State == ResourceRecoveryTaskConsumerOutboxPending || record.State == ResourceRecoveryTaskConsumerOutboxRetryable) && !record.AvailableAt.After(now)
			expired := record.State == ResourceRecoveryTaskConsumerOutboxDelivering && !record.DeliveryLeaseUntil.After(now)
			if !eligible && !expired { continue }
			if record.Attempts == ^uint64(0) { return false, fmt.Errorf("outbox attempt counter overflow for %q", record.ID) }
			if record.DeliveryGeneration == ^uint64(0) { return false, fmt.Errorf("outbox delivery generation overflow for %q", record.ID) }
			record.State = ResourceRecoveryTaskConsumerOutboxDelivering
			record.DeliveryOwner = workerID
			record.DeliveryGeneration++
			record.DeliveryLeaseUntil = now.Add(lease)
			record.Attempts++
			record.UpdatedAt = now
			claimed = cloneResourceRecoveryTaskConsumerOutboxRecord(*record)
			found = true
			rebuildResourceRecoveryTaskConsumerOutboxIndexV1(snapshot)
			return true, nil
		}
		return false, nil
	})
	return claimed, found, err
}

// AckOutbox marks a delivery complete only for the worker holding its lease.
func (s *ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2) AckOutbox(ctx context.Context, id, workerID string, deliveryGeneration uint64) error {
	return s.update(ctx, func(snapshot *ResourceRecoveryTaskConsumerCoordinationSnapshotV2) (bool, error) {
		for i := range snapshot.Outbox {
			record := &snapshot.Outbox[i]
			if record.ID != id { continue }
			if record.State != ResourceRecoveryTaskConsumerOutboxDelivering || record.DeliveryOwner != workerID || record.DeliveryGeneration != deliveryGeneration || !record.DeliveryLeaseUntil.After(time.Now()) {
				return false, fmt.Errorf("outbox delivery lease lost for %q", id)
			}
			record.State = ResourceRecoveryTaskConsumerOutboxDelivered
			record.DeliveryOwner = ""
			record.DeliveryLeaseUntil = time.Time{}
			record.LastError = ""
			record.UpdatedAt = time.Now()
			rebuildResourceRecoveryTaskConsumerOutboxIndexV1(snapshot)
			return true, nil
		}
		return false, fmt.Errorf("outbox record %q not found", id)
	})
}

// RetryOutbox schedules another delivery or moves the record to dead letter.
// The caller supplies the retry time so backoff policy stays outside storage.
func (s *ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2) RetryOutbox(
	ctx context.Context, id, workerID string, deliveryGeneration uint64, reason string, availableAt time.Time, maxAttempts uint64,
) (ResourceRecoveryTaskConsumerOutboxState, error) {
	var state ResourceRecoveryTaskConsumerOutboxState
	err := s.update(ctx, func(snapshot *ResourceRecoveryTaskConsumerCoordinationSnapshotV2) (bool, error) {
		for i := range snapshot.Outbox {
			record := &snapshot.Outbox[i]
			if record.ID != id { continue }
			if record.State != ResourceRecoveryTaskConsumerOutboxDelivering || record.DeliveryOwner != workerID || record.DeliveryGeneration != deliveryGeneration || !record.DeliveryLeaseUntil.After(time.Now()) {
				return false, fmt.Errorf("outbox delivery lease lost for %q", id)
			}
			record.DeliveryOwner = ""
			record.DeliveryLeaseUntil = time.Time{}
			record.LastError = reason
			record.UpdatedAt = time.Now()
			if maxAttempts > 0 && record.Attempts >= maxAttempts {
				record.State = ResourceRecoveryTaskConsumerOutboxDeadLetter
			} else {
				record.State = ResourceRecoveryTaskConsumerOutboxRetryable
				record.AvailableAt = availableAt
			}
			state = record.State
			rebuildResourceRecoveryTaskConsumerOutboxIndexV1(snapshot)
			return true, nil
		}
		return false, fmt.Errorf("outbox record %q not found", id)
	})
	return state, err
}

func (s *ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2) ListOutbox(ctx context.Context) ([]ResourceRecoveryTaskConsumerOutboxRecord, error) {
	if s == nil || s.store == nil { return nil, fmt.Errorf("nil v2 coordination ownership adapter") }
	snapshot, err := s.store.Load(ctx)
	if err != nil { return nil, err }
	out := make([]ResourceRecoveryTaskConsumerOutboxRecord, len(snapshot.Outbox))
	for i, record := range snapshot.Outbox { out[i] = cloneResourceRecoveryTaskConsumerOutboxRecord(record) }
	return out, nil
}


// ResourceRecoveryTaskConsumerFencedOutboxCommitter atomically commits a
// task result and its durable external-delivery intent.
type ResourceRecoveryTaskConsumerFencedOutboxCommitter interface {
	CommitFencedOutbox(context.Context, ResourceRecoveryTaskConsumerOwnershipToken, string, string, []byte) error
}

var _ ResourceRecoveryTaskConsumerFencedOutboxCommitter = (*ResourceRecoveryTaskConsumerCoordinationOwnershipStoreV2)(nil)
