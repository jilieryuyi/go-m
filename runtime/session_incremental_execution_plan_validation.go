package runtime

import (
	"fmt"
	"reflect"

	"github.com/jilieryuyi/go-m/semantic"
)

// ValidateIncrementalExecutionPlan checks structural invariants required by
// the tracker and evaluator. It is intentionally non-forcing.
func ValidateIncrementalExecutionPlan(plan IncrementalExecutionPlan, currentRevision uint64) error {
	if plan.CurrentRevision != currentRevision {
		return fmt.Errorf("incremental plan revision %d does not match session revision %d", plan.CurrentRevision, currentRevision)
	}
	stepOf := make(map[semantic.MemberIdentity]int)
	for i, step := range plan.Steps {
		if step.Index != i {
			return fmt.Errorf("incremental step at position %d declares index %d", i, step.Index)
		}
		if len(step.Members) == 0 {
			return fmt.Errorf("incremental step %d has no members", i)
		}
		for _, member := range step.Members {
			if member.Identity.Section == "" || member.Identity.Member == "" {
				return fmt.Errorf("incremental step %d contains an empty member identity", i)
			}
			if previous, exists := stepOf[member.Identity]; exists {
				return fmt.Errorf("member %s!%s occurs in steps %d and %d", member.Identity.Section, member.Identity.Member, previous, i)
			}
			stepOf[member.Identity] = i
		}
	}
	validateChanges := func(label string, changes []semantic.MemberChange, kind semantic.MemberChangeKind, requirePrevious, requireCurrent bool) (map[semantic.MemberIdentity]struct{}, error) {
		identities := make(map[semantic.MemberIdentity]struct{}, len(changes))
		for _, change := range changes {
			identity := change.Identity
			if identity.Section == "" || identity.Member == "" {
				return nil, fmt.Errorf("%s diff contains an empty member identity", label)
			}
			if change.Kind != kind || (change.Previous != nil) != requirePrevious || (change.Current != nil) != requireCurrent {
				return nil, fmt.Errorf("%s diff entry for %s has inconsistent change metadata", label, identity)
			}
			if _, exists := identities[identity]; exists {
				return nil, fmt.Errorf("%s diff member %s occurs more than once", label, identity)
			}
			identities[identity] = struct{}{}
		}
		return identities, nil
	}
	added, err := validateChanges("added", plan.Diff.Added, semantic.MemberAdded, false, true)
	if err != nil { return err }
	modified, err := validateChanges("modified", plan.Diff.Modified, semantic.MemberModified, true, true)
	if err != nil { return err }
	const knownModificationKinds = semantic.MemberValueChanged |
		semantic.MemberAttributesChanged |
		semantic.MemberSharedFlagChanged |
		semantic.MemberNameFormChanged
	for _, change := range plan.Diff.Modified {
		if change.ModificationKinds == 0 || change.ModificationKinds & ^knownModificationKinds != 0 {
			return fmt.Errorf("modified diff entry for %s has invalid modification kinds", change.Identity)
		}
	}
	for _, change := range plan.Diff.Added {
		if change.ModificationKinds != 0 {
			return fmt.Errorf("added diff entry for %s has modification kinds", change.Identity)
		}
	}
	for _, change := range plan.Diff.Removed {
		if change.ModificationKinds != 0 {
			return fmt.Errorf("removed diff entry for %s has modification kinds", change.Identity)
		}
	}
	dependenciesChanged, err := validateChanges("dependencies-changed", plan.Diff.DependenciesChanged, semantic.MemberDependenciesChanged, true, true)
	if err != nil { return err }
	for _, change := range plan.Diff.DependenciesChanged {
		if change.ModificationKinds != 0 {
			return fmt.Errorf("dependencies-changed diff entry for %s has modification kinds", change.Identity)
		}
	}
	for identity := range added {
		if _, exists := modified[identity]; exists {
			return fmt.Errorf("member %s is both added and modified", identity)
		}
		if _, exists := dependenciesChanged[identity]; exists {
			return fmt.Errorf("member %s is both added and dependencies-changed", identity)
		}
	}
	validateEdges := func(label string, edges []semantic.DependencyEdgeChange) error {
		seen := make(map[semantic.DependencyEdgeChange]struct{}, len(edges))
		for _, edge := range edges {
			if edge.Consumer.Section == "" || edge.Consumer.Member == "" || edge.Dependency.Section == "" || edge.Dependency.Member == "" {
				return fmt.Errorf("%s dependency edge contains an empty identity", label)
			}
			if _, exists := seen[edge]; exists {
				return fmt.Errorf("%s dependency edge %s -> %s occurs more than once", label, edge.Consumer, edge.Dependency)
			}
			seen[edge] = struct{}{}
			if _, exists := dependenciesChanged[edge.Consumer]; !exists {
				return fmt.Errorf("%s edge consumer %s is absent from dependencies-changed diff", label, edge.Consumer)
			}
		}
		return nil
	}
	if err := validateEdges("added", plan.Diff.AddedEdges); err != nil { return err }
	if err := validateEdges("removed", plan.Diff.RemovedEdges); err != nil { return err }
	addedEdges := make(map[semantic.DependencyEdgeChange]struct{}, len(plan.Diff.AddedEdges))
	for _, edge := range plan.Diff.AddedEdges {
		addedEdges[edge] = struct{}{}
	}
	removedEdges := make(map[semantic.DependencyEdgeChange]struct{}, len(plan.Diff.RemovedEdges))
	for _, edge := range plan.Diff.RemovedEdges {
		if _, alsoAdded := addedEdges[edge]; alsoAdded {
			return fmt.Errorf("dependency edge %s -> %s is both added and removed", edge.Consumer, edge.Dependency)
		}
		removedEdges[edge] = struct{}{}
	}
	changedEdgeConsumers := make(map[semantic.MemberIdentity]struct{}, len(dependenciesChanged))
	for edge := range addedEdges { changedEdgeConsumers[edge.Consumer] = struct{}{} }
	for edge := range removedEdges { changedEdgeConsumers[edge.Consumer] = struct{}{} }
	for identity := range dependenciesChanged {
		if _, hasEdge := changedEdgeConsumers[identity]; !hasEdge {
			return fmt.Errorf("dependencies-changed member %s has no added or removed dependency edge", identity)
		}
	}
	ambiguous := make(map[semantic.MemberIdentity]struct{}, len(plan.Diff.Ambiguous))
	for _, identity := range plan.Diff.Ambiguous {
		if identity.Section == "" || identity.Member == "" {
			return fmt.Errorf("ambiguous diff contains an empty member identity")
		}
		if _, exists := ambiguous[identity]; exists {
			return fmt.Errorf("ambiguous member %s occurs more than once", identity)
		}
		ambiguous[identity] = struct{}{}
		if _, exists := added[identity]; exists { return fmt.Errorf("ambiguous member %s is also added", identity) }
		if _, exists := modified[identity]; exists { return fmt.Errorf("ambiguous member %s is also modified", identity) }
		if _, exists := dependenciesChanged[identity]; exists { return fmt.Errorf("ambiguous member %s is also dependencies-changed", identity) }
	}

	removed := make(map[semantic.MemberIdentity]struct{}, len(plan.Removed))
	for _, identity := range plan.Removed {
		if identity.Section == "" || identity.Member == "" {
			return fmt.Errorf("removed list contains an empty member identity")
		}
		if _, exists := removed[identity]; exists {
			return fmt.Errorf("removed member %s!%s occurs more than once", identity.Section, identity.Member)
		}
		removed[identity] = struct{}{}
	}
	diffRemoved := make(map[semantic.MemberIdentity]struct{}, len(plan.Diff.Removed))
	for _, change := range plan.Diff.Removed {
		if change.Identity.Section == "" || change.Identity.Member == "" {
			return fmt.Errorf("removed diff contains an empty member identity")
		}
		if change.Kind != semantic.MemberRemoved || change.Previous == nil || change.Current != nil {
			return fmt.Errorf("removed diff entry for %s has inconsistent removal metadata", change.Identity)
		}
		if _, exists := diffRemoved[change.Identity]; exists {
			return fmt.Errorf("removed diff member %s occurs more than once", change.Identity)
		}
		diffRemoved[change.Identity] = struct{}{}
	}
	if len(removed) != len(diffRemoved) {
		return fmt.Errorf("removed identity list does not match dependency diff")
	}
	for identity := range removed {
		if _, exists := diffRemoved[identity]; !exists {
			return fmt.Errorf("removed identity %s is absent from dependency diff", identity)
		}
	}

	unaffected := make(map[semantic.MemberIdentity]struct{}, len(plan.Unaffected))
	for _, identity := range plan.Unaffected {
		if identity.Section == "" || identity.Member == "" {
			return fmt.Errorf("unaffected list contains an empty member identity")
		}
		if _, exists := stepOf[identity]; exists {
			return fmt.Errorf("member %s!%s is both scheduled and unaffected", identity.Section, identity.Member)
		}
		if _, exists := unaffected[identity]; exists {
			return fmt.Errorf("unaffected member %s!%s occurs more than once", identity.Section, identity.Member)
		}
		unaffected[identity] = struct{}{}
	}
	for label, identities := range map[string]map[semantic.MemberIdentity]struct{}{
		"added": added,
		"modified": modified,
		"dependencies-changed": dependenciesChanged,
	} {
		for identity := range identities {
			if _, scheduled := stepOf[identity]; !scheduled {
				return fmt.Errorf("%s member %s is absent from scheduled steps", label, identity)
			}
		}
	}
	for identity := range ambiguous {
		if _, exists := removed[identity]; exists {
			return fmt.Errorf("ambiguous member %s is also removed", identity)
		}
	}
	for identity := range removed {
		if _, scheduled := stepOf[identity]; scheduled {
			return fmt.Errorf("removed member %s!%s is also scheduled", identity.Section, identity.Member)
		}
		if _, retained := unaffected[identity]; retained {
			return fmt.Errorf("removed member %s!%s is also unaffected", identity.Section, identity.Member)
		}
	}
	for stepIndex, step := range plan.Steps {
		for _, member := range step.Members {
			seen := make(map[semantic.MemberIdentity]struct{}, len(member.Dependencies))
			for _, dependency := range member.Dependencies {
				if dependency.Section == "" || dependency.Member == "" {
					return fmt.Errorf("dependency of %s!%s has an empty member identity",
						member.Identity.Section, member.Identity.Member)
				}
				if _, duplicate := seen[dependency]; duplicate {
					return fmt.Errorf("dependency %s!%s of %s!%s occurs more than once",
						dependency.Section, dependency.Member, member.Identity.Section, member.Identity.Member)
				}
				seen[dependency] = struct{}{}
				dependencyStep, scheduled := stepOf[dependency]
				if !scheduled {
					if _, retained := unaffected[dependency]; !retained {
						return fmt.Errorf("dependency %s!%s of %s!%s is neither scheduled nor unaffected",
							dependency.Section, dependency.Member, member.Identity.Section, member.Identity.Member)
					}
					continue
				}
				if dependencyStep == stepIndex {
					continue // Internal SCC edge.
				}
				if dependencyStep > stepIndex {
					return fmt.Errorf("plan is not dependency-first: step %d depends on later step %d", stepIndex, dependencyStep)
				}
			}
		}
	}
	return nil
}


