package semantic

import (
	"testing"

	"github.com/jilieryuyi/go-m/ast"
)

func TestAnalysisResultSnapshotConformanceMatrix(t *testing.T) {
	program := parseProgramForResolution(t, "section Main; A = 1; B = A;")
	model := BuildSemanticModel(program)
	resolution := Resolve(program)
	inference := InferTypes(program, resolution)

	tests := []struct {
		name string
		in   *AnalysisResult
		check func(*testing.T, *AnalysisResult)
	}{
		{
			name: "nil receiver",
			in: nil,
			check: func(t *testing.T, got *AnalysisResult) {
				if got != nil { t.Fatalf("snapshot = %#v, want nil", got) }
			},
		},
		{
			name: "empty result",
			in: &AnalysisResult{},
			check: func(t *testing.T, got *AnalysisResult) {
				if got == nil || got.Model != nil || got.Resolution != nil || got.Inference != nil || got.Dependencies != nil {
					t.Fatalf("empty snapshot = %#v", got)
				}
			},
		},
		{
			name: "model only",
			in: &AnalysisResult{Model: model},
			check: func(t *testing.T, got *AnalysisResult) {
				if got.Model == nil || got.Model == model || got.Resolution != nil || got.Inference != nil {
					t.Fatalf("model-only snapshot = %#v", got)
				}
				if got.Model.Program != program { t.Fatal("model snapshot changed AST identity") }
			},
		},
		{
			name: "resolution only",
			in: &AnalysisResult{Resolution: resolution},
			check: func(t *testing.T, got *AnalysisResult) {
				if got.Resolution == nil || got.Resolution == resolution || got.Model == nil {
					t.Fatalf("resolution-only snapshot = %#v", got)
				}
				if got.Model != got.Resolution.Model { t.Fatal("model and resolution snapshots must share one model") }
			},
		},
		{
			name: "complete semantic result",
			in: &AnalysisResult{Model: model, Resolution: resolution, Inference: inference},
			check: func(t *testing.T, got *AnalysisResult) {
				if got.Model == model || got.Resolution == resolution || got.Inference == inference {
					t.Fatal("complete snapshot retained a mutable source pass")
				}
				if got.Model != got.Resolution.Model { t.Fatal("model and resolution snapshots must share one model") }
				if got.Model.Program != program { t.Fatal("complete snapshot changed canonical AST identity") }
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if test.in == nil {
				test.check(t, test.in.Snapshot())
				return
			}
			test.check(t, test.in.Snapshot())
		})
	}
}

func TestAnalyzeProgramWithDependenciesUsesExplicitOptionalPass(t *testing.T) {
	program := parseProgramForResolution(t, "section Provider; shared Base = 40; section Consumer; Result = let local = Provider!Base, f = (x) => local + x in f(2);")

	plain := AnalyzeProgram(program, nil)
	if plain.Dependencies != nil {
		t.Fatal("AnalyzeProgram should not construct the optional dependency graph")
	}

	withDependencies := AnalyzeProgramWithDependencies(program, nil)
	if withDependencies == nil || withDependencies.Dependencies == nil {
		t.Fatal("dependency-enabled analysis did not return a graph")
	}
	if err := withDependencies.Dependencies.Validate(); err != nil {
		t.Fatalf("dependency graph is invalid: %v", err)
	}
	if withDependencies.Model != withDependencies.Resolution.Model {
		t.Fatal("analysis passes do not share the canonical semantic model")
	}

	var resultMember *ast.SectionMember
	for _, section := range program.Sections {
		if section == nil { continue }
		for _, member := range section.Members {
			if member != nil && member.Name != nil && member.Name.Name == "Result" {
				resultMember = member
			}
		}
	}
	if resultMember == nil { t.Fatal("Result declaration not found") }
	node := withDependencies.Dependencies.Nodes[resultMember]
	if node == nil || len(node.Dependencies) != 1 || node.Dependencies[0].Name.Name != "Base" {
		t.Fatalf("Result dependencies = %#v; want Provider!Base", node)
	}

	snapshot := withDependencies.Snapshot()
	if snapshot.Dependencies == nil || snapshot.Dependencies == withDependencies.Dependencies {
		t.Fatal("analysis snapshot did not detach the optional dependency graph")
	}
	if snapshot.Dependencies.SnapshotVersion() != withDependencies.Dependencies.SnapshotVersion() {
		t.Fatal("dependency graph snapshot did not preserve logical version")
	}
	if snapshot.Model != snapshot.Resolution.Model {
		t.Fatal("snapshot broke cross-pass model identity")
	}
	if snapshot.Dependencies.Nodes[resultMember] == nil {
		t.Fatal("dependency snapshot changed canonical AST member identity")
	}

	delete(snapshot.Dependencies.Nodes, resultMember)
	if withDependencies.Dependencies.Nodes[resultMember] == nil {
		t.Fatal("mutating dependency snapshot changed source graph")
	}
}

func TestAnalyzeProgramWithDependenciesPreservesDuplicateAndBuiltinDiagnostics(t *testing.T) {
	program := parseProgramForResolution(t, "section Main; Value = 1; Value = 2; Result = HostFunction(Value);")
	signature := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "value", Type: primitive("number")}},
		Return: typePointer(primitive("text")),
	}
	registry, err := NewBuiltinRegistry("snapshot-matrix-v1", []BuiltinDescriptor{{Name: "HostFunction", Signature: &signature}})
	if err != nil { t.Fatal(err) }

	result := AnalyzeProgramWithDependencies(program, registry)
	if result == nil || result.Dependencies == nil { t.Fatal("missing analysis result or dependency graph") }
	if len(result.Model.Diagnostics) == 0 { t.Fatal("duplicate declaration diagnostic was not preserved") }
	var builtinBound bool
	for _, binding := range result.Resolution.NodeBindings {
		if binding != nil && binding.Symbol != nil && binding.Symbol.Kind == SymbolBuiltin && binding.Symbol.Name == "HostFunction" {
			builtinBound = true
		}
	}
	if !builtinBound { t.Fatal("registered builtin binding was not preserved") }

	snapshot := result.Snapshot()
	if len(snapshot.Diagnostics) != len(result.Diagnostics) {
		t.Fatalf("snapshot diagnostics = %d; want %d", len(snapshot.Diagnostics), len(result.Diagnostics))
	}
	if err := snapshot.Dependencies.Validate(); err != nil {
		t.Fatalf("snapshot dependency graph is invalid: %v", err)
	}
}
