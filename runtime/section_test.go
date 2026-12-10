package runtime

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/parser"
)

func evaluateProgramSource(t *testing.T, source string) (Value, error) {
	t.Helper()
	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 {
		t.Fatalf("parse program: %v", diagnostics)
	}
	return NewEvaluator().EvaluateProgram(program, NewEnvironment(nil))
}

func TestSectionRuntimeExportsSharedMembersLazily(t *testing.T) {
	value, err := evaluateProgramSource(t, `section Sales;
		shared Total = Taxed + 10;
		Taxed = Base * 2;
		Base = 15;
		Unused = Missing;
	`)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok, err := value.FieldWithContext("Total", NewEvaluationContext()); err != nil || !ok || got.String() != "40" {
		t.Fatalf("Total = %v, %v, %v", got, ok, err)
	}
	if _, ok, _ := value.FieldWithContext("Taxed", NewEvaluationContext()); ok {
		t.Fatal("private member was exported")
	}
	if _, ok, _ := value.FieldWithContext("Unused", NewEvaluationContext()); ok {
		t.Fatal("unshared unused member was exported")
	}
}

func TestSectionRuntimeSupportsForwardReferencesAndDetectsCycles(t *testing.T) {
	value, err := evaluateProgramSource(t, `section Demo;
		shared Result = Later + 1;
		Later = 8;
	`)
	if err != nil {
		t.Fatal(err)
	}
	got, ok, err := value.FieldWithContext("Result", NewEvaluationContext())
	if err != nil || !ok || got.String() != "9" {
		t.Fatalf("forward reference result = %v, %v, %v", got, ok, err)
	}

	value, err = evaluateProgramSource(t, `section Cycle;
		shared A = B;
		B = A;
	`)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = value.FieldWithContext("A", NewEvaluationContext())
	if !errors.Is(err, ErrCyclicThunk) {
		t.Fatalf("cycle error = %v, want ErrCyclicThunk", err)
	}
}

func TestSectionRuntimeMultipleSectionsAndDuplicateMembers(t *testing.T) {
	value, err := evaluateProgramSource(t, `section First;
		shared Value = 1;
		section Second;
		shared Value = 2;
	`)
	if err != nil {
		t.Fatal(err)
	}
	first, ok := value.Field("First")
	if !ok { t.Fatal("missing First section") }
	second, ok := value.Field("Second")
	if !ok { t.Fatal("missing Second section") }
	if got, ok, _ := first.FieldWithContext("Value", NewEvaluationContext()); !ok || got.String() != "1" {
		t.Fatalf("First.Value = %v", got)
	}
	if got, ok, _ := second.FieldWithContext("Value", NewEvaluationContext()); !ok || got.String() != "2" {
		t.Fatalf("Second.Value = %v", got)
	}

	program, diagnostics := parser.Parse(`section Bad; shared A = 1; A = 2;`)
	if len(diagnostics) != 0 { t.Fatal(diagnostics) }
	if _, err := NewEvaluator().EvaluateProgram(program, NewEnvironment(nil)); err == nil {
		t.Fatal("expected duplicate member error")
	}
}

func TestSectionRuntimeCrossSectionAccess(t *testing.T) {
	value, err := evaluateProgramSource(t, `section First;
		shared Answer = Second!Value + 2;
		section Second;
		shared Value = 40;
	`)
	if err != nil { t.Fatal(err) }
	first, ok := value.Field("First")
	if !ok { t.Fatal("missing First") }
	got, found, err := first.FieldWithContext("Answer", NewEvaluationContext())
	if err != nil || !found || got.String() != "42" {
		t.Fatalf("cross-section member = %v, %v, %v", got, found, err)
	}
}


func TestSectionRuntimeDetectsCrossSectionCycles(t *testing.T) {
	value, err := evaluateProgramSource(t, `section First;
		shared Value = Second!Value;
		section Second;
		shared Value = First!Value;
	`)
	if err != nil {
		t.Fatalf("initializing mutually dependent sections should remain lazy: %v", err)
	}
	first, ok := value.Field("First")
	if !ok {
		t.Fatal("missing First section")
	}
	_, found, err := first.FieldWithContext("Value", NewEvaluationContext())
	if !found {
		t.Fatal("First.Value was not exported")
	}
	if !errors.Is(err, ErrCyclicThunk) {
		t.Fatalf("cross-section cycle error = %v, want ErrCyclicThunk", err)
	}
}

func TestSectionRuntimeForwardReferenceAcrossThreeSections(t *testing.T) {
	value, err := evaluateProgramSource(t, `section Alpha;
		shared Result = Beta!Intermediate + 1;
		section Beta;
		shared Intermediate = Gamma!Base * 2;
		section Gamma;
		shared Base = 20;
	`)
	if err != nil {
		t.Fatalf("initializing forward-referencing sections: %v", err)
	}
	alpha, ok := value.Field("Alpha")
	if !ok {
		t.Fatal("missing Alpha section")
	}
	got, found, err := alpha.FieldWithContext("Result", NewEvaluationContext())
	if err != nil || !found || got.String() != "41" {
		t.Fatalf("Alpha.Result = %v, %v, %v; want 41, true, nil", got, found, err)
	}
}

func TestSectionRuntimeRejectsDuplicateSectionNames(t *testing.T) {
	program, diagnostics := parser.Parse(`section Repeated; shared A = 1; section Repeated; shared B = 2;`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse duplicate sections: %v", diagnostics)
	}
	if _, err := NewEvaluator().EvaluateProgram(program, NewEnvironment(nil)); err == nil {
		t.Fatal("expected duplicate section name to be rejected")
	}
}


func TestSectionRuntimePropagatesAndMemoizesNestedSectionFailure(t *testing.T) {
	value, err := evaluateProgramSource(t, `section Alpha;
		shared Result = Beta!Intermediate;
		section Beta;
		shared Intermediate = Gamma!Missing;
		section Gamma;
		shared Present = 42;
	`)
	if err != nil {
		t.Fatalf("lazy section initialization: %v", err)
	}
	alpha, ok := value.Field("Alpha")
	if !ok {
		t.Fatal("missing Alpha section")
	}
	_, found, firstErr := alpha.FieldWithContext("Result", NewEvaluationContext())
	if !found || !errors.Is(firstErr, ErrUnknownBinding) {
		t.Fatalf("first nested failure = found %v, err %v; want unknown binding", found, firstErr)
	}
	_, found, secondErr := alpha.FieldWithContext("Result", NewEvaluationContext())
	if !found || secondErr != firstErr {
		t.Fatalf("second nested failure = found %v, err %v; want memoized error identity %v", found, secondErr, firstErr)
	}
}

func TestSectionRuntimeTransientDependencyFailureCanRetryAcrossSections(t *testing.T) {
	program, diagnostics := parser.Parse(`section Alpha;
		shared Result = Beta!Value + 1;
		section Beta;
		shared Value = Gate;
	`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse program: %v", diagnostics)
	}
	var attempts int32
	environment := NewEnvironment(nil)
	gate := NewThunk(func(*EvaluationContext) (Value, error) {
		if atomic.AddInt32(&attempts, 1) == 1 {
			return Value{}, context.Canceled
		}
		return NumberFromInt64(41), nil
	})
	if err := environment.DefineThunk("Gate", gate); err != nil {
		t.Fatal(err)
	}
	value, err := NewEvaluator().EvaluateProgram(program, environment)
	if err != nil {
		t.Fatalf("lazy section initialization: %v", err)
	}
	alpha, ok := value.Field("Alpha")
	if !ok {
		t.Fatal("missing Alpha section")
	}
	_, found, firstErr := alpha.FieldWithContext("Result", NewEvaluationContext())
	if !found || !errors.Is(firstErr, context.Canceled) {
		t.Fatalf("first evaluation = found %v, err %v; want context.Canceled", found, firstErr)
	}
	got, found, retryErr := alpha.FieldWithContext("Result", NewEvaluationContext())
	if retryErr != nil || !found || got.String() != "42" {
		t.Fatalf("retry result = %v, %v, %v; want 42, true, nil", got, found, retryErr)
	}
	if got := atomic.LoadInt32(&attempts); got != 2 {
		t.Fatalf("Gate evaluator attempts = %d, want 2", got)
	}
}


