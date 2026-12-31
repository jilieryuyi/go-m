package semantic

import "testing"

func TestAnalyzeProgramWithOptionsPreservesGraphFreeDefault(t *testing.T) {
	program := parseProgramForResolution(t, "section Main; A = 1; B = A;")
	result, err := AnalyzeProgramWithOptions(program, AnalysisOptions{})
	if err != nil {
		t.Fatalf("AnalyzeProgramWithOptions() error = %v", err)
	}
	if result == nil {
		t.Fatal("analysis returned nil")
	}
	if result.Dependencies != nil {
		t.Fatal("zero-value options unexpectedly built a dependency graph")
	}
}

func TestAnalyzeProgramWithOptionsBuildsAndValidatesDependencies(t *testing.T) {
	program := parseProgramForResolution(t, "section Provider; shared Base = 40; section Consumer; Result = Provider!Base + 2;")
	result, err := AnalyzeProgramWithOptions(program, AnalysisOptions{
		IncludeDependencies: true,
		Validate: true,
	})
	if err != nil {
		t.Fatalf("AnalyzeProgramWithOptions() error = %v", err)
	}
	if result == nil || result.Dependencies == nil {
		t.Fatal("dependency-enabled pipeline did not return a graph")
	}
	if err := result.Validate(); err != nil {
		t.Fatalf("returned result does not validate: %v", err)
	}
}

func TestAnalyzeProgramWithOptionsUsesExplicitBuiltinRegistry(t *testing.T) {
	program := parseProgramForResolution(t, "section Main; Result = HostFunction(1);")
	signature := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "value", Type: primitive("number")}},
		Return: typePointer(primitive("text")),
	}
	registry, err := NewBuiltinRegistry("pipeline-test-v1", []BuiltinDescriptor{{
		Name: "HostFunction",
		Signature: &signature,
	}})
	if err != nil {
		t.Fatal(err)
	}

	result, err := AnalyzeProgramWithOptions(program, AnalysisOptions{
		Builtins: registry,
		Validate: true,
	})
	if err != nil {
		t.Fatalf("AnalyzeProgramWithOptions() error = %v", err)
	}
	var found bool
	for _, binding := range result.Resolution.NodeBindings {
		if binding != nil && binding.Symbol != nil &&
			binding.Symbol.Kind == SymbolBuiltin && binding.Symbol.Name == "HostFunction" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("explicit builtin registry was not applied")
	}
}
