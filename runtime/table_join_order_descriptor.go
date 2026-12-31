package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

// JoinOrderExecutionDescriptor is the immutable-by-convention record emitted
// by the physical left-deep pipeline builder. Its fingerprint identifies the
// exact relation order and predicate-to-stage mapping consumed by that builder;
// it is not a security signature or proof that a caller later consumed rows.
type JoinOrderExecutionDescriptor struct {
	Fingerprint string `json:"fingerprint"`
	RelationOrder []int `json:"relationOrder"`
	Steps []JoinOrderExecutionStep `json:"steps"`
	JoinNodeIDsInExecutionOrder []string `json:"joinNodeIdsInExecutionOrder"`
}

// cloneJoinOrderExecutionDescriptor detaches all mutable slices before the
// descriptor is retained by a Table or exposed through a statistics snapshot.
func cloneJoinOrderExecutionDescriptor(source *JoinOrderExecutionDescriptor) *JoinOrderExecutionDescriptor {
	if source == nil { return nil }
	clone := &JoinOrderExecutionDescriptor{
		Fingerprint: source.Fingerprint,
		RelationOrder: append([]int(nil), source.RelationOrder...),
		Steps: make([]JoinOrderExecutionStep, len(source.Steps)),
		JoinNodeIDsInExecutionOrder: append([]string(nil), source.JoinNodeIDsInExecutionOrder...),
	}
	for i, step := range source.Steps {
		clone.Steps[i] = step
		clone.Steps[i].PredicateIndexes = append([]int(nil), step.PredicateIndexes...)
	}
	return clone
}

func newJoinOrderExecutionDescriptor(plan JoinOrderPlan, steps []JoinOrderExecutionStep, joinNodeIDs []string) (*JoinOrderExecutionDescriptor, error) {
	if len(joinNodeIDs) != len(steps) {
		return nil, fmt.Errorf("Join node mapping has %d IDs for %d execution steps", len(joinNodeIDs), len(steps))
	}
	seenNodeIDs := make(map[string]struct{}, len(joinNodeIDs))
	for _, id := range joinNodeIDs {
		if id == "" {
			return nil, fmt.Errorf("Join execution descriptor contains an empty logical node ID")
		}
		if _, exists := seenNodeIDs[id]; exists {
			return nil, fmt.Errorf("Join execution descriptor repeats logical node ID %q", id)
		}
		seenNodeIDs[id] = struct{}{}
	}
	descriptor := &JoinOrderExecutionDescriptor{
		RelationOrder: append([]int(nil), plan.RelationOrder...),
		Steps: make([]JoinOrderExecutionStep, len(steps)),
		JoinNodeIDsInExecutionOrder: append([]string(nil), joinNodeIDs...),
	}
	for i, step := range steps {
		descriptor.Steps[i] = step
		descriptor.Steps[i].PredicateIndexes = append([]int(nil), step.PredicateIndexes...)
	}
	payload := struct {
		RelationOrder []int `json:"relationOrder"`
		Steps []JoinOrderExecutionStep `json:"steps"`
		JoinNodeIDsInExecutionOrder []string `json:"joinNodeIdsInExecutionOrder"`
	}{RelationOrder: descriptor.RelationOrder, Steps: descriptor.Steps, JoinNodeIDsInExecutionOrder: descriptor.JoinNodeIDsInExecutionOrder}
	encoded, err := json.Marshal(payload)
	if err != nil { return nil, fmt.Errorf("marshal Join execution descriptor: %w", err) }
	sum := sha256.Sum256(encoded)
	descriptor.Fingerprint = hex.EncodeToString(sum[:])
	return descriptor, nil
}

func equalJoinOrderRelationIndexes(left, right []int) bool {
	if len(left) != len(right) { return false }
	for i := range left { if left[i] != right[i] { return false } }
	return true
}

// ValidateJoinOrderExecutionSnapshot verifies that the execution snapshot
// carries a self-consistent descriptor emitted by BuildInnerJoinPipeline and
// that its relation order is exactly the optimizer order being analyzed.
func ValidateJoinOrderExecutionSnapshot(plan JoinOrderPlan, snapshot TableExecutionStatsSnapshot) error {
	if snapshot.JoinOrderExecutionFingerprint == "" {
		return fmt.Errorf("execution snapshot has no builder-produced Join execution descriptor")
	}
	if !equalJoinOrderRelationIndexes(snapshot.JoinOrderRelationOrder, plan.RelationOrder) {
		return fmt.Errorf("execution snapshot relation order does not match the supplied JoinOrderPlan")
	}
	if len(snapshot.JoinOrderExecutionSteps) != len(plan.RelationOrder)-1 {
		return fmt.Errorf("execution snapshot Join execution descriptor has an invalid step count")
	}
	if len(snapshot.JoinOrderJoinNodeIDsInExecutionOrder) != len(snapshot.JoinOrderExecutionSteps) {
		return fmt.Errorf("execution snapshot Join node mapping does not match the number of execution steps")
	}
	seenNodeIDs := make(map[string]struct{}, len(snapshot.JoinOrderJoinNodeIDsInExecutionOrder))
	for _, id := range snapshot.JoinOrderJoinNodeIDsInExecutionOrder {
		if id == "" { return fmt.Errorf("execution snapshot contains an empty Join node ID") }
		if _, exists := seenNodeIDs[id]; exists { return fmt.Errorf("execution snapshot repeats Join node ID %q", id) }
		seenNodeIDs[id] = struct{}{}
	}
	descriptor := &JoinOrderExecutionDescriptor{
		Fingerprint: snapshot.JoinOrderExecutionFingerprint,
		RelationOrder: append([]int(nil), snapshot.JoinOrderRelationOrder...),
		Steps: make([]JoinOrderExecutionStep, len(snapshot.JoinOrderExecutionSteps)),
		JoinNodeIDsInExecutionOrder: append([]string(nil), snapshot.JoinOrderJoinNodeIDsInExecutionOrder...),
	}
	seenPredicateIndexes := make(map[int]struct{})
	for i, step := range snapshot.JoinOrderExecutionSteps {
		if len(step.PredicateIndexes) == 0 {
			return fmt.Errorf("execution snapshot Join execution step %d has no predicates", i+1)
		}
		descriptor.Steps[i] = step
		descriptor.Steps[i].PredicateIndexes = append([]int(nil), step.PredicateIndexes...)
		if step.Ordinal != i+1 || step.RelationIndex != plan.RelationOrder[i+1] {
			return fmt.Errorf("execution snapshot Join execution step %d does not match optimizer order", i+1)
		}
		for _, predicateIndex := range step.PredicateIndexes {
			if predicateIndex < 0 {
				return fmt.Errorf("execution snapshot Join execution step %d has a negative predicate index", i+1)
			}
			if _, exists := seenPredicateIndexes[predicateIndex]; exists {
				return fmt.Errorf("execution snapshot repeats predicate index %d", predicateIndex)
			}
			seenPredicateIndexes[predicateIndex] = struct{}{}
		}
	}
	expected, err := newJoinOrderExecutionDescriptor(plan, descriptor.Steps, descriptor.JoinNodeIDsInExecutionOrder)
	if err != nil { return err }
	if expected.Fingerprint != descriptor.Fingerprint {
		return fmt.Errorf("execution snapshot Join execution descriptor fingerprint is inconsistent")
	}
	return nil
}
