package semantic

import (
	"fmt"
	"reflect"
	"sort"

	"github.com/jilieryuyi/go-m/ast"
)

// MemberChangeKind classifies a declaration-level change between two parses.
type MemberChangeKind string

const (
	MemberAdded               MemberChangeKind = "added"
	MemberRemoved             MemberChangeKind = "removed"
	MemberModified            MemberChangeKind = "modified"
	MemberDependenciesChanged MemberChangeKind = "dependencies_changed"
)

// MemberModificationKind describes which parts of an existing declaration changed.
type MemberModificationKind uint8

const (
	MemberValueChanged MemberModificationKind = 1 << iota
	MemberAttributesChanged
	MemberSharedFlagChanged
	MemberNameFormChanged
)

// MemberChange describes one logical member change. Previous is nil for an
// addition; Current is nil for a removal. ModificationKinds is populated for
// existing declarations whose structure changed.
type MemberChange struct {
	Identity          MemberIdentity
	Kind              MemberChangeKind
	Previous          *ast.SectionMember
	Current           *ast.SectionMember
	ModificationKinds MemberModificationKind
}

// DependencyEdgeChange identifies one direct dependency edge added or removed
// for a member whose identity is unambiguous in both graph versions.
type DependencyEdgeChange struct {
	Consumer   MemberIdentity
	Dependency MemberIdentity
}

// DependencyGraphDiff is a deterministic comparison of two dependency graphs.
// Ambiguous identities are excluded from automatic matching because duplicate
// declarations do not have a unique stable identity.
type DependencyGraphDiff struct {
	Added               []MemberChange
	Removed             []MemberChange
	Modified            []MemberChange
	DependenciesChanged []MemberChange
	Ambiguous           []MemberIdentity
	AddedEdges          []DependencyEdgeChange
	RemovedEdges        []DependencyEdgeChange
}

// CompareDependencyGraphs compares declarations by stable identity rather
// than AST pointer. Source spans are ignored when comparing member structure,
// so inserting unrelated text does not mark every later member as modified.
func CompareDependencyGraphs(previous, current *DependencyGraph) DependencyGraphDiff {
	var diff DependencyGraphDiff
	if previous == current {
		// The graph is immutable after construction. A self-comparison has no
		// declaration or edge changes; only duplicate identities remain
		// diagnostically relevant. Scan the identity index directly to avoid
		// allocating the two temporary maps used by uniqueMembers.
		if previous != nil {
			for identity, declarations := range previous.identityMembers {
				if len(declarations) != 1 || declarations[0] == nil {
					diff.Ambiguous = append(diff.Ambiguous, identity)
				}
			}
		}
		sortIdentities(diff.Ambiguous)
		return diff
	}
	oldMembers, oldAmbiguous := uniqueMembers(previous)
	newMembers, newAmbiguous := uniqueMembers(current)

	ambiguous := make(map[MemberIdentity]struct{}, len(oldAmbiguous)+len(newAmbiguous))
	for identity := range oldAmbiguous {
		ambiguous[identity] = struct{}{}
	}
	for identity := range newAmbiguous {
		ambiguous[identity] = struct{}{}
	}
	for identity := range ambiguous {
		diff.Ambiguous = append(diff.Ambiguous, identity)
	}
	sortIdentities(diff.Ambiguous)

	identities := make(map[MemberIdentity]struct{}, len(oldMembers)+len(newMembers))
	for identity := range oldMembers {
		identities[identity] = struct{}{}
	}
	for identity := range newMembers {
		identities[identity] = struct{}{}
	}
	ordered := make([]MemberIdentity, 0, len(identities))
	for identity := range identities {
		if _, skip := ambiguous[identity]; !skip {
			ordered = append(ordered, identity)
		}
	}
	sortIdentities(ordered)

	for _, identity := range ordered {
		oldMember, hadOld := oldMembers[identity]
		newMember, hasNew := newMembers[identity]
		switch {
		case !hadOld && hasNew:
			diff.Added = append(diff.Added, MemberChange{Identity: identity, Kind: MemberAdded, Current: newMember})
		case hadOld && !hasNew:
			diff.Removed = append(diff.Removed, MemberChange{Identity: identity, Kind: MemberRemoved, Previous: oldMember})
		case hadOld && hasNew:
			if !sameMemberStructure(oldMember, newMember) {
				diff.Modified = append(diff.Modified, MemberChange{
					Identity: identity, Kind: MemberModified, Previous: oldMember, Current: newMember,
					ModificationKinds: memberModificationKinds(oldMember, newMember),
				})
			}
			oldEdges := dependencyIdentities(previous, previous.Nodes[oldMember])
			newEdges := dependencyIdentities(current, current.Nodes[newMember])
			added, removed := diffDependencyIdentities(oldEdges, newEdges)
			for _, dependency := range added {
				diff.AddedEdges = append(diff.AddedEdges, DependencyEdgeChange{Consumer: identity, Dependency: dependency})
			}
			for _, dependency := range removed {
				diff.RemovedEdges = append(diff.RemovedEdges, DependencyEdgeChange{Consumer: identity, Dependency: dependency})
			}
			if len(added) != 0 || len(removed) != 0 {
				diff.DependenciesChanged = append(diff.DependenciesChanged, MemberChange{Identity: identity, Kind: MemberDependenciesChanged, Previous: oldMember, Current: newMember})
			}
		}
	}
	return diff
}