func TestSectionRuntimeNestedRecordListDependencyChain(t *testing.T) {
	value, err := evaluateProgramSource(t, `section Alpha;
		shared Payload = [Rows = {Beta!Value, Beta!Other}];
		section Beta;
		shared Value = 42;
		shared Other = 43;
	`)
	if err != nil {
		t.Fatalf("lazy section initialization: %v", err)
	}
	alpha, ok := value.Field("Alpha")
	if !ok {
		t.Fatal("missing Alpha section")
	}
	context := NewEvaluationContext()
	payload, found, err := alpha.FieldWithContext("Payload", context)
	if err != nil || !found {
		t.Fatalf("Alpha.Payload = %v, %v, %v", payload, found, err)
	}
	rows, found, err := payload.FieldWithContext("Rows", context)
	if err != nil || !found {
		t.Fatalf("Payload.Rows = %v, %v, %v", rows, found, err)
	}
	first, err := rows.ListItem(context, 0)
	if err != nil || first.String() != "42" {
		t.Fatalf("Rows[0] = %v, %v; want 42", first, err)
	}
	second, err := rows.ListItem(context, 1)
	if err != nil || second.String() != "43" {
		t.Fatalf("Rows[1] = %v, %v; want 43", second, err)
	}
}

func TestSectionRuntimeNestedContainerFailureRemainsLazy(t *testing.T) {
	value, err := evaluateProgramSource(t, `section Alpha;
		shared Payload = [Rows = {Beta!Missing}];
		section Beta;
		shared Present = 1;
	`)
	if err != nil {
		t.Fatalf("container construction should remain lazy: %v", err)
	}
	alpha, ok := value.Field("Alpha")
	if !ok {
		t.Fatal("missing Alpha section")
	}
	context := NewEvaluationContext()
	payload, found, err := alpha.FieldWithContext("Payload", context)
	if err != nil || !found {
		t.Fatalf("Alpha.Payload = %v, %v, %v", payload, found, err)
	}
	rows, found, err := payload.FieldWithContext("Rows", context)
	if err != nil || !found {
		t.Fatalf("Payload.Rows = %v, %v, %v", rows, found, err)
	}
	// Building the record and list must not force their element expressions.
	_, err = rows.ListItem(context, 0)
	if !errors.Is(err, ErrUnknownBinding) {
		t.Fatalf("forcing nested missing dependency = %v, want ErrUnknownBinding", err)
	}
}

func TestEvaluateProgramSnapshotsSectionASTBeforeLazyEvaluation(t *testing.T) {
	program, diagnostics := parser.Parse(`section Snapshot; shared Value = 41;`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse program: %v", diagnostics)
	}
	value, err := NewEvaluator().EvaluateProgram(program, NewEnvironment(nil))
	if err != nil {
		t.Fatal(err)
	}

	// The exported record is lazy. Mutating parser-owned AST after evaluation
	// returns must not rewrite the expression retained by its thunk.
	program.Sections[0].Members[0].Value.(*ast.Literal).Value = "99"
	got, found, err := value.FieldWithContext("Value", NewEvaluationContext())
	if err != nil || !found || got.String() != "41" {
		t.Fatalf("snapshot value = %v, %v, %v; want 41", got, found, err)
	}
}

func TestEvaluateSectionSnapshotsDeclarationBeforeLazyEvaluation(t *testing.T) {
	program, diagnostics := parser.Parse(`section Snapshot; shared Value = 7;`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse program: %v", diagnostics)
	}
	section, err := NewEvaluator().EvaluateSection(program.Sections[0], NewEnvironment(nil))
	if err != nil {
		t.Fatal(err)
	}
	program.Sections[0].Members[0].Value.(*ast.Literal).Value = "88"
	got, found, err := section.Exports.FieldWithContext("Value", NewEvaluationContext())
	if err != nil || !found || got.String() != "7" {
		t.Fatalf("direct section snapshot = %v, %v, %v; want 7", got, found, err)
	}
}

func TestEvaluateProgramSnapshotsExpressionASTBeforeLazyListAccess(t *testing.T) {
	program, diagnostics := parser.Parse(`{1, 2}`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse expression: %v", diagnostics)
	}
	value, err := NewEvaluator().EvaluateProgram(program, NewEnvironment(nil))
	if err != nil {
		t.Fatal(err)
	}
	program.Expression.(*ast.ListExpr).Items[0].(*ast.Literal).Value = "99"
	got, err := value.ListItem(NewEvaluationContext(), 0)
	if err != nil || got.String() != "1" {
		t.Fatalf("snapshot list item = %v, %v; want 1", got, err)
	}
}

func TestEvaluateProgramRejectsSyntaxDiagnosticsBeforeExecution(t *testing.T) {
	program, diagnostics := parser.Parse("if true then 42 else")
	if len(diagnostics) == 0 { t.Fatal("expected parser diagnostics") }
	if program == nil || !program.HasSyntaxErrors { t.Fatal("parser did not retain the syntax-error state on Program") }
	_, err := NewEvaluator().EvaluateProgram(program, NewEnvironment(nil))
	if !errors.Is(err, ErrProgramHasSyntaxErrors) { t.Fatalf("EvaluateProgram error = %v, want ErrProgramHasSyntaxErrors", err) }
}

func TestEvaluateProgramRejectsSyntaxDamagedSectionDocument(t *testing.T) {
	program, diagnostics := parser.Parse("section Broken; shared Value = ;")
	if len(diagnostics) == 0 { t.Fatal("expected parser diagnostics for malformed section") }
	if program == nil || !program.HasSyntaxErrors { t.Fatal("parser did not retain section syntax-error state") }
	_, err := NewEvaluator().EvaluateProgram(program, NewEnvironment(nil))
	if !errors.Is(err, ErrProgramHasSyntaxErrors) { t.Fatalf("EvaluateProgram error = %v, want ErrProgramHasSyntaxErrors", err) }
}

func TestSectionRuntimeQualifiedAccessCanReadNonSharedMembers(t *testing.T) {
	program, diagnostics := parser.Parse("section Alpha; shared Result = Beta!Private; section Beta; Private = 41; shared Public = 42;")
	if len(diagnostics) != 0 { t.Fatalf("parse program: %v", diagnostics) }
	value, err := NewEvaluator().EvaluateProgram(program, NewEnvironment(nil))
	if err != nil { t.Fatalf("initialize sections lazily: %v", err) }
	alpha, ok := value.Field("Alpha")
	if !ok { t.Fatal("missing Alpha section") }
	got, found, err := alpha.FieldWithContext("Result", NewEvaluationContext())
	if err != nil || !found || got.String() != "41" {
		t.Fatalf("Alpha.Result = %v, %v, %v; want 41", got, found, err)
	}
}

func TestSectionRuntimeUsesHostBindingsAndShadowsThemWithLocalMembers(t *testing.T) {
	program, diagnostics := parser.Parse("section Local; shared FromHost = HostValue; shared Shadowed = Value; Value = 2;")
	if len(diagnostics) != 0 { t.Fatalf("parse program: %v", diagnostics) }
	environment := NewEnvironment(nil)
	if err := environment.Define("HostValue", NumberFromInt64(40)); err != nil { t.Fatal(err) }
	if err := environment.Define("Value", NumberFromInt64(1)); err != nil { t.Fatal(err) }
	value, err := NewEvaluator().EvaluateProgram(program, environment)
	if err != nil { t.Fatal(err) }
	for name, want := range map[string]string{"FromHost": "40", "Shadowed": "2"} {
		got, found, err := value.FieldWithContext(name, NewEvaluationContext())
		if err != nil || !found || got.String() != want { t.Errorf("%s = %v, %v, %v; want %s", name, got, found, err, want) }
	}
}