// ValidateIncrementalExecutionPlanForSession binds a structurally valid plan
// to the exact dependency-graph snapshot owned by a session. It also verifies
// that each scheduled step is exactly one current SCC and that copied member
// dependency lists still match the graph.
func ValidateIncrementalExecutionPlanForSession(plan IncrementalExecutionPlan, session *EvaluationSession) error {
	if session == nil || session.result == nil {
		return fmt.Errorf("nil M evaluation session")
	}
	if err := ValidateIncrementalExecutionPlan(plan, session.revision); err != nil {
		return err
	}
	graph := session.dependencyGraph
	if graph == nil {
		if len(plan.Steps) != 0 || len(plan.Unaffected) != 0 ||
			len(plan.Removed) != 0 ||
			len(plan.Diff.Added) != 0 || len(plan.Diff.Modified) != 0 ||
			len(plan.Diff.Removed) != 0 || len(plan.Diff.DependenciesChanged) != 0 ||
			len(plan.Diff.AddedEdges) != 0 || len(plan.Diff.RemovedEdges) != 0 ||
			len(plan.Diff.Ambiguous) != 0 {
			return fmt.Errorf("incremental plan contains members or diff metadata but session has no dependency graph")
		}
		if plan.PreviousSnapshotVersion != 0 || plan.CurrentSnapshotVersion != 0 {
			return fmt.Errorf("incremental plan graph snapshot versions %d -> %d are set but session has no dependency graph",
				plan.PreviousSnapshotVersion, plan.CurrentSnapshotVersion)
		}
		return nil
	}
	version := graph.SnapshotVersion()
	if version == 0 || plan.CurrentSnapshotVersion == 0 || plan.CurrentSnapshotVersion != version {
		return fmt.Errorf("incremental plan graph snapshot %d does not match session graph snapshot %d",
			plan.CurrentSnapshotVersion, version)
	}
	if err := graph.Validate(); err != nil {
		return fmt.Errorf("session dependency graph is invalid: %w", err)
	}

	componentOf := make(map[semantic.MemberIdentity]int)
	componentSizes := make(map[int]int)
	componentCyclic := make(map[int]bool)
	actualDependencies := make(map[semantic.MemberIdentity]map[semantic.MemberIdentity]struct{})
	for componentIndex, component := range graph.DependencyOrder() {
		componentCyclic[componentIndex] = len(component) > 1
		for _, declaration := range component {
			identity, ok := graph.IdentityOf(declaration)
			if !ok {
				continue
			}
			if graph.IdentityCount(identity) != 1 {
				return fmt.Errorf("session graph identity %s is ambiguous", identity)
			}
			componentOf[identity] = componentIndex
			componentSizes[componentIndex]++
			dependencies := make(map[semantic.MemberIdentity]struct{})
			if node := graph.Nodes[declaration]; node != nil {
				for _, dependency := range node.Dependencies {
					if dependency == declaration {
						componentCyclic[componentIndex] = true
					}
					dependencyIdentity, exists := graph.IdentityOf(dependency)
					if exists {
						dependencies[dependencyIdentity] = struct{}{}
					}
				}
			}
			actualDependencies[identity] = dependencies
		}
	}

	for _, identity := range plan.Removed {
		if _, exists := componentOf[identity]; exists {
			return fmt.Errorf("removed member %s is still present in current session graph", identity)
		}
	}

	seenComponents := make(map[int]int)
	for stepIndex, step := range plan.Steps {
		componentIndex := -1
		for _, member := range step.Members {
			actualComponent, exists := componentOf[member.Identity]
			if !exists {
				return fmt.Errorf("scheduled member %s is absent from current session graph", member.Identity)
			}
			if componentIndex == -1 {
				componentIndex = actualComponent
			} else if componentIndex != actualComponent {
				return fmt.Errorf("step %d combines members from different SCCs", stepIndex)
			}
			actual := actualDependencies[member.Identity]
			provided := make(map[semantic.MemberIdentity]struct{}, len(member.Dependencies))
			for _, dependency := range member.Dependencies {
				provided[dependency] = struct{}{}
			}
			if len(actual) != len(provided) {
				return fmt.Errorf("dependency list for %s does not match session graph", member.Identity)
			}
			for dependency := range actual {
				if _, exists := provided[dependency]; !exists {
					return fmt.Errorf("dependency list for %s omits %s", member.Identity, dependency)
				}
			}
		}
		if previous, exists := seenComponents[componentIndex]; exists {
			return fmt.Errorf("SCC %d is split across steps %d and %d", componentIndex, previous, stepIndex)
		}
		seenComponents[componentIndex] = stepIndex
		if step.Cyclic != componentCyclic[componentIndex] {
			return fmt.Errorf("step %d cyclic flag is %t; current session SCC %d cyclic status is %t",
				stepIndex, step.Cyclic, componentIndex, componentCyclic[componentIndex])
		}
		// A scheduled SCC must include every declaration in that component.
		// Count members once while building componentOf; rescanning the entire
		// identity map for every step made validation quadratic for wide DAGs
		// containing many independent SCCs.
		expectedCount := componentSizes[componentIndex]
		if expectedCount != len(step.Members) {
			return fmt.Errorf("step %d contains %d members; SCC %d contains %d", stepIndex, len(step.Members), componentIndex, expectedCount)
		}
	}
	scheduledSet := make(map[semantic.MemberIdentity]struct{})
	for _, step := range plan.Steps {
		for _, member := range step.Members {
			scheduledSet[member.Identity] = struct{}{}
		}
	}
	unaffectedSet := make(map[semantic.MemberIdentity]struct{}, len(plan.Unaffected))
	for _, identity := range plan.Unaffected {
		if _, exists := componentOf[identity]; !exists {
			return fmt.Errorf("unaffected member %s is absent from current session graph", identity)
		}
		unaffectedSet[identity] = struct{}{}
	}
	// The plan is a partition of the current graph: every current member must
	// be either scheduled exactly once or explicitly retained as unaffected.
	for identity := range componentOf {
		if _, scheduled := scheduledSet[identity]; scheduled {
			continue
		}
		if _, retained := unaffectedSet[identity]; !retained {
			return fmt.Errorf("current graph member %s is omitted from both steps and unaffected members", identity)
		}
	}

	// Bind the current-side diff metadata to the graph, rather than merely
	// checking that its identities are well-formed. Added edges must exist in
	// the current graph; removed edges must not. Both edge kinds describe a
	// surviving consumer whose dependency set changed.
	for _, change := range plan.Diff.Added {
		if _, exists := componentOf[change.Identity]; !exists {
			return fmt.Errorf("added diff member %s is absent from current session graph", change.Identity)
		}
	}
	for _, change := range plan.Diff.Modified {
		if _, exists := componentOf[change.Identity]; !exists {
			return fmt.Errorf("modified diff member %s is absent from current session graph", change.Identity)
		}
	}
	for _, change := range plan.Diff.DependenciesChanged {
		if _, exists := componentOf[change.Identity]; !exists {
			return fmt.Errorf("dependencies-changed member %s is absent from current session graph", change.Identity)
		}
	}
	for _, edge := range plan.Diff.AddedEdges {
		dependencies, exists := actualDependencies[edge.Consumer]
		if !exists {
			return fmt.Errorf("added dependency edge consumer %s is absent from current session graph", edge.Consumer)
		}
		if _, exists := componentOf[edge.Dependency]; !exists {
			return fmt.Errorf("added dependency edge target %s is absent from current session graph", edge.Dependency)
		}
		if _, exists := dependencies[edge.Dependency]; !exists {
			return fmt.Errorf("added dependency edge %s -> %s is absent from current session graph", edge.Consumer, edge.Dependency)
		}
	}
	for _, edge := range plan.Diff.RemovedEdges {
		dependencies, exists := actualDependencies[edge.Consumer]
		if !exists {
			return fmt.Errorf("removed dependency edge consumer %s is absent from current session graph", edge.Consumer)
		}
		if _, exists := dependencies[edge.Dependency]; exists {
			return fmt.Errorf("removed dependency edge %s -> %s is still present in current session graph", edge.Consumer, edge.Dependency)
		}
	}
	return nil
}


