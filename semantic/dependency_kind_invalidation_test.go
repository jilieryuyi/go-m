package semantic

import (
	"testing"
)

func TestDependencyEdgesRetainValueAndTypeKinds(t *testing.T) {
	program := parseDependencyProgram(t, `section Main;
		Input = 1;
		ValueUse = Input + 1;
		TypeUse = type nullable (Input);
		MixedUse = Input + (type nullable (Input));`)
	graph := BuildDependencyGraph(program, Resolve(program))
	members := program.Sections[0].Members
	input := members[0]

	assertKinds := func(member *ast.SectionMember, want []MemberDependencyKind) {
		t.Helper()
		edges := graph.Nodes[member].Edges
		if len(edges) != len(want) {
			t.Fatalf("%s has %d edges, want %d: %#v", member.Name.Name, len(edges), len(want), edges)
		}
		for index, edge := range edges {
			if edge.To != input {
				t.Fatalf("%s edge %d targets %v, want Input", member.Name.Name, index, edge.To)
			}
			if edge.Kind != want[index] {
				t.Fatalf("%s edge %d kind = %d, want %d", member.Name.Name, index, edge.Kind, want[index])
			}
		}
	}
	assertKinds(members[1], []MemberDependencyKind{MemberDependencyValue})
	assertKinds(members[2], []MemberDependencyKind{MemberDependencyType})
	assertKinds(members[3], []MemberDependencyKind{MemberDependencyValue, MemberDependencyType})
}

func TestDependencyGraphInvalidationCanFilterByReferenceKind(t *testing.T) {
	program := parseDependencyProgram(t, `section Main;
		Input = 1;
		ValueUse = Input + 1;
		TypeUse = type nullable (Input);
		MixedUse = Input + (type nullable (Input));
		DownstreamValue = TypeUse + 1;
		DownstreamType = type nullable (ValueUse);`)
	graph := BuildDependencyGraph(program, Resolve(program))
	members := program.Sections[0].Members
	input := members[0]

	assertNames := func(got []*ast.SectionMember, want ...string) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("affected count = %d, want %d: %#v", len(got), len(want), got)
		}
		for index, name := range want {
			if got[index].Name.Name != name {
				t.Fatalf("affected[%d] = %s, want %s", index, got[index].Name.Name, name)
			}
		}
	}
	assertNames(graph.DependentsOfByKind(input, MemberDependencyValue), "ValueUse", "MixedUse")
	assertNames(graph.DependentsOfByKind(input, MemberDependencyType), "TypeUse", "MixedUse")
	assertNames(graph.AffectedByChangesByKind(MemberDependencyValue, input),
		"Input", "ValueUse", "MixedUse", "DownstreamType")
	assertNames(graph.AffectedByChangesByKind(MemberDependencyType, input),
		"Input", "TypeUse", "MixedUse", "DownstreamValue")
	assertNames(graph.AffectedByChangesByKind(MemberDependencyValue|MemberDependencyType, input),
		"Input", "ValueUse", "TypeUse", "MixedUse", "DownstreamValue", "DownstreamType")
}

func TestDependencyGraphKindFilteredInvalidationHandlesNilAndUnknownInputs(t *testing.T) {
	program := parseDependencyProgram(t, "section Main; Value = 1;")
	graph := BuildDependencyGraph(program, Resolve(program))
	if got := graph.DependentsOfByKind(nil, MemberDependencyValue); len(got) != 0 {
		t.Fatalf("nil member dependents = %#v, want empty", got)
	}
	if got := graph.AffectedByChangesByKind(0, program.Sections[0].Members[0]); len(got) != 0 {
		t.Fatalf("zero-kind invalidation = %#v, want empty", got)
	}
	if got := graph.AffectedByChangesByKind(MemberDependencyValue, nil); len(got) != 0 {
		t.Fatalf("nil-member invalidation = %#v, want empty", got)
	}
}
