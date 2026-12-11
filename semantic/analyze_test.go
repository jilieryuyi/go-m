package semantic

import (
	"testing"

	"github.com/jilieryuyi/go-m/ast"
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

func TestAnalyzeResolvesForwardSectionMemberReferences(t *testing.T) {
	program, parseDiagnostics := parser.Parse(`
section Consumer;
Value = Provider!Answer;
section Provider;
shared Answer = 42;
`)
	if len(parseDiagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", parseDiagnostics)
	}
	if diagnostics := Analyze(program); len(diagnostics) != 0 {
		t.Fatalf("semantic diagnostics = %v, forward section reference should resolve", diagnostics)
	}
}

func TestAnalyzeReportsUnknownSectionReference(t *testing.T) {
	program, parseDiagnostics := parser.Parse(`
section Consumer;
Value = Missing!Answer;
`)
	if len(parseDiagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", parseDiagnostics)
	}
	diagnostics := Analyze(program)
	if len(diagnostics) != 1 || diagnostics[0].Message != "unknown section in section access: Missing" {
		t.Fatalf("diagnostics = %#v, want unknown section diagnostic", diagnostics)
	}
}

func TestAnalyzeReportsUnknownMemberReference(t *testing.T) {
	program, parseDiagnostics := parser.Parse(`
section Provider;
Known = 1;
section Consumer;
Value = Provider!Missing;
`)
	if len(parseDiagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", parseDiagnostics)
	}
	diagnostics := Analyze(program)
	if len(diagnostics) != 1 || diagnostics[0].Message != "unknown member in section access: Provider!Missing" {
		t.Fatalf("diagnostics = %#v, want unknown member diagnostic", diagnostics)
	}
}

func TestAnalyzeFindsSectionReferencesInNestedExpressions(t *testing.T) {
	program, parseDiagnostics := parser.Parse(`
section Provider;
Known = 1;
section Consumer;
Value = if true then [Nested = Provider!Missing] else (each Provider!Known);
`)
	if len(parseDiagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", parseDiagnostics)
	}
	diagnostics := Analyze(program)
	if len(diagnostics) != 1 || diagnostics[0].Message != "unknown member in section access: Provider!Missing" {
		t.Fatalf("diagnostics = %#v, want nested unknown member diagnostic", diagnostics)
	}
}


func TestAnalyzeReportsAmbiguousSharedMemberOnlyWhenReferenced(t *testing.T) {
	program, parseDiagnostics := parser.Parse(`
section First;
shared Value = 1;
section Second;
shared Value = 2;
section Consumer;
Result = Value;
`)
	if len(parseDiagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", parseDiagnostics)
	}
	diagnostics := Analyze(program)
	if len(diagnostics) != 1 || diagnostics[0].Message != "ambiguous shared member reference: Value" {
		t.Fatalf("diagnostics = %#v, want one ambiguous shared member diagnostic", diagnostics)
	}
	if diagnostics[0].Span.Start.Offset == 0 {
		t.Fatalf("diagnostic span = %#v, want reference location", diagnostics[0].Span)
	}
}

func TestAnalyzeAllowsDuplicateSharedNamesWhenNotReferenced(t *testing.T) {
	program, parseDiagnostics := parser.Parse(`
section First;
shared Value = 1;
section Second;
shared Value = 2;
`)
	if len(parseDiagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", parseDiagnostics)
	}
	if diagnostics := Analyze(program); len(diagnostics) != 0 {
		t.Fatalf("diagnostics = %v, duplicate shared definitions are only ambiguous when accessed", diagnostics)
	}
}

func TestAnalyzeLocalSectionMemberShadowsAmbiguousSharedName(t *testing.T) {
	program, parseDiagnostics := parser.Parse(`
section First;
shared Value = 1;
section Second;
shared Value = 2;
section Consumer;
Value = 3;
Result = Value;
`)
	if len(parseDiagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", parseDiagnostics)
	}
	if diagnostics := Analyze(program); len(diagnostics) != 0 {
		t.Fatalf("diagnostics = %v, local member should shadow shared members", diagnostics)
	}
}

func TestAnalyzeLexicalBindingsShadowAmbiguousSharedNames(t *testing.T) {
	program, parseDiagnostics := parser.Parse(`
section First;
shared Value = 1;
section Second;
shared Value = 2;
section Consumer;
Local = let Value = 3 in Value;
Function = (Value) => Value;
`)
	if len(parseDiagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", parseDiagnostics)
	}
	if diagnostics := Analyze(program); len(diagnostics) != 0 {
		t.Fatalf("diagnostics = %v, let bindings and parameters should shadow shared members", diagnostics)
	}
}

func TestSemanticVisitorsIgnoreTypedNilASTNodes(t *testing.T) {
	var expression *ast.Identifier
	var sectionAccess *ast.SectionAccessExpr
	var typeFromExpression *ast.TypeFromExpression
	var nullableType *ast.NullableType
	var listType *ast.ListType
	var recordType *ast.RecordType
	var functionType *ast.FunctionType
	var tableType *ast.TableType

	visitExpr(expression, func(*ast.SectionAccessExpr) { t.Fatal("visited typed-nil expression") })
	visitExpr(sectionAccess, func(*ast.SectionAccessExpr) { t.Fatal("visited typed-nil section access") })
	visitBareIdentifiers(expression, nil, func(*ast.Identifier) { t.Fatal("visited typed-nil identifier") })

	visitType(typeFromExpression, func(*ast.SectionAccessExpr) { t.Fatal("visited typed-nil type-from-expression") })
	visitType(nullableType, func(*ast.SectionAccessExpr) { t.Fatal("visited typed-nil nullable type") })
	visitType(listType, func(*ast.SectionAccessExpr) { t.Fatal("visited typed-nil list type") })
	visitType(recordType, func(*ast.SectionAccessExpr) { t.Fatal("visited typed-nil record type") })
	visitType(functionType, func(*ast.SectionAccessExpr) { t.Fatal("visited typed-nil function type") })
	visitType(tableType, func(*ast.SectionAccessExpr) { t.Fatal("visited typed-nil table type") })
}
func TestAnalyzeProgramIntegratesModelResolutionAndInference(t *testing.T) {
	program, parseDiagnostics := parser.Parse(`
section Main;
shared Source = 42;
shared Result = if Source then "yes" else "no";
`)
	if len(parseDiagnostics) != 0 {
		t.Fatalf("parse diagnostics = %v", parseDiagnostics)
	}

	result := AnalyzeProgram(program, nil)
	if result == nil || result.Model == nil || result.Resolution == nil || result.Inference == nil {
		t.Fatalf("analysis result is incomplete: %#v", result)
	}
	if result.Model != result.Resolution.Model {
		t.Fatal("analysis result model and resolution model differ")
	}
	if len(result.Diagnostics) == 0 {
		t.Fatal("expected inference to report non-logical if condition")
	}
	found := false
	for _, diagnostic := range result.Diagnostics {
		if diagnostic.Code == DiagnosticTypeMismatch && diagnostic.Message == "if condition must have type logical, got number" {
			found = true
		}
	}
	if !found {
		t.Fatalf("unified diagnostics omitted type inference finding: %#v", result.Diagnostics)
	}
}

func TestAnalyzeProgramNilInputReturnsUsableEmptyResult(t *testing.T) {
	result := AnalyzeProgram(nil, nil)
	if result == nil || result.Model == nil || result.Resolution == nil || result.Inference == nil {
		t.Fatalf("nil input result is incomplete: %#v", result)
	}
	if len(result.Diagnostics) != 0 {
		t.Fatalf("nil input diagnostics = %#v", result.Diagnostics)
	}
}

func TestAnalysisResultSnapshotPreservesCrossPassIdentity(t *testing.T) {
	program := parseProgramForResolution(t, "section Main; shared Answer = 42; Result = Answer;")
	original := AnalyzeProgram(program, nil)
	snapshot := original.Snapshot()
	if snapshot == original || snapshot.Model == original.Model { t.Fatal("analysis snapshot reused source result") }
	if snapshot.Model != snapshot.Resolution.Model { t.Fatal("model and resolution do not share one snapshot model") }
	if snapshot.Model.Program != program || snapshot.Resolution.Model.Program != program {
		t.Fatal("snapshot changed canonical AST program identity")
	}
	for _, symbol := range snapshot.Model.OrderedShared {
		if symbol == nil { continue }
		if snapshot.Resolution.DeclarationSymbols[symbol.Declaration] != symbol {
			t.Fatalf("shared symbol %q lost cross-pass identity", symbol.Name)
		}
	}
	for _, binding := range snapshot.Resolution.NodeBindings {
		if binding == nil || binding.Symbol == nil { continue }
		if binding.Scope != nil && func() bool { symbol, ok := binding.Scope.Lookup(binding.Symbol.Name); return !ok || symbol != binding.Symbol }() {
			t.Fatalf("binding %q does not reference the cloned scope symbol", binding.Symbol.Name)
		}
	}
	if len(snapshot.Diagnostics) > 0 {
		snapshot.Diagnostics[0].Message = "changed"
		if original.Diagnostics[0].Message == "changed" { t.Fatal("diagnostics alias source") }
	}
}
