package semantic

import (
	"strings"
	"testing"
)

func TestAnalysisResultValidateChecksAggregateDiagnosticStream(t *testing.T) {
	program := parseProgramForResolution(t, "section Main; A = 1; A = 2;")
	result := AnalyzeProgram(program, nil)
	if len(result.Diagnostics) == 0 {
		t.Fatal("expected duplicate declaration diagnostics")
	}
	if err := result.Validate(); err != nil {
		t.Fatalf("valid diagnostic stream rejected: %v", err)
	}

	snapshot := result.Snapshot()
	if len(snapshot.Diagnostics) == 0 {
		t.Fatal("snapshot lost aggregate diagnostics")
	}
	if len(snapshot.Diagnostics[0].Related) == 0 {
		t.Fatal("expected related declaration information")
	}
	originalRelated := result.Diagnostics[0].Related[0].Message
	snapshot.Diagnostics[0].Related[0].Message = "mutated snapshot diagnostic"
	if result.Diagnostics[0].Related[0].Message != originalRelated {
		t.Fatal("mutating snapshot diagnostic changed source result")
	}

	result.Diagnostics[0].Message = "tampered aggregate"
	if err := result.Validate(); err == nil || !strings.Contains(err.Error(), "diagnostic stream") {
		t.Fatalf("Validate() error = %v; want aggregate diagnostic mismatch", err)
	}
}

func TestAnalysisResultValidatePreservesDistinctDiagnosticLocations(t *testing.T) {
	program := parseProgramForResolution(t, "section Main; A = MissingSection!X; B = MissingSection!X;")
	result := AnalyzeProgram(program, nil)
	if len(result.Diagnostics) < 2 {
		t.Fatalf("diagnostics = %d; want separate findings at separate source locations", len(result.Diagnostics))
	}
	if err := result.Validate(); err != nil {
		t.Fatalf("distinct source diagnostics should validate: %v", err)
	}
}
