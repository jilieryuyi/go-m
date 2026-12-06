package runtime

import (
	"fmt"
	"sort"
)

// ResourceRecoveryTaskConsumerOutboxIndexV1 is a persisted materialized index.
// ByID is globally sorted; ByState contains sorted IDs for each lifecycle state.
// It is an optimization only: the Outbox records remain the source of truth.
type ResourceRecoveryTaskConsumerOutboxIndexEntryV1 struct {
	ID string `json:"id"`
	Position int `json:"position"`
}

type ResourceRecoveryTaskConsumerOutboxIndexV1 struct {
	Version uint8 `json:"version"`
	ByID []ResourceRecoveryTaskConsumerOutboxIndexEntryV1 `json:"by_id"`
	ByState map[ResourceRecoveryTaskConsumerOutboxState][]ResourceRecoveryTaskConsumerOutboxIndexEntryV1 `json:"by_state"`
}

func cloneResourceRecoveryTaskConsumerOutboxIndexV1(in *ResourceRecoveryTaskConsumerOutboxIndexV1) *ResourceRecoveryTaskConsumerOutboxIndexV1 {
	if in == nil {
		return nil
	}
	out := &ResourceRecoveryTaskConsumerOutboxIndexV1{
		Version: in.Version,
		ByID: append([]ResourceRecoveryTaskConsumerOutboxIndexEntryV1(nil), in.ByID...),
		ByState: make(map[ResourceRecoveryTaskConsumerOutboxState][]ResourceRecoveryTaskConsumerOutboxIndexEntryV1, len(in.ByState)),
	}
	for state, ids := range in.ByState {
		out.ByState[state] = append([]ResourceRecoveryTaskConsumerOutboxIndexEntryV1(nil), ids...)
	}
	return out
}

// rebuildResourceRecoveryTaskConsumerOutboxIndexV1 derives deterministic index
// entries from the canonical Outbox slice. Call before committing any mutation.
func rebuildResourceRecoveryTaskConsumerOutboxIndexV1(snapshot *ResourceRecoveryTaskConsumerCoordinationSnapshotV2) {
	index := &ResourceRecoveryTaskConsumerOutboxIndexV1{
		Version: 1,
		ByID: make([]ResourceRecoveryTaskConsumerOutboxIndexEntryV1, 0, len(snapshot.Outbox)),
		ByState: make(map[ResourceRecoveryTaskConsumerOutboxState][]ResourceRecoveryTaskConsumerOutboxIndexEntryV1),
	}
	for _, record := range snapshot.Outbox {
		entry := ResourceRecoveryTaskConsumerOutboxIndexEntryV1{ID: record.ID, Position: len(index.ByID)}
		index.ByID = append(index.ByID, entry)
		index.ByState[record.State] = append(index.ByState[record.State], entry)
	}
	sort.Slice(index.ByID, func(i, j int) bool { return index.ByID[i].ID < index.ByID[j].ID })
	for state := range index.ByState {
		sort.Slice(index.ByState[state], func(i, j int) bool {
			return index.ByState[state][i].ID < index.ByState[state][j].ID
		})
	}
	snapshot.OutboxIndex = index
}

func validateResourceRecoveryTaskConsumerOutboxIndexV1(snapshot ResourceRecoveryTaskConsumerCoordinationSnapshotV2) error {
	index := snapshot.OutboxIndex
	if index == nil {
		return nil // Legacy snapshots are upgraded on their next mutation.
	}
	if index.Version != 1 {
		return fmt.Errorf("unsupported outbox index version %d", index.Version)
	}
	expected := ResourceRecoveryTaskConsumerCoordinationSnapshotV2{Outbox: snapshot.Outbox}
	rebuildResourceRecoveryTaskConsumerOutboxIndexV1(&expected)
	if len(index.ByID) != len(expected.OutboxIndex.ByID) {
		return fmt.Errorf("outbox ID index cardinality mismatch")
	}
	for i := range index.ByID {
		if index.ByID[i] != expected.OutboxIndex.ByID[i] {
			return fmt.Errorf("outbox ID index mismatch at position %d", i)
		}
	}
	if len(index.ByState) != len(expected.OutboxIndex.ByState) {
		return fmt.Errorf("outbox state index cardinality mismatch")
	}
	for state, expectedIDs := range expected.OutboxIndex.ByState {
		actualIDs, ok := index.ByState[state]
		if !ok || len(actualIDs) != len(expectedIDs) {
			return fmt.Errorf("outbox state index mismatch for %q", state)
		}
		for i := range expectedIDs {
			if actualIDs[i] != expectedIDs[i] {
				return fmt.Errorf("outbox state index mismatch for %q at position %d", state, i)
			}
		}
	}
	return nil
}
