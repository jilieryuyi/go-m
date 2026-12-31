package runtime

import (
	"context"
	"fmt"
)

// ResourceRecoveryTaskConsumerWALAppenderV1 is the durable append boundary
// used by the coordination committer.
type ResourceRecoveryTaskConsumerWALAppenderV1 interface {
	Append(payload []byte) (uint64, error)
}

// ResourceRecoveryTaskConsumerWALFencedCommitterV1 is the authoritative
// coordination boundary that rejects stale ownership tokens.
type ResourceRecoveryTaskConsumerWALFencedCommitterV1 interface {
	CommitWALFenced(context.Context, ResourceRecoveryTaskConsumerOwnershipToken, uint64, string, []byte) error
}

// ResourceRecoveryTaskConsumerWALCommitterV1 bridges durable WAL append and
// the coordination store's fenced, revisioned commit. A failed coordination
// commit leaves the already-synced WAL frame available for explicit replay.
type ResourceRecoveryTaskConsumerWALCommitterV1 struct {
	WAL ResourceRecoveryTaskConsumerWALAppenderV1
	Coordination ResourceRecoveryTaskConsumerWALFencedCommitterV1
	// StreamID is persisted on each WAL-backed coordination effect when supported.
	StreamID string
	WALInstanceID string
	WALPath string
}

func NewResourceRecoveryTaskConsumerWALCommitterV1(
	wal ResourceRecoveryTaskConsumerWALAppenderV1,
	coordination ResourceRecoveryTaskConsumerWALFencedCommitterV1,
) (*ResourceRecoveryTaskConsumerWALCommitterV1, error) {
	if wal == nil { return nil, fmt.Errorf("nil WAL appender") }
	if coordination == nil { return nil, fmt.Errorf("nil WAL coordination committer") }
	return &ResourceRecoveryTaskConsumerWALCommitterV1{WAL: wal, Coordination: coordination}, nil
}

// NewResourceRecoveryTaskConsumerWALCommitterForStreamV1 creates a committer
// whose coordination effects carry an explicit, stable stream identity.
func NewResourceRecoveryTaskConsumerWALCommitterForStreamV1(
	wal ResourceRecoveryTaskConsumerWALAppenderV1,
	coordination ResourceRecoveryTaskConsumerWALFencedCommitterV1,
	streamID string,
) (*ResourceRecoveryTaskConsumerWALCommitterV1, error) {
	if err := validateResourceRecoveryTaskConsumerWALStreamIDV1(streamID, false); err != nil { return nil, err }
	committer, err := NewResourceRecoveryTaskConsumerWALCommitterV1(wal, coordination)
	if err != nil { return nil, err }
	if _, ok := coordination.(interface {
		CommitWALFencedStreamIdentity(context.Context, ResourceRecoveryTaskConsumerOwnershipToken, string, string, string, uint64, string, []byte) error
		ClaimWALStreamIdentity(context.Context, ResourceRecoveryTaskConsumerOwnershipToken, string, string, string) error
	}); !ok { return nil, fmt.Errorf("coordination committer does not support WAL file identity claims") }
	identityProvider, ok := wal.(interface {
		WALIdentity() (string, error)
		WALLocation() string
	})
	if !ok { return nil, fmt.Errorf("WAL appender does not expose a durable file identity") }
	identity, err := identityProvider.WALIdentity()
	if err != nil { return nil, fmt.Errorf("read WAL file identity: %w", err) }
	if identity == "" || identityProvider.WALLocation() == "" {
		return nil, fmt.Errorf("WAL appender returned an empty file identity or location")
	}
	committer.StreamID = streamID
	committer.WALInstanceID = identity
	committer.WALPath = identityProvider.WALLocation()
	return committer, nil
}

func (c *ResourceRecoveryTaskConsumerWALCommitterV1) validateStreamBinding() error {
	if err := validateResourceRecoveryTaskConsumerWALStreamIDV1(c.StreamID, true); err != nil { return err }
	if c.StreamID == "" {
		if c.WALInstanceID != "" || c.WALPath != "" { return fmt.Errorf("legacy WAL committer cannot carry a named file identity") }
		return nil
	}
	provider, ok := c.WAL.(interface {
		WALIdentity() (string, error)
		WALLocation() string
	})
	if !ok { return fmt.Errorf("WAL appender does not expose a durable file identity") }
	identity, err := provider.WALIdentity()
	if err != nil { return fmt.Errorf("read WAL file identity: %w", err) }
	if identity != c.WALInstanceID || provider.WALLocation() != c.WALPath {
		return fmt.Errorf("WAL appender identity changed after committer construction")
	}
	return nil
}

