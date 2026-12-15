package semantic

import (
	"fmt"
	"math/rand"
	"reflect"
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/ast"
)

// oracleAffectedIdentities deliberately walks node occurrence edges directly;
// it does not call the production reverse-index or closure helpers.
func oracleAffectedIdentities(graph *DependencyGraph, kinds MemberDependencyKind, seeds map[MemberIdentity]struct{}) map[MemberIdentity]struct{} {
	result := make(map[MemberIdentity]struct{}, len(seeds))
	if graph == nil || kinds == 0 {
		return result
	}
	present := make(map[MemberIdentity]struct{}, len(graph.Nodes))
	for member := range graph.Nodes {
		if identity, ok := graph.IdentityOf(member); ok {
			present[identity] = struct{}{}
		}
	}
	queue := make([]MemberIdentity, 0, len(seeds))
	for identity := range seeds {
		if _, exists := present[identity]; !exists {
			continue
		}
		queue = append(queue, identity)
		result[identity] = struct{}{}
	}
	for cursor := 0; cursor < len(queue); cursor++ {
		dependency := queue[cursor]
		for consumer, node := range graph.Nodes {
			if node == nil {
				continue
			}
			usesDependency := false
			for _, edge := range node.Edges {
				if edge.To == nil || edge.Kind&kinds == 0 {
					continue
				}
				target, ok := graph.IdentityOf(edge.To)
				if ok && target == dependency {
					usesDependency = true
					break
				}
			}
			if !usesDependency {
				continue
			}
			identity, ok := graph.IdentityOf(consumer)
			if !ok {
				continue
			}
			if _, exists := result[identity]; !exists {
				result[identity] = struct{}{}
				queue = append(queue, identity)
			}
		}
	}
	return result
}

func oracleDependencyIdentitiesForKinds(graph *DependencyGraph, member *ast.SectionMember, kinds MemberDependencyKind) map[MemberIdentity]struct{} {
	result := make(map[MemberIdentity]struct{})
	if graph == nil || member == nil {
		return result
	}
	node := graph.Nodes[member]
	if node == nil {
		return result
	}
	for _, edge := range node.Edges {
		if edge.To == nil || edge.Kind&kinds == 0 {
			continue
		}
		if identity, ok := graph.IdentityOf(edge.To); ok {
			result[identity] = struct{}{}
		}
	}
	return result
}

func oracleDependencyChangeRelevant(previous, current *DependencyGraph, change MemberChange, kinds MemberDependencyKind) bool {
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
	oldDependencies := oracleDependencyIdentitiesForKinds(previous, previousMember, kinds)
	newDependencies := oracleDependencyIdentitiesForKinds(current, currentMember, kinds)
	if len(oldDependencies) != len(newDependencies) {
		return true
	}
	for identity := range oldDependencies {
		if _, ok := newDependencies[identity]; !ok {
			return true
		}
	}
	return false
}

func oraclePlanInvalidated(previous, current *DependencyGraph, diff DependencyGraphDiff, kinds MemberDependencyKind) (map[MemberIdentity]struct{}, map[MemberIdentity]struct{}) {
	seeds := make(map[MemberIdentity]struct{})
	for _, changes := range [][]MemberChange{diff.Added, diff.Removed, diff.Modified} {
		for _, change := range changes {
			seeds[change.Identity] = struct{}{}
		}
	}
	for _, change := range diff.DependenciesChanged {
		if oracleDependencyChangeRelevant(previous, current, change, kinds) {
			seeds[change.Identity] = struct{}{}
		}
	}
	for _, identity := range diff.Ambiguous {
		seeds[identity] = struct{}{}
	}
	oldClosure := oracleAffectedIdentities(previous, kinds, seeds)
	for identity := range oldClosure {
		seeds[identity] = struct{}{}
	}
	currentClosure := oracleAffectedIdentities(current, kinds, seeds)
	for identity := range currentClosure {
		seeds[identity] = struct{}{}
	}
	return seeds, currentClosure
}

func identitySetFromMembers(graph *DependencyGraph, members []*ast.SectionMember) map[MemberIdentity]struct{} {
	result := make(map[MemberIdentity]struct{}, len(members))
	for _, member := range members {
		if identity, ok := graph.IdentityOf(member); ok {
			result[identity] = struct{}{}
		}
	}
	return result
}

func sortedIdentitySet(set map[MemberIdentity]struct{}) []MemberIdentity {
	result := make([]MemberIdentity, 0, len(set))
	for identity := range set {
		result = append(result, identity)
	}
	sortIdentities(result)
	return result
}

