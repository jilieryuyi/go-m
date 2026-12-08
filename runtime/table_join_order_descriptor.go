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