// AppendAndCommit syncs a WAL frame first, then commits its sequence and
// payload under the current owner token in the coordination store. If the
// second step fails, the returned sequence identifies the durable frame that
// recovery may replay with the same effect ID and ownership token.
func (c *ResourceRecoveryTaskConsumerWALCommitterV1) AppendAndCommit(
	ctx context.Context,
	token ResourceRecoveryTaskConsumerOwnershipToken,
	effectID string,
	payload []byte,
) (uint64, error) {
	if c == nil || c.WAL == nil || c.Coordination == nil {
		return 0, fmt.Errorf("incomplete WAL committer")
	}
	if ctx == nil { return 0, fmt.Errorf("nil WAL commit context") }
	if err := ctx.Err(); err != nil { return 0, err }
	if err := c.validateStreamBinding(); err != nil { return 0, err }
	if effectID == "" { return 0, fmt.Errorf("effect ID must not be empty") }
	if err := validateResourceRecoveryTaskConsumerOwnershipTokenShape(token); err != nil { return 0, err }
	if c.StreamID != "" {
		claimer, ok := c.Coordination.(interface {
			ClaimWALStreamIdentity(context.Context, ResourceRecoveryTaskConsumerOwnershipToken, string, string, string) error
		})
		if !ok { return 0, fmt.Errorf("coordination committer does not support WAL file identity claims") }
		if err := claimer.ClaimWALStreamIdentity(ctx, token, c.StreamID, c.WALInstanceID, c.WALPath); err != nil {
			return 0, fmt.Errorf("claim WAL stream identity before append: %w", err)
		}
	}
	sequence, err := c.WAL.Append(payload)
	if err != nil { return 0, err }
	var commitErr error
	if c.StreamID != "" {
		streamCommitter, ok := c.Coordination.(interface { CommitWALFencedStreamIdentity(context.Context, ResourceRecoveryTaskConsumerOwnershipToken, string, string, string, uint64, string, []byte) error })
		if !ok { return sequence, fmt.Errorf("coordination committer does not support WAL file identity binding") }
		commitErr = streamCommitter.CommitWALFencedStreamIdentity(ctx, token, c.StreamID, c.WALInstanceID, c.WALPath, sequence, effectID, payload)
	} else {
		commitErr = c.Coordination.CommitWALFenced(ctx, token, sequence, effectID, payload)
	}
	if commitErr != nil {
		return sequence, fmt.Errorf("WAL frame %d is durable but coordination commit failed: %w", sequence, commitErr)
	}
	return sequence, nil
}

// ReplayFrame commits an already durable frame without appending it again.
// Replaying the same frame/effect is idempotent; stale owner tokens are rejected
// by the authoritative coordination store.
func (c *ResourceRecoveryTaskConsumerWALCommitterV1) ReplayFrame(
	ctx context.Context,
	token ResourceRecoveryTaskConsumerOwnershipToken,
	frame ResourceRecoveryTaskConsumerWALFrameV1,
	effectID string,
) error {
	if c == nil || c.Coordination == nil { return fmt.Errorf("incomplete WAL committer") }
	if ctx == nil { return fmt.Errorf("nil WAL replay context") }
	if err := ctx.Err(); err != nil { return err }
	if frame.Sequence == 0 { return ErrResourceRecoveryTaskConsumerWALInvalidSequence }
	if err := c.validateStreamBinding(); err != nil { return err }
	if effectID == "" { return fmt.Errorf("effect ID must not be empty") }
	if err := validateResourceRecoveryTaskConsumerOwnershipTokenShape(token); err != nil { return err }
	if c.StreamID != "" {
		streamCommitter, ok := c.Coordination.(interface { CommitWALFencedStreamIdentity(context.Context, ResourceRecoveryTaskConsumerOwnershipToken, string, string, string, uint64, string, []byte) error })
		if !ok { return fmt.Errorf("coordination committer does not support WAL file identity binding") }
		return streamCommitter.CommitWALFencedStreamIdentity(ctx, token, c.StreamID, c.WALInstanceID, c.WALPath, frame.Sequence, effectID, frame.Payload)
	}
	return c.Coordination.CommitWALFenced(ctx, token, frame.Sequence, effectID, frame.Payload)
}
