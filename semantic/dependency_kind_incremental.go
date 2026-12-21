package semantic

import (
	"github.com/jilieryuyi/go-m/ast"
)

// AffectedByIdentitiesByKind resolves stable identities in this snapshot and
// returns their transitive reverse-dependency closure using only selected edge
// kinds. The seed declarations are always included when they exist.
func (g *DependencyGraph) AffectedByIdentitiesByKind(kinds MemberDependencyKind, changed ...MemberIdentity) []*ast.SectionMember {
	if g == nil || kinds == 0 || len(changed) == 0 {
		return nil
	}
	members := make([]*ast.SectionMember, 0, len(changed))
	seen := make(map[*ast.SectionMember]struct{}, len(changed))
	for _, identity := range changed {
		for _, member := range g.MembersWithIdentity(identity) {
			if _, exists := seen[member]; exists {
				continue
			}
			seen[member] = struct{}{}
			members = append(members, member)
		}
	}
	return g.AffectedByChangesByKind(kinds, members...)
}

// KindAwareIncrementalAnalysisPlan is a dependency-kind-specific worklist.
// Its member pointers belong to CurrentSnapshotVersion; identities are stable
// across reparses. Components are dependency-first SCCs in the selected graph.
type KindAwareIncrementalAnalysisPlan struct {
	PreviousSnapshotVersion uint64
	CurrentSnapshotVersion  uint64
	Kinds                   MemberDependencyKind
	Diff                    DependencyGraphDiff
	AffectedMembers         []*ast.SectionMember
	// InvalidatedIdentities includes changed seeds and old-snapshot consumers.
	// Unlike Components, it retains identities that no longer have a current
	// declaration or cannot participate in the current dependency schedule.
	InvalidatedIdentities []MemberIdentity
	Components            [][]MemberIdentity
	CyclicComponents      [][]MemberIdentity
}

// PlanIncrementalAnalysisByKind builds an invalidation closure and schedule
// restricted to kinds. Changes are seeded in both snapshots before identities
// are translated into the current graph, preserving consumers of removed
// declarations. Changed declarations themselves are included regardless of
// whether their incoming edges match kinds.
func (diff DependencyGraphDiff) PlanIncrementalAnalysisByKind(previous, current *DependencyGraph, kinds MemberDependencyKind) KindAwareIncrementalAnalysisPlan {
	plan := KindAwareIncrementalAnalysisPlan{
		PreviousSnapshotVersion: previous.SnapshotVersion(),
		CurrentSnapshotVersion:  current.SnapshotVersion(),
		Kinds:                   kinds,
		Diff:                    cloneDependencyGraphDiff(diff),
		AffectedMembers:         []*ast.SectionMember{},
		InvalidatedIdentities:   []MemberIdentity{},
		Components:              [][]MemberIdentity{},
		CyclicComponents:        [][]MemberIdentity{},
	}
	if current == nil || kinds == 0 {
		return plan
	}

	changedSet := make(map[MemberIdentity]struct{})
	addChanges := func(changes []MemberChange) {
		for _, change := range changes {
			changedSet[change.Identity] = struct{}{}
		}
	}
	addChanges(diff.Added)
	addChanges(diff.Removed)
	addChanges(diff.Modified)
	for _, change := range diff.DependenciesChanged {
		if dependencyChangeAffectsKinds(previous, current, change, kinds) {
			changedSet[change.Identity] = struct{}{}
		}
	}
	// Ambiguous identities cannot safely reuse a previously unique cached type.
	// Treat them as change seeds so both old and current reverse closures are
	// invalidated, just like modified or removed declarations.
	for _, identity := range diff.Ambiguous {
		changedSet[identity] = struct{}{}
	}
	changed := make([]MemberIdentity, 0, len(changedSet))
	for identity := range changedSet {
		changed = append(changed, identity)
	}
	sortIdentities(changed)
	if len(changed) == 0 {
		return plan
	}

	// Expand against the old topology first so deletion invalidates former
	// consumers, then expand against the current topology for newly-added edges.
	if previous != nil {
		for _, member := range previous.AffectedByIdentitiesByKind(kinds, changed...) {
			if identity, ok := previous.IdentityOf(member); ok {
				changedSet[identity] = struct{}{}
			}
		}
	}
	changed = changed[:0]
	for identity := range changedSet {
		changed = append(changed, identity)
	}
	sortIdentities(changed)
	plan.AffectedMembers = current.AffectedByIdentitiesByKind(kinds, changed...)
	// Include current-topology consumers as well as the previous-topology
	// closure. This makes the exported identity set a complete description of
	// every current member scheduled for invalidation, including newly added
	// dependency paths.
	for _, member := range plan.AffectedMembers {
		if identity, ok := current.IdentityOf(member); ok {
			changedSet[identity] = struct{}{}
		}
	}
	plan.InvalidatedIdentities = make([]MemberIdentity, 0, len(changedSet))
	for identity := range changedSet {
		plan.InvalidatedIdentities = append(plan.InvalidatedIdentities, identity)
	}
	sortIdentities(plan.InvalidatedIdentities)

	affected := make(map[*ast.SectionMember]struct{}, len(plan.AffectedMembers))
	for _, member := range plan.AffectedMembers {
		affected[member] = struct{}{}
	}
	for _, component := range current.DependencyOrderByKind(kinds) {
		intersects := false
		identities := make([]MemberIdentity, 0, len(component))
		for _, member := range component {
			if _, ok := affected[member]; ok {
				intersects = true
			}
			if identity, ok := current.IdentityOf(member); ok {
				identities = append(identities, identity)
			}
		}
		if intersects && len(identities) != 0 {
			plan.Components = append(plan.Components, identities)
		}
	}
	for _, component := range current.CyclicComponentsByKind(kinds) {
		intersects := false
		identities := make([]MemberIdentity, 0, len(component))
		for _, member := range component {
			if _, ok := affected[member]; ok {
				intersects = true
			}
			if identity, ok := current.IdentityOf(member); ok {
				identities = append(identities, identity)
			}
		}
		if intersects && len(identities) != 0 {
			plan.CyclicComponents = append(plan.CyclicComponents, identities)
		}
	}
	return plan
}

