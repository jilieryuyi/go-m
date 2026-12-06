package semantic

import "testing"

func TestAffectedByIdentitiesByKindFiltersReverseClosure(t *testing.T) {
	program := parseDependencyProgram(t, `section Main;
		Root = 1;
		TypeConsumer = type nullable (Root);
		ValueConsumer = Root + 1;
		TransitiveType = type nullable (TypeConsumer);`)
	graph := BuildDependencyGraph(program, Resolve(program))
	root := MemberIdentity{Section: "Main", Member: "Root"}

	got := graph.AffectedByIdentitiesByKind(MemberDependencyType, root)
	names := make(map[string]bool)
	for _, member := range got {
		names[member.Name.Name] = true
	}
	for _, want := range []string{"Root", "TypeConsumer", "TransitiveType"} {
		if !names[want] {
			t.Errorf("type closure missing %s: %v", want, names)
		}
	}
	if names["ValueConsumer"] {
		t.Fatalf("type closure leaked value-only consumer: %v", names)
	}
}

func TestPlanIncrementalAnalysisByKindSeparatesTypeAndValueConsumers(t *testing.T) {
	previousProgram := parseDependencyProgram(t, `section Main;
		Root = 1;
		TypeConsumer = type nullable (Root);
		ValueConsumer = Root + 1;`)
	currentProgram := parseDependencyProgram(t, `section Main;
		Root = 2;
		TypeConsumer = type nullable (Root);
		ValueConsumer = Root + 1;`)
	previous := BuildDependencyGraph(previousProgram, Resolve(previousProgram))
	current := BuildDependencyGraph(currentProgram, Resolve(currentProgram))
	diff := CompareDependencyGraphs(previous, current)

	plan := diff.PlanIncrementalAnalysisByKind(previous, current, MemberDependencyType)
	names := make(map[string]bool)
	for _, member := range plan.AffectedMembers {
		names[member.Name.Name] = true
	}
	if !names["Root"] || !names["TypeConsumer"] {
		t.Fatalf("type plan omitted expected members: %v", names)
	}
	if names["ValueConsumer"] {
		t.Fatalf("type plan included value-only consumer: %v", names)
	}
	if plan.Kinds != MemberDependencyType || plan.CurrentSnapshotVersion != current.SnapshotVersion() {
		t.Fatalf("plan metadata = %#v", plan)
	}

	valuePlan := diff.PlanIncrementalAnalysisByKind(previous, current, MemberDependencyValue)
	valueNames := make(map[string]bool)
	for _, member := range valuePlan.AffectedMembers {
		valueNames[member.Name.Name] = true
	}
	if !valueNames["Root"] || !valueNames["ValueConsumer"] {
		t.Fatalf("value plan omitted expected members: %v", valueNames)
	}
	if valueNames["TypeConsumer"] {
		t.Fatalf("value plan included type-only consumer: %v", valueNames)
	}
}

func TestPlanIncrementalAnalysisByKindUsesPreviousGraphForRemovedMembers(t *testing.T) {
	previousProgram := parseDependencyProgram(t, `section Main;
		Removed = 1;
		TypeConsumer = type nullable (Removed);
		ValueConsumer = Removed + 1;`)
	currentProgram := parseDependencyProgram(t, `section Main;
		TypeConsumer = type nullable (Removed);
		ValueConsumer = Removed + 1;`)
	previous := BuildDependencyGraph(previousProgram, Resolve(previousProgram))
	current := BuildDependencyGraph(currentProgram, Resolve(currentProgram))
	diff := CompareDependencyGraphs(previous, current)

	plan := diff.PlanIncrementalAnalysisByKind(previous, current, MemberDependencyType)
	names := make(map[string]bool)
	for _, member := range plan.AffectedMembers {
		names[member.Name.Name] = true
	}
	if !names["TypeConsumer"] {
		t.Fatalf("removed type dependency did not invalidate its old consumer: %v", names)
	}
	if names["ValueConsumer"] {
		t.Fatalf("removed type dependency invalidated value-only consumer: %v", names)
	}
}

func TestKindAwareIncrementalPlanCloneDetachesSlices(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; A = 1;")
	graph := BuildDependencyGraph(program, Resolve(program))
	diff := DependencyGraphDiff{
		Modified: []MemberChange{{Identity: MemberIdentity{Section: "Main", Member: "A"}, Kind: MemberModified}},
	}
	plan := diff.PlanIncrementalAnalysisByKind(graph, graph, MemberDependencyValue)
	clone := plan.Clone()
	if len(clone.AffectedMembers) != len(plan.AffectedMembers) || len(clone.InvalidatedIdentities) != len(plan.InvalidatedIdentities) || len(clone.Components) != len(plan.Components) {
		t.Fatalf("clone lost plan data: %#v", clone)
	}
	if len(clone.InvalidatedIdentities) > 0 {
		clone.InvalidatedIdentities[0] = MemberIdentity{}
		if plan.InvalidatedIdentities[0] == (MemberIdentity{}) {
			t.Fatal("mutating cloned invalidation identities changed original plan")
		}
	}
	if len(clone.Components) > 0 {
		clone.Components[0][0] = MemberIdentity{}
		if plan.Components[0][0] == (MemberIdentity{}) {
			t.Fatal("mutating cloned components changed original plan")
		}
	}
}