// IncrementalAnalysisPlan is the deterministic work description derived from
// comparing two dependency graph snapshots.
type IncrementalAnalysisPlan struct {
	// PreviousSnapshotVersion and CurrentSnapshotVersion bind this worklist to
	// the exact graph snapshots used to derive it. Zero means unversioned input.
	PreviousSnapshotVersion uint64
	CurrentSnapshotVersion  uint64
	Diff                    DependencyGraphDiff
	AffectedMembers         []*ast.SectionMember
	Components              [][]MemberIdentity
	CyclicComponents        [][]MemberIdentity
	InvalidationPaths       []InvalidationPath
	// invalidationPathsOmitted records that the plan was built without
	// provenance paths instead of having them removed after construction.
	invalidationPathsOmitted bool
}

// Clone returns an independent copy of the plan's mutable containers.
// AST member pointers in the diff and affected-member worklist remain shared
// references to their source snapshots; callers must retain those ASTs and
// keep them immutable for as long as either plan may be used. Snapshot versions
// are preserved, so the clone remains bound to the same logical snapshot pair.
func (plan IncrementalAnalysisPlan) Clone() IncrementalAnalysisPlan {
	clone := plan
	clone.Diff = plan.Diff.Clone()
	clone.AffectedMembers = cloneSlice(plan.AffectedMembers)
	clone.Components = cloneIdentityComponents(plan.Components)
	clone.CyclicComponents = cloneIdentityComponents(plan.CyclicComponents)
	if plan.InvalidationPaths != nil {
		clone.InvalidationPaths = make([]InvalidationPath, len(plan.InvalidationPaths))
		for index, path := range plan.InvalidationPaths {
			clone.InvalidationPaths[index] = cloneInvalidationPath(path)
		}
	}
	return clone
}

func cloneIdentityComponents(components [][]MemberIdentity) [][]MemberIdentity {
	if components == nil {
		return nil
	}
	clone := make([][]MemberIdentity, len(components))
	for index, component := range components {
		clone[index] = cloneSlice(component)
	}
	return clone
}

// PlanIncrementalAnalysis builds the minimal current-snapshot worklist and its
// dependency-first SCC schedule. Removed declarations are represented in Diff;
// only declarations that still exist in current can appear in AffectedMembers.
// Clone returns a detached copy of the diff's mutable slice containers.
// Previous and Current declaration pointers remain shared references to the
// source ASTs; callers must retain those ASTs and treat them as immutable.
func (diff DependencyGraphDiff) Clone() DependencyGraphDiff {
	return cloneDependencyGraphDiff(diff)
}

func cloneDependencyGraphDiff(diff DependencyGraphDiff) DependencyGraphDiff {
	cloneChanges := func(changes []MemberChange) []MemberChange {
		return cloneSlice(changes)
	}
	diff.Added = cloneChanges(diff.Added)
	diff.Removed = cloneChanges(diff.Removed)
	diff.Modified = cloneChanges(diff.Modified)
	diff.DependenciesChanged = cloneChanges(diff.DependenciesChanged)
	diff.Ambiguous = cloneSlice(diff.Ambiguous)
	diff.AddedEdges = cloneSlice(diff.AddedEdges)
	diff.RemovedEdges = cloneSlice(diff.RemovedEdges)
	return diff
}

// IncrementalAnalysisOptions controls optional, potentially expensive plan details.
type IncrementalAnalysisOptions struct {
	// IncludeInvalidationPaths adds root-to-member provenance records. Disable
	// it for scheduler/worklist consumers that need only the affected closure.
	IncludeInvalidationPaths bool
}

func (diff DependencyGraphDiff) PlanIncrementalAnalysis(previous, current *DependencyGraph) IncrementalAnalysisPlan {
	return diff.PlanIncrementalAnalysisWithOptions(previous, current, IncrementalAnalysisOptions{IncludeInvalidationPaths: true})
}

// PlanIncrementalAnalysisWithOptions builds an incremental worklist and SCC
// schedule. The default options omit detailed paths to avoid output-sensitive
// path allocations when callers only need scheduling information.
func (diff DependencyGraphDiff) PlanIncrementalAnalysisWithOptions(previous, current *DependencyGraph, options IncrementalAnalysisOptions) IncrementalAnalysisPlan {
	plan := IncrementalAnalysisPlan{
		PreviousSnapshotVersion:  previous.SnapshotVersion(),
		CurrentSnapshotVersion:   current.SnapshotVersion(),
		Diff:                     cloneDependencyGraphDiff(diff),
		AffectedMembers:          diff.AffectedMembers(previous, current),
		invalidationPathsOmitted: !options.IncludeInvalidationPaths,
	}
	plan.Components = affectedComponentsForMembers(current, plan.AffectedMembers)
	if options.IncludeInvalidationPaths {
		plan.InvalidationPaths = diff.InvalidationPaths(previous, current)
	}
	if current == nil || len(plan.Components) == 0 {
		return plan
	}
	affected := make(map[*ast.SectionMember]struct{}, len(plan.AffectedMembers))
	for _, member := range plan.AffectedMembers {
		affected[member] = struct{}{}
	}
	for _, component := range current.CyclicComponents() {
		identities := make([]MemberIdentity, 0, len(component))
		intersects := false
		for _, member := range component {
			if _, ok := affected[member]; ok {
				intersects = true
			}
			if identity, ok := current.IdentityOf(member); ok {
				identities = append(identities, identity)
			}
		}
		if intersects && len(identities) > 0 {
			plan.CyclicComponents = append(plan.CyclicComponents, identities)
		}
	}
	return plan
}