func dependencyChangeAffectsKinds(previous, current *DependencyGraph, change MemberChange, kinds MemberDependencyKind) bool {
	previousMember := change.Previous
	if previousMember == nil {
		if members := previous.MembersWithIdentity(change.Identity); len(members) == 1 {
			previousMember = members[0]
		}
	}
	currentMember := change.Current
	if currentMember == nil {
		if members := current.MembersWithIdentity(change.Identity); len(members) == 1 {
			currentMember = members[0]
		}
	}
	if previousMember == nil && currentMember == nil {
		return true
	}
	previousDependencies := filteredDependencyIdentities(previous, previousMember, kinds)
	currentDependencies := filteredDependencyIdentities(current, currentMember, kinds)
	return !equalIdentitySlices(previousDependencies, currentDependencies)
}

func filteredDependencyIdentities(graph *DependencyGraph, member *ast.SectionMember, kinds MemberDependencyKind) []MemberIdentity {
	if graph == nil || member == nil {
		return nil
	}
	node := graph.Nodes[member]
	if node == nil {
		return nil
	}
	identities := make([]MemberIdentity, 0, len(node.Edges))
	for _, edge := range node.Edges {
		if edge.To == nil || edge.Kind&kinds == 0 {
			continue
		}
		if identity, ok := graph.IdentityOf(edge.To); ok {
			identities = append(identities, identity)
		}
	}
	sortIdentities(identities)
	return uniqueSortedIdentities(identities)
}

func equalIdentitySlices(left, right []MemberIdentity) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

// Clone returns a detached copy of the plan's mutable slice containers.
func (plan KindAwareIncrementalAnalysisPlan) Clone() KindAwareIncrementalAnalysisPlan {
	clone := plan
	clone.Diff = cloneDependencyGraphDiff(plan.Diff)
	clone.AffectedMembers = cloneSlice(plan.AffectedMembers)
	clone.InvalidatedIdentities = cloneSlice(plan.InvalidatedIdentities)
	clone.Components = cloneIdentityComponents(plan.Components)
	clone.CyclicComponents = cloneIdentityComponents(plan.CyclicComponents)
	return clone
}
