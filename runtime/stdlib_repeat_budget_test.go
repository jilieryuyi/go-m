package runtime

import (
    "errors"
    "testing"

    "github.com/jilieryuyi/go-m/parser"
)

func evaluateWithContextAndStandardLibrary(t *testing.T, source string, ctx *EvaluationContext) (Value, error) {
    t.Helper()
    program, diagnostics := parser.Parse(source)
    if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", source, diagnostics) }
    env := NewEnvironment(nil)
    if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
    return NewEvaluator().EvaluateWithContext(program.Expression, env, ctx)
}

func TestListRepeatEnforcesSharedExecutionBudgets(t *testing.T) {
    t.Run("row budget", func(t *testing.T) {
        ctx := NewEvaluationContextWithLimits(nil, 2, 1024)
        _, err := evaluateWithContextAndStandardLibrary(t, "List.Repeat(7, 3)", ctx)
        if !errors.Is(err, ErrEvaluationRowLimit) { t.Fatalf("error = %v, want row limit", err) }
        if got := ctx.RowsConsumed(); got != 0 { t.Fatalf("rows consumed = %d, want 0", got) }
    })
    t.Run("byte budget", func(t *testing.T) {
        ctx := NewEvaluationContextWithLimits(nil, 10, 71)
        _, err := evaluateWithContextAndStandardLibrary(t, "List.Repeat(7, 3)", ctx)
        if !errors.Is(err, ErrEvaluationByteLimit) { t.Fatalf("error = %v, want byte limit", err) }
        if got := ctx.BytesConsumed(); got != 0 { t.Fatalf("bytes consumed = %d, want 0", got) }
		if got := ctx.RowsConsumed(); got != 0 { t.Fatalf("rows consumed = %d, want 0 after atomic rejection", got) }
    })
    t.Run("exact reservation", func(t *testing.T) {
        ctx := NewEvaluationContextWithLimits(nil, 3, 72)
        got, err := evaluateWithContextAndStandardLibrary(t, "List.Repeat(7, 3)", ctx)
        if err != nil { t.Fatal(err) }
        if length, ok := got.ListLength(); !ok || length != 3 { t.Fatalf("length = %d known=%t, want 3", length, ok) }
        if ctx.RowsConsumed() != 3 || ctx.BytesConsumed() != 72 { t.Fatalf("usage rows=%d bytes=%d, want 3/72", ctx.RowsConsumed(), ctx.BytesConsumed()) }
    })
}

func TestTextRepeatEnforcesSharedByteBudget(t *testing.T) {
    ctx := NewEvaluationContextWithLimits(nil, 100, 5)
    _, err := evaluateWithContextAndStandardLibrary(t, `Text.Repeat("é", 3)`, ctx)
    if !errors.Is(err, ErrEvaluationByteLimit) { t.Fatalf("error = %v, want byte limit", err) }
    if got := ctx.BytesConsumed(); got != 0 { t.Fatalf("bytes consumed = %d, want 0", got) }
}

func TestTextRepeatChargesExactUTF8OutputBytes(t *testing.T) {
    ctx := NewEvaluationContextWithLimits(nil, 100, 6)
    got, err := evaluateWithContextAndStandardLibrary(t, `Text.Repeat("é", 3)`, ctx)
    if err != nil { t.Fatal(err) }
    if value, ok := got.Text(); !ok || value != "ééé" { t.Fatalf("result = %q, want ééé", value) }
    if ctx.BytesConsumed() != 6 { t.Fatalf("bytes consumed = %d, want 6", ctx.BytesConsumed()) }
}

func TestRepeatZeroDoesNotConsumeBudgets(t *testing.T) {
    listCtx := NewEvaluationContextWithLimits(nil, 1, 1)
    list, err := evaluateWithContextAndStandardLibrary(t, "List.Repeat(7, 0)", listCtx)
    if err != nil { t.Fatal(err) }
    if length, ok := list.ListLength(); !ok || length != 0 { t.Fatalf("list length = %d known=%t, want 0", length, ok) }
    if listCtx.RowsConsumed() != 0 || listCtx.BytesConsumed() != 0 { t.Fatalf("list zero usage rows=%d bytes=%d", listCtx.RowsConsumed(), listCtx.BytesConsumed()) }
    textCtx := NewEvaluationContextWithLimits(nil, 1, 1)
    text, err := evaluateWithContextAndStandardLibrary(t, `Text.Repeat("x", 0)`, textCtx)
    if err != nil { t.Fatal(err) }
    if value, ok := text.Text(); !ok || value != "" { t.Fatalf("text result = %q, want empty", value) }
    if textCtx.BytesConsumed() != 0 { t.Fatalf("text bytes consumed = %d, want 0", textCtx.BytesConsumed()) }
}