func TestEvaluateProgramRejectsMixedExpressionAndSectionShape(t *testing.T) {
	program, diagnostics := parser.Parse("42")
	if len(diagnostics) != 0 { t.Fatalf("parse expression: %v", diagnostics) }
	sections, diagnostics := parser.Parse("section Extra; shared Value = 1;")
	if len(diagnostics) != 0 { t.Fatalf("parse section: %v", diagnostics) }
	program.Sections = sections.Sections
	_, err := NewEvaluator().EvaluateProgram(program, NewEnvironment(nil))
	if !errors.Is(err, ErrInvalidProgramShape) { t.Fatalf("mixed program error = %v, want ErrInvalidProgramShape", err) }
}

func TestEvaluateProgramPreflightsAllSectionDeclarations(t *testing.T) {
	program, diagnostics := parser.Parse("section First; shared Value = 1; section Second; shared A = 1; A = 2;")
	if len(diagnostics) != 0 { t.Fatalf("parse program: %v", diagnostics) }
	environment := NewEnvironment(nil)
	if err := environment.Define("Host", NumberFromInt64(9)); err != nil { t.Fatal(err) }
	before := environment.LocalNames()
	_, err := NewEvaluator().EvaluateProgram(program, environment)
	if !errors.Is(err, ErrInvalidSectionDeclaration) { t.Fatalf("preflight error = %v, want ErrInvalidSectionDeclaration", err) }
	after := environment.LocalNames()
	if strings.Join(before, ",") != strings.Join(after, ",") { t.Fatalf("host environment changed: before %v, after %v", before, after) }
}

func TestEvaluateProgramPreflightRejectsNilLaterSection(t *testing.T) {
	program, diagnostics := parser.Parse("section First; shared Value = 1;")
	if len(diagnostics) != 0 { t.Fatalf("parse program: %v", diagnostics) }
	program.Sections = append(program.Sections, nil)
	_, err := NewEvaluator().EvaluateProgram(program, NewEnvironment(nil))
	if !errors.Is(err, ErrInvalidSectionDeclaration) { t.Fatalf("nil section error = %v, want ErrInvalidSectionDeclaration", err) }
}

func TestEvaluateProgramPreflightRejectsTypedNilMemberExpression(t *testing.T) {
	program, diagnostics := parser.Parse("section TypedNil; shared Value = 1;")
	if len(diagnostics) != 0 { t.Fatalf("parse program: %v", diagnostics) }
	program.Sections[0].Members[0].Value = (*ast.Literal)(nil)
	_, err := NewEvaluator().EvaluateProgram(program, NewEnvironment(nil))
	if !errors.Is(err, ErrInvalidSectionDeclaration) { t.Fatalf("typed nil expression error = %v, want ErrInvalidSectionDeclaration", err) }
}

func TestSectionRuntimeAllowsEmptySection(t *testing.T) {
	value, err := evaluateProgramSource(t, "section Empty;")
	if err != nil { t.Fatalf("evaluate empty section: %v", err) }
	if value.Kind() != KindRecord { t.Fatalf("empty section export kind = %v, want record", value.Kind()) }
	if count, ok := value.RecordFieldCount(); !ok || count != 0 { t.Fatalf("empty section export fields = %d, %v; want 0, true", count, ok) }
}

func TestEvaluateProgramPreflightErrorOrderFollowsSourceOrder(t *testing.T) {
	program, diagnostics := parser.Parse("section Duplicate; shared Value = 1; section Duplicate; shared Other = 2;")
	if len(diagnostics) != 0 { t.Fatalf("parse program: %v", diagnostics) }
	_, err := NewEvaluator().EvaluateProgram(program, NewEnvironment(nil))
	if !errors.Is(err, ErrInvalidSectionDeclaration) { t.Fatalf("preflight error = %v, want ErrInvalidSectionDeclaration", err) }
	want := "duplicate section \"Duplicate\""
	if !strings.Contains(err.Error(), want) { t.Fatalf("preflight error = %v, want %q", err, want) }
}


func TestSectionRuntimeResolvesSharedMembersUnqualifiedAcrossSections(t *testing.T) {
	value, err := evaluateProgramSource(t, `section Producer; shared Answer = 41;
		section Consumer; shared Result = Answer + 1;`)
	if err != nil { t.Fatal(err) }
	consumer, ok := value.Field("Consumer")
	if !ok { t.Fatal("missing Consumer section") }
	got, found, err := consumer.FieldWithContext("Result", NewEvaluationContext())
	if err != nil || !found || got.String() != "42" {
		t.Fatalf("Consumer.Result = %v, %v, %v; want 42", got, found, err)
	}
}

func TestSectionRuntimeLocalMemberShadowsAmbiguousSharedName(t *testing.T) {
	value, err := evaluateProgramSource(t, `section First; shared Value = 1;
		section Second; shared Value = 2;
		section Consumer; shared Local = Value; Value = 3;`)
	if err != nil { t.Fatal(err) }
	consumer, ok := value.Field("Consumer")
	if !ok { t.Fatal("missing Consumer section") }
	got, found, err := consumer.FieldWithContext("Local", NewEvaluationContext())
	if err != nil || !found || got.String() != "3" {
		t.Fatalf("Consumer.Local = %v, %v, %v; want local shadow 3", got, found, err)
	}
}

func TestSectionRuntimeAmbiguousSharedNameFailsOnlyWhenForced(t *testing.T) {
	value, err := evaluateProgramSource(t, `section First; shared Value = 1;
		section Second; shared Value = 2;
		section Consumer; shared Result = Value;`)
	if err != nil { t.Fatalf("lazy initialization should succeed: %v", err) }
	consumer, ok := value.Field("Consumer")
	if !ok { t.Fatal("missing Consumer section") }
	_, found, err := consumer.FieldWithContext("Result", NewEvaluationContext())
	if !found || !errors.Is(err, ErrAmbiguousSharedMember) {
		t.Fatalf("ambiguous shared lookup = found %v, err %v; want ErrAmbiguousSharedMember", found, err)
	}
}

func TestSectionRuntimeIntrinsicsExposeAllSectionsAndOnlySharedGlobals(t *testing.T) {
	value, err := evaluateProgramSource(t, `section Alpha;
		shared Snapshot = #sections;
		shared Globals = #shared;
		Private = 1;
		section Beta;
		shared Public = 2;
		Private = 3;`)
	if err != nil { t.Fatal(err) }
	alphaExports, ok := value.Field("Alpha")
	if !ok { t.Fatal("missing Alpha section") }
	snapshot, found, err := alphaExports.FieldWithContext("Snapshot", NewEvaluationContext())
	if err != nil || !found { t.Fatalf("Alpha.Snapshot = %v, %v, %v", snapshot, found, err) }
	alpha, found, err := snapshot.FieldWithContext("Alpha", NewEvaluationContext())
	if err != nil || !found { t.Fatalf("#sections.Alpha = %v, %v, %v", alpha, found, err) }
	if local, ok, err := alpha.FieldWithContext("Private", NewEvaluationContext()); err != nil || !ok || local.String() != "1" {
		t.Fatalf("#sections.Alpha.Private = %v, %v, %v; want 1", local, ok, err)
	}
	globals, found, err := alphaExports.FieldWithContext("Globals", NewEvaluationContext())
	if err != nil || !found { t.Fatalf("Globals = %v, %v, %v", globals, found, err) }
	if _, ok, err := globals.FieldWithContext("Public", NewEvaluationContext()); err != nil || !ok {
		t.Fatalf("#shared.Public = found %v, err %v; want present", ok, err)
	}
	if _, ok, err := globals.FieldWithContext("Private", NewEvaluationContext()); err != nil || ok {
		t.Fatalf("#shared.Private = found %v, err %v; want absent", ok, err)
	}
}


