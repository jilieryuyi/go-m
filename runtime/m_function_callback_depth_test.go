package runtime

import (
	"errors"
	"testing"

	"github.com/jilieryuyi/go-m/ast"\n\t"github.com/jilieryuyi/go-m/parser"\n\t"github.com/jilieryuyi/go-m/token"
)

// These integration tests exercise legacy Callable values through the same
// M-function callback boundary used by List.Generate and Table.TransformRows.
// The callback re-enters the evaluator with the active context; that nested
// evaluation must observe the callback's reserved depth frame.
func TestListGenerateLegacyCallbackSharesEvaluationDepthBudget(t *testing.T) {
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}

	ctx := NewEvaluationContextWithExecutionLimits(nil, 100, 1<<20, 2)
	extension := &contextCapturingExtension{context: ctx}
	if err := env.Define("Initial", FunctionValue(extension)); err != nil {
		t.Fatal(err)
	}

	program, diagnostics := parser.Parse(`List.Generate(() => Initial(), each false, each _ + 1)`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	value, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}

	if _, err := value.ListItem(ctx, 0); !errors.Is(err, ErrListIndexOutOfRange) {
		t.Fatalf("first generated item error = %v, want end of list", err)
	}
	if extension.calls != 1 {
		t.Fatalf("legacy callback calls = %d, want 1", extension.calls)
	}
	if !errors.Is(extension.nestedErr, ErrEvaluationDepthLimit) {
		t.Fatalf("nested evaluation error = %v, want depth limit", extension.nestedErr)
	}
	if depth := ctx.DepthConsumed(); depth != 0 {
		t.Fatalf("List.Generate leaked callback depth frames: %d", depth)
	}
}

func TestTableTransformRowsLegacyCallbackSharesEvaluationDepthBudget(t *testing.T) {
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}

	ctx := NewEvaluationContextWithExecutionLimits(nil, 100, 1<<20, 1)
	extension := &contextCapturingExtension{context: ctx}
	if err := env.Define("Transform", FunctionValue(extension)); err != nil {
		t.Fatal(err)
	}

	program, diagnostics := parser.Parse(`Table.TransformRows(Table.FromRows({{1}}, {"ID"}), Transform)`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	value, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}

	result, err := value.ListItem(ctx, 0)
	if err != nil {
		t.Fatalf("first transformed row: %v", err)
	}
	if number, ok := result.Number(); !ok || number.Int64() != 99 {
		t.Fatalf("transformed value = %v, want 99", result)
	}
	if extension.calls != 1 {
		t.Fatalf("legacy callback calls = %d, want 1", extension.calls)
	}
	if !errors.Is(extension.nestedErr, ErrEvaluationDepthLimit) {
		t.Fatalf("nested evaluation error = %v, want depth limit", extension.nestedErr)
	}
	if depth := ctx.DepthConsumed(); depth != 0 {
		t.Fatalf("Table.TransformRows leaked callback depth frames: %d", depth)
	}
}

func TestRecordTransformFieldsLegacyCallbackSharesEvaluationDepthBudget(t *testing.T) {
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}

	ctx := NewEvaluationContextWithExecutionLimits(nil, 100, 1<<20, 1)
	extension := &contextCapturingExtension{context: ctx}
	if err := env.Define("Transform", FunctionValue(extension)); err != nil {
		t.Fatal(err)
	}

	program, diagnostics := parser.Parse(`Record.TransformFields([A=1], {{"A", Transform}})`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	value, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}

	result, found, err := value.FieldWithContext("A", ctx)
	if err != nil {
		t.Fatalf("transformed field: %v", err)
	}
	if !found {
		t.Fatal("transformed field A not found")
	}
	if number, ok := result.Number(); !ok || number.Int64() != 99 {
		t.Fatalf("transformed field = %v, want 99", result)
	}
	if extension.calls != 1 {
		t.Fatalf("legacy callback calls = %d, want 1", extension.calls)
	}
	if !errors.Is(extension.nestedErr, ErrEvaluationDepthLimit) {
		t.Fatalf("nested evaluation error = %v, want depth limit", extension.nestedErr)
	}
	if depth := ctx.DepthConsumed(); depth != 0 {
		t.Fatalf("Record.TransformFields leaked callback depth frames: %d", depth)
	}
}

