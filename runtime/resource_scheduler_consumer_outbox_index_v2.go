package runtime

import (
	"fmt"
	"sort"
)

// ResourceRecoveryTaskConsumerOutboxIndexV1 is a persisted materialized index.
// ByID is globally sorted; ByState contains sorted ID/position entries per state.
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
// entries from the canonical Outbox slice. Call when Outbox IDs or states change.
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
		return nil // Legacy snapshots are upgraded on their next Outbox mutation.
	}
	if index.Version != 1 {
		return fmt.Errorf("unsupported outbox index version %d", index.Version)
	}
	if len(index.ByID) != len(snapshot.Outbox) {
		return fmt.Errorf("outbox ID index cardinality mismatch")
	}
	seenPositions := make([]bool, len(snapshot.Outbox))
	for i, entry := range index.ByID {
		if entry.Position < 0 || entry.Position >= len(snapshot.Outbox) {
			return fmt.Errorf("outbox ID index position %d is out of range", entry.Position)
		}
		if seenPositions[entry.Position] {
			return fmt.Errorf("duplicate outbox ID index position %d", entry.Position)
		}
		seenPositions[entry.Position] = true
		if snapshot.Outbox[entry.Position].ID != entry.ID {
			return fmt.Errorf("outbox ID index entry %q points to a different record", entry.ID)
		}
		if i > 0 && index.ByID[i-1].ID >= entry.ID {
			return fmt.Errorf("outbox ID index is not strictly sorted")
		}
	}
	expectedStateCounts := make(map[ResourceRecoveryTaskConsumerOutboxState]int)
	for _, record := range snapshot.Outbox {
		expectedStateCounts[record.State]++
	}
	if len(index.ByState) != len(expectedStateCounts) {
		return fmt.Errorf("outbox state index cardinality mismatch")
	}
	seenStatePositions := make([]bool, len(snapshot.Outbox))
	for state, expectedCount := range expectedStateCounts {
		entries, ok := index.ByState[state]
		if !ok || len(entries) != expectedCount {
			return fmt.Errorf("outbox state index mismatch for %q", state)
		}
		for i, entry := range entries {
			if entry.Position < 0 || entry.Position >= len(snapshot.Outbox) {
				return fmt.Errorf("outbox state index position %d is out of range", entry.Position)
			}
			if seenStatePositions[entry.Position] {
				return fmt.Errorf("duplicate outbox state index position %d", entry.Position)
			}
			seenStatePositions[entry.Position] = true
			record := snapshot.Outbox[entry.Position]
			if record.ID != entry.ID || record.State != state {
				return fmt.Errorf("outbox state index entry %q does not match canonical record", entry.ID)
			}
			if i > 0 && entries[i-1].ID >= entry.ID {
				return fmt.Errorf("outbox state index for %q is not strictly sorted", state)
			}
		}
	}
	return nil
}

// findResourceRecoveryTaskConsumerOutboxPositionsV1 resolves a bounded set of IDs
// through the sorted materialized ID index. It validates each hit against the
// canonical slice before returning positions, and never trusts stale offsets.
func findResourceRecoveryTaskConsumerOutboxPositionsV1(
	snapshot *ResourceRecoveryTaskConsumerCoordinationSnapshotV2,
	ids map[string]uint64,
) (map[string]int, error) {
	if snapshot.OutboxIndex == nil {
		rebuildResourceRecoveryTaskConsumerOutboxIndexV1(snapshot)
	}
	index := snapshot.OutboxIndex
	if index.Version != 1 {
		return nil, fmt.Errorf("unsupported outbox index version %d", index.Version)
	}
	positions := make(map[string]int, len(ids))
	for id := range ids {
		i := sort.Search(len(index.ByID), func(i int) bool {
			return index.ByID[i].ID >= id
		})
		if i == len(index.ByID) || index.ByID[i].ID != id {
			return nil, fmt.Errorf("outbox record %q not found", id)
		}
		entry := index.ByID[i]
		if entry.Position < 0 || entry.Position >= len(snapshot.Outbox) {
			return nil, fmt.Errorf("outbox ID index position %d is out of range", entry.Position)
		}
		if snapshot.Outbox[entry.Position].ID != id {
			return nil, fmt.Errorf("outbox ID index entry %q points to a different record", id)
		}
		positions[id] = entry.Position
	}
	return positions, nil
}


type resourceRecoveryTaskConsumerOutboxStateChangeV1 struct {
	From ResourceRecoveryTaskConsumerOutboxState
	To   ResourceRecoveryTaskConsumerOutboxState
}