// AffectedComponents returns the current graph's dependency-first SCC schedule
// restricted to the invalidation closure of this diff. Components are kept
// intact, identities are stable, and every returned slice is detached.
func (diff DependencyGraphDiff) AffectedComponents(previous, current *DependencyGraph) [][]MemberIdentity {
	return affectedComponentsForMembers(current, diff.AffectedMembers(previous, current))
}

func affectedComponentsForMembers(current *DependencyGraph, affectedMembers []*ast.SectionMember) [][]MemberIdentity {
	if current == nil || len(affectedMembers) == 0 {
		return nil
	}
	affected := make(map[*ast.SectionMember]struct{}, len(affectedMembers))
	for _, member := range affectedMembers {
		affected[member] = struct{}{}
	}
	var result [][]MemberIdentity
	for _, component := range current.DependencyOrder() {
		intersects := false
		for _, member := range component {
			if _, ok := affected[member]; ok {
				intersects = true
				break
			}
		}
		if !intersects {
			continue
		}
		identities := make([]MemberIdentity, 0, len(component))
		for _, member := range component {
			if identity, ok := current.IdentityOf(member); ok {
				identities = append(identities, identity)
			}
		}
		if len(identities) > 0 {
			result = append(result, identities)
		}
	}
	return result
}

// AffectedMembers returns the members in current that must be reconsidered.
// It combines old-graph and new-graph closures before translating identities,
// which preserves consumers of deleted declarations whose new references no
// longer resolve. Results are members from current only.
func (diff DependencyGraphDiff) AffectedMembers(previous, current *DependencyGraph) []*ast.SectionMember {
	if current == nil || len(diff.Added)+len(diff.Removed)+len(diff.Modified)+len(diff.DependenciesChanged) == 0 {
		return nil
	}
	changed := make(map[MemberIdentity]struct{})
	addChanges := func(changes []MemberChange) {
		for _, change := range changes {
			changed[change.Identity] = struct{}{}
		}
	}
	addChanges(diff.Added)
	addChanges(diff.Removed)
	addChanges(diff.Modified)
	addChanges(diff.DependenciesChanged)

	seeds := make([]MemberIdentity, 0, len(changed))
	for identity := range changed {
		seeds = append(seeds, identity)
	}
	sortIdentities(seeds)

	// Expand in the old graph first. This is essential for removals: the new
	// graph cannot contain reverse edges to a declaration that no longer exists.
	if previous != nil {
		for _, member := range previous.AffectedByIdentities(seeds...) {
			if identity, ok := previous.IdentityOf(member); ok {
				changed[identity] = struct{}{}
			}
		}
	}
	seeds = seeds[:0]
	for identity := range changed {
		seeds = append(seeds, identity)
	}
	sortIdentities(seeds)
	return current.AffectedByIdentities(seeds...)
}

func uniqueMembers(graph *DependencyGraph) (map[MemberIdentity]*ast.SectionMember, map[MemberIdentity]struct{}) {
	members := make(map[MemberIdentity]*ast.SectionMember)
	ambiguous := make(map[MemberIdentity]struct{})
	if graph == nil {
		return members, ambiguous
	}
	for identity, declarations := range graph.identityMembers {
		if len(declarations) != 1 || declarations[0] == nil {
			ambiguous[identity] = struct{}{}
			continue
		}
		members[identity] = declarations[0]
	}
	return members, ambiguous
}

func memberModificationKinds(previous, current *ast.SectionMember) MemberModificationKind {
	if previous == nil || current == nil {
		return 0
	}
	var kinds MemberModificationKind
	if previous.Shared != current.Shared {
		kinds |= MemberSharedFlagChanged
	}
	if previous.Name != nil && current.Name != nil && (previous.Name.Quoted != current.Name.Quoted || previous.Name.Generalized != current.Name.Generalized) {
		kinds |= MemberNameFormChanged
	}
	if !sameExpressionStructure(previous.Attributes, current.Attributes) {
		kinds |= MemberAttributesChanged
	}
	if !sameExpressionStructure(previous.Value, current.Value) {
		kinds |= MemberValueChanged
	}
	return kinds
}

func sameExpressionStructure(previous, current ast.Expr) bool {
	if previous == nil || current == nil {
		return previous == current
	}
	left := ast.CloneSectionMember(&ast.SectionMember{Value: previous})
	right := ast.CloneSectionMember(&ast.SectionMember{Value: current})
	clearSourceSpans(reflect.ValueOf(left))
	clearSourceSpans(reflect.ValueOf(right))
	return reflect.DeepEqual(left.Value, right.Value)
}

func sameMemberStructure(left, right *ast.SectionMember) bool {
	if left == nil || right == nil || left.Name == nil || right.Name == nil {
		return left == right
	}
	leftCopy := ast.CloneSectionMember(left)
	rightCopy := ast.CloneSectionMember(right)
	clearSourceSpans(reflect.ValueOf(leftCopy))
	clearSourceSpans(reflect.ValueOf(rightCopy))
	return reflect.DeepEqual(leftCopy, rightCopy)
}

var sourceBaseType = reflect.TypeOf(ast.Base{})

