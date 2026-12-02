package runtime

import (
    "errors"
    "testing"

    "github.com/jilieryuyi/go-m/parser"
)

func evalBudgetedM(t *testing.T, source string, ctx *EvaluationContext) (Value, error) {
    t.Helper()
    program, diagnostics := parser.Parse(source)
    if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", source, diagnostics) }
    env := NewEnvironment(nil)
    if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
    return NewEvaluator().EvaluateWithContext(program.Expression, env, ctx)
}

func TestListBufferChargesOutputStorage(t *testing.T) {
    ctx := NewEvaluationContextWithLimits(nil, 10, 47)
    _, err := evalBudgetedM(t, "List.Buffer({1, 2})", ctx)
    if !errors.Is(err, ErrEvaluationByteLimit) { t.Fatalf("error = %v, want byte budget error", err) }
    if got := ctx.BytesConsumed(); got != 24 { t.Fatalf("bytes consumed = %d, want 24 (first buffered item only)", got) }
}

func TestTableFromRowsChargesOutputStorage(t *testing.T) {
    ctx := NewEvaluationContextWithLimits(nil, 100, 100)
    _, err := evalBudgetedM(t, "Table.FromRows({{1, 2}, {3, 4}})", ctx)
    if !errors.Is(err, ErrEvaluationByteLimit) { t.Fatalf("error = %v, want byte budget error", err) }
    if got := ctx.BytesConsumed(); got != 0 { t.Fatalf("bytes consumed = %d, want 0 after rejected reservation", got) }
}

func TestTableFromColumnsChargesOutputStorage(t *testing.T) {
    ctx := NewEvaluationContextWithLimits(nil, 100, 100)
    _, err := evalBudgetedM(t, "Table.FromColumns({{1, 2}, {3, 4}})", ctx)
    if !errors.Is(err, ErrEvaluationByteLimit) { t.Fatalf("error = %v, want byte budget error", err) }
    if got := ctx.BytesConsumed(); got != 0 { t.Fatalf("bytes consumed = %d, want 0 after rejected reservation", got) }
}

func TestTableFromListChargesOutputStorage(t *testing.T) {
    ctx := NewEvaluationContextWithLimits(nil, 100, 100)
    _, err := evalBudgetedM(t, `Table.FromList({"a,b", "c,d"})`, ctx)
    if !errors.Is(err, ErrEvaluationByteLimit) { t.Fatalf("error = %v, want byte budget error", err) }
    if got := ctx.BytesConsumed(); got != 0 { t.Fatalf("bytes consumed = %d, want 0 after rejected reservation", got) }
}
