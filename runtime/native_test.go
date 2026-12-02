package runtime

import (
	"context"
	"errors"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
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
    evaluationContext := NewEvaluationContext(hostContext)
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