// clearSourceSpans removes source coordinates recursively while preserving
// every semantic AST field, including quoted identifiers and attributes.
func clearSourceSpans(value reflect.Value) {
	if !value.IsValid() {
		return
	}
	switch value.Kind() {
	case reflect.Interface, reflect.Pointer:
		if value.IsNil() {
			return
		}
		clearSourceSpans(value.Elem())
	case reflect.Struct:
		for index := 0; index < value.NumField(); index++ {
			field := value.Field(index)
			if value.Type().Field(index).Type == sourceBaseType {
				if field.CanSet() {
					field.SetZero()
				}
				continue
			}
			clearSourceSpans(field)
		}
	case reflect.Slice, reflect.Array:
		for index := 0; index < value.Len(); index++ {
			clearSourceSpans(value.Index(index))
		}
	}
}

// diffDependencyIdentities returns deterministic set differences. Inputs are
// sorted and deduplicated by dependencyIdentities.
func diffDependencyIdentities(previous, current []MemberIdentity) (added, removed []MemberIdentity) {
	// Both inputs are sorted. Merge them directly instead of allocating two
	// temporary hash maps for every member comparison.
	i, j := 0, 0
	for i < len(previous) || j < len(current) {
		switch {
		case i == len(previous):
			identity := current[j]
			added = appendUniqueIdentity(added, identity)
			j++
		case j == len(current):
			identity := previous[i]
			removed = appendUniqueIdentity(removed, identity)
			i++
		case previous[i] == current[j]:
			identity := previous[i]
			i++
			j++
			for i < len(previous) && previous[i] == identity {
				i++
			}
			for j < len(current) && current[j] == identity {
				j++
			}
		case identityLess(previous[i], current[j]):
			identity := previous[i]
			removed = appendUniqueIdentity(removed, identity)
			i++
		default:
			identity := current[j]
			added = appendUniqueIdentity(added, identity)
			j++
		}
	}
	return added, removed
}

func appendUniqueIdentity(identities []MemberIdentity, identity MemberIdentity) []MemberIdentity {
	if len(identities) == 0 || identities[len(identities)-1] != identity {
		return append(identities, identity)
	}
	return identities
}

func identityLess(left, right MemberIdentity) bool {
	if left.Section != right.Section {
		return left.Section < right.Section
	}
	return left.Member < right.Member
}

func dependencyIdentities(graph *DependencyGraph, node *DependencyNode) []MemberIdentity {
	if graph == nil || node == nil {
		return nil
	}
	identities := make([]MemberIdentity, 0, len(node.Dependencies))
	for _, dependency := range node.Dependencies {
		if identity, ok := graph.IdentityOf(dependency); ok {
			identities = append(identities, identity)
		}
	}
	sortIdentities(identities)
	return identities
}

func sortIdentities(identities []MemberIdentity) {
	sort.Slice(identities, func(i, j int) bool {
		if identities[i].Section != identities[j].Section {
			return identities[i].Section < identities[j].Section
		}
		return identities[i].Member < identities[j].Member
	})
}

// ChangedIdentities returns the sorted, unique identities of declarations that
// changed between graph snapshots. It includes additions, removals, structural
// modifications, and declarations whose direct dependency sets changed.
// Ambiguous identities are excluded because they cannot be matched safely.
func (diff DependencyGraphDiff) ChangedIdentities() []MemberIdentity {
	changed := make(map[MemberIdentity]struct{},
		len(diff.Added)+len(diff.Removed)+len(diff.Modified)+len(diff.DependenciesChanged))
	for _, changes := range [][]MemberChange{
		diff.Added, diff.Removed, diff.Modified, diff.DependenciesChanged,
	} {
		for _, change := range changes {
			changed[change.Identity] = struct{}{}
		}
	}
	identities := make([]MemberIdentity, 0, len(changed))
	for identity := range changed {
		identities = append(identities, identity)
	}
	sortIdentities(identities)
	return identities
}

// MemberChangeSummary groups all known reasons for reconsidering one member.
// Slices returned by DependencyGraphDiff.ChangeSummaries are detached.
type MemberChangeSummary struct {
	Identity            MemberIdentity
	Kinds               []MemberChangeKind
	ModificationKinds   MemberModificationKind
	AddedDependencies   []MemberIdentity
	RemovedDependencies []MemberIdentity
}

// ChangeSummaries returns one deterministic summary per changed member.
// A member may have multiple change kinds in manually assembled diffs; the
// method merges them without losing the finer-grained modification flags or
// direct dependency edge details.
func (diff DependencyGraphDiff) ChangeSummaries() []MemberChangeSummary {
	byIdentity := make(map[MemberIdentity]*MemberChangeSummary,
		len(diff.Added)+len(diff.Removed)+len(diff.Modified)+len(diff.DependenciesChanged))
	add := func(change MemberChange) *MemberChangeSummary {
		summary := byIdentity[change.Identity]
		if summary == nil {
			summary = &MemberChangeSummary{Identity: change.Identity}
			byIdentity[change.Identity] = summary
		}
		for _, kind := range summary.Kinds {
			if kind == change.Kind {
				summary.ModificationKinds |= change.ModificationKinds
				return summary
			}
		}
		summary.Kinds = append(summary.Kinds, change.Kind)
		summary.ModificationKinds |= change.ModificationKinds
		return summary
	}
	for _, changes := range [][]MemberChange{diff.Added, diff.Removed, diff.Modified, diff.DependenciesChanged} {
		for _, change := range changes {
			add(change)
		}
	}
	for _, edge := range diff.AddedEdges {
		add(MemberChange{Identity: edge.Consumer, Kind: MemberDependenciesChanged}).AddedDependencies =
			append(byIdentity[edge.Consumer].AddedDependencies, edge.Dependency)
	}
	for _, edge := range diff.RemovedEdges {
		add(MemberChange{Identity: edge.Consumer, Kind: MemberDependenciesChanged}).RemovedDependencies =
			append(byIdentity[edge.Consumer].RemovedDependencies, edge.Dependency)
	}
	if len(byIdentity) == 0 {
		return nil
	}
	result := make([]MemberChangeSummary, 0, len(byIdentity))
	for _, summary := range byIdentity {
		sort.Slice(summary.Kinds, func(i, j int) bool { return summary.Kinds[i] < summary.Kinds[j] })
		sortIdentities(summary.AddedDependencies)
		sortIdentities(summary.RemovedDependencies)
		summary.AddedDependencies = uniqueSortedIdentities(summary.AddedDependencies)
		summary.RemovedDependencies = uniqueSortedIdentities(summary.RemovedDependencies)
		result = append(result, *summary)
	}
	sort.Slice(result, func(i, j int) bool { return identityLess(result[i].Identity, result[j].Identity) })
	return result
}

