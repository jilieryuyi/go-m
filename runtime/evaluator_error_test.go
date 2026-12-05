package runtime

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/parser"
)

func TestEvaluatorTrySuccessRecord(t *testing.T) {
	got, err := evaluateSource(t, "try 42")
	if err != nil {
		t.Fatal(err)
	}
	hasError, ok := got.Field("HasError")
	if !ok {
		t.Fatal("try result has no HasError field")
	}
	if value, _ := hasError.Logical(); value {
		t.Fatal("successful try reports HasError = true")
	}
	value, ok := got.Field("Value")
	if !ok || value.String() != "42" {
		t.Fatalf("try Value = %v, %v; want 42", value, ok)
	}
}

func TestEvaluatorTryPreservesExplicitMErrorRecord(t *testing.T) {
	got, err := evaluateSource(t, `try error [Reason = "bad input", Message = "cannot continue", Detail = 7]`)
	if err != nil {
		t.Fatal(err)
	}
	hasError, _ := got.Field("HasError")
	if value, _ := hasError.Logical(); !value {
		t.Fatal("explicit error was not reported")
	}
	errorValue, ok := got.Field("Error")
	if !ok {
		t.Fatal("try result has no Error field")
	}
	reason, ok, fieldErr := errorValue.FieldWithContext("Reason", NewEvaluationContext())
	if fieldErr != nil || !ok || reason.String() != `"bad input"` {
		t.Fatalf("error Reason = %v, %v", reason, ok)
	}
	detail, ok, fieldErr := errorValue.FieldWithContext("Detail", NewEvaluationContext())
	if fieldErr != nil || !ok || detail.String() != "7" {
		t.Fatalf("error Detail = %v, %v", detail, ok)
	}
}

func TestEvaluatorTryCatchesRuntimeFailure(t *testing.T) {
	got, err := evaluateSource(t, "try (1 / 0)")
	if err != nil {
		t.Fatal(err)
	}
	hasError, _ := got.Field("HasError")
	if value, _ := hasError.Logical(); !value {
		t.Fatal("division by zero was not caught")
	}
	errorValue, _ := got.Field("Error")
	reason, ok, fieldErr := errorValue.FieldWithContext("Reason", NewEvaluationContext())
	if fieldErr != nil || !ok || reason.Kind() != KindText {
		t.Fatalf("runtime error Reason = %v, %v", reason, ok)
	}
}

func TestEvaluatorTryOtherwiseReturnsFallbackValue(t *testing.T) {
	got, err := evaluateSource(t, "try (1 / 0) otherwise 99")
	if err != nil || got.String() != "99" {
		t.Fatalf("otherwise result = %v, %v; want 99", got, err)
	}
}

func TestEvaluatorTryCatchInvokesFunctionWithErrorRecord(t *testing.T) {
	got, err := evaluateSource(t, `try error [Reason = "bad"] catch (e) => e[Reason]`)
	if err != nil || got.String() != `"bad"` {
		t.Fatalf("catch result = %v, %v", got, err)
	}
}

func TestEvaluatorTryCatchesLazyBindingFailure(t *testing.T) {
	got, err := evaluateSource(t, `let bad = error [Reason = "lazy"] in try bad`)
	if err != nil {
		t.Fatal(err)
	}
	hasError, _ := got.Field("HasError")
	if value, _ := hasError.Logical(); !value {
		t.Fatal("lazy binding error was not caught")
	}
}

func TestEvaluatorExplicitErrorPropagatesOutsideTry(t *testing.T) {
	_, err := evaluateSource(t, `error [Reason = "uncaught"]`)
	var mError *MError
	if !errors.As(err, &mError) {
		t.Fatalf("error expression returned %T %v; want *MError", err, err)
	}
	if mError.Record.Kind() != KindRecord {
		t.Fatalf("M error record kind = %v", mError.Record.Kind())
	}
}

func TestEvaluatorTryCatchesLazyRecordFieldFailure(t *testing.T) {
	got, err := evaluateSource(t, `try ([A = error [Reason = "field"]])[A]`)
	if err != nil {
		t.Fatal(err)
	}
	hasError, _ := got.Field("HasError")
	if value, _ := hasError.Logical(); !value {
		t.Fatal("lazy record field error was not caught")
	}
}

