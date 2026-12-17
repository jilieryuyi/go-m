package runtime

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
	"github.com/jilieryuyi/go-m/semantic"
)

func evalWithNative(t *testing.T, source string, registry *NativeRegistry) (Value, error) {
	t.Helper()
	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 {
		t.Fatalf("parse %q: %v", source, diagnostics)
	}
	environment := NewEnvironment(nil)
	if err := registry.Install(environment); err != nil {
		t.Fatal(err)
	}
	return NewEvaluator().Evaluate(program.Expression, environment)
}

func TestNativeFunctionReturnsValueAndGoError(t *testing.T) {
	registry := NewNativeRegistry()
	sentinel := errors.New("host operation failed")
	err := registry.Register(&NativeFunction{
		Name: "host",
		Implementation: func([]Value) (Value, error) {
			return Value{}, sentinel
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = evalWithNative(t, "host()", registry)
	if !errors.Is(err, sentinel) {
		t.Fatalf("native error = %v; want original Go error", err)
	}
}

func TestNativeFunctionBindsNamedAndOptionalArguments(t *testing.T) {
	registry := NewNativeRegistry()
	err := registry.Register(&NativeFunction{
		Name: "combine",
		Parameters: []NativeParameter{
			{Name: "left"},
			{Name: "right", Optional: true},
		},
		Implementation: func(arguments []Value) (Value, error) {
			if len(arguments) != 2 {
				t.Fatalf("got %d args, want 2", len(arguments))
			}
			if arguments[1].Kind() != KindNull {
				t.Fatalf("omitted optional argument = %v, want null", arguments[1])
			}
			return arguments[0], nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := evalWithNative(t, "combine(left = 23)", registry)
	if err != nil || got.String() != "23" {
		t.Fatalf("named native call = %v, %v", got, err)
	}
}

func TestNativeFunctionSupportsReorderedNamedArguments(t *testing.T) {
	registry := NewNativeRegistry()
	err := registry.Register(&NativeFunction{
		Name: "pick",
		Parameters: []NativeParameter{{Name: "first"}, {Name: "second"}},
		Implementation: func(arguments []Value) (Value, error) {
			return arguments[0], nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := evalWithNative(t, "pick(second = 2, first = 1)", registry)
	if err != nil || got.String() != "1" {
		t.Fatalf("reordered native call = %v, %v", got, err)
	}
}

func TestNativeFunctionValidatesArgumentAndArity(t *testing.T) {
	registry := NewNativeRegistry()
	err := registry.Register(&NativeFunction{
		Name: "positive",
		Parameters: []NativeParameter{{
			Name: "value",
			Validate: func(value Value) error {
				if value.Kind() != KindNumber {
					return ErrTypeMismatch
				}
				return nil
			},
		}},
		Implementation: func(arguments []Value) (Value, error) {
			return arguments[0], nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := evalWithNative(t, `positive("wrong")`, registry); !errors.Is(err, ErrNativeArgumentType) {
		t.Fatalf("argument validation error = %v", err)
	}
	if _, err := evalWithNative(t, "positive()", registry); !errors.Is(err, ErrInvalidArity) {
		t.Fatalf("arity error = %v", err)
	}
}

func TestNativeRegistryRejectsDuplicateNames(t *testing.T) {
	registry := NewNativeRegistry()
	function := &NativeFunction{Name: "same", Implementation: func([]Value) (Value, error) {
		return NumberFromInt64(1), nil
	}}
	if err := registry.Register(function); err != nil {
		t.Fatal(err)
	}
	if err := registry.Register(function); !errors.Is(err, ErrDuplicateNative) {
		t.Fatalf("duplicate registration error = %v", err)
	}
}

func TestNativeFunctionContextualImplementationReceivesContext(t *testing.T) {
	registry := NewNativeRegistry()
	err := registry.Register(&NativeFunction{
		Name: "contextual",
		Contextual: func(_ []Value, context *EvaluationContext) (Value, error) {
			if context == nil {
				t.Fatal("context is nil")
			}
			return NumberFromInt64(5), nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := evalWithNative(t, "contextual()", registry)
	if err != nil || got.String() != "5" {
		t.Fatalf("contextual call = %v, %v", got, err)
	}
}

func TestNativeFunctionGoErrorIsCatchableByTry(t *testing.T) {
	registry := NewNativeRegistry()
	if err := registry.Register(&NativeFunction{
		Name: "hostFailure",
		Implementation: func([]Value) (Value, error) {
			return Value{}, errors.New("remote service unavailable")
		},
	}); err != nil {
		t.Fatal(err)
	}
	got, err := evalWithNative(t, "try hostFailure()", registry)
	if err != nil {
		t.Fatal(err)
	}
	hasError, ok := got.Field("HasError")
	if !ok {
		t.Fatal("try result has no HasError")
	}
	failed, _ := hasError.Logical()
	if !failed {
		t.Fatal("try did not catch native Go error")
	}
	errorRecord, ok := got.Field("Error")
	if !ok {
		t.Fatal("try result has no Error record")
	}
	message, ok, fieldErr := errorRecord.FieldWithContext("Message", NewEvaluationContext())
	if fieldErr != nil || !ok || message.String() != `"remote service unavailable"` {
		t.Fatalf("native failure Message = %v, %v, %v", message, ok, fieldErr)
	}
}

func TestNativeRegistryLookupReturnsIsolatedDescriptor(t *testing.T) {
	registry := NewNativeRegistry()
	original := &NativeFunction{
		Name: "stable",
		Parameters: []NativeParameter{{Name: "value"}},
		Implementation: func(arguments []Value) (Value, error) {
			return arguments[0], nil
		},
	}
	if err := registry.Register(original); err != nil {
		t.Fatal(err)
	}
	lookedUp, err := registry.Get("stable")
	if err != nil {
		t.Fatal(err)
	}
	lookedUp.Name = "mutated"
	lookedUp.Parameters[0].Name = "changed"
	again, err := registry.Get("stable")
	if err != nil {
		t.Fatal(err)
	}
	if again.Name != "stable" || again.Parameters[0].Name != "value" {
		t.Fatalf("registry descriptor mutated through lookup: %#v", again)
	}
}


func TestNativeOptionalNullSkipsNonNullableValidator(t *testing.T) {
	registry := NewNativeRegistry()
	if err := registry.Register(&NativeFunction{
		Name: "optionalNumber",
		Parameters: []NativeParameter{{
			Name: "value",
			Optional: true,
			Validate: func(value Value) error {
				if value.Kind() != KindNumber { return ErrTypeMismatch }
				return nil
			},
		}},
		Implementation: func(arguments []Value) (Value, error) {
			return arguments[0], nil
		},
	}); err != nil { t.Fatal(err) }
	got, err := evalWithNative(t, "optionalNumber()", registry)
	if err != nil || got.Kind() != KindNull {
		t.Fatalf("omitted optional argument = %v, %v; want null", got, err)
	}
}


func TestLazyNativeFunctionDoesNotForceUnusedArgument(t *testing.T) {
	registry := NewNativeRegistry()
	if err := registry.Register(&NativeFunction{
		Name: "lazyIgnore",
		Parameters: []NativeParameter{{Name: "value"}},
		Lazy: func(_ []*Thunk, _ *EvaluationContext) (Value, error) {
			return NumberFromInt64(42), nil
		},
	}); err != nil { t.Fatal(err) }
	got, err := evalWithNative(t, `lazyIgnore(error "must remain unused")`, registry)
	if err != nil || got.String() != "42" { t.Fatalf("lazy native call = %v, %v", got, err) }
}

func TestLazyNativeFunctionForcesAndValidatesOnlyDemandedArguments(t *testing.T) {
	registry := NewNativeRegistry()
	if err := registry.Register(&NativeFunction{
		Name: "lazyPick",
		Parameters: []NativeParameter{
			{Name: "unused", Validate: func(Value) error { return errors.New("unused validator ran") }},
			{Name: "selected", Validate: func(value Value) error {
				if value.Kind() != KindNumber { return ErrTypeMismatch }
				return nil
			}},
		},
		Lazy: func(arguments []*Thunk, context *EvaluationContext) (Value, error) {
			return arguments[1].Force(context)
		},
	}); err != nil { t.Fatal(err) }
	got, err := evalWithNative(t, `lazyPick(unused = error "unused", selected = 17)`, registry)
	if err != nil || got.String() != "17" { t.Fatalf("lazy native named call = %v, %v", got, err) }
}

func TestLazyNativeFunctionValidatorRunsWhenArgumentIsForced(t *testing.T) {
	registry := NewNativeRegistry()
	if err := registry.Register(&NativeFunction{
		Name: "lazyNumber",
		Parameters: []NativeParameter{{Name: "value", Validate: func(value Value) error {
			if value.Kind() != KindNumber { return ErrTypeMismatch }
			return nil
		}}},
		Lazy: func(arguments []*Thunk, context *EvaluationContext) (Value, error) {
			return arguments[0].Force(context)
		},
	}); err != nil { t.Fatal(err) }
	if _, err := evalWithNative(t, `lazyNumber("wrong")`, registry); !errors.Is(err, ErrNativeArgumentType) {
		t.Fatalf("lazy argument validation error = %v", err)
	}
}

func TestNativeInvocationHonorsCanceledEvaluationContext(t *testing.T) {
    hostContext, cancel := context.WithCancel(context.Background())
    cancel()
    evaluationContext := NewEvaluationContextWithContext(hostContext)
    called := false
    legacy := &NativeFunction{Name: "legacy", Implementation: func([]Value) (Value, error) { called = true; return NumberFromInt64(1), nil }}
    if _, err := legacy.Invoke(nil, evaluationContext); !errors.Is(err, context.Canceled) { t.Fatalf("legacy invoke error = %v, want context.Canceled", err) }
    if called { t.Fatal("legacy implementation ran after cancellation") }
    contextual := &NativeFunction{Name: "contextual", Contextual: func([]Value, *EvaluationContext) (Value, error) { called = true; return NumberFromInt64(1), nil }}
    if _, err := contextual.Invoke(nil, evaluationContext); !errors.Is(err, context.Canceled) { t.Fatalf("contextual invoke error = %v, want context.Canceled", err) }
    if called { t.Fatal("contextual implementation ran after cancellation") }
    lazy := &NativeFunction{Name: "lazy", Parameters: []NativeParameter{{Name: "value"}}, Lazy: func([]*Thunk, *EvaluationContext) (Value, error) { called = true; return NumberFromInt64(1), nil }}
    if _, err := lazy.InvokeWithThunks([]*Thunk{NewThunk(func(*EvaluationContext) (Value, error) { return NumberFromInt64(1), nil })}, evaluationContext); !errors.Is(err, context.Canceled) { t.Fatalf("lazy invoke error = %v, want context.Canceled", err) }
    if called { t.Fatal("lazy implementation ran after cancellation") }
}


func TestNativeFunctionEnforcesDeclarativeParameterTypes(t *testing.T) {
	registry := NewNativeRegistry()
	numberType := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	if err := registry.Register(&NativeFunction{
		Name: "typedNative",
		Parameters: []NativeParameter{{Name: "value", Type: &numberType}},
		Implementation: func(arguments []Value) (Value, error) { return arguments[0], nil },
	}); err != nil { t.Fatal(err) }
	if got, err := evalWithNative(t, "typedNative(42)", registry); err != nil || got.String() != "42" {
		t.Fatalf("valid typed native call = %v, %v", got, err)
	}
	if _, err := evalWithNative(t, `typedNative("42")`, registry); !errors.Is(err, ErrNativeArgumentType) {
		t.Fatalf("invalid typed native call error = %v", err)
	}
}

func TestNativeRegistryClonesDeclarativeFunctionTypeMetadata(t *testing.T) {
	registry := NewNativeRegistry()
	numberType := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	returnType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	fn := &NativeFunction{
		Name: "typedDescriptor",
		Parameters: []NativeParameter{{Name: "value", Type: &numberType}},
		ReturnType: &returnType,
		Implementation: func([]Value) (Value, error) { return TextValue("ok"), nil },
	}
	if err := registry.Register(fn); err != nil { t.Fatal(err) }
	numberType.Name = "text"
	returnType.Name = "number"
	fn.Parameters[0].Type.Name = "logical"
	fn.ReturnType.Name = "logical"
	registered, err := registry.Get("typedDescriptor")
	if err != nil { t.Fatal(err) }
	if got := registered.FunctionType().String(); got != "function(value: number) as text" {
		t.Fatalf("registered signature was mutated: %s", got)
	}
	registered.Parameters[0].Type.Name = "logical"
	registered.ReturnType.Name = "logical"
	again, err := registry.Get("typedDescriptor")
	if err != nil { t.Fatal(err) }
	if got := again.FunctionType().String(); got != "function(value: number) as text" {
		t.Fatalf("lookup metadata mutation escaped registry: %s", got)
	}
}


func TestNativeFunctionEnforcesDeclarativeReturnType(t *testing.T) {
	registry := NewNativeRegistry()
	numberType := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	if err := registry.Register(&NativeFunction{
		Name: "wrongNativeResult",
		ReturnType: &numberType,
		Implementation: func([]Value) (Value, error) { return TextValue("not a number"), nil },
	}); err != nil { t.Fatal(err) }
	if _, err := evalWithNative(t, "wrongNativeResult()", registry); !errors.Is(err, ErrNativeReturnType) {
		t.Fatalf("invalid native return error = %v", err)
	}
}


func TestLazyNativeFunctionTypeValidationIsDemandDriven(t *testing.T) {
	registry := NewNativeRegistry()
	numberType := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	if err := registry.Register(&NativeFunction{
		Name: "lazyTyped",
		Parameters: []NativeParameter{{Name: "value", Type: &numberType}},
		Lazy: func(arguments []*Thunk, context *EvaluationContext) (Value, error) {
			return NumberFromInt64(42), nil
		},
	}); err != nil { t.Fatal(err) }
	if got, err := evalWithNative(t, `lazyTyped("not forced")`, registry); err != nil || got.String() != "42" {
		t.Fatalf("unused typed native argument was forced: %v, %v", got, err)
	}

	registry = NewNativeRegistry()
	if err := registry.Register(&NativeFunction{
		Name: "lazyTypedPick",
		Parameters: []NativeParameter{{Name: "value", Type: &numberType}},
		Lazy: func(arguments []*Thunk, context *EvaluationContext) (Value, error) {
			return arguments[0].Force(context)
		},
	}); err != nil { t.Fatal(err) }
	if _, err := evalWithNative(t, `lazyTypedPick("wrong")`, registry); !errors.Is(err, ErrNativeArgumentType) {
		t.Fatalf("demanded typed native argument error = %v", err)
	}
}


func TestNativeOptionalParameterDistinguishesOmissionFromNull(t *testing.T) {
	registry := NewNativeRegistry()
	err := registry.Register(&NativeFunction{
		Name: "optionalNumber",
		Parameters: []NativeParameter{{
			Name: "value",
			Optional: true,
			Validate: func(value Value) error {
				if value.Kind() != KindNumber { return ErrTypeMismatch }
				return nil
			},
		}},
		Implementation: func(arguments []Value) (Value, error) { return arguments[0], nil },
	})
	if err != nil { t.Fatal(err) }
	if got, err := evalWithNative(t, "optionalNumber()", registry); err != nil || got.Kind() != KindNull {
		t.Fatalf("omitted optional native argument = %v, %v", got, err)
	}
	if _, err := evalWithNative(t, "optionalNumber(null)", registry); !errors.Is(err, ErrNativeArgumentType) {
		t.Fatalf("explicit null should be validated, got %v", err)
	}
}


func TestLazyNativeOptionalArgumentDistinguishesOmissionFromNull(t *testing.T) {
	registry := NewNativeRegistry()
	if err := registry.Register(&NativeFunction{
		Name: "lazyOptionalNumber",
		Parameters: []NativeParameter{
			{Name: "optional", Optional: true, Validate: func(value Value) error {
				if value.Kind() != KindNumber { return ErrTypeMismatch }
				return nil
			}},
			{Name: "required"},
		},
		Lazy: func(arguments []*Thunk, context *EvaluationContext) (Value, error) {
			omitted, err := arguments[0].Force(context)
			if err != nil { return Value{}, err }
			if omitted.Kind() != KindNull { return Value{}, errors.New("omitted optional argument was not null") }
			return arguments[1].Force(context)
		},
	}); err != nil { t.Fatal(err) }

	got, err := evalWithNative(t, "lazyOptionalNumber(required = 9)", registry)
	if err != nil || got.String() != "9" {
		t.Fatalf("omitted lazy optional argument = %v, %v", got, err)
	}
	if _, err := evalWithNative(t, "lazyOptionalNumber(optional = null, required = 9)", registry); !errors.Is(err, ErrNativeArgumentType) {
		t.Fatalf("explicit null lazy argument should be validated, got %v", err)
	}
}


func TestLazyNativeFunctionDoesNotForceUnusedArguments(t *testing.T) {
	registry := NewNativeRegistry()
	if err := registry.Register(&NativeFunction{
		Name: "lazyPickFirst",
		Parameters: []NativeParameter{{Name: "first"}, {Name: "unused"}},
		Lazy: func(arguments []*Thunk, context *EvaluationContext) (Value, error) {
			return arguments[0].Force(context)
		},
	}); err != nil { t.Fatal(err) }

	got, err := evalWithNative(t, "lazyPickFirst(7, 1 / 0)", registry)
	if err != nil || got.String() != "7" {
		t.Fatalf("lazy native call evaluated unused argument: %v, %v", got, err)
	}
}

func TestLazyNativeFunctionMemoizesForcedArgumentValidation(t *testing.T) {
	calls := 0
	fn := &NativeFunction{
		Name: "lazyMemoized",
		Parameters: []NativeParameter{{
			Name: "value",
			Validate: func(value Value) error {
				calls++
				if value.Kind() != KindNumber { return ErrTypeMismatch }
				return nil
			},
		}},
		Lazy: func(arguments []*Thunk, context *EvaluationContext) (Value, error) {
			first, err := arguments[0].Force(context)
			if err != nil { return Value{}, err }
			second, err := arguments[0].Force(context)
			if err != nil { return Value{}, err }
			if first.String() != second.String() { return Value{}, errors.New("memoized argument changed between forces") }
			return second, nil
		},
	}
	sourceCalls := 0
	source := NewThunk(func(*EvaluationContext) (Value, error) {
		sourceCalls++
		return NumberFromInt64(11), nil
	})
	got, err := fn.InvokeWithThunks([]*Thunk{source}, NewEvaluationContext())
	if err != nil || got.String() != "11" {
		t.Fatalf("lazy native result = %v, %v", got, err)
	}
	if sourceCalls != 1 { t.Fatalf("source thunk evaluated %d times, want 1", sourceCalls) }
	if calls != 1 { t.Fatalf("argument validator ran %d times, want 1", calls) }
}


func TestLazyNativeFunctionMemoizesArgumentErrors(t *testing.T) {
	sentinel := errors.New("argument source failed")
	sourceCalls := 0
	validationCalls := 0
	fn := &NativeFunction{
		Name: "lazyErrorMemo",
		Parameters: []NativeParameter{{
			Name: "value",
			Validate: func(Value) error {
				validationCalls++
				return nil
			},
		}},
		Lazy: func(arguments []*Thunk, context *EvaluationContext) (Value, error) {
			_, firstErr := arguments[0].Force(context)
			_, secondErr := arguments[0].Force(context)
			if !errors.Is(firstErr, sentinel) {
				return Value{}, errors.New("first force did not preserve source error")
			}
			if firstErr != secondErr {
				return Value{}, errors.New("repeated force did not return memoized error")
			}
			return Value{}, firstErr
		},
	}
	source := NewThunk(func(*EvaluationContext) (Value, error) {
		sourceCalls++
		return Value{}, sentinel
	})
	_, err := fn.InvokeWithThunks([]*Thunk{source}, NewEvaluationContext())
	if !errors.Is(err, sentinel) {
		t.Fatalf("lazy native invocation error = %v, want original source error", err)
	}
	if sourceCalls != 1 {
		t.Fatalf("source thunk evaluated %d times, want 1", sourceCalls)
	}
	if validationCalls != 0 {
		t.Fatalf("validator ran %d times after source failure, want 0", validationCalls)
	}
}

func TestLazyNativeFunctionMemoizesValidationErrors(t *testing.T) {
	validationErr := errors.New("rejected argument")
	sourceCalls := 0
	validationCalls := 0
	fn := &NativeFunction{
		Name: "lazyValidationErrorMemo",
		Parameters: []NativeParameter{{
			Name: "value",
			Validate: func(Value) error {
				validationCalls++
				return validationErr
			},
		}},
		Lazy: func(arguments []*Thunk, context *EvaluationContext) (Value, error) {
			_, firstErr := arguments[0].Force(context)
			_, secondErr := arguments[0].Force(context)
			if !errors.Is(firstErr, ErrNativeArgumentType) {
				return Value{}, errors.New("first force did not report native argument type error")
			}
			if firstErr != secondErr {
				return Value{}, errors.New("repeated force did not return memoized validation error")
			}
			return Value{}, firstErr
		},
	}
	source := NewThunk(func(*EvaluationContext) (Value, error) {
		sourceCalls++
		return NumberFromInt64(3), nil
	})
	_, err := fn.InvokeWithThunks([]*Thunk{source}, NewEvaluationContext())
	if !errors.Is(err, ErrNativeArgumentType) {
		t.Fatalf("lazy native validation error = %v, want ErrNativeArgumentType", err)
	}
	if sourceCalls != 1 {
		t.Fatalf("source thunk evaluated %d times, want 1", sourceCalls)
	}
	if validationCalls != 1 {
		t.Fatalf("validator ran %d times, want 1", validationCalls)
	}
}


func TestNativeInvocationModesEnforceReturnTypeConsistently(t *testing.T) {
	numberType := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	tests := []struct {
		name string
		configure func(*NativeFunction)
	}{
		{
			name: "eager",
			configure: func(fn *NativeFunction) {
				fn.Implementation = func([]Value) (Value, error) { return TextValue("wrong"), nil }
			},
		},
		{
			name: "contextual",
			configure: func(fn *NativeFunction) {
				fn.Contextual = func([]Value, *EvaluationContext) (Value, error) {
					return TextValue("wrong"), nil
				}
			},
		},
		{
			name: "lazy",
			configure: func(fn *NativeFunction) {
				fn.Lazy = func([]*Thunk, *EvaluationContext) (Value, error) {
					return TextValue("wrong"), nil
				}
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fn := &NativeFunction{Name: "typedResult", ReturnType: &numberType}
			test.configure(fn)
			var got Value
			var err error
			if test.name == "lazy" {
				got, err = fn.InvokeWithThunks(nil, NewEvaluationContext())
			} else {
				got, err = fn.Invoke(nil, NewEvaluationContext())
			}
			if !errors.Is(err, ErrNativeReturnType) {
				t.Fatalf("invocation result = %v, error = %v; want ErrNativeReturnType", got, err)
			}
		})
	}
}

func TestLazyNativeInvocationPreservesMErrorBeforeReturnTypeCheck(t *testing.T) {
	numberType := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	fn := &NativeFunction{
		Name: "lazyErrorResult",
		ReturnType: &numberType,
		Lazy: func([]*Thunk, *EvaluationContext) (Value, error) {
			return ErrorValue("expected M error", TextValue("expected M error")), nil
		},
	}
	_, err := fn.InvokeWithThunks(nil, NewEvaluationContext())
	var mError *MError
	if err == nil || !errors.As(err, &mError) {
		t.Fatalf("lazy M error result = %v (%T), want *MError", err, err)
	}
	if reason, found := mError.Record.Field("Reason"); !found || reason.String() != `"expected M error"` {
		t.Fatalf("lazy M error reason = %v found=%v, want original reason", reason, found)
	}
}


func TestNativeAndClosureCallsShareNamedArgumentBindingSemantics(t *testing.T) {
	registry := NewNativeRegistry()
	if err := registry.Register(&NativeFunction{
		Name: "pick",
		Parameters: []NativeParameter{{Name: "first"}, {Name: "second"}},
		Implementation: func(arguments []Value) (Value, error) { return arguments[0], nil },
	}); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		source string
		want string
		wantError bool
	}{
		{
			name: "reordered named arguments",
			source: "let pick = (first, second) => first in pick(second = 2, first = 1)",
			want: "1",
		},
		{
			name: "duplicate named argument",
			source: "let pick = (first, second) => first in pick(first = 1, first = 2)",
			wantError: true,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			nativeSource := strings.Replace(test.source,
				"let pick = (first, second) => first in pick",
				"pick", 1)
			if test.wantError {
				_, closureDiagnostics := parser.Parse(test.source)
				_, nativeDiagnostics := parser.Parse(nativeSource)
				if len(closureDiagnostics) == 0 && len(nativeDiagnostics) == 0 {
					t.Fatalf("expected parse diagnostics for duplicate named arguments; closure=%v native=%v", closureDiagnostics, nativeDiagnostics)
				}
				return
			}
			closureValue, closureErr := evaluateSource(t, test.source)
			nativeValue, nativeErr := evalWithNative(t, nativeSource, registry)
			if closureErr != nil || nativeErr != nil {
				t.Fatalf("call errors: closure=%v native=%v", closureErr, nativeErr)
			}
			if closureValue.String() != test.want || nativeValue.String() != test.want {
				t.Fatalf("call results: closure=%v native=%v; want %s", closureValue, nativeValue, test.want)
			}
		})
	}
}


func TestNativeInvocationModesRejectInvalidResultsConsistently(t *testing.T) {
	tests := []struct {
		name      string
		configure func(*NativeFunction)
		invoke    func(*NativeFunction) (Value, error)
	}{
		{
			name: "eager",
			configure: func(fn *NativeFunction) {
				fn.Implementation = func([]Value) (Value, error) { return Value{}, nil }
			},
			invoke: func(fn *NativeFunction) (Value, error) {
				return fn.Invoke(nil, NewEvaluationContext())
			},
		},
		{
			name: "lazy",
			configure: func(fn *NativeFunction) {
				fn.Lazy = func([]*Thunk, *EvaluationContext) (Value, error) { return Value{}, nil }
			},
			invoke: func(fn *NativeFunction) (Value, error) {
				return fn.InvokeWithThunks(nil, NewEvaluationContext())
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fn := &NativeFunction{Name: "invalidResult"}
			test.configure(fn)
			if _, err := test.invoke(fn); !errors.Is(err, ErrInvalidNativeFunction) {
				t.Fatalf("invalid result error = %v, want ErrInvalidNativeFunction", err)
			}
		})
	}
}


func TestNativeFunctionRequiresExactlyOneImplementationMode(t *testing.T) {
	implementation := func([]Value) (Value, error) { return NullValue(), nil }
	contextual := func([]Value, *EvaluationContext) (Value, error) { return NullValue(), nil }
	lazy := func([]*Thunk, *EvaluationContext) (Value, error) { return NullValue(), nil }
	tests := []struct {
		name string
		fn   *NativeFunction
	}{
		{name: "none", fn: &NativeFunction{Name: "none"}},
		{name: "eager and contextual", fn: &NativeFunction{Name: "bothEager", Implementation: implementation, Contextual: contextual}},
		{name: "eager and lazy", fn: &NativeFunction{Name: "bothLazy", Implementation: implementation, Lazy: lazy}},
		{name: "contextual and lazy", fn: &NativeFunction{Name: "bothContextual", Contextual: contextual, Lazy: lazy}},
		{name: "all modes", fn: &NativeFunction{Name: "allModes", Implementation: implementation, Contextual: contextual, Lazy: lazy}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := test.fn.validateSignature(); !errors.Is(err, ErrInvalidNativeFunction) {
				t.Fatalf("validateSignature() error = %v, want ErrInvalidNativeFunction", err)
			}
			if err := NewNativeRegistry().Register(test.fn); !errors.Is(err, ErrInvalidNativeFunction) {
				t.Fatalf("Register() error = %v, want ErrInvalidNativeFunction", err)
			}
		})
	}
}


func TestEagerNativeCallValidatesShapeBeforeEvaluatingArguments(t *testing.T) {
	registry := NewNativeRegistry()
	argumentEvaluated := false
	if err := registry.Register(&NativeFunction{
		Name: "markArgument",
		Implementation: func([]Value) (Value, error) {
			argumentEvaluated = true
			return NumberFromInt64(1), nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := registry.Register(&NativeFunction{
		Name: "zeroArguments",
		Implementation: func([]Value) (Value, error) {
			return NumberFromInt64(0), nil
		},
	}); err != nil {
		t.Fatal(err)
	}

	_, err := evalWithNative(t, "zeroArguments(markArgument())", registry)
	if !errors.Is(err, ErrInvalidArity) {
		t.Fatalf("invalid eager call error = %v, want ErrInvalidArity", err)
	}
	if argumentEvaluated {
		t.Fatal("eager argument was evaluated before call-shape validation")
	}
}

func TestEagerNativeNamedArgumentsPreserveSourceEvaluationOrder(t *testing.T) {
	registry := NewNativeRegistry()
	var evaluationOrder []string
	for _, name := range []string{"firstValue", "secondValue"} {
		name := name
		if err := registry.Register(&NativeFunction{
			Name: name,
			Implementation: func([]Value) (Value, error) {
				evaluationOrder = append(evaluationOrder, name)
				if name == "firstValue" {
					return NumberFromInt64(1), nil
				}
				return NumberFromInt64(2), nil
			},
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := registry.Register(&NativeFunction{
		Name: "orderedPair",
		Parameters: []NativeParameter{{Name: "first"}, {Name: "second"}},
		Implementation: func(arguments []Value) (Value, error) {
			if arguments[0].String() != "1" || arguments[1].String() != "2" {
				t.Fatalf("ordered arguments = %v, want [1 2]", arguments)
			}
			return arguments[0], nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	got, err := evalWithNative(t, "orderedPair(second = secondValue(), first = firstValue())", registry)
	if err != nil || got.String() != "1" {
		t.Fatalf("named eager invocation = %v, %v", got, err)
	}
	if strings.Join(evaluationOrder, ",") != "secondValue,firstValue" {
		t.Fatalf("argument evaluation order = %v, want source order", evaluationOrder)
	}
}


func TestNativeInvocationDoesNotPublishResultAfterCancellation(t *testing.T) {
	for _, mode := range []string{"eager", "lazy"} {
		t.Run(mode, func(t *testing.T) {
			hostContext, cancel := context.WithCancel(context.Background())
			evaluationContext := NewEvaluationContextWithContext(hostContext)
			function := &NativeFunction{Name: "cancelDuringCall"}
			if mode == "eager" {
				function.Implementation = func([]Value) (Value, error) {
					cancel()
					return NumberFromInt64(42), nil
				}
				_, err := function.Invoke(nil, evaluationContext)
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("eager invocation error = %v, want context.Canceled", err)
				}
			} else {
				function.Lazy = func([]*Thunk, *EvaluationContext) (Value, error) {
					cancel()
					return NumberFromInt64(42), nil
				}
				_, err := function.InvokeWithThunks(nil, evaluationContext)
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("lazy invocation error = %v, want context.Canceled", err)
				}
			}
		})
	}
}


func TestPresenceAwareNativeFunctionDistinguishesOmittedAndExplicitNull(t *testing.T) {
	registry := NewNativeRegistry()
	if err := registry.Register(&NativeFunction{
		Name: "optionalPresence",
		Parameters: []NativeParameter{
			{Name: "first"},
			{Name: "middle", Optional: true},
			{Name: "last"},
		},
		PresenceAware: func(arguments []Value, supplied []bool, _ *EvaluationContext) (Value, error) {
			if len(arguments) != 3 || len(supplied) != 3 {
				t.Fatalf("normalized call shape: arguments=%d supplied=%v", len(arguments), supplied)
			}
			if arguments[1].Kind() != KindNull {
				t.Fatalf("middle value = %v, want null for both omitted and explicit-null cases", arguments[1])
			}
			return LogicalValue(supplied[1]), nil
		},
	}); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		source string
		want   bool
	}{
		{source: "optionalPresence(1, last = 3)", want: false},
		{source: "optionalPresence(1, middle = null, last = 3)", want: true},
		{source: "optionalPresence(last = 3, first = 1)", want: false},
	}
	for _, test := range tests {
		got, err := evalWithNative(t, test.source, registry)
		if err != nil {
			t.Fatalf("%s: %v", test.source, err)
		}
		actual, ok := got.Logical()
		if !ok || actual != test.want {
			t.Fatalf("%s = %v; want presence %t", test.source, got, test.want)
		}
	}
}

func TestPresenceAwareNativeFunctionReceivesDetachedPresenceBitmap(t *testing.T) {
	registry := NewNativeRegistry()
	calls := 0
	if err := registry.Register(&NativeFunction{
		Name: "mutatePresence",
		Parameters: []NativeParameter{{Name: "value", Optional: true}},
		PresenceAware: func(_ []Value, supplied []bool, _ *EvaluationContext) (Value, error) {
			calls++
			if len(supplied) != 1 || !supplied[0] {
				t.Fatalf("supplied = %v; want [true]", supplied)
			}
			supplied[0] = false
			return LogicalValue(true), nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	got, err := evalWithNative(t, "mutatePresence(value = null)", registry)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("calls = %d; want 1", calls)
	}
	if value, ok := got.Logical(); !ok || !value {
		t.Fatalf("result = %v; want true", got)
	}
}


func TestPresenceAwareNativeDirectInvokeNormalizesOmittedOptionalSuffix(t *testing.T) {
	function := &NativeFunction{
		Name: "directPresence",
		Parameters: []NativeParameter{{Name: "required"}, {Name: "optional", Optional: true}},
		PresenceAware: func(arguments []Value, supplied []bool, _ *EvaluationContext) (Value, error) {
			if len(arguments) != 2 || len(supplied) != 2 {
				t.Fatalf("direct normalized call: arguments=%d supplied=%v", len(arguments), supplied)
			}
			if arguments[1].Kind() != KindNull || supplied[1] {
				t.Fatalf("omitted optional = value:%v supplied:%v; want null/false", arguments[1], supplied[1])
			}
			return LogicalValue(true), nil
		},
	}
	got, err := function.Invoke([]Value{NumberFromInt64(7)}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if value, ok := got.Logical(); !ok || !value {
		t.Fatalf("direct invocation result = %v; want true", got)
	}
}


func TestNativeFunctionInstantiateSubstitutesParameterAndReturnContracts(t *testing.T) {
	variable := semantic.Type{Kind: semantic.TypeVariable, Name: "T"}
	function := &NativeFunction{
		Name: "identity",
		Parameters: []NativeParameter{{Name: "value", Type: &variable}},
		ReturnType: &variable,
		Implementation: func(arguments []Value) (Value, error) {
			return arguments[0], nil
		},
	}
	instantiated, err := function.Instantiate(map[string]semantic.Type{
		"T": {Kind: semantic.TypePrimitive, Name: "number"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := instantiated.FunctionType().String(), "function(value: number) as number"; got != want {
		t.Fatalf("instantiated signature = %s, want %s", got, want)
	}
	if got, want := function.FunctionType().String(), "function(value: T) as T"; got != want {
		t.Fatalf("original signature mutated = %s, want %s", got, want)
	}
	if _, err := instantiated.Invoke([]Value{TextValue("not a number")}, NewEvaluationContext()); !errors.Is(err, ErrNativeArgumentType) {
		t.Fatalf("instantiated argument error = %v, want ErrNativeArgumentType", err)
	}
	got, err := instantiated.Invoke([]Value{NumberFromInt64(7)}, NewEvaluationContext())
	if err != nil || got.String() != "7" {
		t.Fatalf("instantiated invocation = %v, %v", got, err)
	}
}

func TestNativeFunctionInstantiateSubstitutesNestedTypeMetadata(t *testing.T) {
	variable := semantic.Type{Kind: semantic.TypeVariable, Name: "T"}
	listOfT := semantic.Type{Kind: semantic.TypeList, Item: &variable}
	record := semantic.Type{Kind: semantic.TypeRecord, Open: true, Fields: []semantic.TypeField{
		{Name: "Values", Type: listOfT},
	}}
	function := &NativeFunction{
		Name: "acceptRecord",
		Parameters: []NativeParameter{{Name: "record", Type: &record}},
		Implementation: func(arguments []Value) (Value, error) { return arguments[0], nil },
	}
	instantiated, err := function.Instantiate(map[string]semantic.Type{
		"T": {Kind: semantic.TypePrimitive, Name: "number"},
	})
	if err != nil {
		t.Fatal(err)
	}
	actual, err := RecordValue(
		RecordField{Name: "Values", Value: ListValue(NumberFromInt64(1), NumberFromInt64(2))},
		RecordField{Name: "Extra", Value: TextValue("allowed")},
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := instantiated.Invoke([]Value{actual}, NewEvaluationContext()); err != nil {
		t.Fatalf("nested instantiated Record/List contract rejected valid value: %v", err)
	}
	invalid, err := RecordValue(
		RecordField{Name: "Values", Value: ListValue(TextValue("wrong"))},
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := instantiated.Invoke([]Value{invalid}, NewEvaluationContext()); !errors.Is(err, ErrNativeArgumentType) {
		t.Fatalf("nested instantiated contract error = %v, want ErrNativeArgumentType", err)
	}
}


func TestEvaluatorAutomaticallyInstantiatesGenericNativeFunction(t *testing.T) {
	variable := semantic.Type{Kind: semantic.TypeVariable, Name: "T"}
	registry := NewNativeRegistry()
	if err := registry.Register(&NativeFunction{
		Name: "genericIdentity",
		Parameters: []NativeParameter{{Name: "value", Type: &variable}},
		ReturnType: &variable,
		Implementation: func(arguments []Value) (Value, error) { return arguments[0], nil },
	}); err != nil {
		t.Fatal(err)
	}
	got, err := evalWithNative(t, "genericIdentity(42)", registry)
	if err != nil || got.String() != "42" {
		t.Fatalf("automatically specialized native call = %v, %v", got, err)
	}
	got, err = evalWithNative(t, `genericIdentity("text")`, registry)
	if err != nil || got.String() != `"text"` {
		t.Fatalf("text specialization = %v, %v", got, err)
	}
}

func TestEvaluatorGenericNativeReturnContractUsesInferredType(t *testing.T) {
	variable := semantic.Type{Kind: semantic.TypeVariable, Name: "T"}
	registry := NewNativeRegistry()
	if err := registry.Register(&NativeFunction{
		Name: "badGeneric",
		Parameters: []NativeParameter{{Name: "value", Type: &variable}},
		ReturnType: &variable,
		Implementation: func([]Value) (Value, error) { return TextValue("wrong"), nil },
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := evalWithNative(t, "badGeneric(42)", registry); !errors.Is(err, ErrNativeReturnType) {
		t.Fatalf("generic return contract error = %v, want ErrNativeReturnType", err)
	}
}


func TestNativeFunctionInfersNestedGenericTypesFromMaterializedArguments(t *testing.T) {
	variable := semantic.Type{Kind: semantic.TypeVariable, Name: "T"}
	listOfVariable := semantic.Type{Kind: semantic.TypeList, Item: &variable}
	function := &NativeFunction{
		Name: "firstGeneric",
		Parameters: []NativeParameter{{Name: "values", Type: &listOfVariable}},
		ReturnType: &variable,
		Implementation: func(arguments []Value) (Value, error) {
			items, ok := arguments[0].List()
			if !ok || len(items) == 0 {
				return Value{}, errors.New("expected a non-empty materialized list")
			}
			return items[0], nil
		},
	}
	actual := ListValue(NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3))
	instantiated, err := function.InstantiateForArguments([]Value{actual}, []bool{true}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if got, want := instantiated.FunctionType().String(), "function(values: list<number>) as number"; got != want {
		t.Fatalf("specialized nested signature = %s, want %s", got, want)
	}
	if _, err := instantiated.Invoke([]Value{ListValue(TextValue("wrong"))}, NewEvaluationContext()); !errors.Is(err, ErrNativeArgumentType) {
		t.Fatalf("nested generic argument error = %v, want ErrNativeArgumentType", err)
	}
}


func TestLazyNativeFunctionSpecializesFromCompletedThunkWithoutForcingPendingArguments(t *testing.T) {
	variable := semantic.Type{Kind: semantic.TypeVariable, Name: "T"}
	completed := NewThunk(func(*EvaluationContext) (Value, error) {
		return NumberFromInt64(12), nil
	})
	if _, err := completed.Force(NewEvaluationContext()); err != nil {
		t.Fatal(err)
	}
	pendingCalls := 0
	pending := NewThunk(func(*EvaluationContext) (Value, error) {
		pendingCalls++
		return TextValue("unused"), nil
	})
	function := &NativeFunction{
		Name: "lazyGeneric",
		Parameters: []NativeParameter{
			{Name: "known", Type: &variable},
			{Name: "unused", Type: &variable, Optional: true},
		},
		ReturnType: &variable,
		Lazy: func(arguments []*Thunk, context *EvaluationContext) (Value, error) {
			value, err := arguments[0].Force(context)
			if err != nil {
				return Value{}, err
			}
			return value, nil
		},
	}
	got, err := function.InvokeWithThunks([]*Thunk{completed, pending}, NewEvaluationContext())
	if err != nil || got.String() != "12" {
		t.Fatalf("lazy generic invocation = %v, %v", got, err)
	}
	if pendingCalls != 0 {
		t.Fatalf("generic inference forced pending thunk %d time(s)", pendingCalls)
	}
}

func TestLazyNativeFunctionUsesInferredReturnContract(t *testing.T) {
	variable := semantic.Type{Kind: semantic.TypeVariable, Name: "T"}
	argument := NewThunk(func(*EvaluationContext) (Value, error) {
		return NumberFromInt64(5), nil
	})
	if _, err := argument.Force(NewEvaluationContext()); err != nil {
		t.Fatal(err)
	}
	function := &NativeFunction{
		Name: "badLazyGeneric",
		Parameters: []NativeParameter{{Name: "value", Type: &variable}},
		ReturnType: &variable,
		Lazy: func([]*Thunk, *EvaluationContext) (Value, error) {
			return TextValue("wrong"), nil
		},
	}
	if _, err := function.InvokeWithThunks([]*Thunk{argument}, NewEvaluationContext()); !errors.Is(err, ErrNativeReturnType) {
		t.Fatalf("lazy inferred return contract error = %v, want ErrNativeReturnType", err)
	}
}


func TestLazyNativeGenericInferenceUsesStaticArgumentTypeWithoutForcing(t *testing.T) {
	variable := semantic.Type{Kind: semantic.TypeVariable, Name: "T"}
	registry := NewNativeRegistry()
	if err := registry.Register(&NativeFunction{
		Name: "lazyStatic",
		Parameters: []NativeParameter{{Name: "value", Type: &variable}},
		ReturnType: &variable,
		Lazy: func([]*Thunk, *EvaluationContext) (Value, error) {
			// Deliberately ignore the argument. Its expression must not run
			// merely because generic inference needs its type.
			return NumberFromInt64(7), nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	got, err := evalWithNative(t, "lazyStatic(1 / 0)", registry)
	if err != nil || got.String() != "7" {
		t.Fatalf("static lazy generic inference = %v, %v; want 7 without forcing division", got, err)
	}
}

func TestLazyNativeGenericStaticTypeControlsReturnContract(t *testing.T) {
	variable := semantic.Type{Kind: semantic.TypeVariable, Name: "T"}
	registry := NewNativeRegistry()
	if err := registry.Register(&NativeFunction{
		Name: "lazyStaticMismatch",
		Parameters: []NativeParameter{{Name: "value", Type: &variable}},
		ReturnType: &variable,
		Lazy: func([]*Thunk, *EvaluationContext) (Value, error) {
			return NumberFromInt64(7), nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := evalWithNative(t, `lazyStaticMismatch("text")`, registry); !errors.Is(err, ErrNativeReturnType) {
		t.Fatalf("static generic return contract error = %v, want ErrNativeReturnType", err)
	}
}

func TestThunkStaticTypeIsDetachedAndDoesNotForce(t *testing.T) {
	typeInfo := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	calls := 0
	thunk := NewTypedThunk(func(*EvaluationContext) (Value, error) {
		calls++
		return NumberFromInt64(1), nil
	}, typeInfo)
	typeInfo.Name = "text"
	got, ok := thunk.StaticType()
	if !ok || got.String() != "number" {
		t.Fatalf("static type = %v, %v; want detached number type", got, ok)
	}
	if calls != 0 || thunk.Status() != ThunkPending {
		t.Fatalf("static type inspection forced thunk: calls=%d state=%v", calls, thunk.Status())
	}
}

func TestNativeRegistryInstallIsAtomicOnConflict(t *testing.T) {
	registry := NewNativeRegistry()
	for _, name := range []string{"Alpha", "Beta"} {
		functionName := name
		if err := registry.Register(&NativeFunction{
			Name: functionName,
			Implementation: func([]Value) (Value, error) {
				return TextValue(functionName), nil
			},
		}); err != nil {
			t.Fatal(err)
		}
	}
	env := NewEnvironment(nil)
	if err := env.Define("Beta", TextValue("preexisting")); err != nil {
		t.Fatal(err)
	}
	if err := registry.Install(env); !errors.Is(err, ErrDuplicateBinding) {
		t.Fatalf("install conflict = %v, want ErrDuplicateBinding", err)
	}
	if env.HasLocal("Alpha") {
		t.Fatal("failed registry install partially installed Alpha")
	}
	if got, err := env.Get("Beta"); err != nil || got.String() != "\"preexisting\"" {
		t.Fatalf("preexisting Beta binding changed: %v, %v", got, err)
	}
}

func TestNativeRegistryInstallPublishesCompleteCallableSet(t *testing.T) {
	registry := NewNativeRegistry()
	for _, name := range []string{"Zulu", "Alpha", "Middle"} {
		functionName := name
		if err := registry.Register(&NativeFunction{
			Name: functionName,
			Implementation: func([]Value) (Value, error) {
				return TextValue(functionName), nil
			},
		}); err != nil {
			t.Fatal(err)
		}
	}
	env := NewEnvironment(nil)
	if err := registry.Install(env); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Alpha", "Middle", "Zulu"} {
		value, err := env.Get(name)
		if err != nil {
			t.Fatalf("installed %s: %v", name, err)
		}
		callable, ok := value.Function()
		if !ok {
			t.Fatalf("%s binding kind = %v, want function", name, value.Kind())
		}
		result, err := callable.Call(nil), error(nil)
		if err != nil || result.String() != "\""+name+"\"" {
			t.Fatalf("%s invocation = %v, %v", name, result, err)
		}
	}
}

func TestNativeRegistryRegisterBatchIsAtomic(t *testing.T) {
	registry := NewNativeRegistry()
	if err := registry.Register(&NativeFunction{
		Name: "Existing",
		Implementation: func([]Value) (Value, error) { return NullValue(), nil },
	}); err != nil {
		t.Fatal(err)
	}
	makeFunction := func(name string) *NativeFunction {
		return &NativeFunction{
			Name: name,
			Implementation: func([]Value) (Value, error) { return TextValue(name), nil },
		}
	}
	if err := registry.RegisterBatch([]*NativeFunction{makeFunction("New"), makeFunction("Existing")}); !errors.Is(err, ErrDuplicateNative) {
		t.Fatalf("batch conflict = %v, want ErrDuplicateNative", err)
	}
	if _, err := registry.Get("New"); !errors.Is(err, ErrUnknownNative) {
		t.Fatalf("partial registration found New: %v", err)
	}
	if err := registry.RegisterBatch([]*NativeFunction{makeFunction("A"), makeFunction("B")}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(registry.Names(), ","); got != "A,B,Existing" {
		t.Fatalf("registered names = %q", got)
	}
}

func TestNativeRegistryRegisterBatchRejectsDuplicatesAndInvalidEntries(t *testing.T) {
	registry := NewNativeRegistry()
	valid := func(name string) *NativeFunction {
		return &NativeFunction{Name: name, Implementation: func([]Value) (Value, error) {
			return NullValue(), nil
		}}
	}
	cases := []struct {
		name string
		batch []*NativeFunction
		want error
	}{
		{name: "duplicate within batch", batch: []*NativeFunction{valid("A"), valid("A")}, want: ErrDuplicateNative},
		{name: "nil entry", batch: []*NativeFunction{valid("A"), nil}, want: ErrInvalidNativeFunction},
		{name: "invalid signature", batch: []*NativeFunction{{Name: "Bad"}}, want: ErrInvalidNativeFunction},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if err := registry.RegisterBatch(test.batch); !errors.Is(err, test.want) {
				t.Fatalf("RegisterBatch error = %v, want %v", err, test.want)
			}
			if len(registry.Names()) != 0 {
				t.Fatalf("failed batch modified registry: %v", registry.Names())
			}
		})
	}
}

func TestNativeRegistryUnregisterDoesNotMutateInstalledEnvironment(t *testing.T) {
	registry := NewNativeRegistry()
	if err := registry.Register(&NativeFunction{
		Name: "Stable",
		Implementation: func([]Value) (Value, error) { return NumberFromInt64(42), nil },
	}); err != nil {
		t.Fatal(err)
	}
	env := NewEnvironment(nil)
	if err := registry.Install(env); err != nil {
		t.Fatal(err)
	}
	if err := registry.Unregister("Stable"); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Get("Stable"); !errors.Is(err, ErrUnknownNative) {
		t.Fatalf("unregistered lookup error = %v", err)
	}
	value, err := env.Get("Stable")
	if err != nil {
		t.Fatalf("installed environment lost its callable: %v", err)
	}
	callable, ok := value.Function()
	if !ok {
		t.Fatalf("installed value kind = %v, want function", value.Kind())
	}
	if got := callable.Call(nil).String(); got != "42" {
		t.Fatalf("installed callable result = %s, want 42", got)
	}
	if err := registry.Unregister("Stable"); !errors.Is(err, ErrUnknownNative) {
		t.Fatalf("repeated unregister error = %v, want ErrUnknownNative", err)
	}
}

func TestNativeRegistrySnapshotIsDetachedAndSorted(t *testing.T) {
	registry := NewNativeRegistry()
	typeInfo := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	for _, name := range []string{"Zulu", "Alpha"} {
		if err := registry.Register(&NativeFunction{
			Name: name,
			Parameters: []NativeParameter{{Name: "value", Type: &typeInfo}},
			Implementation: func([]Value) (Value, error) { return NullValue(), nil },
		}); err != nil {
			t.Fatal(err)
		}
	}
	snapshot := registry.Snapshot()
	if len(snapshot) != 2 || snapshot[0].Name != "Alpha" || snapshot[1].Name != "Zulu" {
		t.Fatalf("snapshot order = %#v", snapshot)
	}
	snapshot[0].Parameters[0].Type.Name = "text"
	snapshot[0].Name = "Mutated"
	got, err := registry.Get("Alpha")
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Alpha" || got.Parameters[0].Type.String() != "number" {
		t.Fatalf("snapshot mutation leaked into registry: %#v", got)
	}
}

func TestNativeRegistryConcurrentBatchRegisterSnapshotAndUnregister(t *testing.T) {
	registry := NewNativeRegistry()
	var workers sync.WaitGroup
	for worker := 0; worker < 8; worker++ {
		workers.Add(1)
		go func(worker int) {
			defer workers.Done()
			for index := 0; index < 100; index++ {
				name := fmt.Sprintf("worker_%d_%d", worker, index)
				function := &NativeFunction{
					Name: name,
					Implementation: func([]Value) (Value, error) { return NullValue(), nil },
				}
				if err := registry.RegisterBatch([]*NativeFunction{function}); err != nil {
					t.Errorf("register %s: %v", name, err)
					return
				}
				if _, err := registry.Get(name); err != nil {
					t.Errorf("get %s: %v", name, err)
					return
				}
				if len(registry.Snapshot()) == 0 {
					t.Error("snapshot unexpectedly empty after registration")
					return
				}
				if err := registry.Unregister(name); err != nil {
					t.Errorf("unregister %s: %v", name, err)
					return
				}
			}
		}(worker)
	}
	workers.Wait()
	if names := registry.Names(); len(names) != 0 {
		if len(names) > 5 {
			names = names[:5]
		}
		t.Fatalf("registry retained names after concurrent lifecycle: %v", names)
	}
}

func TestNativeRegistryUnregisterBatchIsAtomic(t *testing.T) {
	registry := NewNativeRegistry()
	for _, name := range []string{"A", "B", "C"} {
		if err := registry.Register(&NativeFunction{
			Name: name,
			Implementation: func([]Value) (Value, error) { return NullValue(), nil },
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := registry.UnregisterBatch([]string{"A", "Missing"}); !errors.Is(err, ErrUnknownNative) {
		t.Fatalf("batch removal error = %v, want ErrUnknownNative", err)
	}
	if got := strings.Join(registry.Names(), ","); got != "A,B,C" {
		t.Fatalf("failed batch removal changed registry: %s", got)
	}
	if err := registry.UnregisterBatch([]string{"A", "B"}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(registry.Names(), ","); got != "C" {
		t.Fatalf("successful batch removal left %s", got)
	}
	if err := registry.UnregisterBatch([]string{"C", "C"}); !errors.Is(err, ErrDuplicateNative) {
		t.Fatalf("duplicate removal name error = %v, want ErrDuplicateNative", err)
	}
	if got := strings.Join(registry.Names(), ","); got != "C" {
		t.Fatalf("duplicate batch removal changed registry: %s", got)
	}
}

func TestNativeRegistryRevisionTracksSuccessfulMutations(t *testing.T) {
	registry := NewNativeRegistry()
	if got := registry.Revision(); got != 0 {
		t.Fatalf("initial revision = %d, want 0", got)
	}
	makeFunction := func(name string, result int64) *NativeFunction {
		return &NativeFunction{
			Name: name,
			Implementation: func([]Value) (Value, error) { return NumberFromInt64(result), nil },
		}
	}
	if err := registry.RegisterBatch([]*NativeFunction{makeFunction("A", 1), makeFunction("B", 2)}); err != nil {
		t.Fatal(err)
	}
	if got := registry.Revision(); got != 1 {
		t.Fatalf("batch registration revision = %d, want 1", got)
	}
	if err := registry.Register(makeFunction("A", 3)); !errors.Is(err, ErrDuplicateNative) {
		t.Fatalf("duplicate registration error = %v", err)
	}
	if got := registry.Revision(); got != 1 {
		t.Fatalf("failed registration advanced revision to %d", got)
	}
	if err := registry.ReplaceBatch([]*NativeFunction{makeFunction("A", 10), makeFunction("C", 30)}); err != nil {
		t.Fatal(err)
	}
	if got := registry.Revision(); got != 2 {
		t.Fatalf("replacement revision = %d, want 2", got)
	}
	if err := registry.UnregisterBatch([]string{"B", "C"}); err != nil {
		t.Fatal(err)
	}
	if got := registry.Revision(); got != 3 {
		t.Fatalf("batch removal revision = %d, want 3", got)
	}
	if err := registry.Unregister("A"); err != nil {
		t.Fatal(err)
	}
	if got := registry.Revision(); got != 4 {
		t.Fatalf("single removal revision = %d, want 4", got)
	}
}

func TestNativeRegistryReplaceBatchIsAtomicAndReplacesImplementation(t *testing.T) {
	registry := NewNativeRegistry()
	makeFunction := func(name string, result int64) *NativeFunction {
		return &NativeFunction{
			Name: name,
			Implementation: func([]Value) (Value, error) { return NumberFromInt64(result), nil },
		}
	}
	if err := registry.RegisterBatch([]*NativeFunction{makeFunction("A", 1), makeFunction("B", 2)}); err != nil {
		t.Fatal(err)
	}
	if err := registry.ReplaceBatch([]*NativeFunction{makeFunction("A", 10), {Name: "Invalid"}}); !errors.Is(err, ErrInvalidNativeFunction) {
		t.Fatalf("invalid replacement error = %v, want ErrInvalidNativeFunction", err)
	}
	if got := registry.Revision(); got != 1 {
		t.Fatalf("failed replacement revision = %d, want 1", got)
	}
	a, err := registry.Get("A")
	if err != nil {
		t.Fatal(err)
	}
	if got := a.Call(nil).String(); got != "1" {
		t.Fatalf("failed replacement changed A result to %s", got)
	}
	if err := registry.ReplaceBatch([]*NativeFunction{makeFunction("A", 10), makeFunction("C", 30)}); err != nil {
		t.Fatal(err)
	}
	a, err = registry.Get("A")
	if err != nil {
		t.Fatal(err)
	}
	if got := a.Call(nil).String(); got != "10" {
		t.Fatalf("replacement A result = %s, want 10", got)
	}
	if _, err := registry.Get("B"); err != nil {
		t.Fatalf("replacement unexpectedly removed unrelated B: %v", err)
	}
}

func TestNativeRegistryVersionedSnapshotKeepsRevisionAndDescriptorsConsistent(t *testing.T) {
	registry := NewNativeRegistry()
	makeFunction := func(name string, result int64) *NativeFunction {
		return &NativeFunction{
			Name: name,
			Implementation: func([]Value) (Value, error) { return NumberFromInt64(result), nil },
		}
	}
	if err := registry.RegisterBatch([]*NativeFunction{makeFunction("Z", 1), makeFunction("A", 2)}); err != nil {
		t.Fatal(err)
	}
	snapshot := registry.VersionedSnapshot()
	if snapshot.Revision != 1 || len(snapshot.Functions) != 2 {
		t.Fatalf("snapshot revision/functions = %d/%d", snapshot.Revision, len(snapshot.Functions))
	}
	if snapshot.Functions[0].Name != "A" || snapshot.Functions[1].Name != "Z" {
		t.Fatalf("snapshot order = %s, %s", snapshot.Functions[0].Name, snapshot.Functions[1].Name)
	}
	if err := registry.ReplaceBatch([]*NativeFunction{makeFunction("A", 20)}); err != nil {
		t.Fatal(err)
	}
	if snapshot.Revision != 1 || snapshot.Functions[0].Call(nil).String() != "2" {
		t.Fatal("previous snapshot changed after registry replacement")
	}
	if got := registry.Revision(); got != 2 {
		t.Fatalf("live registry revision = %d, want 2", got)
	}
}

func TestNativeRegistryInstallVersionedReturnsInstalledRevision(t *testing.T) {
	registry := NewNativeRegistry()
	if err := registry.Register(&NativeFunction{
		Name: "versioned",
		Implementation: func([]Value) (Value, error) { return NumberFromInt64(7), nil },
	}); err != nil {
		t.Fatal(err)
	}
	environment := NewEnvironment(nil)
	revision, err := registry.InstallVersioned(environment)
	if err != nil {
		t.Fatal(err)
	}
	if revision != registry.Revision() || revision != 1 {
		t.Fatalf("installed revision = %d, registry revision = %d", revision, registry.Revision())
	}
	value, err := environment.Get("versioned")
	if err != nil {
		t.Fatal(err)
	}
	callable, ok := value.Function()
	if !ok || callable.Call(nil).String() != "7" {
		t.Fatalf("installed callable = %v, want function returning 7", value)
	}
	if err := registry.ReplaceBatch([]*NativeFunction{{
		Name: "versioned",
		Implementation: func([]Value) (Value, error) { return NumberFromInt64(8), nil },
	}}); err != nil {
		t.Fatal(err)
	}
	if revision == registry.Revision() {
		t.Fatal("registry mutation did not advance revision after installation")
	}
	if got := callable.Call(nil).String(); got != "7" {
		t.Fatalf("existing environment callable changed to %s after registry update", got)
	}
}

func TestNativeRegistryInstallVersionedConflictDoesNotReportInstalledRevision(t *testing.T) {
	registry := NewNativeRegistry()
	if err := registry.Register(&NativeFunction{
		Name: "conflict",
		Implementation: func([]Value) (Value, error) { return NullValue(), nil },
	}); err != nil {
		t.Fatal(err)
	}
	environment := NewEnvironment(nil)
	if err := environment.Define("conflict", TextValue("existing")); err != nil {
		t.Fatal(err)
	}
	revision, err := registry.InstallVersioned(environment)
	if !errors.Is(err, ErrDuplicateBinding) {
		t.Fatalf("install conflict = %v, want ErrDuplicateBinding", err)
	}
	if revision != 0 {
		t.Fatalf("failed install reported revision %d, want 0", revision)
	}
	if environment.HasLocal("conflict") {
		value, getErr := environment.Get("conflict")
		if getErr != nil || value.String() != "\"existing\"" {
			t.Fatalf("failed install changed existing binding: %v, %v", value, getErr)
		}
	}
}