// ValidateIncrementalExecutionPlanBetweenSessions binds both ends of an
// incremental plan to the exact previous and current session revisions and
// graph snapshots. ValidateIncrementalExecutionPlanForSession can only verify
// the current side; callers retaining the previous session should use this
// stronger form to prevent a plan from being replayed against another base.
func ValidateIncrementalExecutionPlanBetweenSessions(plan IncrementalExecutionPlan, previous, current *EvaluationSession) error {
	if previous == nil || previous.result == nil {
		return fmt.Errorf("nil previous M evaluation session")
	}
	if current == nil || current.result == nil {
		return fmt.Errorf("nil current M evaluation session")
	}
	if plan.PreviousRevision != previous.revision {
		return fmt.Errorf("incremental plan previous revision %d does not match previous session revision %d",
			plan.PreviousRevision, previous.revision)
	}
	if graph := previous.dependencyGraph; graph == nil {
		if plan.PreviousSnapshotVersion != 0 {
			return fmt.Errorf("incremental plan previous graph snapshot %d is set but previous session has no dependency graph",
				plan.PreviousSnapshotVersion)
		}
	} else {
		version := graph.SnapshotVersion()
		if version == 0 || plan.PreviousSnapshotVersion != version {
			return fmt.Errorf("incremental plan previous graph snapshot %d does not match previous session graph snapshot %d",
				plan.PreviousSnapshotVersion, version)
		}
		if err := graph.Validate(); err != nil {
			return fmt.Errorf("previous session dependency graph is invalid: %w", err)
		}
	}
	if previous.dependencyGraph == nil || current.dependencyGraph == nil {
		if previous.dependencyGraph != current.dependencyGraph {
			expected := semantic.CompareDependencyGraphs(previous.dependencyGraph, current.dependencyGraph)
			if !reflect.DeepEqual(plan.Diff, expected) {
				return fmt.Errorf("incremental plan diff does not match previous/current dependency graphs")
			}
		}
	} else {
		expected := semantic.CompareDependencyGraphs(previous.dependencyGraph, current.dependencyGraph)
		if !reflect.DeepEqual(plan.Diff, expected) {
			return fmt.Errorf("incremental plan diff does not match previous/current dependency graphs")
		}
	}
	return ValidateIncrementalExecutionPlanForSession(plan, current)
}