func TestSectionRuntimeSharedRecordIncludesHostBindingsLazily(t *testing.T) {
	var attempts int32
	environment := NewEnvironment(nil)
	hostThunk := NewThunk(func(*EvaluationContext) (Value, error) {
		atomic.AddInt32(&attempts, 1)
		return NumberFromInt64(9), nil
	})
	if err := environment.DefineThunk("HostValue", hostThunk); err != nil { t.Fatal(err) }
	program, diagnostics := parser.Parse(`section Host;
		shared Globals = #shared;`)
	if len(diagnostics) != 0 { t.Fatal(diagnostics) }
	value, err := NewEvaluator().EvaluateProgram(program, environment)
	if err != nil { t.Fatal(err) }
	if got := atomic.LoadInt32(&attempts); got != 0 {
		t.Fatalf("#shared forced host binding during construction: %d calls", got)
	}
	globals, found, err := value.FieldWithContext("Globals", NewEvaluationContext())
	if err != nil || !found { t.Fatalf("Globals = %v, %v, %v", globals, found, err) }
	got, found, err := globals.FieldWithContext("HostValue", NewEvaluationContext())
	if err != nil || !found || got.String() != "9" {
		t.Fatalf("#shared.HostValue = %v, %v, %v; want 9", got, found, err)
	}
	if got := atomic.LoadInt32(&attempts); got != 1 {
		t.Fatalf("host binding evaluation count = %d, want 1", got)
	}
}

func TestSectionRuntimeHostAndSharedNameCollisionIsLazyAmbiguity(t *testing.T) {
	environment := NewEnvironment(nil)
	if err := environment.Define("Value", NumberFromInt64(10)); err != nil { t.Fatal(err) }
	program, diagnostics := parser.Parse(`section Producer; shared Value = 1;
		section Consumer; shared Result = Value;`)
	if len(diagnostics) != 0 { t.Fatal(diagnostics) }
	value, err := NewEvaluator().EvaluateProgram(program, environment)
	if err != nil { t.Fatalf("global collision should remain lazy: %v", err) }
	consumer, ok := value.Field("Consumer")
	if !ok { t.Fatal("missing Consumer section") }
	_, found, err := consumer.FieldWithContext("Result", NewEvaluationContext())
	if !found || !errors.Is(err, ErrAmbiguousGlobalBinding) {
		t.Fatalf("host/shared collision = found %v, err %v; want ErrAmbiguousGlobalBinding", found, err)
	}
}


func TestSectionRuntimeSectionNamespaceDoesNotCollideWithHostGlobal(t *testing.T) {
	environment := NewEnvironment(nil)
	if err := environment.Define("Target", NumberFromInt64(99)); err != nil { t.Fatal(err) }
	program, diagnostics := parser.Parse(`section Target;
		shared Private = 7;
		shared Qualified = Target!Private;
		shared Host = Target;`)
	if len(diagnostics) != 0 { t.Fatal(diagnostics) }
	value, err := NewEvaluator().EvaluateProgram(program, environment)
	if err != nil { t.Fatal(err) }
	qualified, found, err := value.FieldWithContext("Qualified", NewEvaluationContext())
	if err != nil || !found || qualified.String() != "7" {
		t.Fatalf("Target!Private = %v, %v, %v; want 7", qualified, found, err)
	}
	host, found, err := value.FieldWithContext("Host", NewEvaluationContext())
	if err != nil || !found || host.String() != "99" {
		t.Fatalf("unqualified Target = %v, %v, %v; want host value 99", host, found, err)
	}
}

func TestSectionNamespaceCanShareNameWithGlobalMember(t *testing.T) {
	value, err := evaluateProgramSource(t, `section SharedName;
		shared SharedName = 10;
		shared Qualified = SharedName!SharedName;
		section Consumer;
		shared Unqualified = SharedName;
		shared Explicit = SharedName!SharedName;`)
	if err != nil { t.Fatal(err) }
	consumer, ok := value.Field("Consumer")
	if !ok { t.Fatal("missing Consumer section") }
	for name, want := range map[string]string{"Unqualified": "10", "Explicit": "10"} {
		got, found, err := consumer.FieldWithContext(name, NewEvaluationContext())
		if err != nil || !found || got.String() != want {
			t.Errorf("Consumer.%s = %v, %v, %v; want %s", name, got, found, err, want)
		}
	}
}

func TestEvaluateLinkedDocumentExportsOnlySharedMembersLazily(t *testing.T) {
	var calls int32
	environment := NewEnvironment(nil)
	if err := environment.DefineThunk("HostValue", NewThunk(func(*EvaluationContext) (Value, error) {
		atomic.AddInt32(&calls, 1)
		return NumberFromInt64(40), nil
	})); err != nil {
		t.Fatal(err)
	}
	program, diagnostics := parser.Parse(`section Source;
		shared Exported = HostValue + 2;
		Private = Missing;
	`)
	if len(diagnostics) != 0 {
		t.Fatal(diagnostics)
	}
	document, err := NewEvaluator().EvaluateLinkedDocument(program, environment)
	if err != nil {
		t.Fatal(err)
	}
	if got := atomic.LoadInt32(&calls); got != 0 {
		t.Fatalf("linking forced a host thunk %d times", got)
	}
	exports := document.Value()
	if count, ok := exports.RecordFieldCount(); !ok || count != 1 {
		t.Fatalf("linked export count = %d, %v; want one shared field", count, ok)
	}
	if _, found, err := exports.FieldWithContext("Private", NewEvaluationContext()); err != nil || found {
		t.Fatalf("private member leaked into linked exports: found %v, err %v", found, err)
	}
	value, found, err := exports.FieldWithContext("Exported", NewEvaluationContext())
	if err != nil || !found || value.String() != "42" {
		t.Fatalf("Exported = %v, %v, %v; want 42", value, found, err)
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("host thunk calls = %d, want exactly one", got)
	}
}

func TestLinkDocumentsCombinesExportsWithoutForcingAndRejectsCollisions(t *testing.T) {
	first := linkedDocumentFromSource(t, `section First; shared Alpha = 1;`)
	second := linkedDocumentFromSource(t, `section Second; shared Beta = 2;`)
	linked, err := LinkDocuments(first, second)
	if err != nil {
		t.Fatal(err)
	}
	exports := linked.Value()
	if count, ok := exports.RecordFieldCount(); !ok || count != 2 {
		t.Fatalf("linked field count = %d, %v; want 2", count, ok)
	}
	for name, want := range map[string]string{"Alpha": "1", "Beta": "2"} {
		value, found, fieldErr := exports.FieldWithContext(name, NewEvaluationContext())
		if fieldErr != nil || !found || value.String() != want {
			t.Errorf("%s = %v, %v, %v; want %s", name, value, found, fieldErr, want)
		}
	}

	duplicate := linkedDocumentFromSource(t, `section Third; shared Alpha = 3;`)
	if _, err := LinkDocuments(first, duplicate); !errors.Is(err, ErrAmbiguousSharedMember) {
		t.Fatalf("duplicate linked export error = %v; want ErrAmbiguousSharedMember", err)
	}
}

