package runtime

import (
	"fmt"

	"github.com/jilieryuyi/go-m/semantic"
)

// IncrementalMemberResult is the value produced for one member in an SCC step.
// Values are returned in the step's deterministic member order.
type IncrementalMemberResult struct {
	Identity semantic.MemberIdentity
	Value Value
	Reused bool
}

// EvaluateIncrementalStep forces the requested step through the session's
// existing member thunks. It first initializes the section document, then
// evaluates members in SCC order using the supplied evaluation context.
// Successful reusable scalars are published into the session cache; failed
// members are never published. The caller must complete/fail the tracker step
// only after this method returns.
func (s *EvaluationSession) EvaluateIncrementalStep(plan IncrementalExecutionPlan, stepIndex int, context *EvaluationContext) ([]IncrementalMemberResult, error) {
	if s == nil || s.result == nil {
		return nil, fmt.Errorf("nil M evaluation session")
	}
	if plan.CurrentRevision != s.revision {
		return nil, fmt.Errorf("incremental plan revision %d does not match session revision %d", plan.CurrentRevision, s.revision)
	}
	if stepIndex < 0 || stepIndex >= len(plan.Steps) {
		return nil, fmt.Errorf("incremental step index %d out of range", stepIndex)
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	// Section initialization installs all mutually-visible lazy member thunks.
	// It does not force member expressions.
	if _, err := s.result.Force(context); err != nil {
		return nil, err
	}

	step := plan.Steps[stepIndex]
	results := make([]IncrementalMemberResult, 0, len(step.Members))
	for _, member := range step.Members {
		s.mu.RLock()
		cached, reused := s.memberValues[member.Identity]
		thunk := s.memberThunks[member.Identity]
		s.mu.RUnlock()
		if reused {
			results = append(results, IncrementalMemberResult{Identity: member.Identity, Value: cached, Reused: true})
			continue
		}
		if thunk == nil {
			return results, fmt.Errorf("member thunk not initialized for %s!%s", member.Identity.Section, member.Identity.Member)
		}
		value, err := thunk.Force(context)
		if err != nil {
			return results, fmt.Errorf("evaluate %s!%s: %w", member.Identity.Section, member.Identity.Member, err)
		}
		results = append(results, IncrementalMemberResult{Identity: member.Identity, Value: value})
		if reusable, ok := cloneReusableScalar(value); ok {
			s.mu.Lock()
			// Do not overwrite a value published by another concurrent reader.
			if _, exists := s.memberValues[member.Identity]; !exists {
				s.memberValues[member.Identity] = reusable
			}
			s.mu.Unlock()
		}
	}
	return results, nil
}
