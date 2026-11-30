package semantic

import (
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestAnalyzeDiagnosticsHaveStableCodesAndSeverity(t *testing.T) {
	program, parseDiagnostics := parser.Parse("section A; X = 1; section A; Y = 2;")
	if len(parseDiagnostics) != 0 { t.Fatalf("parse diagnostics = %v", parseDiagnostics) }
	diagnostics := Analyze(program)
	if len(diagnostics) != 1 { t.Fatalf("diagnostics = %#v; want one", diagnostics) }
	if diagnostics[0].Code != DiagnosticDuplicateSection {
		t.Fatalf("diagnostic code = %q; want %q", diagnostics[0].Code, DiagnosticDuplicateSection)
	}
	if diagnostics[0].Severity != SeverityError {
		t.Fatalf("diagnostic severity = %v; want error", diagnostics[0].Severity)
	}
}

func TestResolveAmbiguityDiagnosticHasStableCode(t *testing.T) {
	program := parseProgramForResolution(t, "section A; shared Value = 1; section B; shared Value = 2; section C; Result = Value;")
	result := Resolve(program)
	if len(result.Diagnostics) != 1 { t.Fatalf("diagnostics = %#v; want one", result.Diagnostics) }
	if result.Diagnostics[0].Code != DiagnosticAmbiguousSharedMember {
		t.Fatalf("diagnostic code = %q; want %q", result.Diagnostics[0].Code, DiagnosticAmbiguousSharedMember)
	}
	if result.Diagnostics[0].Severity != SeverityError {
		t.Fatalf("diagnostic severity = %v; want error", result.Diagnostics[0].Severity)
	}
}
