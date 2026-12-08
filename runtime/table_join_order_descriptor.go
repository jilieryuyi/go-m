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
}

// cloneJoinOrderExecutionDescriptor detaches all mutable slices before the
// descriptor is retained by a Table or exposed through a statistics snapshot.
func cloneJoinOrderExecutionDescriptor(source *JoinOrderExecutionDescriptor) *JoinOrderExecutionDescriptor {
	if source == nil { return nil }
	clone := &JoinOrderExecutionDescriptor{
		Fingerprint: source.Fingerprint,
		RelationOrder: append([]int(nil), source.RelationOrder...),
		Steps: make([]JoinOrderExecutionStep, len(source.Steps)),
	}
	for i, step := range source.Steps {
		clone.Steps[i] = step
		clone.Steps[i].PredicateIndexes = append([]int(nil), step.PredicateIndexes...)
	}
	return clone
}

func newJoinOrderExecutionDescriptor(plan JoinOrderPlan, steps []JoinOrderExecutionStep) (*JoinOrderExecutionDescriptor, error) {
	descriptor := &JoinOrderExecutionDescriptor{
		RelationOrder: append([]int(nil), plan.RelationOrder...),
		Steps: make([]JoinOrderExecutionStep, len(steps)),
	}
	for i, step := range steps {
		descriptor.Steps[i] = step
		descriptor.Steps[i].PredicateIndexes = append([]int(nil), step.PredicateIndexes...)
	}
	payload := struct {
		RelationOrder []int `json:"relationOrder"`
		Steps []JoinOrderExecutionStep `json:"steps"`
	}{RelationOrder: descriptor.RelationOrder, Steps: descriptor.Steps}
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
	descriptor := &JoinOrderExecutionDescriptor{
		Fingerprint: snapshot.JoinOrderExecutionFingerprint,
		RelationOrder: append([]int(nil), snapshot.JoinOrderRelationOrder...),
		Steps: make([]JoinOrderExecutionStep, len(snapshot.JoinOrderExecutionSteps)),
	}
	for i, step := range snapshot.JoinOrderExecutionSteps {
		descriptor.Steps[i] = step
		descriptor.Steps[i].PredicateIndexes = append([]int(nil), step.PredicateIndexes...)
		if step.Ordinal != i+1 || step.RelationIndex != plan.RelationOrder[i+1] {
			return fmt.Errorf("execution snapshot Join execution step %d does not match optimizer order", i+1)
		}
	}
	expected, err := newJoinOrderExecutionDescriptor(plan, descriptor.Steps)
	if err != nil { return err }
	if expected.Fingerprint != descriptor.Fingerprint {
		return fmt.Errorf("execution snapshot Join execution descriptor fingerprint is inconsistent")
	}
	return nil
}