func uniqueSortedIdentities(identities []MemberIdentity) []MemberIdentity {
	if len(identities) < 2 {
		return identities
	}
	write := 1
	for read := 1; read < len(identities); read++ {
		if identities[read] != identities[write-1] {
			identities[write] = identities[read]
			write++
		}
	}
	return identities[:write]
}

// InvalidationSnapshot identifies which graph version contains an invalidation
// path. Previous paths preserve consumers of removed declarations; current
// paths describe the graph that will be analyzed after the edit.
type InvalidationSnapshot string

const (
	InvalidationPrevious InvalidationSnapshot = "previous"
	InvalidationCurrent  InvalidationSnapshot = "current"
)

// InvalidationPath explains why an affected member is in the invalidation
// closure. Path is ordered from the changed root to the affected consumer.
type InvalidationPath struct {
	Snapshot InvalidationSnapshot
	Root     MemberIdentity
	Affected MemberIdentity
	Path     []MemberIdentity
}

// InvalidationPaths returns deterministic shortest reverse-dependency paths
// from each changed identity to every reachable member in both graph snapshots.
// Previous and current paths are kept distinct because an edit can add or
// remove the dependency edge that explains invalidation. Ambiguous identities
// are skipped rather than assigning provenance to an arbitrary declaration.
func (diff DependencyGraphDiff) InvalidationPaths(previous, current *DependencyGraph) []InvalidationPath {
	roots := diff.ChangedIdentities()
	if len(roots) == 0 {
		return nil
	}
	var result []InvalidationPath
	result = append(result, invalidationPathsForGraph(previous, roots, InvalidationPrevious)...)
	result = append(result, invalidationPathsForGraph(current, roots, InvalidationCurrent)...)
	sort.Slice(result, func(i, j int) bool {
		left, right := result[i], result[j]
		if left.Snapshot != right.Snapshot {
			return left.Snapshot < right.Snapshot
		}
		if left.Root != right.Root {
			return identityLess(left.Root, right.Root)
		}
		if left.Affected != right.Affected {
			return identityLess(left.Affected, right.Affected)
		}
		return identityPathLess(left.Path, right.Path)
	})
	return result
}

type invalidationQueueItem struct {
	member   *ast.SectionMember
	identity MemberIdentity
	parent   int
}

// InvalidationMembers returns the union of members reachable from changed
// roots in either graph snapshot without materializing root-to-member paths.
// Each member is visited at most once per snapshot.
func (diff DependencyGraphDiff) InvalidationMembers(previous, current *DependencyGraph) []MemberIdentity {
	roots := diff.ChangedIdentities()
	if len(roots) == 0 {
		return nil
	}

	// Expand through the previous graph first. A removed declaration is not
	// present in the current graph, but its former consumers still need to be
	// reconsidered there; seed the current traversal with that old closure.
	oldClosure := invalidationMembersForGraph(previous, roots)
	currentRoots := make([]MemberIdentity, 0, len(roots)+len(oldClosure))
	currentRoots = append(currentRoots, roots...)
	currentRoots = append(currentRoots, oldClosure...)
	sortIdentities(currentRoots)
	currentRoots = compactIdentities(currentRoots)

	affected := make(map[MemberIdentity]struct{}, len(oldClosure)+len(currentRoots))
	for _, identity := range oldClosure {
		affected[identity] = struct{}{}
	}
	for _, identity := range invalidationMembersForGraph(current, currentRoots) {
		affected[identity] = struct{}{}
	}
	result := make([]MemberIdentity, 0, len(affected))
	for identity := range affected {
		result = append(result, identity)
	}
	sortIdentities(result)
	return result
}

// compactIdentities removes adjacent duplicates from an already sorted identity list.
func compactIdentities(identities []MemberIdentity) []MemberIdentity {
	if len(identities) < 2 {
		return identities
	}
	write := 1
	for read := 1; read < len(identities); read++ {
		if identities[read] == identities[write-1] {
			continue
		}
		identities[write] = identities[read]
		write++
	}
	return identities[:write]
}