func TestEvaluateLinkedDocumentCapturesHostEnvironmentSnapshot(t *testing.T) {
	environment := NewEnvironment(nil)
	if err := environment.Define("InitiallyVisible", NumberFromInt64(7)); err != nil {
		t.Fatal(err)
	}
	program, diagnostics := parser.Parse(`section Snapshot;
		shared Captured = InitiallyVisible;
		shared GlobalAtLink = #shared;
		shared AddedLater = AddedAfterLink;
	`)
	if len(diagnostics) != 0 {
		t.Fatal(diagnostics)
	}
	document, err := NewEvaluator().EvaluateLinkedDocument(program, environment)
	if err != nil {
		t.Fatal(err)
	}
	if err := environment.Define("AddedAfterLink", NumberFromInt64(9)); err != nil {
		t.Fatal(err)
	}

	exports := document.Value()
	captured, found, err := exports.FieldWithContext("Captured", NewEvaluationContext())
	if err != nil || !found || captured.String() != "7" {
		t.Fatalf("Captured = %v, %v, %v; want 7", captured, found, err)
	}
	added, found, err := exports.FieldWithContext("AddedLater", NewEvaluationContext())
	if !found || !errors.Is(err, ErrUnknownBinding) {
		t.Fatalf("AddedLater = %v, %v, %v; want captured-scope unknown binding", added, found, err)
	}
	global, found, err := exports.FieldWithContext("GlobalAtLink", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("GlobalAtLink = %v, %v, %v", global, found, err)
	}
	if _, found, err := global.FieldWithContext("AddedAfterLink", NewEvaluationContext()); err != nil || found {
		t.Fatalf("late host binding leaked into captured #shared: found %v, err %v", found, err)
	}
}

func TestEvaluateLinkedDocumentRejectsExpressionDocuments(t *testing.T) {
	program, diagnostics := parser.Parse("1 + 2")
	if len(diagnostics) != 0 {
		t.Fatal(diagnostics)
	}
	if _, err := NewEvaluator().EvaluateLinkedDocument(program, NewEnvironment(nil)); !errors.Is(err, ErrInvalidLinkedDocument) {
		t.Fatalf("expression document link error = %v; want ErrInvalidLinkedDocument", err)
	}
}

func TestEvaluateLinkedDocumentRejectsAmbiguousSharedMembers(t *testing.T) {
	program, diagnostics := parser.Parse(`section First; shared Duplicate = 1;
		section Second; shared Duplicate = 2;`)
	if len(diagnostics) != 0 {
		t.Fatal(diagnostics)
	}
	if _, err := NewEvaluator().EvaluateLinkedDocument(program, NewEnvironment(nil)); !errors.Is(err, ErrAmbiguousSharedMember) {
		t.Fatalf("ambiguous document link error = %v; want ErrAmbiguousSharedMember", err)
	}
}

func linkedDocumentFromSource(t *testing.T, source string) *LinkedDocument {
	t.Helper()
	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 {
		t.Fatalf("parse linked document: %v", diagnostics)
	}
	document, err := NewEvaluator().EvaluateLinkedDocument(program, NewEnvironment(nil))
	if err != nil {
		t.Fatalf("evaluate linked document: %v", err)
	}
	return document
}

func TestLinkedDocumentsCanBeComposedThroughCapturedHostEnvironment(t *testing.T) {
	base := linkedDocumentFromSource(t, `section Base; shared BaseValue = 21;`)
	environment := NewEnvironment(nil)
	if err := environment.Define("EmbeddedBase", base.Value()); err != nil {
		t.Fatal(err)
	}
	program, diagnostics := parser.Parse(`section Consumer;
		shared Embedded = EmbeddedBase;
	`)
	if len(diagnostics) != 0 {
		t.Fatal(diagnostics)
	}
	consumer, err := NewEvaluator().EvaluateLinkedDocument(program, environment)
	if err != nil {
		t.Fatal(err)
	}
	composed, err := LinkDocuments(base, consumer)
	if err != nil {
		t.Fatal(err)
	}
	embedded, found, err := composed.Value().FieldWithContext("Embedded", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("Embedded = %v, %v, %v", embedded, found, err)
	}
	baseValue, found, err := embedded.FieldWithContext("BaseValue", NewEvaluationContext())
	if err != nil || !found || baseValue.String() != "21" {
		t.Fatalf("Embedded.BaseValue = %v, %v, %v; want 21", baseValue, found, err)
	}
}

func TestLinkDocumentsDoesNotForceExportedMemberThunks(t *testing.T) {
	var calls int32
	environment := NewEnvironment(nil)
	if err := environment.DefineThunk("LazyHost", NewThunk(func(*EvaluationContext) (Value, error) {
		atomic.AddInt32(&calls, 1)
		return NumberFromInt64(12), nil
	})); err != nil {
		t.Fatal(err)
	}
	program, diagnostics := parser.Parse(`section Lazy; shared Exported = LazyHost;`)
	if len(diagnostics) != 0 {
		t.Fatal(diagnostics)
	}
	document, err := NewEvaluator().EvaluateLinkedDocument(program, environment)
	if err != nil {
		t.Fatal(err)
	}
	linked, err := LinkDocuments(document)
	if err != nil {
		t.Fatal(err)
	}
	if got := atomic.LoadInt32(&calls); got != 0 {
		t.Fatalf("LinkDocuments forced exported host thunk %d times", got)
	}
	value, found, err := linked.Value().FieldWithContext("Exported", NewEvaluationContext())
	if err != nil || !found || value.String() != "12" {
		t.Fatalf("Exported = %v, %v, %v; want 12", value, found, err)
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("export thunk calls = %d, want exactly one", got)
	}
}

func TestLinkedDocumentsDetectCrossDocumentLazyCycles(t *testing.T) {
	var first, second *LinkedDocument
	firstEnvironment := NewEnvironment(nil)
	secondEnvironment := NewEnvironment(nil)
	if err := firstEnvironment.DefineThunk("ReadSecond", NewThunk(func(context *EvaluationContext) (Value, error) {
		if second == nil {
			return Value{}, errors.New("second linked document is not initialized")
		}
		value, found, err := second.Value().FieldWithContext("Second", context)
		if err != nil {
			return Value{}, err
		}
		if !found {
			return Value{}, ErrUnknownBinding
		}
		return value, nil
	})); err != nil {
		t.Fatal(err)
	}
	if err := secondEnvironment.DefineThunk("ReadFirst", NewThunk(func(context *EvaluationContext) (Value, error) {
		if first == nil {
			return Value{}, errors.New("first linked document is not initialized")
		}
		value, found, err := first.Value().FieldWithContext("First", context)
		if err != nil {
			return Value{}, err
		}
		if !found {
			return Value{}, ErrUnknownBinding
		}
		return value, nil
	})); err != nil {
		t.Fatal(err)
	}

	firstProgram, diagnostics := parser.Parse(`section FirstDocument; shared First = ReadSecond;`)
	if len(diagnostics) != 0 {
		t.Fatal(diagnostics)
	}
	secondProgram, diagnostics := parser.Parse(`section SecondDocument; shared Second = ReadFirst;`)
	if len(diagnostics) != 0 {
		t.Fatal(diagnostics)
	}
	evaluator := NewEvaluator()
	var err error
	first, err = evaluator.EvaluateLinkedDocument(firstProgram, firstEnvironment)
	if err != nil {
		t.Fatal(err)
	}
	second, err = evaluator.EvaluateLinkedDocument(secondProgram, secondEnvironment)
	if err != nil {
		t.Fatal(err)
	}
	if _, found, err := first.Value().FieldWithContext("First", NewEvaluationContext()); !found || !errors.Is(err, ErrCyclicThunk) {
		t.Fatalf("cross-document cycle = found %v, err %v; want ErrCyclicThunk", found, err)
	}
}

func TestRepeatedLinkedDocumentCompositionPreservesThunkMemoization(t *testing.T) {
	var calls int32
	environment := NewEnvironment(nil)
	if err := environment.DefineThunk("Source", NewThunk(func(*EvaluationContext) (Value, error) {
		atomic.AddInt32(&calls, 1)
		return NumberFromInt64(31), nil
	})); err != nil {
		t.Fatal(err)
	}
	program, diagnostics := parser.Parse(`section Reusable; shared Result = Source;`)
	if len(diagnostics) != 0 {
		t.Fatal(diagnostics)
	}
	document, err := NewEvaluator().EvaluateLinkedDocument(program, environment)
	if err != nil {
		t.Fatal(err)
	}
	firstLink, err := LinkDocuments(document)
	if err != nil {
		t.Fatal(err)
	}
	secondLink, err := LinkDocuments(document)
	if err != nil {
		t.Fatal(err)
	}
	for _, linked := range []*LinkedDocument{firstLink, secondLink} {
		value, found, fieldErr := linked.Value().FieldWithContext("Result", NewEvaluationContext())
		if fieldErr != nil || !found || value.String() != "31" {
			t.Fatalf("Result = %v, %v, %v; want 31", value, found, fieldErr)
		}
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("repeated link forced source %d times; want memoized once", got)
	}
}

