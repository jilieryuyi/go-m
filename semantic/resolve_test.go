package semantic

import (
	"testing"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/parser"
)

func parseProgramForResolution(t *testing.T, source string) *ast.Program {
	t.Helper()
	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", diagnostics)
	}
	return program
}

func findIdentifier(t *testing.T, program *ast.Program, name string) *ast.Identifier {
	t.Helper()
	var found *ast.Identifier
	var walk func(ast.Expr)
	walk = func(expr ast.Expr) {
		switch node := expr.(type) {
		case *ast.Identifier:
			if node.Name == name { found = node }
		case *ast.LetExpr:
			for _, b := range node.Bindings { if b != nil { walk(b.Value) } }
			walk(node.In)
		case *ast.FunctionExpr:
			walk(node.Body)
		case *ast.BinaryExpr:
			walk(node.Left); walk(node.Right)
		case *ast.ParenthesizedExpr:
			walk(node.Expression)
		case *ast.InvokeExpr:
			walk(node.Function); for _, a := range node.Arguments { if a != nil { walk(a.Value) } }
		}
	}
	if program.Expression != nil { walk(program.Expression) }
	for _, section := range program.Sections {
		if section != nil { for _, member := range section.Members { if member != nil { walk(member.Value) } } }
	}
	if found == nil { t.Fatalf("identifier %q not found", name) }
	return found
}

func TestResolveBindsSectionLocalMember(t *testing.T) {
	program := parseProgramForResolution(t, "section A; Value = 1; Result = Value;")
	result := Resolve(program)
	id := findIdentifier(t, program, "Value")
	symbol, ok := result.Bindings[id]
	if !ok || symbol.Kind != SymbolSectionMember || symbol.Name != "Value" {
		t.Fatalf("binding = %#v, found=%v; want section member", symbol, ok)
	}
}

func TestResolveBindsUniqueSharedMemberAcrossSections(t *testing.T) {
	program := parseProgramForResolution(t, "section Provider; shared Answer = 42; section Consumer; Result = Answer;")
	result := Resolve(program)
	var reference *ast.Identifier
	for id, symbol := range result.Bindings {
		if id.Name == "Answer" && symbol.Section != nil && symbol.Section.Name.Name == "Provider" { reference = id }
	}
	if reference == nil { t.Fatalf("unique shared reference was not bound: %#v", result.Bindings) }
	if len(result.Diagnostics) != 0 { t.Fatalf("diagnostics = %v", result.Diagnostics) }
}

func TestResolveReportsAmbiguousSharedMemberAtUse(t *testing.T) {
	program := parseProgramForResolution(t, "section A; shared Value = 1; section B; shared Value = 2; section C; Result = Value;")
	result := Resolve(program)
	if len(result.Diagnostics) != 1 || result.Diagnostics[0].Message != "ambiguous shared member reference: Value" {
		t.Fatalf("diagnostics = %#v", result.Diagnostics)
	}
}

func TestResolveLetBindingsAreMutuallyVisible(t *testing.T) {
	program := parseProgramForResolution(t, "section A; shared Value = 1; section B; shared Value = 2; section C; Result = let x = Value, Value = 3 in x + Value;")
	result := Resolve(program)
	if len(result.Diagnostics) != 0 { t.Fatalf("diagnostics = %v, let bindings are recursive and mutually visible", result.Diagnostics) }
	var letSymbolFound bool
	for _, symbol := range result.Bindings { if symbol.Kind == SymbolLetBinding && symbol.Name == "Value" { letSymbolFound = true } }
	if !letSymbolFound { t.Fatal("expected let-bound Value symbol") }
}

func TestResolveFunctionParameterShadowsSharedMember(t *testing.T) {
	program := parseProgramForResolution(t, "section A; shared Value = 1; section B; shared Value = 2; section C; F = (Value) => Value;")
	result := Resolve(program)
	if len(result.Diagnostics) != 0 { t.Fatalf("diagnostics = %v", result.Diagnostics) }
	var parameterFound bool
	for _, symbol := range result.Bindings { if symbol.Kind == SymbolParameter && symbol.Name == "Value" { parameterFound = true } }
	if !parameterFound { t.Fatal("expected parameter binding") }
}

func TestResolveBuiltinRegistryIsExplicit(t *testing.T) {
	program := parseProgramForResolution(t, "section A; Result = CustomBuiltin;")
	withoutRegistry := Resolve(program)
	id := findIdentifier(t, program, "CustomBuiltin")
	if _, ok := withoutRegistry.Bindings[id]; ok { t.Fatal("unknown name must not be silently treated as builtin") }
	withRegistry := Resolve(program, "CustomBuiltin")
	if symbol, ok := withRegistry.Bindings[id]; !ok || symbol.Kind != SymbolBuiltin {
		t.Fatalf("binding = %#v, found=%v; want registered builtin", symbol, ok)
	}
}

func TestResolveSectionAccessBindsNonSharedMember(t *testing.T) {
	program := parseProgramForResolution(t, "section Provider; Private = 1; section Consumer; Result = Provider!Private;")
	result := Resolve(program)
	var found bool
	for _, symbol := range result.Bindings {
		if symbol.Name == "Private" && symbol.Kind == SymbolSectionMember && !symbol.Shared { found = true }
	}
	if !found { t.Fatalf("explicit access to non-shared member was not bound: %#v", result.Bindings) }
}