func orderedInvalidationDependents(graph *DependencyGraph) map[*ast.SectionMember][]*ast.SectionMember {
	ordered := make(map[*ast.SectionMember][]*ast.SectionMember, len(graph.reverseDependencies))
	if graph.reverseDependencies != nil {
		for dependency, dependents := range graph.reverseDependencies {
			ordered[dependency] = append([]*ast.SectionMember(nil), dependents...)
		}
	} else {
		for consumer, node := range graph.Nodes {
			if consumer == nil || node == nil {
				continue
			}
			for _, dependency := range node.Dependencies {
				if dependency != nil {
					ordered[dependency] = append(ordered[dependency], consumer)
				}
			}
		}
	}
	for dependency, dependents := range ordered {
		nonNil := dependents[:0]
		for _, dependent := range dependents {
			if dependent != nil {
				nonNil = append(nonNil, dependent)
			}
		}
		dependents = nonNil
		sort.Slice(dependents, func(i, j int) bool {
			left, leftOK := graph.IdentityOf(dependents[i])
			right, rightOK := graph.IdentityOf(dependents[j])
			if leftOK != rightOK {
				return leftOK
			}
			if leftOK && left != right {
				return identityLess(left, right)
			}
			return dependents[i].GetSpan().Start.Offset < dependents[j].GetSpan().Start.Offset
		})
		ordered[dependency] = dependents
	}
	return ordered
}

func invalidationMembersForGraph(graph *DependencyGraph, roots []MemberIdentity) []MemberIdentity {
	if graph == nil || len(roots) == 0 {
		return nil
	}
	dependents := orderedInvalidationDependents(graph)
	queue := make([]*ast.SectionMember, 0)
	seen := make(map[*ast.SectionMember]struct{})
	identities := make(map[MemberIdentity]struct{})
	for _, root := range roots {
		if graph.IdentityCount(root) != 1 {
			continue
		}
		members := graph.MembersWithIdentity(root)
		if len(members) != 1 || members[0] == nil {
			continue
		}
		if _, exists := seen[members[0]]; exists {
			continue
		}
		seen[members[0]] = struct{}{}
		queue = append(queue, members[0])
	}
	for cursor := 0; cursor < len(queue); cursor++ {
		member := queue[cursor]
		if identity, ok := graph.IdentityOf(member); ok && graph.IdentityCount(identity) == 1 {
			identities[identity] = struct{}{}
		}
		for _, dependent := range dependents[member] {
			if dependent == nil {
				continue
			}
			if _, exists := seen[dependent]; exists {
				continue
			}
			identity, ok := graph.IdentityOf(dependent)
			if !ok || graph.IdentityCount(identity) != 1 {
				continue
			}
			seen[dependent] = struct{}{}
			queue = append(queue, dependent)
		}
	}
	result := make([]MemberIdentity, 0, len(identities))
	for identity := range identities {
		result = append(result, identity)
	}
	sortIdentities(result)
	return result
}

func invalidationPathFromQueue(queue []invalidationQueueItem, index int) []MemberIdentity {
	length := 0
	for cursor := index; cursor >= 0; cursor = queue[cursor].parent {
		length++
	}
	path := make([]MemberIdentity, length)
	for cursor, position := index, length-1; cursor >= 0; cursor, position = queue[cursor].parent, position-1 {
		path[position] = queue[cursor].identity
	}
	return path
}

func invalidationPathsForGraph(graph *DependencyGraph, roots []MemberIdentity, snapshot InvalidationSnapshot) []InvalidationPath {
	if graph == nil || len(roots) == 0 {
		return nil
	}
	orderedDependents := orderedInvalidationDependents(graph)
	var result []InvalidationPath
	for _, root := range roots {
		if graph.IdentityCount(root) != 1 {
			continue
		}
		members := graph.MembersWithIdentity(root)
		if len(members) != 1 || members[0] == nil {
			continue
		}
		queue := []invalidationQueueItem{{member: members[0], identity: root, parent: -1}}
		seen := map[*ast.SectionMember]struct{}{members[0]: {}}
		for cursor := 0; cursor < len(queue); cursor++ {
			item := queue[cursor]
			result = append(result, InvalidationPath{Snapshot: snapshot, Root: root, Affected: item.identity, Path: invalidationPathFromQueue(queue, cursor)})
			for _, dependent := range orderedDependents[item.member] {
				if dependent == nil {
					continue
				}
				if _, exists := seen[dependent]; exists {
					continue
				}
				identity, exists := graph.IdentityOf(dependent)
				if !exists || graph.IdentityCount(identity) != 1 {
					continue
				}
				seen[dependent] = struct{}{}
				queue = append(queue, invalidationQueueItem{member: dependent, identity: identity, parent: cursor})
			}
		}
	}
	return result
}

func identityPathLess(left, right []MemberIdentity) bool {
	limit := len(left)
	if len(right) < limit {
		limit = len(right)
	}
	for i := 0; i < limit; i++ {
		if left[i] != right[i] {
			return identityLess(left[i], right[i])
		}
	}
	return len(left) < len(right)
}

// IncrementalPlanValidation reports inconsistencies between a plan's
// invalidation provenance, affected-member worklist, and SCC schedule.
// Identity lists are sorted and unique. InvalidPaths retains the offending
// path values for diagnostics.
type IncrementalPlanValidation struct {
	MissingInvalidationPaths    []MemberIdentity
	MissingSchedule             []MemberIdentity
	UnexpectedInvalidationPaths []MemberIdentity
	DuplicateScheduled          []MemberIdentity
	Unverifiable                []MemberIdentity
	InvalidPaths                []InvalidationPath
	ScheduleMismatch            bool
	// DiffMismatch reports that the plan's supplied diff differs from a fresh comparison of its snapshots.
	DiffMismatch        bool
	UnidentifiedMembers []*ast.SectionMember
}

