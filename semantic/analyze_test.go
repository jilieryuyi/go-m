package semantic

import (
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestAnalyzeAcceptsUniqueSectionAndMemberNames(t *testing.T) {
	program, parseDiagnostics := parser.Parse(`
section Alpha;
A = 1;
shared B = 2;
section Beta;
A = 3;
`)
	if len(parseDiagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", parseDiagnostics)
	}
	if diagnostics := Analyze(program); len(diagnostics) != 0 {
		t.Fatalf("semantic diagnostics = %v, want none", diagnostics)
	}
}

func TestAnalyzeReportsDuplicateSectionNames(t *testing.T) {
	program, parseDiagnostics := parser.Parse(`
section Alpha;
A = 1;
section Alpha;
B = 2;
`)
	if len(parseDiagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", parseDiagnostics)
	}
	diagnostics := Analyze(program)
	if len(diagnostics) != 1 || diagnostics[0].Message != "duplicate section name: Alpha" {
		t.Fatalf("diagnostics = %#v, want duplicate section name", diagnostics)
	}
	if diagnostics[0].Span.Start.Offset == 0 {
		t.Fatalf("diagnostic span = %#v, want duplicate declaration location", diagnostics[0].Span)
	}
}

func TestAnalyzeReportsDuplicateMemberNames(t *testing.T) {
	program, parseDiagnostics := parser.Parse(`
section Alpha;
A = 1;
shared A = 2;
`)
	if len(parseDiagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", parseDiagnostics)
	}
	diagnostics := Analyze(program)
	if len(diagnostics) != 1 || diagnostics[0].Message != "duplicate section member name: A" {
		t.Fatalf("diagnostics = %#v, want duplicate member name", diagnostics)
	}
}

func TestAnalyzeIsCaseSensitive(t *testing.T) {
	program, parseDiagnostics := parser.Parse(`
section Alpha;
A = 1;
a = 2;
`)
	if len(parseDiagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", parseDiagnostics)
	}
	if diagnostics := Analyze(program); len(diagnostics) != 0 {
		t.Fatalf("semantic diagnostics = %v, M identifiers are case-sensitive", diagnostics)
	}
}

func TestAnalyzeNilProgram(t *testing.T) {
	if diagnostics := Analyze(nil); len(diagnostics) != 0 {
		t.Fatalf("diagnostics = %v, want none", diagnostics)
	}
}
