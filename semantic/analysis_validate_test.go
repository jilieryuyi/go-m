package semantic

import (
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/ast"
)

func TestAnalysisResultValidateAcceptsPartialAndCompleteResults(t *testing.T) {
	program := parseProgramForResolution(t, "section Main; A = 1; B = A;")
	resolution := Resolve(program)
	cases := []struct {
		name string
		result *AnalysisResult
	}{
		{name: "empty", result: &AnalysisResult{}},
		{name: "model only", result: &AnalysisResult{Model: BuildSemanticModel(program)}},
		{name: "resolution only", result: &AnalysisResult{Resolution: resolution}},
		{name: "complete", result: AnalyzeProgramWithDependencies(program, nil)},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if err := test.result.Validate(); err != nil {
				t.Fatalf("Validate() error = %v", err)
			}
			if err := test.result.Snapshot().Validate(); err != nil {
				t.Fatalf("snapshot Validate() error = %v", err)
			}
		})
	}
	if err := (*AnalysisResult)(nil).Validate(); err == nil {
		t.Fatal("nil analysis result must be rejected")
	}
}

func TestAnalysisResultValidateRejectsCrossPassIdentityMismatch(t *testing.T) {
	program := parseProgramForResolution(t, "section Main; A = 1; B = A;")
	result := AnalyzeProgram(program, nil)
	result.Model = result.Model.Snapshot()
	if err := result.Validate(); err == nil || !strings.Contains(err.Error(), "different snapshots") {
		t.Fatalf("Validate() error = %v; want model/resolution snapshot mismatch", err)
	}
}

func TestAnalysisResultValidateRejectsBindingScopeMismatch(t *testing.T) {
	program := parseProgramForResolution(t, "section Main; A = 1; B = A;")
	result := AnalyzeProgram(program, nil)
	var target *Binding
	for _, binding := range result.Resolution.NodeBindings {
		if binding != nil && binding.Symbol != nil && binding.Scope != nil {
			target = binding
			break
		}
	}
	if target == nil { t.Fatal("test program produced no node binding") }
	original := target.Symbol
	target.Symbol = &Symbol{Name: "not-in-scope", Kind: SymbolBuiltin}
	if err := result.Validate(); err == nil || !strings.Contains(err.Error(), "lexical scope") {
		t.Fatalf("Validate() error = %v; want lexical scope mismatch", err)
	}
	target.Symbol = original
	if err := result.Validate(); err != nil {
		t.Fatalf("restored result should validate: %v", err)
	}
}

func TestAnalysisResultValidateRejectsTypedNilInferenceKeyAndInvalidGraph(t *testing.T) {
	program := parseProgramForResolution(t, "section Main; A = 1;")
	result := AnalyzeProgramWithDependencies(program, nil)

	var nilIdentifier *ast.Identifier
	result.Inference.Types[nilIdentifier] = Type{Kind: TypeAny}
	if err := result.Validate(); err == nil || !strings.Contains(err.Error(), "typed-nil") {
		t.Fatalf("Validate() error = %v; want typed-nil inference key", err)
	}
	delete(result.Inference.Types, nilIdentifier)

	for member := range result.Dependencies.Nodes {
		result.Dependencies.Nodes[member] = nil
		break
	}
	if err := result.Validate(); err == nil || !strings.Contains(err.Error(), "dependency graph") {
		t.Fatalf("Validate() error = %v; want invalid dependency graph", err)
	}
}
