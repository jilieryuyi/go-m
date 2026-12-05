package semantic

import "testing"

func TestNewBuiltinRegistryValidatesVersionAndNames(t *testing.T) {
	if _, err := NewBuiltinRegistry("", nil); err == nil { t.Fatal("empty registry version must fail") }
	if _, err := NewBuiltinRegistry("host-v1", []BuiltinDescriptor{{Name: "A"}, {Name: "A"}}); err == nil {
		t.Fatal("duplicate names must fail")
	}
	if _, err := NewBuiltinRegistry("host-v1", []BuiltinDescriptor{{Name: "  "}}); err == nil {
		t.Fatal("blank names must fail")
	}
}

func TestBuiltinRegistryCopiesAndLooksUpDescriptors(t *testing.T) {
	input := []BuiltinDescriptor{{Name: "Text.Normalize", Category: "text", Description: "host intrinsic"}}
	registry, err := NewBuiltinRegistry("host-2026.1", input)
	if err != nil { t.Fatal(err) }
	input[0].Name = "Mutated"
	if got, ok := registry.Lookup("Text.Normalize"); !ok || got.Category != "text" {
		t.Fatalf("lookup = %#v, %v", got, ok)
	}
	copy := registry.Descriptors()
	copy[0].Name = "Mutated"
	if _, ok := registry.Lookup("Text.Normalize"); !ok { t.Fatal("descriptor accessor leaked internal storage") }
	if registry.Version() != "host-2026.1" { t.Fatalf("version = %q", registry.Version()) }
}

func TestResolveWithBuiltinRegistryAttachesMetadata(t *testing.T) {
	program := parseProgramForResolution(t, "section Main; Result = HostTransform;")
	registry, err := NewBuiltinRegistry("host-v2", []BuiltinDescriptor{{Name: "HostTransform", Category: "transform"}})
	if err != nil { t.Fatal(err) }
	resolution := ResolveWithRegistry(program, registry)
	reference := findIdentifier(t, program, "HostTransform")
	symbol := resolution.Bindings[reference]
	if symbol == nil || symbol.Kind != SymbolBuiltin || symbol.Builtin == nil {
		t.Fatalf("builtin binding = %#v", symbol)
	}
	if symbol.Builtin.Category != "transform" || symbol.BuiltinRegistryVersion != "host-v2" {
		t.Fatalf("builtin metadata = %#v, registry version %q", symbol.Builtin, symbol.BuiltinRegistryVersion)
	}
}

func TestResolveBuiltinRegistryDoesNotMaskSharedAmbiguity(t *testing.T) {
	program := parseProgramForResolution(t, "section A; shared Value = 1; section B; shared Value = 2; section C; Result = Value;")
	registry, err := NewBuiltinRegistry("host-v1", []BuiltinDescriptor{{Name: "Value"}})
	if err != nil { t.Fatal(err) }
	resolution := ResolveWithRegistry(program, registry)
	if len(resolution.Diagnostics) != 1 || resolution.Diagnostics[0].Code != DiagnosticAmbiguousSharedMember {
		t.Fatalf("diagnostics = %#v; builtin must not mask ambiguous shared declarations", resolution.Diagnostics)
	}
	reference := findIdentifier(t, program, "Value")
	if _, ok := resolution.Bindings[reference]; ok { t.Fatal("ambiguous shared name must remain unresolved") }
}

func TestLegacyResolveBuiltinNamesRemainCompatible(t *testing.T) {
	program := parseProgramForResolution(t, "section Main; Result = LegacyBuiltin;")
	resolution := Resolve(program, "LegacyBuiltin")
	reference := findIdentifier(t, program, "LegacyBuiltin")
	if symbol := resolution.Bindings[reference]; symbol == nil || symbol.Kind != SymbolBuiltin || symbol.Builtin != nil {
		t.Fatalf("legacy builtin binding = %#v", symbol)
	}
}


func TestBuiltinRegistryValidatesAndDefensivelyCopiesSignatures(t *testing.T) {
	number := primitive("number")
	signature := Type{Kind:TypeFunction, Parameters:[]FunctionTypeParameter{{Name:"value", Type:number}}, Return:typePointer(number)}
	registry, err := NewBuiltinRegistry("typed-v1", []BuiltinDescriptor{{Name:"Typed", Signature:&signature}})
	if err != nil { t.Fatal(err) }
	signature.Parameters[0].Type = primitive("text")
	loaded, ok := registry.Lookup("Typed")
	if !ok || loaded.Signature == nil || loaded.Signature.Parameters[0].Type.String() != "number" {
		t.Fatalf("registered signature was mutated through input: %#v", loaded)
	}
	loaded.Signature.Parameters[0].Type = primitive("logical")
	again, _ := registry.Lookup("Typed")
	if again.Signature.Parameters[0].Type.String() != "number" {
		t.Fatalf("lookup leaked mutable signature storage: %#v", again.Signature)
	}
	if _, err := NewBuiltinRegistry("bad-v1", []BuiltinDescriptor{{Name:"NotFunction", Signature:&number}}); err == nil {
		t.Fatal("non-function builtin signature must be rejected")
	}
}