// Valid reports whether every verifiable affected member has provenance and
// appears in the schedule, and whether all supplied paths are structurally
// valid and consistent with the corresponding graph snapshot.
func (validation IncrementalPlanValidation) Valid() bool {
	return len(validation.MissingInvalidationPaths) == 0 &&
		len(validation.MissingSchedule) == 0 &&
		len(validation.UnexpectedInvalidationPaths) == 0 &&
		len(validation.DuplicateScheduled) == 0 &&
		len(validation.Unverifiable) == 0 &&
		len(validation.InvalidPaths) == 0 &&
		!validation.ScheduleMismatch &&
		!validation.DiffMismatch &&
		len(validation.UnidentifiedMembers) == 0
}

// ValidateIncrementalAnalysisPlan checks a previously constructed plan
// against the graph snapshots it describes. It does not mutate the plan or
// either graph. Members without a unique stable identity are reported as
// unverifiable rather than being matched by source position or pointer.
func ValidateIncrementalAnalysisPlan(previous, current *DependencyGraph, plan IncrementalAnalysisPlan) IncrementalPlanValidation {
	var validation IncrementalPlanValidation
	if !sameDependencyGraphDiff(plan.Diff, CompareDependencyGraphs(previous, current)) {
		validation.DiffMismatch = true
	}
	affected := make(map[MemberIdentity]struct{}, len(plan.AffectedMembers))
	for _, member := range plan.AffectedMembers {
		identity, ok := current.IdentityOf(member)
		if !ok {
			validation.UnidentifiedMembers = append(validation.UnidentifiedMembers, member)
			continue
		}
		if current.IdentityCount(identity) != 1 {
			validation.Unverifiable = append(validation.Unverifiable, identity)
			continue
		}
		affected[identity] = struct{}{}
	}
	scheduled := make(map[MemberIdentity]struct{})
	for _, component := range plan.Components {
		for _, identity := range component {
			if _, exists := scheduled[identity]; exists {
				validation.DuplicateScheduled = append(validation.DuplicateScheduled, identity)
			}
			scheduled[identity] = struct{}{}
		}
	}
	for identity := range affected {
		if _, exists := scheduled[identity]; !exists {
			validation.MissingSchedule = append(validation.MissingSchedule, identity)
		}
	}
	expectedSchedule := plan.Diff.AffectedComponents(previous, current)
	if !sameIdentityComponents(plan.Components, expectedSchedule) {
		validation.ScheduleMismatch = true
	}

	changed := make(map[MemberIdentity]struct{})
	for _, identity := range plan.Diff.ChangedIdentities() {
		changed[identity] = struct{}{}
	}
	provenance := make(map[MemberIdentity]struct{})
	for _, path := range plan.InvalidationPaths {
		graph := (*DependencyGraph)(nil)
		switch path.Snapshot {
		case InvalidationPrevious:
			graph = previous
		case InvalidationCurrent:
			graph = current
		}
		if !validInvalidationPath(graph, changed, path) {
			validation.InvalidPaths = append(validation.InvalidPaths, cloneInvalidationPath(path))
			continue
		}
		provenance[path.Affected] = struct{}{}
		if current != nil && current.IdentityCount(path.Affected) == 1 {
			if _, exists := affected[path.Affected]; !exists {
				validation.UnexpectedInvalidationPaths = append(validation.UnexpectedInvalidationPaths, path.Affected)
			}
		}
	}
	if !plan.invalidationPathsOmitted {
		for identity := range affected {
			if _, exists := provenance[identity]; !exists {
				validation.MissingInvalidationPaths = append(validation.MissingInvalidationPaths, identity)
			}
		}
	}
	sortIdentities(validation.MissingInvalidationPaths)
	sortIdentities(validation.MissingSchedule)
	sortIdentities(validation.UnexpectedInvalidationPaths)
	sortIdentities(validation.DuplicateScheduled)
	sortIdentities(validation.Unverifiable)
	validation.MissingInvalidationPaths = uniqueSortedIdentities(validation.MissingInvalidationPaths)
	validation.MissingSchedule = uniqueSortedIdentities(validation.MissingSchedule)
	validation.UnexpectedInvalidationPaths = uniqueSortedIdentities(validation.UnexpectedInvalidationPaths)
	validation.DuplicateScheduled = uniqueSortedIdentities(validation.DuplicateScheduled)
	validation.Unverifiable = uniqueSortedIdentities(validation.Unverifiable)
	sort.Slice(validation.InvalidPaths, func(i, j int) bool {
		left, right := validation.InvalidPaths[i], validation.InvalidPaths[j]
		if left.Snapshot != right.Snapshot {
			return left.Snapshot < right.Snapshot
		}
		if left.Root != right.Root {
			return identityLess(left.Root, right.Root)
		}
		if left.Affected != right.Affected {
			return identityLess(left.Affected, right.Affected)
		}
		return identityPathLess(left.Path, right.Path)
	})
	return validation
}