func TestRecordTransformFieldsLegacyCallbackReleasesDepthOnPanic(t *testing.T) {
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	ctx := NewEvaluationContextWithExecutionLimits(nil, 100, 1<<20, 1)
	if err := env.Define("Transform", FunctionValue(panicLegacyCallable{})); err != nil {
		t.Fatal(err)
	}
	program, diagnostics := parser.Parse(`Record.TransformFields([A=1], {{"A", Transform}})`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	value, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}

	func() {
		defer func() {
			if recovered := recover(); recovered != "legacy extension panic" {
				t.Fatalf("panic = %v, want legacy extension panic", recovered)
			}
		}()
		_, _, _ = value.FieldWithContext("A", ctx)
	}()
	if depth := ctx.DepthConsumed(); depth != 0 {
		t.Fatalf("Record.TransformFields panic leaked callback depth frames: %d", depth)
	}
}

type nullArgumentLegacyCallable struct {\n\tcontext *EvaluationContext\n\tcalls int\n\tgotNull bool\n\tnestedErr error\n}\n\nfunc (callable *nullArgumentLegacyCallable) Call(arguments []Value) Value {\n\tcallable.calls++\n\tcallable.gotNull = len(arguments) == 1 && arguments[0].Kind() == KindNull\n\t_, callable.nestedErr = NewEvaluator().EvaluateWithContext(\n\t\t&ast.Literal{Kind: token.Number, Value: "1"},\n\t\tNewEnvironment(nil), callable.context,\n\t)\n\treturn NumberFromInt64(99)\n}\n\ntype fixedValueLegacyCallable struct {
	value Value
}

func (callable fixedValueLegacyCallable) Call([]Value) Value {
	return callable.value
}

func TestInvokeMFunctionLegacyCallablePreservesMError(t *testing.T) {
	result, err := invokeMFunction(FunctionValue(fixedValueLegacyCallable{
		value: ErrorValue("callback failed", NullValue()),
	}), nil, NewEvaluationContext())
	if err == nil {
		t.Fatal("invokeMFunction returned no error for an M error value")
	}
	var mErr *MError
	if !errors.As(err, &mErr) {
		t.Fatalf("error = %T %v, want *MError", err, err)
	}
	if result.IsValid() {
		t.Fatalf("result = %v, want invalid value alongside error", result)
	}
}

func TestInvokeMFunctionLegacyCallableRejectsInvalidResult(t *testing.T) {
	result, err := invokeMFunction(FunctionValue(fixedValueLegacyCallable{
		value: Value{},
	}), nil, NewEvaluationContext())
	if err == nil {
		t.Fatal("invokeMFunction returned no error for an invalid callback result")
	}
	if result.IsValid() {
		t.Fatalf("result = %v, want invalid value alongside error", result)
	}
}

func TestRecordTransformFieldsUseNullLegacyCallbackSharesEvaluationDepthBudget(t *testing.T) {
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	ctx := NewEvaluationContextWithExecutionLimits(nil, 100, 1<<20, 1)
	extension := &nullArgumentLegacyCallable{context: ctx}
	if err := env.Define("Transform", FunctionValue(extension)); err != nil {
		t.Fatal(err)
	}
	program, diagnostics := parser.Parse(`Record.TransformFields([A=1], {{"Missing", Transform}}, "UseNull")`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	value, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}

	result, found, err := value.FieldWithContext("Missing", ctx)
	if err != nil {
		t.Fatalf("transformed missing field: %v", err)
	}
	if !found {
		t.Fatal("transformed missing field not found")
	}
	if number, ok := result.Number(); !ok || number.Int64() != 99 {
		t.Fatalf("transformed missing field = %v, want 99", result)
	}
	if extension.calls != 1 {
		t.Fatalf("legacy callback calls = %d, want 1", extension.calls)
	}
	if !extension.gotNull {\n\t\tt.Fatal("UseNull callback argument was not null")\n\t}\n\tif !errors.Is(extension.nestedErr, ErrEvaluationDepthLimit) {
		t.Fatalf("nested evaluation error = %v, want depth limit", extension.nestedErr)
	}
	if depth := ctx.DepthConsumed(); depth != 0 {
		t.Fatalf("Record.TransformFields UseNull leaked callback depth frames: %d", depth)
	}
}
