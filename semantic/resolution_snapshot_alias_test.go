package semantic

import (
	"testing"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/parser"
)

func TestResolutionSnapshotDetachesNestedDependencyIndexesAndBindings(t *testing.T) {
	program, diagnostics := parser.Parse(`
section Provider;
shared Base = 1;
section Consumer;
Derived = Base + Provider!Base + Source!Input;
Typed = type nullable (Base);
section Source;
Input = 10;
Result = let local = Consumer!Derived in (arg) => local + arg;
`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", diagnostics)
	}
	original := Resolve(program)
	provider, consumer, source := program.Sections[0], program.Sections[1], program.Sections[2]
	base, derived := provider.Members[0], consumer.Members[0]
	input := source.Members[0]

	if len(original.dependencyReferences[consumer][provider]) == 0 ||
		len(original.memberDependencyReferences[derived][base]) == 0 ||
		len(original.memberDependencyValueReferences[derived][input]) == 0 ||
		len(original.memberDependencyTypeReferences[consumer.Members[1]][base]) == 0 ||
		len(original.memberDependencyReferenceDetails[derived][base]) == 0 {
		t.Fatal("fixture did not populate every nested dependency-reference index")
	}
	originalSectionRefs := append([]ast.Node(nil), original.dependencyReferences[consumer][provider]...)
	originalMemberRefs := append([]ast.Node(nil), original.memberDependencyReferences[derived][base]...)
	originalValueRefs := append([]ast.Node(nil), original.memberDependencyValueReferences[derived][input]...)
	originalTypeRefs := append([]ast.Node(nil), original.memberDependencyTypeReferences[consumer.Members[1]][base]...)
	originalDetails := append([]MemberDependencyReference(nil), original.memberDependencyReferenceDetails[derived][base]...)
	originalReferences := append([]ast.Node(nil), original.References[base]...)
	originalSectionDependencies := append([]*ast.Section(nil), original.SectionDependencies[consumer]...)
	originalSectionDependents := append([]*ast.Section(nil), original.SectionDependents[provider]...)
	originalMemberDependencies := append([]*ast.SectionMember(nil), original.MemberDependencies[derived]...)
	originalMemberDependents := append([]*ast.SectionMember(nil), original.MemberDependents[base]...)

	snapshot := original.Snapshot()
	if snapshot == original || snapshot.Model == original.Model {
		t.Fatal("snapshot aliases source resolution or model")
	}
	if snapshot.Sections[consumer] == original.Sections[consumer] ||
		snapshot.Sections[consumer].Parent != snapshot.Global ||
		snapshot.Sections[consumer].Parent == original.Global {
		t.Fatal("section scope parent topology was not cloned consistently")
	}
	if snapshot.dependencyReferences[consumer][provider][0] != originalSectionRefs[0] ||
		snapshot.memberDependencyReferences[derived][base][0] != originalMemberRefs[0] ||
		snapshot.memberDependencyValueReferences[derived][input][0] != originalValueRefs[0] ||
		snapshot.memberDependencyTypeReferences[consumer.Members[1]][base][0] != originalTypeRefs[0] ||
		snapshot.memberDependencyReferenceDetails[derived][base][0] != originalDetails[0] {
		t.Fatal("snapshot changed canonical AST reference identities or dependency details")
	}
	if &snapshot.dependencyReferences[consumer][provider][0] == &original.dependencyReferences[consumer][provider][0] ||
		&snapshot.memberDependencyReferences[derived][base][0] == &original.memberDependencyReferences[derived][base][0] ||
		&snapshot.memberDependencyValueReferences[derived][input][0] == &original.memberDependencyValueReferences[derived][input][0] ||
		&snapshot.memberDependencyTypeReferences[consumer.Members[1]][base][0] == &original.memberDependencyTypeReferences[consumer.Members[1]][base][0] ||
		&snapshot.memberDependencyReferenceDetails[derived][base][0] == &original.memberDependencyReferenceDetails[derived][base][0] ||
		&snapshot.References[base][0] == &original.References[base][0] {
		t.Fatal("one or more nested reference slices alias the source")
	}
	if &snapshot.SectionDependencies[consumer][0] == &original.SectionDependencies[consumer][0] ||
		&snapshot.SectionDependents[provider][0] == &original.SectionDependents[provider][0] ||
		&snapshot.MemberDependencies[derived][0] == &original.MemberDependencies[derived][0] ||
		&snapshot.MemberDependents[base][0] == &original.MemberDependents[base][0] {
		t.Fatal("one or more dependency adjacency slices alias the source")
	}

	var sourceBinding, clonedBinding *Binding
	for node, binding := range original.NodeBindings {
		if binding != nil && binding.Kind == BindingIdentifier && binding.Scope != nil && binding.Scope.Kind == ScopeFunction {
			sourceBinding = binding
			clonedBinding = snapshot.NodeBindings[node]
			break
		}
	}
	if sourceBinding == nil || clonedBinding == nil {
		t.Fatal("fixture did not produce a let-scope identifier binding")
	}
	if clonedBinding == sourceBinding || clonedBinding.Scope == sourceBinding.Scope ||
		clonedBinding.Symbol == sourceBinding.Symbol {
		t.Fatal("binding record, scope, or symbol metadata was not detached")
	}
	if clonedBinding.Node != sourceBinding.Node {
		t.Fatal("snapshot did not preserve canonical AST node identity")
	}
	if clonedBinding.Scope.Parent == nil || clonedBinding.Scope.Parent.Kind != ScopeLet {
		t.Fatal("let scope parent topology was not preserved")
	}
	if clonedBinding.Scope.Parent.Parent == nil || clonedBinding.Scope.Parent.Parent.Kind != ScopeSection ||
		clonedBinding.Scope.Parent.Parent.Parent != snapshot.Global {
		t.Fatal("function/let scopes do not lead to cloned section and global scopes")
	}

	// Mutate every nested map/slice family and one binding/scope/symbol record.
	snapshot.dependencyReferences[consumer][provider][0] = nil
	snapshot.memberDependencyReferences[derived][base][0] = nil
	snapshot.memberDependencyValueReferences[derived][input][0] = nil
	snapshot.memberDependencyTypeReferences[consumer.Members[1]][base][0] = nil
	snapshot.memberDependencyReferenceDetails[derived][base][0].Kind = 0
	snapshot.References[base][0] = nil
	snapshot.SectionDependencies[consumer][0] = nil
	snapshot.SectionDependents[provider][0] = nil
	snapshot.MemberDependencies[derived][0] = nil
	snapshot.MemberDependents[base][0] = nil
	clonedBinding.Kind = 0
	clonedBinding.Scope.Symbols[clonedBinding.Symbol.Name] = nil
	clonedBinding.Symbol.Name = "mutated"

	if original.dependencyReferences[consumer][provider][0] != originalSectionRefs[0] ||
		original.memberDependencyReferences[derived][base][0] != originalMemberRefs[0] ||
		original.memberDependencyValueReferences[derived][input][0] != originalValueRefs[0] ||
		original.memberDependencyTypeReferences[consumer.Members[1]][base][0] != originalTypeRefs[0] ||
		original.memberDependencyReferenceDetails[derived][base][0] != originalDetails[0] ||
		original.References[base][0] != originalReferences[0] {
		t.Fatal("mutating nested reference snapshot changed source resolution")
	}
	if original.SectionDependencies[consumer][0] != originalSectionDependencies[0] ||
		original.SectionDependents[provider][0] != originalSectionDependents[0] ||
		original.MemberDependencies[derived][0] != originalMemberDependencies[0] ||
		original.MemberDependents[base][0] != originalMemberDependents[0] {
		t.Fatal("mutating adjacency snapshot changed source resolution")
	}
	resolvedSourceSymbol, found := sourceBinding.Scope.Lookup(sourceBinding.Symbol.Name)
	if sourceBinding.Kind != BindingIdentifier || sourceBinding.Symbol.Name == "mutated" || !found ||
		resolvedSourceSymbol != sourceBinding.Symbol {
		t.Fatal("mutating cloned binding, scope, or symbol changed source resolution")
	}
	if err := (&AnalysisResult{Model: original.Model, Resolution: original}).Validate(); err != nil {
		t.Fatalf("source resolution became invalid after snapshot mutations: %v", err)
	}
}

func TestResolutionSnapshotSupportsNilModelAndNilReceiver(t *testing.T) {
	var nilResolution *Resolution
	if got := nilResolution.Snapshot(); got != nil {
		t.Fatalf("nil receiver Snapshot() = %#v, want nil", got)
	}
	partial := (&Resolution{}).Snapshot()
	if partial == nil || partial.Model != nil || partial.Global != nil {
		t.Fatalf("partial resolution snapshot = %#v, want detached empty resolution", partial)
	}
	if err := (&AnalysisResult{Resolution: partial}).Validate(); err != nil {
		t.Fatalf("partial resolution snapshot is invalid: %v", err)
	}
}
