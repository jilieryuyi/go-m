package runtime

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/parser"
)

func parseSessionProgram(t *testing.T, source string) *ast.Program {
	t.Helper()
	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 {
		t.Fatalf("parse program: %v", diagnostics)
	}
	return program
}

func TestEvaluationSessionSnapshotsProgramAndEnvironment(t *testing.T) {
	program := parseSessionProgram(t, `section Snapshot; shared Result = Base + 1;`)
	environment := NewEnvironment(nil)
	if err := environment.Define("Base", NumberFromInt64(10)); err != nil {
		t.Fatal(err)
	}
	session, err := NewEvaluationSession(nil, program, environment, 17)
	if err != nil {
		t.Fatal(err)
	}
	if session.Revision() != 17 {
		t.Fatalf("revision = %d, want 17", session.Revision())
	}

	// Both caller-owned inputs may change after session construction. The
	// session must continue to execute the exact source and bindings it captured.
	program.Sections[0].Members[0].Value.(*ast.BinaryExpr).Right.(*ast.Literal).Value = "100"
	if err := environment.Define("Late", NumberFromInt64(500)); err != nil {
		t.Fatal(err)
	}
	program.Sections[0].Members[0].Value.(*ast.BinaryExpr).Left.(*ast.Identifier).Name = "Late"

	value, err := session.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	got, found, err := value.FieldWithContext("Result", NewEvaluationContext())
	if err != nil || !found || got.String() != "11" {
		t.Fatalf("snapshot result = %v, %v, %v; want 11", got, found, err)
	}
}

func TestEvaluationSessionMemoizesProgramInitialization(t *testing.T) {
	program := parseSessionProgram(t, `section Demo; shared Result = Host + 1;`)
	environment := NewEnvironment(nil)
	var calls atomic.Int32
	if err := environment.DefineThunk("Host", NewThunk(func(*EvaluationContext) (Value, error) {
		calls.Add(1)
		return NumberFromInt64(41), nil
	})); err != nil {
		t.Fatal(err)
	}
	session, err := NewEvaluationSession(nil, program, environment, 1)
	if err != nil {
		t.Fatal(err)
	}
	first, err := session.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	second, err := session.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	if first.Kind() != second.Kind() {
		t.Fatalf("repeated session result kinds differ: %v and %v", first.Kind(), second.Kind())
	}
	if got := calls.Load(); got != 0 {
		t.Fatalf("program initialization forced lazy Host %d times; want 0", got)
	}
	for _, value := range []Value{first, second} {
		result, found, err := value.FieldWithContext("Result", NewEvaluationContext())
		if err != nil || !found || result.String() != "42" {
			t.Fatalf("Result = %v, %v, %v; want 42", result, found, err)
		}
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("Host thunk calls = %d, want 1", got)
	}
}

func TestEvaluationSessionCanceledOwnerCanRetry(t *testing.T) {
	program := parseSessionProgram(t, `42`)
	session, err := NewEvaluationSession(nil, program, NewEnvironment(nil), 3)
	if err != nil {
		t.Fatal(err)
	}
	host, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := session.EvaluateWithContext(NewEvaluationContextWithContext(host)); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled evaluation error = %v, want context.Canceled", err)
	}
	value, err := session.Evaluate()
	if err != nil || value.String() != "42" {
		t.Fatalf("retry = %v, %v; want 42", value, err)
	}
}

func TestNewEvaluationSessionRejectsInvalidProgram(t *testing.T) {
	if _, err := NewEvaluationSession(nil, nil, nil, 0); !errors.Is(err, ErrProgramHasNoExpression) {
		t.Fatalf("nil program error = %v", err)
	}
	program, diagnostics := parser.Parse(`if true then 1 else`)
	if len(diagnostics) == 0 { t.Fatal("expected syntax diagnostics") }
	if _, err := NewEvaluationSession(nil, program, nil, 0); !errors.Is(err, ErrProgramHasSyntaxErrors) {
		t.Fatalf("syntax-error program error = %v", err)
	}
}


func TestEvaluationSessionForwardsExpressionContextAndRetriesBudgetFailure(t *testing.T) {
	program := parseSessionProgram(t, `Host`)
	environment := NewEnvironment(nil)
	var attempts atomic.Int32
	if err := environment.DefineThunk("Host", NewThunk(func(context *EvaluationContext) (Value, error) {
		attempts.Add(1)
		if err := context.consumeRows(2); err != nil {
			return Value{}, err
		}
		return NumberFromInt64(42), nil
	})); err != nil {
		t.Fatal(err)
	}
	session, err := NewEvaluationSession(nil, program, environment, 4)
	if err != nil {
		t.Fatal(err)
	}
	limited := NewEvaluationContextWithRowLimit(context.Background(), 1)
	if _, err := session.EvaluateWithContext(limited); !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("limited evaluation error = %v, want ErrEvaluationRowLimit", err)
	}
	value, err := session.Evaluate()
	if err != nil || value.String() != "42" {
		t.Fatalf("retry result = %v, %v; want 42", value, err)
	}
	if got := attempts.Load(); got != 2 {
		t.Fatalf("Host attempts = %d, want 2", got)
	}
}