func TestEvaluatorNestedTryTreatsInnerErrorRecordAsValue(t *testing.T) {
	got, err := evaluateSource(t, "try (try (1 / 0))")
	if err != nil {
		t.Fatal(err)
	}
	hasError, _ := got.Field("HasError")
	if value, _ := hasError.Logical(); value {
		t.Fatal("outer try treated inner try result record as an error")
	}
	value, ok := got.Field("Value")
	if !ok || value.Kind() != KindRecord {
		t.Fatalf("nested try Value = %v, %v; want inner result record", value, ok)
	}
}

func TestEvaluatorTryDoesNotSwallowCatchHandlerFailure(t *testing.T) {
	_, err := evaluateSource(t, `try (1 / 0) catch (e) => missing`)
	if err == nil {
		t.Fatal("catch handler failure was swallowed")
	}
}

type errorReturningNative struct{}

func (errorReturningNative) Call([]Value) Value {
	return ErrorValue("native failure", TextValue("native reason"))
}

func TestEvaluatorTryCatchesNativeCallableErrorValue(t *testing.T) {
	program, diagnostics := parser.Parse("try native()")
	if len(diagnostics) != 0 {
		t.Fatal(diagnostics)
	}
	environment := NewEnvironment(nil)
	if err := environment.Define("native", FunctionValue(errorReturningNative{})); err != nil {
		t.Fatal(err)
	}
	got, err := NewEvaluator().Evaluate(program.Expression, environment)
	if err != nil {
		t.Fatal(err)
	}
	hasError, _ := got.Field("HasError")
	if value, _ := hasError.Logical(); !value {
		t.Fatal("native ErrorValue was not promoted to a catchable M error")
	}
	errorRecord, _ := got.Field("Error")
	reason, ok, fieldErr := errorRecord.FieldWithContext("Reason", NewEvaluationContext())
	if fieldErr != nil || !ok || reason.String() != `"native reason"` {
		t.Fatalf("native error Reason = %v, %v, %v", reason, ok, fieldErr)
	}
	message, ok, fieldErr := errorRecord.FieldWithContext("Message", NewEvaluationContext())
	if fieldErr != nil || !ok || message.String() != `"native failure"` {
		t.Fatalf("native error Message = %v, %v, %v", message, ok, fieldErr)
	}
}

func TestEvaluatorNativeCallableErrorPropagatesOutsideTry(t *testing.T) {
	program, diagnostics := parser.Parse("native()")
	if len(diagnostics) != 0 {
		t.Fatal(diagnostics)
	}
	environment := NewEnvironment(nil)
	if err := environment.Define("native", FunctionValue(errorReturningNative{})); err != nil {
		t.Fatal(err)
	}
	_, err := NewEvaluator().Evaluate(program.Expression, environment)
	var mError *MError
	if !errors.As(err, &mError) {
		t.Fatalf("native error returned %T %v; want *MError", err, err)
	}
}


func TestMErrorFormattingDoesNotForceLazyRecordFields(t *testing.T) {
	evaluations := 0
	record := lazyRecordValue([]LazyRecordField{
		{Name: "Reason", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			evaluations++
			return TextValue("deferred reason"), nil
		})},
		{Name: "Detail", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			evaluations++
			return NumberFromInt64(7), nil
		})},
	})
	merr := &MError{Record: record}
	if got := merr.Error(); got != "M error: <lazy-record:2>" {
		t.Fatalf("MError diagnostic = %q", got)
	}
	if evaluations != 0 {
		t.Fatalf("formatting MError evaluated %d fields, want zero", evaluations)
	}
	if _, found, err := record.FieldWithContext("Reason", NewEvaluationContext()); err != nil || !found {
		t.Fatalf("explicit field access found=%v err=%v", found, err)
	}
	if evaluations != 1 {
		t.Fatalf("explicit access evaluations = %d, want one", evaluations)
	}
}


