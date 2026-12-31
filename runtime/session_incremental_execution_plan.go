package runtime

import "github.com/jilieryuyi/go-m/semantic"

// IncrementalExecutionPlan is the runtime-facing projection of semantic
// invalidation analysis. Steps are dependency-first SCC scheduling units.
// Members inside a step must be handled together, even when only one member
// was the original edit seed.
type IncrementalExecutionPlan struct {
	PreviousRevision uint64
	CurrentRevision  uint64
	PreviousSnapshotVersion uint64
	CurrentSnapshotVersion uint64
	Diff semantic.DependencyGraphDiff
	Steps []IncrementalExecutionStep
	Unaffected []semantic.MemberIdentity
	Removed []semantic.MemberIdentity
}

// IncrementalExecutionStep is one current SCC in dependency-first order.
type IncrementalExecutionStep struct {
	Index int
	Cyclic bool
	Members []EvaluationPlanMember
}

// IncrementalExecutionPlanFrom computes the minimal current-revision work
// schedule from the previous session. It is non-forcing and does not mutate
// either session. SCCs are expanded as indivisible scheduling units, and
// unaffected current members are reported separately for cache retention.
func (s *EvaluationSession) IncrementalExecutionPlanFrom(previous *EvaluationSession) IncrementalExecutionPlan {
	if s == nil || previous == nil || s.dependencyGraph == nil || previous.program == nil {
		return IncrementalExecutionPlan{}
	}
	analysis := s.IncrementalPlanFrom(previous, semantic.IncrementalAnalysisOptions{})
	snapshot := s.PlanSnapshot()
	currentByIdentity := make(map[semantic.MemberIdentity]EvaluationPlanMember)
	for _, component := range snapshot.Components {
		for _, member := range component.Members {
			currentByIdentity[member.Identity] = member
		}
	}
	affected := make(map[semantic.MemberIdentity]struct{})
	plan := IncrementalExecutionPlan{
		PreviousRevision: previous.revision,
		CurrentRevision: s.revision,
		PreviousSnapshotVersion: analysis.PreviousSnapshotVersion,
		CurrentSnapshotVersion: analysis.CurrentSnapshotVersion,
		Diff: analysis.Diff.Clone(),
		Steps: make([]IncrementalExecutionStep, 0, len(analysis.Components)),
		Unaffected: make([]semantic.MemberIdentity, 0),
		Removed: make([]semantic.MemberIdentity, 0, len(analysis.Diff.Removed)),
	}
	cyclic := make(map[semantic.MemberIdentity]struct{})
	for _, component := range analysis.CyclicComponents {
		for _, identity := range component {
			cyclic[identity] = struct{}{}
		}
	}
	for index, component := range analysis.Components {
		step := IncrementalExecutionStep{Index: index, Members: make([]EvaluationPlanMember, 0, len(component))}
		for _, identity := range component {
			member, exists := currentByIdentity[identity]
			if !exists {
				continue
			}
			step.Members = append(step.Members, member)
			affected[identity] = struct{}{}
			if _, isCyclic := cyclic[identity]; isCyclic {
				step.Cyclic = true
			}
		}
		if len(step.Members) > 0 {
			plan.Steps = append(plan.Steps, step)
		}
	}
	for _, component := range snapshot.Components {
		for _, member := range component.Members {
			if _, isAffected := affected[member.Identity]; !isAffected {
				plan.Unaffected = append(plan.Unaffected, member.Identity)
			}
		}
	}
	for _, change := range analysis.Diff.Removed {
		plan.Removed = append(plan.Removed, change.Identity)
	}
	return plan
}