func TestKindAwareIncrementalPlanMatchesIndependentClosureOracle(t *testing.T) {
	rng := rand.New(rand.NewSource(141142))
	const memberCount = 14
	refs := make([]int, memberCount)
	for index := range refs {
		refs[index] = rng.Intn(memberCount)
	}
	makeProgram := func(values []int, omit int, addExtra bool) string {
		var source strings.Builder
		source.WriteString("section Main;\n")
		for index, dependency := range values {
			if index == omit {
				continue
			}
			if dependency < 0 {
				fmt.Fprintf(&source, "M%d = %d;\n", index, index)
			} else {
				fmt.Fprintf(&source, "M%d = M%d + %d;\n", index, dependency, index)
			}
		}
		if addExtra {
			source.WriteString("Extra = M0 + M1;\n")
		}
		return source.String()
	}
	previousValues := append([]int(nil), refs...)
	previousSource := makeProgram(previousValues, -1, false)
	for round := 0; round < 36; round++ {
		currentValues := append([]int(nil), previousValues...)
		changedIndex := rng.Intn(memberCount)
		currentValues[changedIndex] = rng.Intn(memberCount)
		if rng.Intn(3) == 0 {
			currentValues[changedIndex] = -1
		}
		removed := -1
		if round%7 == 3 {
			removed = rng.Intn(memberCount)
		}
		previousProgram := parseDependencyProgram(t, previousSource)
		currentSource := makeProgram(currentValues, removed, round%5 == 2)
		currentProgram := parseDependencyProgram(t, currentSource)
		previous := BuildDependencyGraph(previousProgram, Resolve(previousProgram))
		current := BuildDependencyGraph(currentProgram, Resolve(currentProgram))
		if err := previous.Validate(); err != nil {
			t.Fatalf("round %d previous graph invalid: %v", round, err)
		}
		if err := current.Validate(); err != nil {
			t.Fatalf("round %d current graph invalid: %v", round, err)
		}
		diff := CompareDependencyGraphs(previous, current)
		for _, kinds := range []MemberDependencyKind{MemberDependencyValue, MemberDependencyType, MemberDependencyValue | MemberDependencyType} {
			wantInvalidated, wantCurrent := oraclePlanInvalidated(previous, current, diff, kinds)
			got := diff.PlanIncrementalAnalysisByKind(previous, current, kinds)
			gotCurrent := identitySetFromMembers(current, got.AffectedMembers)
			if !reflect.DeepEqual(sortedIdentitySet(gotCurrent), sortedIdentitySet(wantCurrent)) {
				t.Fatalf("round %d kinds %d current closure mismatch\n got: %#v\nwant: %#v", round, kinds, sortedIdentitySet(gotCurrent), sortedIdentitySet(wantCurrent))
			}
			if !reflect.DeepEqual(got.InvalidatedIdentities, sortedIdentitySet(wantInvalidated)) {
				t.Fatalf("round %d kinds %d invalidation mismatch\n got: %#v\nwant: %#v", round, kinds, got.InvalidatedIdentities, sortedIdentitySet(wantInvalidated))
			}
		}
		previousValues = currentValues
		previousSource = currentSource
	}
}

func memberChangeSignature(changes []MemberChange) []string {
	result := make([]string, 0, len(changes))
	for _, change := range changes {
		result = append(result, fmt.Sprintf("%s:%s:%d", change.Identity.String(), change.Kind, change.ModificationKinds))
	}
	return result
}

func edgeChangeSignature(changes []DependencyEdgeChange) []string {
	result := make([]string, 0, len(changes))
	for _, change := range changes {
		result = append(result, change.Consumer.String()+"->"+change.Dependency.String())
	}
	return result
}

func TestDependencyGraphDiffEdgeChangesAreStableAcrossBuilds(t *testing.T) {
	first := parseDependencyProgram(t, "section Main; A = 1; B = A + A; C = B;")
	second := parseDependencyProgram(t, "section Main; A = 2; B = A + A; C = B;")
	firstGraph := BuildDependencyGraph(first, Resolve(first))
	secondGraph := BuildDependencyGraph(second, Resolve(second))
	want := CompareDependencyGraphs(firstGraph, secondGraph)
	for attempt := 0; attempt < 12; attempt++ {
		left := BuildDependencyGraph(first, Resolve(first))
		right := BuildDependencyGraph(second, Resolve(second))
		got := CompareDependencyGraphs(left, right)
		if !reflect.DeepEqual(memberChangeSignature(got.Added), memberChangeSignature(want.Added)) ||
			!reflect.DeepEqual(memberChangeSignature(got.Removed), memberChangeSignature(want.Removed)) ||
			!reflect.DeepEqual(memberChangeSignature(got.Modified), memberChangeSignature(want.Modified)) ||
			!reflect.DeepEqual(memberChangeSignature(got.DependenciesChanged), memberChangeSignature(want.DependenciesChanged)) ||
			!reflect.DeepEqual(got.Ambiguous, want.Ambiguous) ||
			!reflect.DeepEqual(edgeChangeSignature(got.AddedEdges), edgeChangeSignature(want.AddedEdges)) ||
			!reflect.DeepEqual(edgeChangeSignature(got.RemovedEdges), edgeChangeSignature(want.RemovedEdges)) {
			t.Fatalf("comparison attempt %d produced nondeterministic diff", attempt)
		}
	}
}
