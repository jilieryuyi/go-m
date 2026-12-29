package semantic

import (
	"testing"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/parser"
)

func TestResolutionBuildsMemberDependenciesAcrossAndWithinSections(t *testing.T) {
	program, diagnostics := parser.Parse(`
section A;
Base = 1;
Derived = Base + B!Input;
Result = Derived + B!Input;
section B;
Input = 10;
`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", diagnostics)
	}
	result := Resolve(program)
	base := program.Sections[0].Members[0]
	derived := program.Sections[0].Members[1]
	resultMember := program.Sections[0].Members[2]
	input := program.Sections[1].Members[0]

	derivedDeps := result.MemberDependenciesOf(derived)
	if len(derivedDeps) != 2 || derivedDeps[0].Target != base || derivedDeps[1].Target != input {
		t.Fatalf("Derived dependencies = %#v, want Base then B.Input", derivedDeps)
	}
	if len(derivedDeps[0].References) != 1 || len(derivedDeps[1].References) != 1 {
		t.Fatalf("Derived reference sites = %#v, want one per dependency", derivedDeps)
	}
	resultDeps := result.MemberDependenciesOf(resultMember)
	if len(resultDeps) != 2 || resultDeps[0].Target != derived || resultDeps[1].Target != input {
		t.Fatalf("Result dependencies = %#v, want Derived then B.Input", resultDeps)
	}
	dependents := result.MemberDependentsOf(input)
	if len(dependents) != 2 || dependents[0] != derived || dependents[1] != resultMember {
		t.Fatalf("Input dependents = %#v, want Derived then Result", dependents)
	}
}

func TestAffectedMembersReturnsTransitiveDependentsInStableOrder(t *testing.T) {
	program, diagnostics := parser.Parse(`
section A;
First = 1;
Second = First + 1;
Third = Second + 1;
Fourth = First + Third;
`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", diagnostics)
	}
	result := Resolve(program)
	members := program.Sections[0].Members
	got := result.AffectedMembers(members[0])
	want := []*ast.SectionMember{members[0], members[1], members[3], members[2]}
	if len(got) != len(want) {
		t.Fatalf("affected members = %d, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("affected[%d] = %p, want %p", i, got[i], want[i])
		}
	}
}

func TestAffectedMembersTerminatesOnCyclesAndIncludesSelfReference(t *testing.T) {
	program, diagnostics := parser.Parse(`
section A;
First = Second;
Second = First;
Independent = 1;
Self = Self;
`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", diagnostics)
	}
	result := Resolve(program)
	members := program.Sections[0].Members
	got := result.AffectedMembers(members[0])
	if len(got) != 2 || got[0] != members[0] || got[1] != members[1] {
		t.Fatalf("cycle affected members = %#v, want First and Second once", got)
	}
	selfDeps := result.MemberDependenciesOf(members[3])
	if len(selfDeps) != 1 || selfDeps[0].Target != members[3] {
		t.Fatalf("self dependencies = %#v, want self edge", selfDeps)
	}
}

func TestMemberDependencyQueriesReturnDefensiveCopies(t *testing.T) {
	program, diagnostics := parser.Parse("section A; Source = Target; Target = 1;")
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", diagnostics)
	}
	result := Resolve(program)
	source, target := program.Sections[0].Members[0], program.Sections[0].Members[1]
	dependencies := result.MemberDependenciesOf(source)
	if len(dependencies) != 1 {
		t.Fatalf("dependencies = %d, want 1", len(dependencies))
	}
	dependencies[0].Target = nil
	dependencies[0].References[0] = nil
	if got := result.MemberDependenciesOf(source); got[0].Target != target || got[0].References[0] == nil {
		t.Fatal("mutating dependency query changed internal member graph")
	}
	dependents := result.MemberDependentsOf(target)
	dependents[0] = nil
	if got := result.MemberDependentsOf(target); got[0] != source {
		t.Fatal("mutating dependents query changed internal member graph")
	}
}

func TestMemberDependenciesDistinguishValueAndTypeReferences(t *testing.T) {
	program, diagnostics := parser.Parse(`
section A;
Input = 1;
ValueUse = Input + 1;
TypeUse = type nullable (Input);
MixedUse = Input + (type nullable (Input));
`)
	if len(diagnostics) != 0 { t.Fatalf("parse diagnostics = %v", diagnostics) }
	resolution := Resolve(program)
	members := program.Sections[0].Members
	assertKinds := func(member *ast.SectionMember, wantValue, wantType int) {
		t.Helper()
		dependencies := resolution.MemberDependenciesOf(member)
		if len(dependencies) != 1 || dependencies[0].Target != members[0] {
			t.Fatalf("%s dependencies = %#v, want only Input", member.Name.Name, dependencies)
		}
		dependency := dependencies[0]
		if len(dependency.ValueReferences) != wantValue || len(dependency.TypeReferences) != wantType {
			t.Fatalf("%s value/type references = %d/%d, want %d/%d", member.Name.Name, len(dependency.ValueReferences), len(dependency.TypeReferences), wantValue, wantType)
		}
		if len(dependency.ReferenceDetails) != wantValue+wantType {
			t.Fatalf("%s reference details = %d, want %d", member.Name.Name, len(dependency.ReferenceDetails), wantValue+wantType)
		}
		for _, detail := range dependency.ReferenceDetails {
			if detail.Node == nil { t.Fatalf("%s contains a nil reference node", member.Name.Name) }
			if detail.Kind != MemberDependencyValue && detail.Kind != MemberDependencyType {
				t.Fatalf("%s has unexpected dependency kind %d", member.Name.Name, detail.Kind)
			}
		}
	}
	assertKinds(members[1], 1, 0)
	assertKinds(members[2], 0, 1)
	assertKinds(members[3], 1, 1)
}

func TestAffectedMembersCanBeFilteredByDependencyKind(t *testing.T) {
	program, diagnostics := parser.Parse(`
section A;
Input = 1;
ValueUse = Input + 1;
TypeUse = type nullable (Input);
MixedUse = Input + (type nullable (Input));
`)
	if len(diagnostics) != 0 { t.Fatalf("parse diagnostics = %v", diagnostics) }
	resolution := Resolve(program)
	members := program.Sections[0].Members
	assertAffected := func(kind MemberDependencyKind, want []*ast.SectionMember) {
		t.Helper()
		got := resolution.AffectedMembersByKind(members[0], kind)
		if len(got) != len(want) { t.Fatalf("affected members for kind %d = %d, want %d", kind, len(got), len(want)) }
		for i := range want {
			if got[i] != want[i] { t.Fatalf("affected[%d] for kind %d = %p, want %p", i, kind, got[i], want[i]) }
		}
	}
	assertAffected(MemberDependencyValue, []*ast.SectionMember{members[0], members[1], members[3]})
	assertAffected(MemberDependencyType, []*ast.SectionMember{members[0], members[2], members[3]})
	assertAffected(MemberDependencyValue|MemberDependencyType, []*ast.SectionMember{members[0], members[1], members[2], members[3]})
	if got := resolution.AffectedMembersByKind(members[0], 0); len(got) != 0 {
		t.Fatalf("zero-kind affected members = %#v, want nil", got)
	}
}
