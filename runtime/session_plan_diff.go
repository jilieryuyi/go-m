package runtime

import (
	"reflect"

	"github.com/jilieryuyi/go-m/semantic"
)

// EvaluationPlanDiff compares two detached plan snapshots. Added and Changed
// members are grouped using the current snapshot's SCC boundaries; Removed
// members are listed separately because they no longer belong to a current
// scheduling component.
type EvaluationPlanDiff struct {
	PreviousRevision uint64
	CurrentRevision  uint64
	Added            []semantic.MemberIdentity
	Removed          []semantic.MemberIdentity
	Changed          []EvaluationPlanMemberChange
	Components       []EvaluationPlanDiffComponent
}

// EvaluationPlanMemberChange describes a member whose direct dependency list
// changed between snapshots. State changes alone do not alter the graph plan.
type EvaluationPlanMemberChange struct {
	Identity          semantic.MemberIdentity
	PreviousDependencies []semantic.MemberIdentity
	CurrentDependencies  []semantic.MemberIdentity
}

// EvaluationPlanDiffComponent preserves the current SCC grouping for the
// added and dependency-changed members in that component.
type EvaluationPlanDiffComponent struct {
	Index   int
	Members []semantic.MemberIdentity
}

// CompareEvaluationPlanSnapshots returns a deterministic structural diff.
// It does not access a session or evaluate expressions. Identity order follows
// the supplied snapshots, and component indexes refer to the current plan.
func CompareEvaluationPlanSnapshots(previous, current EvaluationPlanSnapshot) EvaluationPlanDiff {
	diff := EvaluationPlanDiff{
		PreviousRevision: previous.Revision,
		CurrentRevision:  current.Revision,
		Added:            make([]semantic.MemberIdentity, 0),
		Removed:          make([]semantic.MemberIdentity, 0),
		Changed:          make([]EvaluationPlanMemberChange, 0),
		Components:       make([]EvaluationPlanDiffComponent, 0),
	}

	previousMembers := make(map[semantic.MemberIdentity]EvaluationPlanMember)
	for _, component := range previous.Components {
		for _, member := range component.Members {
			previousMembers[member.Identity] = member
		}
	}
	currentMembers := make(map[semantic.MemberIdentity]struct{})
	for _, component := range current.Components {
		for _, member := range component.Members {
			currentMembers[member.Identity] = struct{}{}
		}
	}
	for _, component := range previous.Components {
		for _, member := range component.Members {
			if _, exists := currentMembers[member.Identity]; !exists {
				diff.Removed = append(diff.Removed, member.Identity)
			}
		}
	}

	for _, component := range current.Components {
		componentDiff := EvaluationPlanDiffComponent{Index: component.Index, Members: make([]semantic.MemberIdentity, 0)}
		for _, member := range component.Members {
			old, exists := previousMembers[member.Identity]
			if !exists {
				diff.Added = append(diff.Added, member.Identity)
				componentDiff.Members = append(componentDiff.Members, member.Identity)
				continue
			}
			if !reflect.DeepEqual(old.Dependencies, member.Dependencies) {
				diff.Changed = append(diff.Changed, EvaluationPlanMemberChange{
					Identity: member.Identity,
					PreviousDependencies: cloneMemberIdentities(old.Dependencies),
					CurrentDependencies: cloneMemberIdentities(member.Dependencies),
				})
				componentDiff.Members = append(componentDiff.Members, member.Identity)
			}
		}
		if len(componentDiff.Members) > 0 {
			diff.Components = append(diff.Components, componentDiff)
		}
	}
	return diff
}

func cloneMemberIdentities(source []semantic.MemberIdentity) []semantic.MemberIdentity {
	if source == nil {
		return nil
	}
	return append([]semantic.MemberIdentity{}, source...)
}
