package semantic

import (
	"fmt"
	"math/rand"
	"reflect"
	"strings"
	"testing"
)

func renderIncrementalChainProgram(names []string, dependencies []int, removed map[int]bool, extraCycle bool) string {
	var source strings.Builder
	source.WriteString("section Main;\n")
	for index, name := range names {
		if name == "" || removed[index] {
			continue
		}
		dependency := dependencies[index]
		if dependency < 0 || dependency >= len(names) || names[dependency] == "" || removed[dependency] {
			fmt.Fprintf(&source, "%s = %d;\n", name, index+1)
		} else {
			fmt.Fprintf(&source, "%s = %s + %d;\n", name, names[dependency], index+1)
		}
	}
	if extraCycle && len(names) >= 3 && names[0] != "" && names[1] != "" && !removed[0] && !removed[1] {
		fmt.Fprintf(&source, "%s = %s + 1;\n", names[0], names[1])
	}
	return source.String()
}

func TestIncrementalPlanMatchesOracleAcrossRandomSnapshotChains(t *testing.T) {
	rng := rand.New(rand.NewSource(145145))
	const memberCount = 12
	names := make([]string, memberCount)
	dependencies := make([]int, memberCount)
	for index := range names {
		names[index] = fmt.Sprintf("M%d", index)
		dependencies[index] = rng.Intn(memberCount)
	}
	removed := make(map[int]bool)
	previousProgram := parseDependencyProgram(t, renderIncrementalChainProgram(names, dependencies, removed, false))
	previous := BuildDependencyGraph(previousProgram, Resolve(previousProgram))
	cache := NewMemberTypeCache()
	for member := range previous.Nodes {
		if !cache.Store(previous, member, primitive("number")) {
			t.Fatalf("initial cache seed failed")
		}
	}

	for round := 0; round < 48; round++ {
		nextNames := append([]string(nil), names...)
		nextDependencies := append([]int(nil), dependencies...)
		nextRemoved := make(map[int]bool, len(removed))
		for index, value := range removed {
			nextRemoved[index] = value
		}

		// Each round performs a reproducible edit mix: reference rewrite,
		// deletion/recreation, rename, or cycle-edge toggle.
		slot := rng.Intn(memberCount)
		switch round % 6 {
		case 0:
			nextDependencies[slot] = rng.Intn(memberCount)
		case 1:
			nextRemoved[slot] = true
		case 2:
			nextRemoved[slot] = false
		case 3:
			nextNames[slot] = fmt.Sprintf("Renamed%d_%d", slot, round)
		case 4:
			nextDependencies[slot] = slot
		case 5:
			nextDependencies[slot] = (slot + 1) % memberCount
		}
		cycle := round%4 == 2
		currentSource := renderIncrementalChainProgram(nextNames, nextDependencies, nextRemoved, cycle)
		currentProgram := parseDependencyProgram(t, currentSource)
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
			plan := diff.PlanIncrementalAnalysisByKind(previous, current, kinds)
			gotCurrent := identitySetFromMembers(current, plan.AffectedMembers)
			if !reflect.DeepEqual(sortedIdentitySet(gotCurrent), sortedIdentitySet(wantCurrent)) {
				t.Fatalf("round %d kinds %d affected mismatch: got %v want %v", round, kinds, sortedIdentitySet(gotCurrent), sortedIdentitySet(wantCurrent))
			}
			if !reflect.DeepEqual(plan.InvalidatedIdentities, sortedIdentitySet(wantInvalidated)) {
				t.Fatalf("round %d kinds %d invalidated mismatch: got %v want %v", round, kinds, plan.InvalidatedIdentities, sortedIdentitySet(wantInvalidated))
			}
		}
		typePlan := diff.PlanIncrementalAnalysisByKind(previous, current, MemberDependencyType)
		invalidated := make(map[MemberIdentity]struct{}, len(typePlan.InvalidatedIdentities))
		for _, identity := range typePlan.InvalidatedIdentities {
			invalidated[identity] = struct{}{}
		}
		cache.ApplyPlan(typePlan)
		for member := range current.Nodes {
			identity, ok := current.IdentityOf(member)
			if !ok {
				continue
			}
			_, shouldMiss := invalidated[identity]
			_, hit := cache.Get(current, member)
			if shouldMiss == hit {
				t.Fatalf("round %d cache identity %v: invalidated=%v hit=%v", round, identity, shouldMiss, hit)
			}
			if !shouldMiss && !hit {
				t.Fatalf("round %d unaffected cache entry %v did not migrate", round, identity)
			}
		}
		for member := range current.Nodes {
			identity, ok := current.IdentityOf(member)
			if !ok || current.IdentityCount(identity) != 1 {
				continue
			}
			if !cache.Store(current, member, primitive("number")) {
				t.Fatalf("round %d cache recompute failed", round)
			}
		}
		names, dependencies, removed = nextNames, nextDependencies, nextRemoved
		previous = current
	}
}
