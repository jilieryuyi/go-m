package semantic

import (
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestSemanticAnalysisLifecycleParseAnalyzeValidateSnapshot(t *testing.T) {
	source := "section Source; shared Base = 40; section Report; Value = let increment = (x) => x + 2 in Source!Base + increment(1);"
	program, parseDiagnostics := parser.Parse(source)
	if len(parseDiagnostics) != 0 {
		t.Fatalf("Parse() diagnostics = %v", parseDiagnostics)
	}

	result, err := AnalyzeProgramWithOptions(program, AnalysisOptions{
		IncludeDependencies: true,
		Validate: true,
	})
	if err != nil {
		t.Fatalf("analysis pipeline failed: %v", err)
	}
	if result == nil || result.Model == nil || result.Resolution == nil ||
		result.Inference == nil || result.Dependencies == nil {
		t.Fatal("analysis lifecycle omitted a requested pass")
	}

	retained := result.Snapshot()
	if err := retained.Validate(); err != nil {
		t.Fatalf("retained snapshot failed validation: %v", err)
	}
	if retained.Model != retained.Resolution.Model {
		t.Fatal("retained model and resolution do not share snapshot identity")
	}
	if retained.Dependencies == result.Dependencies {
		t.Fatal("retained dependency graph aliases the original")
	}

	if len(retained.Diagnostics) != 0 {
		retained.Diagnostics[0].Message = "consumer mutation"
		if len(result.Diagnostics) == 0 || result.Diagnostics[0].Message == "consumer mutation" {
			t.Fatal("consumer mutation leaked into original diagnostics")
		}
	}
	if err := result.Validate(); err != nil {
		t.Fatalf("original result changed after snapshot consumption: %v", err)
	}
}