func validInvalidationPath(graph *DependencyGraph, changed map[MemberIdentity]struct{}, path InvalidationPath) bool {
	if graph == nil || len(path.Path) == 0 || path.Path[0] != path.Root || path.Path[len(path.Path)-1] != path.Affected {
		return false
	}
	if _, exists := changed[path.Root]; !exists || graph.IdentityCount(path.Root) != 1 {
		return false
	}
	seen := make(map[MemberIdentity]struct{}, len(path.Path))
	for _, identity := range path.Path {
		if graph.IdentityCount(identity) != 1 {
			return false
		}
		if _, exists := seen[identity]; exists {
			return false
		}
		seen[identity] = struct{}{}
	}
	for index := 0; index+1 < len(path.Path); index++ {
		members := graph.MembersWithIdentity(path.Path[index])
		if len(members) != 1 {
			return false
		}
		found := false
		for _, dependent := range graph.DependentsOf(members[0]) {
			identity, ok := graph.IdentityOf(dependent)
			if ok && identity == path.Path[index+1] {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func cloneInvalidationPath(path InvalidationPath) InvalidationPath {
	path.Path = cloneSlice(path.Path)
	return path
}

// cloneSlice copies a slice while preserving the distinction between nil and
// non-nil empty slices. This keeps Clone methods value-faithful for callers
// that use nil to represent an unspecified collection.
func cloneSlice[T any](source []T) []T {
	if source == nil {
		return nil
	}
	clone := make([]T, len(source))
	copy(clone, source)
	return clone
}

func sameIdentityComponents(left, right [][]MemberIdentity) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if len(left[index]) != len(right[index]) {
			return false
		}
		for member := range left[index] {
			if left[index][member] != right[index][member] {
				return false
			}
		}
	}
	return true
}

// sameDependencyGraphDiff compares the semantic contents of two graph diffs.
// AST pointers are intentionally compared by stable identity and change
// classification, not by address, because independently parsed snapshots
// necessarily contain different AST nodes.
func sameDependencyGraphDiff(left, right DependencyGraphDiff) bool {
	sameChanges := func(a, b []MemberChange) bool {
		if len(a) != len(b) {
			return false
		}
		for i := range a {
			if a[i].Identity != b[i].Identity || a[i].Kind != b[i].Kind || a[i].ModificationKinds != b[i].ModificationKinds {
				return false
			}
		}
		return true
	}
	sameEdges := func(a, b []DependencyEdgeChange) bool {
		if len(a) != len(b) {
			return false
		}
		for i := range a {
			if a[i] != b[i] {
				return false
			}
		}
		return true
	}
	if !sameChanges(left.Added, right.Added) ||
		!sameChanges(left.Removed, right.Removed) ||
		!sameChanges(left.Modified, right.Modified) ||
		!sameChanges(left.DependenciesChanged, right.DependenciesChanged) ||
		!sameEdges(left.AddedEdges, right.AddedEdges) ||
		!sameEdges(left.RemovedEdges, right.RemovedEdges) ||
		len(left.Ambiguous) != len(right.Ambiguous) {
		return false
	}
	for i := range left.Ambiguous {
		if left.Ambiguous[i] != right.Ambiguous[i] {
			return false
		}
	}
	return true
}

// RebuildDependencyGraph constructs and validates a new dependency snapshot,
// then compares it with the previous snapshot. The previous graph is never
// mutated. Callers should publish the returned snapshot only after this
// function succeeds; existing readers may continue using the previous
// snapshot until they release it.
//
// This is a controlled rebuild boundary, not an in-place incremental graph
// mutation. All forward/reverse adjacency, identity indexes, SCCs, and
// schedules are regenerated together from the supplied program and
// resolution. The returned diff describes semantic changes between snapshots.
func RebuildDependencyGraph(previous *DependencyGraph, program *ast.Program, resolution *Resolution) (*DependencyGraph, DependencyGraphDiff, error) {
	current := BuildDependencyGraph(program, resolution)
	if err := current.Validate(); err != nil {
		return nil, DependencyGraphDiff{}, fmt.Errorf("validate rebuilt dependency graph: %w", err)
	}
	diff := CompareDependencyGraphs(previous, current)
	return current, diff, nil
}

// ValidateSnapshots rejects applying this plan to graph snapshots other than
// the pair from which it was derived. Both graphs must have builder-assigned,
// non-zero versions. Rebuilds and separately built equivalent graphs are
// intentionally distinct snapshots; derive a fresh plan for them.
func (plan IncrementalAnalysisPlan) ValidateCurrentSnapshot(current *DependencyGraph) error {
	if plan.CurrentSnapshotVersion == 0 {
		return fmt.Errorf("incremental analysis plan is not bound to a versioned current snapshot")
	}
	if current == nil {
		return fmt.Errorf("incremental analysis plan requires a current snapshot")
	}
	if got := current.SnapshotVersion(); got != plan.CurrentSnapshotVersion {
		return fmt.Errorf("incremental analysis plan current snapshot is stale: got version %d, want %d", got, plan.CurrentSnapshotVersion)
	}
	return nil
}

// ValidateSnapshots verifies both graph versions used to derive this plan.
// Consumers that retain only the target graph may use ValidateCurrentSnapshot.
func (plan IncrementalAnalysisPlan) ValidateSnapshots(previous, current *DependencyGraph) error {
	if plan.PreviousSnapshotVersion == 0 {
		return fmt.Errorf("incremental analysis plan is not bound to a versioned previous snapshot")
	}
	if previous == nil {
		return fmt.Errorf("incremental analysis plan requires a previous snapshot")
	}
	if got := previous.SnapshotVersion(); got != plan.PreviousSnapshotVersion {
		return fmt.Errorf("incremental analysis plan previous snapshot is stale: got version %d, want %d", got, plan.PreviousSnapshotVersion)
	}
	return plan.ValidateCurrentSnapshot(current)
}