// applyResourceRecoveryTaskConsumerOutboxStateChangesV1 updates only the
// affected state buckets. The globally sorted ID index and canonical positions
// remain unchanged because this operation never inserts or removes records.
func applyResourceRecoveryTaskConsumerOutboxStateChangesV1(
	snapshot *ResourceRecoveryTaskConsumerCoordinationSnapshotV2,
	changes map[string]resourceRecoveryTaskConsumerOutboxStateChangeV1,
) error {
	if len(changes) == 0 {
		return nil
	}
	if snapshot.OutboxIndex == nil {
		rebuildResourceRecoveryTaskConsumerOutboxIndexV1(snapshot)
	}
	index := snapshot.OutboxIndex
	if index.Version != 1 {
		return fmt.Errorf("unsupported outbox index version %d", index.Version)
	}
	type resolvedChange struct {
		id string
		position int
		from ResourceRecoveryTaskConsumerOutboxState
		to ResourceRecoveryTaskConsumerOutboxState
	}
	resolved := make([]resolvedChange, 0, len(changes))
	removals := make(map[ResourceRecoveryTaskConsumerOutboxState]map[string]struct{})
	additions := make(map[ResourceRecoveryTaskConsumerOutboxState][]ResourceRecoveryTaskConsumerOutboxIndexEntryV1)
	for id, change := range changes {
		i := sort.Search(len(index.ByID), func(i int) bool { return index.ByID[i].ID >= id })
		if i == len(index.ByID) || index.ByID[i].ID != id {
			return fmt.Errorf("outbox state transition record %q not found in ID index", id)
		}
		entry := index.ByID[i]
		if entry.Position < 0 || entry.Position >= len(snapshot.Outbox) {
			return fmt.Errorf("outbox ID index position %d is out of range", entry.Position)
		}
		record := snapshot.Outbox[entry.Position]
		if record.ID != id || record.State != change.To {
			return fmt.Errorf("outbox state transition for %q does not match canonical record", id)
		}
		if change.From == change.To {
			continue
		}
		resolved = append(resolved, resolvedChange{id: id, position: entry.Position, from: change.From, to: change.To})
		if removals[change.From] == nil {
			removals[change.From] = make(map[string]struct{})
		}
		removals[change.From][id] = struct{}{}
		additions[change.To] = append(additions[change.To], entry)
	}
	// Validate destination buckets as well: a duplicate can only be
	// discovered during merge, so detect it before removing any source entries.
	for state, added := range additions {
		entries := index.ByState[state]
		for _, candidate := range added {
			i := sort.Search(len(entries), func(i int) bool { return entries[i].ID >= candidate.ID })
			if i < len(entries) && entries[i].ID == candidate.ID {
				return fmt.Errorf("duplicate outbox state index entry %q in destination state %q", candidate.ID, state)
			}
		}
	}
	// Validate every source entry before mutating any bucket.
	for _, change := range resolved {
		entries := index.ByState[change.from]
		i := sort.Search(len(entries), func(i int) bool { return entries[i].ID >= change.id })
		if i == len(entries) || entries[i].ID != change.id || entries[i].Position != change.position {
			return fmt.Errorf("outbox source state index missing %q in state %q", change.id, change.from)
		}
	}
	// Filter each source bucket once, avoiding repeated O(bucket-size) shifts.
	for state, remove := range removals {
		entries := index.ByState[state]
		kept := make([]ResourceRecoveryTaskConsumerOutboxIndexEntryV1, 0, len(entries)-len(remove))
		for _, entry := range entries {
			if _, drop := remove[entry.ID]; !drop {
				kept = append(kept, entry)
			}
		}
		if len(kept) == 0 {
			delete(index.ByState, state)
		} else {
			index.ByState[state] = kept
		}
	}
	// Merge each sorted additions batch into its destination bucket once.
	for state, added := range additions {
		sort.Slice(added, func(i, j int) bool { return added[i].ID < added[j].ID })
		existing := index.ByState[state]
		merged := make([]ResourceRecoveryTaskConsumerOutboxIndexEntryV1, 0, len(existing)+len(added))
		i, j := 0, 0
		for i < len(existing) && j < len(added) {
			if existing[i].ID < added[j].ID {
				merged = append(merged, existing[i])
				i++
			} else if added[j].ID < existing[i].ID {
				merged = append(merged, added[j])
				j++
			} else {
				return fmt.Errorf("duplicate outbox state index entry %q in state %q", existing[i].ID, state)
			}
		}
		merged = append(merged, existing[i:]...)
		merged = append(merged, added[j:]...)
		index.ByState[state] = merged
	}
	return nil
}
