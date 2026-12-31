package runtime

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"sync"
	"time"
)

// ResourceRecoveryTaskConsumerFencedEffect is an immutable committed result.
type ResourceRecoveryTaskConsumerFencedEffect struct {
	GroupID string
	TaskID string
	EffectID string
	ConsumerID string
	AssignmentEpoch uint64
	MemberGeneration uint64
	LeaseGeneration uint64
	// WALSequence links this committed effect to a durable WAL frame. Zero
	// means the effect was committed through the legacy non-WAL API.
	WALSequence uint64
	// WALStreamID identifies the durable WAL namespace. Empty is retained for
	// legacy records written before stream identity was persisted.
	WALStreamID string
	Payload []byte
	PayloadHash [32]byte
	CommittedAt time.Time
}

// ResourceRecoveryTaskConsumerWALCheckpointV1 records a verified WAL prefix
// covered by the coordination snapshot at CoordinationRevision.
type ResourceRecoveryTaskConsumerWALCheckpointV1 struct {
	StreamID string `json:"stream_id"`
	ThroughSequence uint64 `json:"through_sequence"`
	WALPrefixHash [32]byte `json:"wal_prefix_hash"`
	CoordinationRevision uint64 `json:"coordination_revision"`
	CreatedAt time.Time `json:"created_at"`
}

type resourceRecoveryTaskConsumerEffectKey struct {
	groupID string
	taskID string
	effectID string
}

type resourceRecoveryTaskConsumerTaskKey struct {
	groupID string
	taskID string
}

// MemoryResourceRecoveryTaskConsumerFencedEffectStore is a process-local
// fencing authority and idempotent result sink. Ownership activation and
// effect commit are serialized by the same mutex.
type MemoryResourceRecoveryTaskConsumerFencedEffectStore struct {
	mu sync.Mutex
	owners map[resourceRecoveryTaskConsumerTaskKey]ResourceRecoveryTaskConsumerOwnershipToken
	effects map[resourceRecoveryTaskConsumerEffectKey]ResourceRecoveryTaskConsumerFencedEffect
}

func NewMemoryResourceRecoveryTaskConsumerFencedEffectStore() *MemoryResourceRecoveryTaskConsumerFencedEffectStore {
	return &MemoryResourceRecoveryTaskConsumerFencedEffectStore{
		owners: make(map[resourceRecoveryTaskConsumerTaskKey]ResourceRecoveryTaskConsumerOwnershipToken),
		effects: make(map[resourceRecoveryTaskConsumerEffectKey]ResourceRecoveryTaskConsumerFencedEffect),
	}
}

// ActivateOwnership installs the token that will be authoritative at the
// effect boundary. Callers should activate the planned next owner before
// publishing the new assignment or exposing its grants; then old writes are
// fenced before the new consumer starts work. Do not activate an owner from an
// uncommitted plan unless the caller controls that publication sequence.
// Epochs and generations may only move forward. A different owner cannot
// replace an owner within the same assignment epoch.
func (s *MemoryResourceRecoveryTaskConsumerFencedEffectStore) ActivateOwnership(ctx context.Context, token ResourceRecoveryTaskConsumerOwnershipToken) error {
	if s == nil { return fmt.Errorf("nil fenced effect store") }
	if ctx == nil { return fmt.Errorf("nil fenced effect context") }
	if err := ctx.Err(); err != nil { return err }
	if err := validateResourceRecoveryTaskConsumerOwnershipTokenShape(token); err != nil { return err }
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil { return err }
	if s.owners == nil { s.owners = make(map[resourceRecoveryTaskConsumerTaskKey]ResourceRecoveryTaskConsumerOwnershipToken) }
	key := resourceRecoveryTaskConsumerTaskKey{groupID:token.GroupID, taskID:token.TaskID}
	current, exists := s.owners[key]
	if exists {
		if token.AssignmentEpoch < current.AssignmentEpoch { return fmt.Errorf("ownership assignment epoch cannot move backwards") }
		if token.AssignmentEpoch == current.AssignmentEpoch {
			if token.ConsumerID != current.ConsumerID { return fmt.Errorf("task owner cannot change within assignment epoch %d", token.AssignmentEpoch) }
			if token.MemberGeneration < current.MemberGeneration { return fmt.Errorf("member generation cannot move backwards") }
			if token.LeaseGeneration < current.LeaseGeneration { return fmt.Errorf("lease generation cannot move backwards") }
			if token.MemberGeneration == current.MemberGeneration && token.LeaseGeneration == current.LeaseGeneration { return nil }
		}
	}
	s.owners[key] = token
	return nil
}