func TestResolveExposesNodeLevelBindingRecords(t *testing.T) {
	program := parseProgramForResolution(t, "section Provider; Value = 1; section Consumer; Result = let local = Provider!Value in (arg) => local;")
	result := Resolve(program)
	var letDeclaration, parameterDeclaration, explicitAccess, localReference bool
	for node, binding := range result.NodeBindings {
		if binding == nil || binding.Node != node || binding.Symbol == nil || binding.Scope == nil {
			t.Fatalf("invalid node binding for %T: %#v", node, binding)
		}
		switch n := node.(type) {
		case *ast.LetBinding:
			letDeclaration = binding.Kind == BindingLetDeclaration && binding.Symbol.Kind == SymbolLetBinding
		case *ast.Parameter:
			parameterDeclaration = binding.Kind == BindingParameterDeclaration && binding.Symbol.Kind == SymbolParameter
		case *ast.SectionAccessExpr:
			explicitAccess = binding.Kind == BindingSectionAccess && binding.Symbol.Name == "Value"
		case *ast.Identifier:
			if n.Name == "local" && binding.Symbol.Kind == SymbolLetBinding {
				localReference = binding.Kind == BindingIdentifier
			}
		}
	}
	if !letDeclaration || !parameterDeclaration || !explicitAccess || !localReference {
		t.Fatalf("missing node bindings: let=%v parameter=%v access=%v local=%v", letDeclaration, parameterDeclaration, explicitAccess, localReference)
	}
}

func TestSymbolSnapshotDetachesBuiltinMetadataAndPreservesCanonicalIdentity(t *testing.T) {
	program := parseProgramForResolution(t, "section Main; Result = HostFunction;")
	signature := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "value", Type: Type{Kind: TypeRecord, Fields: []TypeField{{Name: "id", Type: primitive("number")}}}}},
		Return: typePointer(primitive("text")),
	}
	registry, err := NewBuiltinRegistry("host-snapshot-v1", []BuiltinDescriptor{{Name: "HostFunction", Signature: &signature}})
	if err != nil { t.Fatal(err) }
	resolution := ResolveWithRegistry(program, registry)
	reference := findIdentifier(t, program, "HostFunction")
	canonical, ok := resolution.SymbolFor(reference)
	if !ok || canonical == nil || canonical.Builtin == nil { t.Fatal("canonical builtin symbol not found") }

	snapshot := canonical.Snapshot()
	if snapshot.Builtin == canonical.Builtin { t.Fatal("snapshot retained canonical descriptor pointer") }
	snapshot.Builtin.Signature.Parameters[0].Type.Fields[0].Name = "changed"
	snapshot.Builtin.Description = "changed"
	if canonical.Builtin.Signature.Parameters[0].Type.Fields[0].Name != "id" ||
		canonical.Builtin.Description != "" {
		t.Fatal("mutating symbol snapshot changed canonical symbol metadata")
	}
	again, ok := resolution.SymbolFor(reference)
	if !ok || again != canonical { t.Fatal("SymbolFor no longer returns canonical pointer identity") }
}

func TestResolutionSnapshotDetachesIndexesAndPreservesBindingIdentity(t *testing.T) {
	program := parseProgramForResolution(t, "section Main; A = 1; B = A;")
	original := Resolve(program)
	snapshot := original.Snapshot()
	if snapshot == original || snapshot.Model == original.Model { t.Fatal("resolution snapshot reused source containers") }
	if snapshot.Model.Program != program { t.Fatal("snapshot changed AST program identity") }
	if len(snapshot.Bindings) != len(original.Bindings) { t.Fatal("snapshot lost identifier bindings") }
	for node, binding := range snapshot.NodeBindings {
		if binding == nil { continue }
		if binding.Node != node { t.Fatal("binding node identity changed") }
		if binding.Symbol != nil && binding.Scope != nil {
			if func() bool { symbol, ok := binding.Scope.Lookup(binding.Symbol.Name); return !ok || symbol != binding.Symbol }() {
				t.Fatalf("binding symbol %q is not canonical within snapshot scope", binding.Symbol.Name)
			}
		}
	}
	var identifier *ast.Identifier
	for node := range original.Bindings { identifier = node; break }
	if identifier != nil {
		snapshot.Bindings[identifier] = nil
		if original.Bindings[identifier] == nil { t.Fatal("binding map aliases source") }
	}
	mutated := false
	for section, scope := range snapshot.Sections {
		for name, symbol := range scope.Symbols {
			originalSymbol := original.Sections[section].Symbols[name]
			if originalSymbol == nil { t.Fatalf("source scope missing symbol %q", name) }
			symbol.Name = "Mutated"
			if originalSymbol.Name != name { t.Fatal("scope symbol snapshot mutation changed source") }
			mutated = true
			break
		}
		if mutated { break }
	}
	if !mutated { t.Fatal("test program produced no section-scope symbols") }
}