func TestLinkedDocumentExportsHonorHostCancellation(t *testing.T) {
	var calls int32
	environment := NewEnvironment(nil)
	if err := environment.DefineThunk("Cancelable", NewThunk(func(*EvaluationContext) (Value, error) {
		atomic.AddInt32(&calls, 1)
		return NumberFromInt64(5), nil
	})); err != nil {
		t.Fatal(err)
	}
	program, diagnostics := parser.Parse(`section Cancellation; shared Value = Cancelable;`)
	if len(diagnostics) != 0 {
		t.Fatal(diagnostics)
	}
	document, err := NewEvaluator().EvaluateLinkedDocument(program, environment)
	if err != nil {
		t.Fatal(err)
	}
	hostContext, cancel := context.WithCancel(context.Background())
	cancel()
	_, found, err := document.Value().FieldWithContext("Value", NewEvaluationContextWithContext(hostContext))
	if found || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled linked read = found %v, err %v; want context.Canceled", found, err)
	}
	if got := atomic.LoadInt32(&calls); got != 0 {
		t.Fatalf("canceled read evaluated host thunk %d times", got)
	}
}

func TestLinkedDocumentSnapshotsNestedHostScopeShadowing(t *testing.T) {
	parent := NewEnvironment(nil)
	if err := parent.Define("HostName", NumberFromInt64(1)); err != nil {
		t.Fatal(err)
	}
	child := parent.Child()
	if err := child.Define("HostName", NumberFromInt64(2)); err != nil {
		t.Fatal(err)
	}
	program, diagnostics := parser.Parse(`section NestedScope; shared Captured = HostName;`)
	if len(diagnostics) != 0 {
		t.Fatal(diagnostics)
	}
	document, err := NewEvaluator().EvaluateLinkedDocument(program, child)
	if err != nil {
		t.Fatal(err)
	}
	value, found, err := document.Value().FieldWithContext("Captured", NewEvaluationContext())
	if err != nil || !found || value.String() != "2" {
		t.Fatalf("Captured = %v, %v, %v; want nearest host value 2", value, found, err)
	}
}

