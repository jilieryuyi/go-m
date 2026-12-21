package semantic

import (
	"testing"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/parser"
)

func parseLetBindingForInferenceTest(t *testing.T, source string) (*ast.LetBinding, *TypeInference) {
	t.Helper()
	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 {
		t.Fatalf("Parse() diagnostics = %#v", diagnostics)
	}
	let, ok := program.Expression.(*ast.LetExpr)
	if !ok || let == nil || len(let.Bindings) != 1 || let.Bindings[0] == nil {
		t.Fatalf("program expression = %#v, want one let binding", program.Expression)
	}
	return let.Bindings[0], InferTypes(program, Resolve(program))
}

func TestBindingTypeForReturnsDetachedNestedType(t *testing.T) {
	binding, inferred := parseLetBindingForInferenceTest(t, "let x = [Nested = {1, 2}] in x")

	got, ok := inferred.BindingTypeFor(binding)
	if !ok {
		t.Fatal("BindingTypeFor() did not find the canonical let binding")
	}
	if got.Kind != TypeRecord || len(got.Fields) != 1 || got.Fields[0].Type.Kind != TypeList {
		t.Fatalf("binding type = %#v", got)
	}

	got.Fields[0].Type.Item.Name = "mutated"
	again, ok := inferred.BindingTypeFor(binding)
	if !ok {
		t.Fatal("BindingTypeFor() lost the binding after a detached read")
	}
	if again.Fields[0].Type.Item.Name != "number" {
		t.Fatalf("mutating returned type changed inference state: %#v", again)
	}
}

func TestBindingsSnapshotAndInferenceSnapshotAreDetached(t *testing.T) {
	binding, inferred := parseLetBindingForInferenceTest(t, "let x = [Nested = {1, 2}] in x")

	bindings := inferred.BindingsSnapshot()
	bindings[binding].Fields[0].Type.Item.Name = "snapshot-mutated"
	if got, _ := inferred.BindingTypeFor(binding); got.Fields[0].Type.Item.Name != "number" {
		t.Fatalf("mutating BindingsSnapshot() changed source inference: %#v", got)
	}

	snapshot := inferred.Snapshot()
	snapshot.Bindings[binding].Fields[0].Type.Item.Name = "result-mutated"
	if got, _ := inferred.BindingTypeFor(binding); got.Fields[0].Type.Item.Name != "number" {
		t.Fatalf("mutating Snapshot() changed source inference: %#v", got)
	}
	if got, _ := snapshot.BindingTypeFor(binding); got.Fields[0].Type.Item.Name != "result-mutated" {
		t.Fatalf("mutating snapshot did not stay local: %#v", got)
	}
}

func TestBindingTypeForHandlesNilAndUnknownBindings(t *testing.T) {
	var inferred *TypeInference
	if _, ok := inferred.BindingTypeFor(nil); ok {
		t.Fatal("nil inference unexpectedly resolved a binding")
	}
	if got := inferred.BindingsSnapshot(); got != nil {
		t.Fatalf("nil BindingsSnapshot() = %#v, want nil", got)
	}

	binding, result := parseLetBindingForInferenceTest(t, "let x = 1 in x")
	if _, ok := result.BindingTypeFor(nil); ok {
		t.Fatal("nil binding unexpectedly resolved")
	}
	other := &ast.LetBinding{}
	if _, ok := result.BindingTypeFor(other); ok {
		t.Fatal("non-canonical binding unexpectedly resolved")
	}
	if got, ok := result.BindingTypeFor(binding); !ok || got.String() != "number" {
		t.Fatalf("canonical binding lookup = %s, %v", got.String(), ok)
	}
}
