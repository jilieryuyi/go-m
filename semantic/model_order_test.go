package semantic

import "testing"

func TestSemanticModelTraversalPreservesSourceOrder(t *testing.T) {
	program := parseProgramForResolution(t, "section Z; B = 1; A = 2; shared Export = 3; section A; shared Other = 4;")
	model := BuildSemanticModel(program)
	sections := model.SectionsInOrder()
	if len(sections) != 2 || sections[0].Name.Name != "Z" || sections[1].Name.Name != "A" {
		t.Fatalf("section order = %#v", sections)
	}
	members := model.MembersInOrder(sections[0])
	if len(members) != 3 || members[0].Name.Name != "B" || members[1].Name.Name != "A" || members[2].Name.Name != "Export" {
		t.Fatalf("member order = %#v", members)
	}
	shared := model.SharedSymbolsInOrder()
	if len(shared) != 2 || shared[0].Name != "Export" || shared[1].Name != "Other" {
		t.Fatalf("shared order = %#v", shared)
	}
	sections[0] = nil
	members[0] = nil
	shared[0] = nil
	if model.SectionsInOrder()[0] == nil || model.MembersInOrder(program.Sections[0])[0] == nil || model.SharedSymbolsInOrder()[0] == nil {
		t.Fatal("ordered accessors must return defensive slice copies")
	}
}

func TestResolverUsesFirstDeclarationAndDeterministicIndexes(t *testing.T) {
	program := parseProgramForResolution(t, "section Main; Value = 1; Value = 2; Result = Value;")
	model := BuildSemanticModel(program)
	members := model.MembersInOrder(program.Sections[0])
	if len(members) != 3 { t.Fatalf("ordered members should retain duplicate declarations: %d", len(members)) }
	if model.Members[program.Sections[0]]["Value"] != members[0] {
		t.Fatal("lookup index must retain first declaration")
	}
	resolution := Resolve(program)
	reference := findIdentifier(t, program, "Value")
	if resolution.Bindings[reference] == nil || resolution.Bindings[reference].Declaration != members[0] {
		t.Fatal("resolver must bind to first declaration deterministically")
	}
}