func TestEmbedLinkedDocumentPreservesLazyExportsAndEnvironmentAccess(t *testing.T) {
	var calls int32
	host := NewEnvironment(nil)
	if err := host.DefineThunk("HostValue", NewThunk(func(*EvaluationContext) (Value, error) {
		atomic.AddInt32(&calls, 1)
		return NumberFromInt64(64), nil
	})); err != nil {
		t.Fatal(err)
	}
	program, diagnostics := parser.Parse(`section EmbeddedSource;
		shared Answer = HostValue + 2;
		Private = 999;
	`)
	if len(diagnostics) != 0 {
		t.Fatal(diagnostics)
	}
	linked, err := NewEvaluator().EvaluateLinkedDocument(program, host)
	if err != nil {
		t.Fatal(err)
	}
	embedded, err := EmbedLinkedDocument(linked)
	if err != nil {
		t.Fatal(err)
	}
	if got := atomic.LoadInt32(&calls); got != 0 {
		t.Fatalf("embedding forced host thunk %d times", got)
	}
	consumer := NewEnvironment(nil)
	if err := consumer.DefineEmbeddedDocument("Source", embedded); err != nil {
		t.Fatal(err)
	}
	value, err := consumer.GetWithContext("Source", NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	answer, found, err := value.FieldWithContext("Answer", NewEvaluationContext())
	if err != nil || !found || answer.String() != "66" {
		t.Fatalf("Source.Answer = %v, %v, %v; want 66", answer, found, err)
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("host thunk calls = %d, want exactly one", got)
	}
	if _, found, err := value.FieldWithContext("Private", NewEvaluationContext()); err != nil || found {
		t.Fatalf("private member leaked through embedding: found %v, err %v", found, err)
	}
}

func TestEmbeddedDocumentValueRejectsInvalidHandles(t *testing.T) {
	if _, err := EmbedLinkedDocument(nil); !errors.Is(err, ErrInvalidEmbeddedDocument) {
		t.Fatalf("nil linked document error = %v; want ErrInvalidEmbeddedDocument", err)
	}
	var embedded *EmbeddedDocument
	if _, err := embedded.Value(); !errors.Is(err, ErrInvalidEmbeddedDocument) {
		t.Fatalf("nil embedded handle error = %v; want ErrInvalidEmbeddedDocument", err)
	}
	if err := NewEnvironment(nil).DefineEmbeddedDocument("Missing", nil); !errors.Is(err, ErrInvalidEmbeddedDocument) {
		t.Fatalf("nil embedded binding error = %v; want ErrInvalidEmbeddedDocument", err)
	}
}

func TestEmbeddedDocumentValuePreservesErrorsAndCancellation(t *testing.T) {
	host := NewEnvironment(nil)
	if err := host.DefineThunk("Failure", NewThunk(func(*EvaluationContext) (Value, error) {
		return Value{}, ErrUnknownBinding
	})); err != nil {
		t.Fatal(err)
	}
	program, diagnostics := parser.Parse(`section EmbeddedFailure; shared Broken = Failure;`)
	if len(diagnostics) != 0 {
		t.Fatal(diagnostics)
	}
	linked, err := NewEvaluator().EvaluateLinkedDocument(program, host)
	if err != nil {
		t.Fatal(err)
	}
	embedded, err := EmbedLinkedDocument(linked)
	if err != nil {
		t.Fatal(err)
	}
	value, err := embedded.Value()
	if err != nil {
		t.Fatal(err)
	}
	_, found, err := value.FieldWithContext("Broken", NewEvaluationContext())
	if !found || !errors.Is(err, ErrUnknownBinding) {
		t.Fatalf("embedded failure = found %v, err %v; want ErrUnknownBinding", found, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, found, err = value.FieldWithContext("Broken", NewEvaluationContextWithContext(ctx))
	if found || !errors.Is(err, context.Canceled) {
		t.Fatalf("embedded canceled read = found %v, err %v; want context.Canceled", found, err)
	}
}

func TestEmbeddedDocumentFirstClassValueDelegatesLazyRecordAccess(t *testing.T) {
	var calls int32
	host := NewEnvironment(nil)
	if err := host.DefineThunk("Dependency", NewThunk(func(*EvaluationContext) (Value, error) {
		atomic.AddInt32(&calls, 1)
		return NumberFromInt64(40), nil
	})); err != nil { t.Fatal(err) }
	program, diagnostics := parser.Parse(`section ValueSource; shared Answer = Dependency + 2; Private = 99;`)
	if len(diagnostics) != 0 { t.Fatal(diagnostics) }
	linked, err := NewEvaluator().EvaluateLinkedDocument(program, host)
	if err != nil { t.Fatal(err) }
	handle, err := EmbedLinkedDocument(linked)
	if err != nil { t.Fatal(err) }
	value, err := EmbeddedDocumentValue(handle)
	if err != nil { t.Fatal(err) }
	if value.Kind() != KindEmbeddedDocument || value.String() != "<embedded-document>" {
		t.Fatalf("embedded value = %v, kind %v", value, value.Kind())
	}
	if count, ok := value.RecordFieldCount(); !ok || count != 1 {
		t.Fatalf("embedded field count = %d, %v; want 1", count, ok)
	}
	if got := atomic.LoadInt32(&calls); got != 0 {
		t.Fatalf("constructing embedded value forced dependency %d times", got)
	}
	answer, found, err := value.FieldWithContext("Answer", NewEvaluationContext())
	if err != nil || !found || answer.String() != "42" {
		t.Fatalf("embedded Answer = %v, %v, %v; want 42", answer, found, err)
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("dependency calls = %d, want one", got)
	}
	if _, found, err := value.FieldWithContext("Private", NewEvaluationContext()); err != nil || found {
		t.Fatalf("private field lookup = found %v, err %v", found, err)
	}
	fields, err := value.FieldsWithContext(NewEvaluationContext())
	if err != nil || len(fields) != 1 || fields[0].Name != "Answer" || fields[0].Value.String() != "42" {
		t.Fatalf("embedded fields = %#v, err %v", fields, err)
	}
	if _, ok := value.EmbeddedDocument(); !ok {
		t.Fatal("embedded document accessor did not return its handle")
	}
}

func TestEmbeddedDocumentValueRejectsInvalidAndHonorsCancellation(t *testing.T) {
	if _, err := EmbeddedDocumentValue(nil); !errors.Is(err, ErrInvalidEmbeddedDocument) {
		t.Fatalf("nil embedded value error = %v", err)
	}
	invalid := Value{kind: KindEmbeddedDocument}
	if _, _, err := invalid.FieldWithContext("X", NewEvaluationContext()); !errors.Is(err, ErrInvalidEmbeddedDocument) {
		t.Fatalf("invalid embedded field access error = %v", err)
	}
	host := NewEnvironment(nil)
	program, diagnostics := parser.Parse(`section EmptyEmbedded; shared X = 1;`)
	if len(diagnostics) != 0 { t.Fatal(diagnostics) }
	linked, err := NewEvaluator().EvaluateLinkedDocument(program, host)
	if err != nil { t.Fatal(err) }
	handle, err := EmbedLinkedDocument(linked)
	if err != nil { t.Fatal(err) }
	value, err := EmbeddedDocumentValue(handle)
	if err != nil { t.Fatal(err) }
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, found, err := value.FieldWithContext("X", NewEvaluationContextWithContext(ctx))
	if found || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled embedded lookup = found %v, err %v", found, err)
	}
}

func TestEmbeddedDocumentValuesParticipateInFieldProjectionAndEquality(t *testing.T) {
	program, diagnostics := parser.Parse(`section Comparable; shared Answer = 42;`)
	if len(diagnostics) != 0 { t.Fatal(diagnostics) }
	linked, err := NewEvaluator().EvaluateLinkedDocument(program, NewEnvironment(nil))
	if err != nil { t.Fatal(err) }
	handle, err := EmbedLinkedDocument(linked)
	if err != nil { t.Fatal(err) }
	left, err := EmbeddedDocumentValue(handle)
	if err != nil { t.Fatal(err) }
	right, err := EmbeddedDocumentValue(handle)
	if err != nil { t.Fatal(err) }
	environment := NewEnvironment(nil)
	if err := environment.Define("Left", left); err != nil { t.Fatal(err) }
	if err := environment.Define("Right", right); err != nil { t.Fatal(err) }

	fieldProgram, diagnostics := parser.Parse("Left.Answer")
	if len(diagnostics) != 0 { t.Fatal(diagnostics) }
	field, err := NewEvaluator().EvaluateProgram(fieldProgram, environment)
	if err != nil || field.String() != "42" {
		t.Fatalf("embedded field expression = %v, err %v", field, err)
	}
	equalityProgram, diagnostics := parser.Parse("Left = Right")
	if len(diagnostics) != 0 { t.Fatal(diagnostics) }
	equal, err := NewEvaluator().EvaluateProgram(equalityProgram, environment)
	if err != nil { t.Fatal(err) }
	if result, ok := equal.Logical(); !ok || !result {
		t.Fatalf("embedded document equality = %v; want true", equal)
	}
	normalRecord, err := RecordValue(RecordField{Name: "Answer", Value: NumberFromInt64(42)})
	if err != nil { t.Fatal(err) }
	if err := environment.Define("Normal", normalRecord); err != nil { t.Fatal(err) }
	crossKindProgram, diagnostics := parser.Parse("Left = Normal")
	if len(diagnostics) != 0 { t.Fatal(diagnostics) }
	crossKind, err := NewEvaluator().EvaluateProgram(crossKindProgram, environment)
	if err != nil { t.Fatal(err) }
	if result, ok := crossKind.Logical(); !ok || !result {
		t.Fatalf("embedded/ordinary record equality = %v; want true", crossKind)
	}
}

func TestEmbeddedDocumentValueRejectsIncompleteHandleWithoutPanicking(t *testing.T) {
	invalid := Value{kind: KindEmbeddedDocument, embeddedDocument: &EmbeddedDocument{}}
	if _, ok := invalid.EmbeddedDocument(); ok {
		t.Fatal("accessor accepted an embedded handle without a linked document")
	}
	if invalid.IsRecordLike() {
		t.Fatal("incomplete embedded handle was classified as record-like")
	}
	if _, ok := invalid.RecordFieldCount(); ok {
		t.Fatal("incomplete embedded handle exposed a field count")
	}
	if _, err := invalid.RecordFieldAtWithContext(0, NewEvaluationContext()); !errors.Is(err, ErrInvalidEmbeddedDocument) {
		t.Fatalf("RecordFieldAt error = %v", err)
	}
	if _, err := invalid.FieldsWithContext(NewEvaluationContext()); !errors.Is(err, ErrInvalidEmbeddedDocument) {
		t.Fatalf("FieldsWithContext error = %v", err)
	}
	if _, _, err := invalid.FieldWithContext("X", NewEvaluationContext()); !errors.Is(err, ErrInvalidEmbeddedDocument) {
		t.Fatalf("FieldWithContext error = %v", err)
	}
	if _, ok := invalid.Fields(); ok {
		t.Fatal("Fields accepted an incomplete embedded handle")
	}
	if _, ok := invalid.Field("X"); ok {
		t.Fatal("Field accepted an incomplete embedded handle")
	}
}


func TestSectionEnvironmentMemberAccessIsTargetedAndMemoized(t *testing.T) {
	program, diagnostics := parser.Parse(`section Demo;
		shared Result = Host + 1;
		Private = 7;
	`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse section: %v", diagnostics)
	}
	var attempts atomic.Int32
	parent := NewEnvironment(nil)
	if err := parent.DefineThunk("Host", NewThunk(func(*EvaluationContext) (Value, error) {
		attempts.Add(1)
		return NumberFromInt64(41), nil
	})); err != nil {
		t.Fatal(err)
	}
	section, err := NewEvaluator().EvaluateSection(program.Sections[0], parent)
	if err != nil {
		t.Fatal(err)
	}
	if !section.HasMember("Result") || !section.HasMember("Private") || section.HasMember("Host") {
		t.Fatal("HasMember must report only declarations owned by the section")
	}
	names := section.MemberNames()
	if len(names) != 2 || names[0] != "Private" || names[1] != "Result" {
		t.Fatalf("MemberNames() = %#v; want [Private Result]", names)
	}
	if got := attempts.Load(); got != 0 {
		t.Fatalf("section initialization forced Host %d times; want 0", got)
	}

	context := NewEvaluationContext()
	first, err := section.GetMemberWithContext("Result", context)
	if err != nil || first.String() != "42" {
		t.Fatalf("first Result = %v, %v; want 42", first, err)
	}
	second, err := section.GetMemberWithContext("Result", context)
	if err != nil || second.String() != "42" {
		t.Fatalf("second Result = %v, %v; want 42", second, err)
	}
	if got := attempts.Load(); got != 1 {
		t.Fatalf("Host thunk attempts = %d, want 1", got)
	}
	private, err := section.GetMember("Private")
	if err != nil || private.String() != "7" {
		t.Fatalf("Private = %v, %v; want 7", private, err)
	}
	if _, err := section.GetMember("Host"); !errors.Is(err, ErrUnknownBinding) {
		t.Fatalf("GetMember(Host) error = %v, want ErrUnknownBinding", err)
	}
}

func TestSectionEnvironmentMemberAccessHandlesNilAndUnknownSections(t *testing.T) {
	var section *SectionEnvironment
	if section.HasMember("A") || len(section.MemberNames()) != 0 {
		t.Fatal("nil section should have no members")
	}
	if _, err := section.GetMember("A"); !errors.Is(err, ErrUnknownBinding) {
		t.Fatalf("nil section GetMember error = %v, want ErrUnknownBinding", err)
	}
	empty := &SectionEnvironment{}
	if _, err := empty.GetMemberWithContext("A", nil); !errors.Is(err, ErrUnknownBinding) {
		t.Fatalf("empty section GetMemberWithContext error = %v, want ErrUnknownBinding", err)
	}
}

func TestSectionMemberFailuresCarryIdentityAndMemoize(t *testing.T) {
	program, diagnostics := parser.Parse("section Broken; shared Value = Missing;")
	if len(diagnostics) != 0 {
		t.Fatalf("parse program: %v", diagnostics)
	}
	value, err := NewEvaluator().EvaluateProgram(program, NewEnvironment(nil))
	if err != nil {
		t.Fatalf("section initialization must remain lazy: %v", err)
	}

	_, found, firstErr := value.FieldWithContext("Value", NewEvaluationContext())
	if !found {
		t.Fatalf("failed lazy field should remain present: %v", firstErr)
	}
	var memberErr *SectionMemberEvaluationError
	if !errors.As(firstErr, &memberErr) {
		t.Fatalf("first error = %T %v, want SectionMemberEvaluationError", firstErr, firstErr)
	}
	if memberErr.Section != "Broken" || memberErr.Member != "Value" {
		t.Fatalf("member error identity = %q.%q, want Broken.Value", memberErr.Section, memberErr.Member)
	}
	if !errors.Is(firstErr, ErrUnknownBinding) {
		t.Fatalf("member error does not preserve ErrUnknownBinding: %v", firstErr)
	}

	_, secondFound, secondErr := value.FieldWithContext("Value", NewEvaluationContext())
	if !secondFound || secondErr != firstErr {
		t.Fatalf("second lookup = found %v, err %v; want memoized error identity %v", secondFound, secondErr, firstErr)
	}
}

func TestNestedSectionMemberFailuresRetainEveryMemberIdentity(t *testing.T) {
	program, diagnostics := parser.Parse("section Alpha; shared Result = Beta!Value; section Beta; shared Value = Missing;")
	if len(diagnostics) != 0 {
		t.Fatalf("parse program: %v", diagnostics)
	}
	value, err := NewEvaluator().EvaluateProgram(program, NewEnvironment(nil))
	if err != nil {
		t.Fatal(err)
	}
	alpha, ok := value.Field("Alpha")
	if !ok {
		t.Fatal("missing Alpha section")
	}
	_, found, err := alpha.FieldWithContext("Result", NewEvaluationContext())
	if !found || !errors.Is(err, ErrUnknownBinding) {
		t.Fatalf("Alpha.Result lookup = found %v, err %v; want wrapped unknown binding", found, err)
	}
	var outer *SectionMemberEvaluationError
	if !errors.As(err, &outer) || outer.Section != "Alpha" || outer.Member != "Result" {
		t.Fatalf("outer error = %#v, want Alpha.Result", outer)
	}
	inner, ok := outer.Err.(*SectionMemberEvaluationError)
	if !ok || inner.Section != "Beta" || inner.Member != "Value" {
		t.Fatalf("inner error = %#v, want Beta.Value", outer.Err)
	}
}

func TestSectionAndMemberAttributesBecomeRuntimeMetadata(t *testing.T) {
	program, diagnostics := parser.Parse(`[Documentation.Name = "module"] section Module; [Documentation.Description = "answer", Version = 1] shared Answer = 42;`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse attributed section: %v", diagnostics)
	}
	value, err := NewEvaluator().EvaluateProgram(program, NewEnvironment(nil))
	if err != nil {
		t.Fatalf("evaluate attributed section: %v", err)
	}
	sectionMetadata, ok := value.Metadata()
	if !ok {
		t.Fatal("section export record has no metadata")
	}

	documentation, found, err := sectionMetadata.FieldWithContext("Documentation", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("section Documentation metadata = %v, %v, %v", documentation, found, err)
	}
	moduleName, found, err := documentation.FieldWithContext("Name", NewEvaluationContext())
	if err != nil || !found || moduleName.String() != "module" {
		t.Fatalf("section Documentation.Name = %v, %v, %v", moduleName, found, err)
	}
	answer, found, err := value.FieldWithContext("Answer", NewEvaluationContext())
	if err != nil || !found || answer.String() != "42" {
		t.Fatalf("Answer = %v, %v, %v", answer, found, err)
	}
	memberMetadata, ok := answer.Metadata()
	if !ok {
		t.Fatal("member value has no metadata")
	}
	description, found, err := memberMetadata.FieldWithContext("Documentation", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("member Documentation metadata = %v, %v, %v", description, found, err)
	}
	textValue, found, err := description.FieldWithContext("Description", NewEvaluationContext())
	if err != nil || !found || textValue.String() != "answer" {
		t.Fatalf("member Documentation.Description = %v, %v, %v", textValue, found, err)
	}
	version, found, err := memberMetadata.FieldWithContext("Version", NewEvaluationContext())
	if err != nil || !found || version.String() != "1" {
		t.Fatalf("member Version metadata = %v, %v, %v", version, found, err)
	}
}

func TestSectionMemberMetadataRemainsLazyUntilMemberRead(t *testing.T) {
	program, diagnostics := parser.Parse(`[Module = "lazy"] section Lazy; [Tag = "deferred"] shared Value = 7;`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse attributed section: %v", diagnostics)
	}
	value, err := NewEvaluator().EvaluateProgram(program, NewEnvironment(nil))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := value.Metadata(); !ok {
		t.Fatal("section metadata missing")
	}
	// Constructing the export record must not force the member expression.
	if got, ok, err := value.FieldWithContext("Value", NewEvaluationContext()); err != nil || !ok || got.String() != "7" {
		t.Fatalf("Value = %v, %v, %v", got, ok, err)
	}
	metadata, ok, err := value.FieldWithContext("Value", NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	if !ok {
		t.Fatal("Value field disappeared")
	}
	if _, ok := metadata.Metadata(); !ok {
		t.Fatal("member metadata missing after forcing member")
	}
}

func TestSectionMemberAttributesMergeWithExpressionMetadata(t *testing.T) {
	program, diagnostics := parser.Parse(`section Metadata; [Rating = 6, Source = "declaration"] shared Answer = (42 meta [Rating = 5, Origin = "expression"]);`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse section: %v", diagnostics)
	}
	value, err := NewEvaluator().EvaluateProgram(program, NewEnvironment(nil))
	if err != nil {
		t.Fatal(err)
	}
	answer, found, err := value.FieldWithContext("Answer", NewEvaluationContext())
	if err != nil || !found || answer.String() != "42" {
		t.Fatalf("Answer = %v, %v, %v", answer, found, err)
	}
	metadata, ok := answer.Metadata()
	if !ok {
		t.Fatal("merged member metadata missing")
	}
	for name, want := range map[string]string{"Rating": "6", "Origin": `"expression"`, "Source": `"declaration"`} {
		got, exists, fieldErr := metadata.FieldWithContext(name, NewEvaluationContext())
		if fieldErr != nil || !exists || got.String() != want {
			t.Errorf("metadata %s = %v, %v, %v; want %s", name, got, exists, fieldErr, want)
		}
	}
}