func TestMErrorGoSyntaxFormattingDoesNotForceLazyFields(t *testing.T) {
	calls := 0
	record := lazyRecordValue([]LazyRecordField{{
		Name: "Reason",
		Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			calls++
			return TextValue("deferred"), nil
		}),
	}})
	merr := &MError{Record: record}
	for _, verb := range []string{"%v", "%s", "%q", "%+v", "%#v"} {
		got := fmt.Sprintf(verb, merr)
		if !strings.Contains(got, "M error") || strings.Contains(got, "lazyFields") || strings.Contains(got, "Thunk") {
			t.Fatalf("MError format %s exposed internals or lost error context: %q", verb, got)
		}
	}
	if calls != 0 {
		t.Fatalf("Go-syntax formatting evaluated %d fields, want zero", calls)
	}
}


func TestEvaluatorRejectsParserRecoveryNodeWithoutTreatingItAsMError(t *testing.T) {
	program, diagnostics := parser.Parse("if true then else 2")
	if len(diagnostics) == 0 {
		t.Fatal("expected parser diagnostics for malformed conditional")
	}
	_, err := NewEvaluator().Evaluate(program.Expression, NewEnvironment(nil))
	if !errors.Is(err, ErrInvalidSyntaxExpression) {
		t.Fatalf("evaluation error = %v, want ErrInvalidSyntaxExpression", err)
	}
	var mError *MError
	if errors.As(err, &mError) {
		t.Fatalf("parser recovery node was incorrectly converted to MError: %v", err)
	}
}

func TestMErrorExpressionRemainsDistinctFromInvalidSyntaxNode(t *testing.T) {
	program, diagnostics := parser.Parse("error null")
	if len(diagnostics) != 0 {
		t.Fatal(diagnostics)
	}
	_, err := NewEvaluator().Evaluate(program.Expression, NewEnvironment(nil))
	var mError *MError
	if !errors.As(err, &mError) {
		t.Fatalf("M error expression returned %T %v, want *MError", err, err)
	}
	if errors.Is(err, ErrInvalidSyntaxExpression) {
		t.Fatalf("valid M error expression was classified as parser recovery: %v", err)
	}
}


func TestEvaluateProgramRejectsSyntaxDiagnosticsBeforeLazyBranchExecution(t *testing.T) {
	program, diagnostics := parser.Parse("if true then 42 else")
	if len(diagnostics) == 0 {
		t.Fatal("expected parser diagnostics")
	}
	_, err := NewEvaluator().EvaluateProgram(program, NewEnvironment(nil))
	if !errors.Is(err, ErrProgramHasSyntaxErrors) {
		t.Fatalf("EvaluateProgram error = %v, want ErrProgramHasSyntaxErrors", err)
	}
}

func TestEvaluateProgramAcceptsCleanProgram(t *testing.T) {
	program, diagnostics := parser.Parse("40 + 2")
	if len(diagnostics) != 0 {
		t.Fatalf("unexpected parse diagnostics: %v", diagnostics)
	}
	value, err := NewEvaluator().EvaluateProgram(program, NewEnvironment(nil))
	if err != nil || value.String() != "42" {
		t.Fatalf("EvaluateProgram = %v, %v; want 42", value, err)
	}
}

func TestEvaluateProgramRejectsProgramWithoutExpression(t *testing.T) {
	_, err := NewEvaluator().EvaluateProgram(&ast.Program{}, NewEnvironment(nil))
	if !errors.Is(err, ErrProgramHasNoExpression) {
		t.Fatalf("EvaluateProgram error = %v, want ErrProgramHasNoExpression", err)
	}
}

func TestMErrorNilReceiverFormattingIsStable(t *testing.T) {
	var merr *MError
	if got := merr.Error(); got != "M error" {
		t.Fatalf("nil MError.Error() = %q, want %q", got, "M error")
	}
	if got := merr.GoString(); got != "M error" {
		t.Fatalf("nil MError.GoString() = %q, want %q", got, "M error")
	}
}

func TestMErrorRemainsDiscoverableThroughWrappedGoErrors(t *testing.T) {
	merr := &MError{Record: ErrorValue("wrapped", TextValue("reason"))}
	wrapped := fmt.Errorf("host boundary: %w", merr)
	var got *MError
	if !errors.As(wrapped, &got) || got != merr {
		t.Fatalf("errors.As(%v) = %p, want original MError %p", wrapped, got, merr)
	}
}
