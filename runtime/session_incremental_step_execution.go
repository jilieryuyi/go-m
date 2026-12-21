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
// Successful reusable scalars are published only after every member in the SCC
// succeeds. The plan executor uses a staged internal path so tracker completion
// remains the publication boundary when steps are run by the scheduler.
func (s *EvaluationSession) EvaluateIncrementalStep(plan IncrementalExecutionPlan, stepIndex int, context *EvaluationContext) ([]IncrementalMemberResult, error) {
	if s == nil {
		return nil, fmt.Errorf("nil M evaluation session")
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	if err := context.HostContext().Err(); err != nil {
		return nil, err
	}
	release, err := s.acquireExecution(context.HostContext())
	if err != nil {
		return nil, err
	}
	defer release()
	return s.evaluateIncrementalStep(plan, stepIndex, context, true)
}

// evaluateIncrementalStep evaluates one SCC. When commit is false, results stay
// hidden from reusable session caches until the scheduler records the step as
// completed. This makes tracker completion the cache publication boundary.
func (s *EvaluationSession) evaluateIncrementalStep(plan IncrementalExecutionPlan, stepIndex int, context *EvaluationContext, commit bool) ([]IncrementalMemberResult, error) {
	if s == nil || s.result == nil {
		return nil, fmt.Errorf("nil M evaluation session")
	}
	if err := ValidateIncrementalExecutionPlanForSession(plan, s); err != nil {
		return nil, err
	}
	if stepIndex < 0 || stepIndex >= len(plan.Steps) {
		return nil, fmt.Errorf("incremental step index %d out of range", stepIndex)
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	// Reject cancellation before changing cache visibility or forcing the
	// session initializer. The check is repeated after the public entry point
	// acquires executionMu, covering cancellation while waiting for ownership.
	if err := context.HostContext().Err(); err != nil {
		return nil, err
	}
	step := plan.Steps[stepIndex]

	// Exclude the entire SCC before forcing any member. A partial success,
	// cancellation, or scheduler rejection must not become an ancestor-cache
	// candidate merely because an individual thunk completed.
	s.mu.Lock()
	for _, member := range step.Members {
		delete(s.memberValues, member.Identity)
		s.memberCacheExcluded[member.Identity] = struct{}{}
	}
	s.mu.Unlock()

	// Section initialization installs all mutually-visible lazy member thunks.
	// It does not force member expressions.
	if _, err := s.result.Force(context); err != nil {
		return nil, err
	}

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
			return nil, fmt.Errorf("member thunk not initialized for %s!%s", member.Identity.Section, member.Identity.Member)
		}
		value, err := thunk.Force(context)
		if err != nil {
			return nil, fmt.Errorf("evaluate %s!%s: %w", member.Identity.Section, member.Identity.Member, err)
		}
		results = append(results, IncrementalMemberResult{Identity: member.Identity, Value: value})
	}
	if err := context.HostContext().Err(); err != nil {
		return nil, err
	}
	if commit {
		s.commitIncrementalStepResults(results)
	}
	return results, nil
}

// excludeIncrementalPlanMembers invalidates every scheduled member before the
// first worker can initialize the section document. Section initialization
// creates thunks only for members absent from the inherited-value cache; doing
// this once for the whole plan prevents one worker from initializing a sibling
// member before another worker has removed that member's stale cached value.
func (s *EvaluationSession) excludeIncrementalPlanMembers(plan IncrementalExecutionPlan) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, step := range plan.Steps {
		for _, member := range step.Members {
			delete(s.memberValues, member.Identity)
			s.memberCacheExcluded[member.Identity] = struct{}{}
		}
	}
}

// commitIncrementalStepResults publishes reusable values only after every
// member in the SCC has evaluated and the caller has accepted the step.
func (s *EvaluationSession) commitIncrementalStepResults(results []IncrementalMemberResult) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, result := range results {
		delete(s.memberCacheExcluded, result.Identity)
		if reusable, ok := cloneReusableScalar(result.Value); ok {
			s.memberValues[result.Identity] = reusable
		}
	}
}
