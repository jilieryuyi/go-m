package runtime

import (
	"errors"
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/parser"
	"github.com/jilieryuyi/go-m/token"
)

// These integration tests exercise Legacy Callable and Closure values through
// the M-function callback boundary used by the standard-library transforms.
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
	if number, ok := result.Number(); !ok || number.Num().Int64() != 99 {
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
	if number, ok := result.Number(); !ok || number.Num().Int64() != 99 {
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

type nullArgumentLegacyCallable struct {
	context *EvaluationContext
	calls int
	gotNull bool
	nestedErr error
}

func (callable *nullArgumentLegacyCallable) Call(arguments []Value) Value {
	callable.calls++
	callable.gotNull = len(arguments) == 1 && arguments[0].Kind() == KindNull
	_, callable.nestedErr = NewEvaluator().EvaluateWithContext(
		&ast.Literal{Kind: token.Number, Value: "1"},
		NewEnvironment(nil), callable.context,
	)
	return NumberFromInt64(99)
}

type fixedValueLegacyCallable struct {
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
	if number, ok := result.Number(); !ok || number.Num().Int64() != 99 {
		t.Fatalf("transformed missing field = %v, want 99", result)
	}
	if extension.calls != 1 {
		t.Fatalf("legacy callback calls = %d, want 1", extension.calls)
	}
	if !extension.gotNull {
		t.Fatal("UseNull callback argument was not null")
	}
	if !errors.Is(extension.nestedErr, ErrEvaluationDepthLimit) {
		t.Fatalf("nested evaluation error = %v, want depth limit", extension.nestedErr)
	}
	if depth := ctx.DepthConsumed(); depth != 0 {
		t.Fatalf("Record.TransformFields UseNull leaked callback depth frames: %d", depth)
	}
}

func TestRecordTransformFieldsClosureCallbackPromotesMErrorValue(t *testing.T) {
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	if err := env.Define("CallbackResult", ErrorValue("closure callback failed", NullValue())); err != nil {
		t.Fatal(err)
	}
	ctx := NewEvaluationContext()
	program, diagnostics := parser.Parse(`Record.TransformFields([A=1], {{"A", each CallbackResult}})`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	value, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	_, _, err = value.FieldWithContext("A", ctx)
	if err == nil {
		t.Fatal("closure callback M error value was returned as an ordinary value")
	}
	var mErr *MError
	if !errors.As(err, &mErr) {
		t.Fatalf("error = %T %v, want *MError", err, err)
	}
}

func TestRecordTransformFieldsClosureCallbackRejectsInvalidResult(t *testing.T) {
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	if err := env.Define("CallbackResult", Value{}); err != nil {
		t.Fatal(err)
	}
	ctx := NewEvaluationContext()
	program, diagnostics := parser.Parse(`Record.TransformFields([A=1], {{"A", each CallbackResult}})`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	value, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	_, _, err = value.FieldWithContext("A", ctx)
	if err == nil {
		t.Fatal("closure callback invalid result was accepted")
	}
	if !strings.Contains(err.Error(), "function returned an invalid value") {
		t.Fatalf("error = %v, want invalid callback result error", err)
	}
}


func TestInvokeMFunctionLegacyCallbackReleasesDepthOnEveryFailurePath(t *testing.T) {
	tests := []struct {
		name string
		callable Callable
		wantPanic any
		wantError bool
	}{
		{
			name: "panic",
			callable: panicLegacyCallable{},
			wantPanic: "legacy extension panic",
		},
		{
			name: "M error",
			callable: fixedValueLegacyCallable{value: ErrorValue("callback failed", NullValue())},
			wantError: true,
		},
		{
			name: "invalid value",
			callable: fixedValueLegacyCallable{value: Value{}},
			wantError: true,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx := NewEvaluationContextWithExecutionLimits(nil, 100, 1<<20, 1)
			invoke := func() {
				_, err := invokeMFunction(FunctionValue(test.callable), nil, ctx)
				if test.wantError && err == nil {
					t.Fatal("invokeMFunction returned no error")
				}
				if !test.wantError && err != nil {
					t.Fatalf("invokeMFunction error = %v", err)
				}
			}
			if test.wantPanic != nil {
				func() {
					defer func() {
						if recovered := recover(); recovered != test.wantPanic {
							t.Fatalf("panic = %v, want %v", recovered, test.wantPanic)
						}
					}()
					invoke()
				}()
			} else {
				invoke()
			}
			if depth := ctx.DepthConsumed(); depth != 0 {
				t.Fatalf("callback failure leaked depth frames: %d", depth)
			}
		})
	}
}
