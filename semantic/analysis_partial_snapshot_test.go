package semantic

import (
	"testing"

	"github.com/jilieryuyi/go-m/ast"
)

func TestAnalysisResultSnapshotSupportsIndependentPartialPasses(t *testing.T) {
	program := parseProgramForResolution(t, "section Main; A = 1; B = A;")
	resolution := Resolve(program)
	inference := InferTypes(program, nil)
	graph := BuildDependencyGraph(program, resolution)
	var nilIdentifier *ast.Identifier

	cases := []struct {
		name string
		result *AnalysisResult
		valid bool
	}{
		{name: "empty", result: &AnalysisResult{}, valid: true},
		{name: "model only", result: &AnalysisResult{Model: BuildSemanticModel(program)}, valid: true},
		{name: "resolution only", result: &AnalysisResult{Resolution: resolution}, valid: true},
		{name: "inference only", result: &AnalysisResult{Inference: inference}, valid: true},
		{name: "dependency graph only", result: &AnalysisResult{Dependencies: graph}, valid: true},
		{name: "diagnostics only", result: &AnalysisResult{Diagnostics: []Diagnostic{{Message: "external diagnostic"}}}, valid: true},
		{name: "inference with typed nil key", result: &AnalysisResult{Inference: &TypeInference{Types: map[ast.Expr]Type{nilIdentifier: UnknownType()}}}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			snapshot := test.result.Snapshot()
			if snapshot == nil {
				t.Fatal("Snapshot() returned nil")
			}
			if err := snapshot.Validate(); (err == nil) != test.valid {
				t.Fatalf("snapshot Validate() error = %v, valid = %v", err, test.valid)
			}
			if err := test.result.Validate(); (err == nil) != test.valid {
				t.Fatalf("source Validate() error = %v, valid = %v", err, test.valid)
			}
			if second := snapshot.Snapshot(); second == nil {
				t.Fatal("second-generation Snapshot() returned nil")
			} else if err := second.Validate(); (err == nil) != test.valid {
				t.Fatalf("second-generation snapshot Validate() error = %v, valid = %v", err, test.valid)
			}
		})
	}
	if got := (*AnalysisResult)(nil).Snapshot(); got != nil {
		t.Fatalf("nil receiver Snapshot() = %#v, want nil", got)
	}
}
