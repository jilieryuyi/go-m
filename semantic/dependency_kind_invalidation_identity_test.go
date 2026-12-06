package semantic

import "testing"

func TestKindAwarePlanInvalidatedIdentitiesCoverCurrentWorklist(t *testing.T) {
	previousProgram := parseDependencyProgram(t, `section Main;
		Root = 1;
		Middle = 0;
		Leaf = Middle + 1;`)
	currentProgram := parseDependencyProgram(t, `section Main;
		Root = 2;
		Middle = Root + 1;
		Leaf = Middle + 1;`)
	previous := BuildDependencyGraph(previousProgram, Resolve(previousProgram))
	current := BuildDependencyGraph(currentProgram, Resolve(currentProgram))
	plan := CompareDependencyGraphs(previous, current).PlanIncrementalAnalysisByKind(previous, current, MemberDependencyValue)

	invalidated := make(map[MemberIdentity]bool, len(plan.InvalidatedIdentities))
	for index, identity := range plan.InvalidatedIdentities {
		if index > 0 {
			prior := plan.InvalidatedIdentities[index-1]
			if prior.Section > identity.Section || (prior.Section == identity.Section && prior.Member >= identity.Member) {
				t.Fatalf("invalidation identities are not strictly sorted: %#v", plan.InvalidatedIdentities)
			}
		}
		invalidated[identity] = true
	}
	for _, member := range plan.AffectedMembers {
		identity, ok := current.IdentityOf(member)
		if !ok {
			t.Fatalf("affected member has no current identity: %#v", member)
		}
		if !invalidated[identity] {
			t.Fatalf("current worklist identity %#v missing from invalidation set: %#v", identity, plan.InvalidatedIdentities)
		}
	}
	for _, name := range []string{"Root", "Middle", "Leaf"} {
		identity := MemberIdentity{Section: "Main", Member: name}
		if !invalidated[identity] {
			t.Fatalf("invalidation set omitted %#v: %#v", identity, plan.InvalidatedIdentities)
		}
	}
}