// CommitFenced applies one effect only when the complete token is the current
// task owner. effectID is idempotent per task; reusing it with different bytes
// is rejected instead of silently overwriting the first result.
func (s *MemoryResourceRecoveryTaskConsumerFencedEffectStore) CommitFenced(ctx context.Context, token ResourceRecoveryTaskConsumerOwnershipToken, effectID string, effect []byte) error {
	if s == nil { return fmt.Errorf("nil fenced effect store") }
	if ctx == nil { return fmt.Errorf("nil fenced effect context") }
	if err := ctx.Err(); err != nil { return err }
	if err := validateResourceRecoveryTaskConsumerOwnershipTokenShape(token); err != nil { return err }
	if effectID == "" { return fmt.Errorf("effect ID must not be empty") }
	hash := sha256.Sum256(effect)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil { return err }
	current, ok := s.owners[resourceRecoveryTaskConsumerTaskKey{groupID:token.GroupID, taskID:token.TaskID}]
	if !ok || current != token { return fmt.Errorf("stale task ownership token") }
	if s.effects == nil { s.effects = make(map[resourceRecoveryTaskConsumerEffectKey]ResourceRecoveryTaskConsumerFencedEffect) }
	key := resourceRecoveryTaskConsumerEffectKey{groupID:token.GroupID, taskID:token.TaskID, effectID:effectID}
	if previous, exists := s.effects[key]; exists {
		if previous.PayloadHash != hash || !bytes.Equal(previous.Payload, effect) { return fmt.Errorf("effect ID %q was already committed with different payload", effectID) }
		return nil
	}
	s.effects[key] = ResourceRecoveryTaskConsumerFencedEffect{
		GroupID:token.GroupID, TaskID:token.TaskID, EffectID:effectID,
		ConsumerID:token.ConsumerID, AssignmentEpoch:token.AssignmentEpoch,
		MemberGeneration:token.MemberGeneration, LeaseGeneration:token.LeaseGeneration,
		Payload:append([]byte(nil), effect...), PayloadHash:hash, CommittedAt:time.Now(),
	}
	return nil
}

// GetEffect returns a detached copy of a committed effect.
func (s *MemoryResourceRecoveryTaskConsumerFencedEffectStore) GetEffect(groupID, taskID, effectID string) (ResourceRecoveryTaskConsumerFencedEffect, bool) {
	if s == nil { return ResourceRecoveryTaskConsumerFencedEffect{}, false }
	s.mu.Lock()
	defer s.mu.Unlock()
	effect, ok := s.effects[resourceRecoveryTaskConsumerEffectKey{groupID:groupID, taskID:taskID, effectID:effectID}]
	if !ok { return ResourceRecoveryTaskConsumerFencedEffect{}, false }
	effect.Payload = append([]byte(nil), effect.Payload...)
	return effect, true
}

func validateResourceRecoveryTaskConsumerOwnershipTokenShape(token ResourceRecoveryTaskConsumerOwnershipToken) error {
	if token.GroupID == "" || token.ConsumerID == "" || token.TaskID == "" || token.AssignmentEpoch == 0 || token.MemberGeneration == 0 || token.LeaseGeneration == 0 {
		return fmt.Errorf("invalid ownership token")
	}
	return nil
}

var _ ResourceRecoveryTaskConsumerFencedEffectStore = (*MemoryResourceRecoveryTaskConsumerFencedEffectStore)(nil)
