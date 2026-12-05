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


func TestDuplicateDeclarationDiagnosticIncludesFirstLocation(t *testing.T) {
	program := parseProgramForResolution(t, "section A; X = 1; section A;")
	diagnostics := Analyze(program)
	if len(diagnostics) != 1 { t.Fatalf("diagnostics = %#v; want one", diagnostics) }
	diagnostic := diagnostics[0]
	if diagnostic.SectionName != "A" || len(diagnostic.Related) != 1 {
		t.Fatalf("diagnostic context = %#v; want section A and first declaration", diagnostic)
	}
	if diagnostic.Related[0].Span.Start.Offset >= diagnostic.Span.Start.Offset {
		t.Fatalf("related declaration should precede duplicate: %#v", diagnostic.Related[0])
	}
}

func TestUnknownMemberDiagnosticIncludesSectionDeclaration(t *testing.T) {
	program := parseProgramForResolution(t, "section A; X = 1; section B; Y = A!Missing;")
	diagnostics := Analyze(program)
	var found *Diagnostic
	for i := range diagnostics {
		if diagnostics[i].Code == DiagnosticUnknownMember {
			found = &diagnostics[i]
			break
		}
	}
	if found == nil { t.Fatal("expected unknown-member diagnostic") }
	if found.SectionName != "A" || found.MemberName != "Missing" || len(found.Related) != 1 {
		t.Fatalf("diagnostic context = %#v", found)
	}
}

func TestResolutionAllDiagnosticsDeduplicatesAnalyzerAndResolver(t *testing.T) {
	program := parseProgramForResolution(t, "section A; shared Value = 1; section B; shared Value = 2; section C; Result = Value;")
	result := Resolve(program)
	all := result.AllDiagnostics()
	ambiguous := 0
	for _, diagnostic := range all {
		if diagnostic.Code == DiagnosticAmbiguousSharedMember {
			ambiguous++
			if len(diagnostic.Related) != 2 || diagnostic.MemberName != "Value" {
				t.Fatalf("ambiguous diagnostic lacks related declarations: %#v", diagnostic)
			}
		}
	}
	if ambiguous != 1 {
		t.Fatalf("ambiguous diagnostics = %d; want exactly one after merge", ambiguous)
	}
	if got := (*Resolution)(nil).AllDiagnostics(); len(got) != 0 {
		t.Fatalf("nil resolution diagnostics = %#v", got)
	}
}

func TestResolutionAllDiagnosticsDetachesRelatedInformation(t *testing.T) {
	original := Diagnostic{
		Code: DiagnosticDuplicateSection,
		Message: "duplicate section",
		Related: []RelatedInformation{{Message: "first declaration"}},
	}
	resolution := &Resolution{
		Model: &SemanticModel{Diagnostics: []Diagnostic{original}},
		Diagnostics: []Diagnostic{{
			Code: DiagnosticUnknownMember,
			Message: "unknown member",
			Related: []RelatedInformation{{Message: "section declaration"}},
		}},
	}
	first := resolution.AllDiagnostics()
	if len(first) != 2 {
		t.Fatalf("diagnostics = %#v; want model and resolver findings", first)
	}
	first[0].Related[0].Message = "caller mutation"
	first[1].Related[0].Message = "caller mutation"
	second := resolution.AllDiagnostics()
	if second[0].Related[0].Message != "first declaration" {
		t.Fatalf("model diagnostic was mutated through snapshot: %#v", second[0].Related)
	}
	if second[1].Related[0].Message != "section declaration" {
		t.Fatalf("resolver diagnostic was mutated through snapshot: %#v", second[1].Related)
	}
}

func TestInferenceAllDiagnosticsDetachesRelatedInformation(t *testing.T) {
	inference := &TypeInference{Diagnostics: []Diagnostic{{
		Code: DiagnosticTypeMismatch,
		Message: "type mismatch",
		Related: []RelatedInformation{{Message: "inference context"}},
	}}}
	first := inference.AllDiagnostics(nil)
	first[0].Related[0].Message = "caller mutation"
	second := inference.AllDiagnostics(nil)
	if second[0].Related[0].Message != "inference context" {
		t.Fatalf("inference diagnostic was mutated through snapshot: %#v", second[0].Related)
	}
}
