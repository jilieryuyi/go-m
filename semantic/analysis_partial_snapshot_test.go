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
	}{
		{name: "empty", result: &AnalysisResult{}},
		{name: "model only", result: &AnalysisResult{Model: BuildSemanticModel(program)}},
		{name: "resolution only", result: &AnalysisResult{Resolution: resolution}},
		{name: "inference only", result: &AnalysisResult{Inference: inference}},
		{name: "dependency graph only", result: &AnalysisResult{Dependencies: graph}},
		{name: "diagnostics only", result: &AnalysisResult{Diagnostics: []Diagnostic{{Message: "external diagnostic"}}}},
		{name: "inference with typed nil key", result: &AnalysisResult{Inference: &TypeInference{Types: map[ast.Expr]Type{nilIdentifier: UnknownType()}}}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			snapshot := test.result.Snapshot()
			if snapshot == nil {
				t.Fatal("Snapshot() returned nil")
			}
			if err := snapshot.Validate(); err != nil {
				t.Fatalf("snapshot Validate() error = %v", err)
			}
			if err := test.result.Validate(); err != nil {
				t.Fatalf("source Validate() error = %v", err)
			}
			if second := snapshot.Snapshot(); second == nil {
				t.Fatal("second-generation Snapshot() returned nil")
			} else if err := second.Validate(); err != nil {
				t.Fatalf("second-generation snapshot Validate() error = %v", err)
			}
		})
	}
	if got := (*AnalysisResult)(nil).Snapshot(); got != nil {
		t.Fatalf("nil receiver Snapshot() = %#v, want nil", got)
	}
}
