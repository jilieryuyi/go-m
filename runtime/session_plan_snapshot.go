package runtime

import "github.com/jilieryuyi/go-m/semantic"

// EvaluationPlanSnapshot is a detached, non-forcing view of the session's
// dependency-first execution schedule. Each component is an SCC and must be
// treated as one scheduling unit; components are ordered so dependencies
// precede their consumers.
type EvaluationPlanSnapshot struct {
	Revision   uint64
	Components []EvaluationPlanComponent
}

// EvaluationPlanComponent is one strongly connected component in the
// dependency-first schedule. Index is its zero-based position in that schedule.
type EvaluationPlanComponent struct {
	Index   int
	Members []EvaluationPlanMember
}

// EvaluationPlanMember describes one declaration without evaluating it.
// Dependencies contains direct inputs in source-expression discovery order.
type EvaluationPlanMember struct {
	Identity     semantic.MemberIdentity
	State        ThunkStatus
	Reused       bool
	Dependencies []semantic.MemberIdentity
}

// PlanSnapshot returns a detached execution-plan snapshot for host schedulers,
// debuggers, and progress UIs. It does not evaluate the program, allocate member
// thunks, wait for in-flight evaluation, or mutate cached member values.
// Members in the same component are mutually reachable and must not be split
// into independently ordered tasks.
func (s *EvaluationSession) PlanSnapshot() EvaluationPlanSnapshot {
	if s == nil || s.dependencyGraph == nil {
		if s == nil {
			return EvaluationPlanSnapshot{}
		}
		s.mu.RLock()
		defer s.mu.RUnlock()
		return EvaluationPlanSnapshot{Revision: s.revision}
	}

	// The dependency graph is an immutable session snapshot. Resolve its SCC
	// order before taking the session lock; only lifecycle state needs locking.
	ordered := s.dependencyGraph.DependencyOrder()

	s.mu.RLock()
	defer s.mu.RUnlock()

	snapshot := EvaluationPlanSnapshot{
		Revision:   s.revision,
		Components: make([]EvaluationPlanComponent, 0, len(ordered)),
	}
	for componentIndex, component := range ordered {
		componentSnapshot := EvaluationPlanComponent{
			Index:   componentIndex,
			Members: make([]EvaluationPlanMember, 0, len(component)),
		}
		for _, member := range component {
			identity, ok := s.dependencyGraph.IdentityOf(member)
			if !ok {
				continue
			}

			memberSnapshot := EvaluationPlanMember{Identity: identity}
			if _, reused := s.memberValues[identity]; reused {
				memberSnapshot.State = ThunkCompleted
				memberSnapshot.Reused = true
			} else if thunk := s.memberThunks[identity]; thunk != nil {
				memberSnapshot.State = thunk.Status()
			} else {
				memberSnapshot.State = ThunkPending
			}

			if node := s.dependencyGraph.Nodes[member]; node != nil && len(node.Dependencies) > 0 {
				memberSnapshot.Dependencies = make([]semantic.MemberIdentity, 0, len(node.Dependencies))
				for _, dependency := range node.Dependencies {
					if dependencyIdentity, exists := s.dependencyGraph.IdentityOf(dependency); exists {
						memberSnapshot.Dependencies = append(memberSnapshot.Dependencies, dependencyIdentity)
					}
				}
			}
			componentSnapshot.Members = append(componentSnapshot.Members, memberSnapshot)
		}
		if len(componentSnapshot.Members) != 0 {
			snapshot.Components = append(snapshot.Components, componentSnapshot)
		}
	}
	return snapshot
}
