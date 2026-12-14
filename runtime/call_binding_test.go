package runtime

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/parser"
	"github.com/jilieryuyi/go-m/semantic"
)

func TestSharedCallBinderSupportsNamedOptionalOmission(t *testing.T) {
	parameters := []callParameter{
		{name: "first"},
		{name: "middle", optional: true},
		{name: "last"},
	}
	callArguments := []*ast.Argument{
		{Name: &ast.Identifier{Name: "first"}, Value: &ast.Literal{}},
		{Name: &ast.Identifier{Name: "last"}, Value: &ast.Literal{}},
	}
	values := []Value{NumberFromInt64(1), NumberFromInt64(3)}
	ordered, err := bindCallArguments(parameters, callArguments, values)
	if err != nil { t.Fatal(err) }
	if len(ordered) != 3 { t.Fatalf("bound argument count = %d", len(ordered)) }
	if n, ok := ordered[0].Number(); !ok || n.RatString() != "1" { t.Fatalf("first = %v", ordered[0]) }
	if ordered[1].Kind() != KindNull { t.Fatalf("omitted optional = %v, want null", ordered[1]) }
	if n, ok := ordered[2].Number(); !ok || n.RatString() != "3" { t.Fatalf("last = %v", ordered[2]) }
}

func TestSharedCallBinderRejectsPositionalAfterNamed(t *testing.T) {
	parameters := []callParameter{{name: "first"}, {name: "second"}}
	callArguments := []*ast.Argument{
		{Name: &ast.Identifier{Name: "second"}, Value: &ast.Literal{}},
		{Value: &ast.Literal{}},
	}
	_, err := bindCallArguments(parameters, callArguments, []Value{NumberFromInt64(2), NumberFromInt64(1)})
	if err == nil || !strings.Contains(err.Error(), "positional argument cannot follow a named argument") {
		t.Fatalf("positional-after-named error = %v", err)
	}
}

func TestClosureNamedArgumentsCanOmitOptionalMiddleParameter(t *testing.T) {
	got, err := evaluateSource(t, "let f = (first, optional middle, last) => last in f(1, last = 3)")
	if err != nil || got.String() != "3" {
		t.Fatalf("optional middle parameter binding = %v, %v", got, err)
	}
}

func TestNativeNamedArgumentsUseSharedBinder(t *testing.T) {
	got := evalTypeLibrary(t, `Text.Start(count = 2, text = "abcd")`)
	if got.String() != `"ab"` {
		t.Fatalf("named native invocation = %v", got)
	}
}


func TestBindClosureArgumentThunksKeepsOptionalParameterLazy(t *testing.T) {
	parameters := []*ast.Parameter{
		{Name: &ast.Identifier{Name: "first"}},
		{Name: &ast.Identifier{Name: "middle"}, Optional: true},
		{Name: &ast.Identifier{Name: "last"}},
	}
	first := NewThunk(func(*EvaluationContext) (Value, error) { return NumberFromInt64(1), nil })
	last := NewThunk(func(*EvaluationContext) (Value, error) { return NumberFromInt64(3), nil })
	arguments := []*ast.Argument{
		{Name: &ast.Identifier{Name: "first"}, Value: &ast.Literal{}},
		{Name: &ast.Identifier{Name: "last"}, Value: &ast.Literal{}},
	}
	ordered, err := bindClosureArgumentThunks(parameters, arguments, []*Thunk{first, last})
	if err != nil { t.Fatal(err) }
	if len(ordered) != 3 { t.Fatalf("thunk count = %d", len(ordered)) }
	if ordered[1] != nil { t.Fatalf("omitted optional thunk = %v, want nil presence marker", ordered[1]) }
}


func BenchmarkBindCallArgumentsNamed(b *testing.B) {
	const count = 128
	parameters := make([]callParameter, count)
	arguments := make([]*ast.Argument, count)
	values := make([]Value, count)
	for i := 0; i < count; i++ {
		name := fmt.Sprintf("parameter_%d", i)
		parameters[i] = callParameter{name: name}
		arguments[i] = &ast.Argument{Name: &ast.Identifier{Name: name}, Value: &ast.Literal{}}
		values[i] = NumberFromInt64(int64(i))
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := bindCallArguments(parameters, arguments, values); err != nil {
			b.Fatal(err)
		}
	}
}


// Both eager and thunk binders must reject ambiguous callable signatures before
// attempting to resolve named arguments. Otherwise duplicate names silently
// resolve to whichever parameter happened to be inserted first.
func TestCallBindersRejectDuplicateParameterNames(t *testing.T) {
	parameters := []callParameter{{name: "value"}, {name: "value", optional: true}}
	argument := &ast.Argument{Name: &ast.Identifier{Name: "value"}, Value: &ast.Literal{}}

	if _, err := bindCallArguments(parameters, []*ast.Argument{argument}, []Value{NumberFromInt64(1)}); err == nil || !strings.Contains(err.Error(), "duplicate callable parameter") {
		t.Fatalf("eager binder duplicate-signature error = %v", err)
	}
	thunk := NewThunk(func(*EvaluationContext) (Value, error) { return NumberFromInt64(1), nil })
	if _, err := bindCallArgumentThunks(parameters, []*ast.Argument{argument}, []*Thunk{thunk}); err == nil || !strings.Contains(err.Error(), "duplicate callable parameter") {
		t.Fatalf("thunk binder duplicate-signature error = %v", err)
	}
}

func TestCallBindersRejectEmptyParameterNames(t *testing.T) {
	parameters := []callParameter{{name: ""}}
	if _, err := bindCallArguments(parameters, nil, nil); err == nil || !strings.Contains(err.Error(), "empty name") {
		t.Fatalf("eager binder empty-name error = %v", err)
	}
	if _, err := bindCallArgumentThunks(parameters, nil, nil); err == nil || !strings.Contains(err.Error(), "empty name") {
		t.Fatalf("thunk binder empty-name error = %v", err)
	}
}

func TestCallBindersMaterializeExplicitNullAndOmittedOptionalAsNull(t *testing.T) {
	parameters := []callParameter{{name: "required"}, {name: "optional", optional: true}}
	arguments := []*ast.Argument{
		{Name: &ast.Identifier{Name: "required"}, Value: &ast.Literal{}},
		{Name: &ast.Identifier{Name: "optional"}, Value: &ast.Literal{}},
	}
	ordered, err := bindCallArguments(parameters, arguments, []Value{NumberFromInt64(1), NullValue()})
	if err != nil { t.Fatal(err) }
	if ordered[1].Kind() != KindNull { t.Fatalf("explicit null = %v", ordered[1]) }

	omitted, err := bindCallArguments(parameters, arguments[:1], []Value{NumberFromInt64(1)})
	if err != nil { t.Fatal(err) }
	if omitted[1].Kind() != KindNull { t.Fatalf("omitted optional = %v", omitted[1]) }
}


func TestCallArgumentThunksPreserveExplicitNullThunk(t *testing.T) {
	parameters := []callParameter{{name: "value", optional: true}}
	argument := &ast.Argument{Name: &ast.Identifier{Name: "value"}, Value: &ast.Literal{}}
	explicitNull := NewThunk(func(*EvaluationContext) (Value, error) { return NullValue(), nil })
	ordered, err := bindCallArgumentThunks(parameters, []*ast.Argument{argument}, []*Thunk{explicitNull})
	if err != nil { t.Fatal(err) }
	if len(ordered) != 1 || ordered[0] == nil { t.Fatalf("explicit null thunk was lost: %#v", ordered) }
	got, err := ordered[0].Force(NewEvaluationContext())
	if err != nil || got.Kind() != KindNull { t.Fatalf("explicit null thunk = %v, %v", got, err) }
}


func TestCallBinderPresenceTracksNamedArgumentAfterOmittedMiddle(t *testing.T) {
	parameters := []callParameter{{name: "first"}, {name: "middle", optional: true}, {name: "last"}}
	arguments := []*ast.Argument{
		{Value: &ast.Literal{}},
		{Name: &ast.Identifier{Name: "last"}, Value: &ast.Literal{}},
	}
	_, supplied, err := bindCallArgumentsWithPresence(parameters, arguments, []Value{NumberFromInt64(1), NumberFromInt64(3)})
	if err != nil { t.Fatal(err) }
	want := []bool{true, false, true}
	for i := range want {
		if supplied[i] != want[i] { t.Fatalf("presence = %v, want %v", supplied, want) }
	}
}


func TestSharedArgumentPositionBinderDrivesEagerAndLazyBinding(t *testing.T) {
	parameters := []callParameter{
		{name: "first"},
		{name: "middle", optional: true},
		{name: "last"},
	}
	arguments := []*ast.Argument{
		{Value: &ast.Literal{}},
		{Name: &ast.Identifier{Name: "last"}, Value: &ast.Literal{}},
	}

	positions, supplied, err := bindArgumentPositions(parameters, arguments)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(positions, []int{0, 2}) {
		t.Fatalf("argument positions = %v, want [0 2]", positions)
	}
	if !reflect.DeepEqual(supplied, []bool{true, false, true}) {
		t.Fatalf("presence = %v, want [true false true]", supplied)
	}

	eager, eagerPresence, err := bindCallArgumentsWithPresence(
		parameters, arguments, []Value{NumberFromInt64(1), NumberFromInt64(3)},
	)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(eagerPresence, supplied) {
		t.Fatalf("eager presence = %v, want %v", eagerPresence, supplied)
	}
	if eager[1].Kind() != KindNull {
		t.Fatalf("eager omitted optional = %v, want null", eager[1])
	}

	first := NewThunk(func(*EvaluationContext) (Value, error) { return NumberFromInt64(1), nil })
	last := NewThunk(func(*EvaluationContext) (Value, error) { return NumberFromInt64(3), nil })
	lazy, err := bindCallArgumentThunks(parameters, arguments, []*Thunk{first, last})
	if err != nil {
		t.Fatal(err)
	}
	if lazy[0] != first || lazy[1] != nil || lazy[2] != last {
		t.Fatalf("lazy binding = %#v, want [first nil last]", lazy)
	}
}


func TestEagerAndLazyBindersValidateCallShapeBeforeValues(t *testing.T) {
	parameters := []callParameter{{name: "value"}}
	_, eagerErr := bindCallArguments(parameters, []*ast.Argument{nil}, []Value{NumberFromInt64(1)})
	if eagerErr == nil || !strings.Contains(eagerErr.Error(), "invalid invocation argument") {
		t.Fatalf("eager malformed-call error = %v", eagerErr)
	}
	_, lazyErr := bindCallArgumentThunks(parameters, []*ast.Argument{nil}, []*Thunk{nil})
	if lazyErr == nil || !strings.Contains(lazyErr.Error(), "invalid invocation argument") {
		t.Fatalf("lazy malformed-call error = %v", lazyErr)
	}
}


func TestCallableSignatureProjectionSharesMetadataAndArity(t *testing.T) {
	closureParameters := []*ast.Parameter{
		{Name: &ast.Identifier{Name: "source"}},
		{Name: &ast.Identifier{Name: "optional"}, Optional: true},
		{Name: &ast.Identifier{Name: "destination"}},
	}
	nativeParameters := []NativeParameter{
		{Name: "source"},
		{Name: "optional", Optional: true},
		{Name: "destination"},
	}
	closureSignature, err := closureCallParameters(closureParameters)
	if err != nil {
		t.Fatal(err)
	}
	nativeSignature := nativeCallParameters(nativeParameters)
	if !reflect.DeepEqual(closureSignature, nativeSignature) {
		t.Fatalf("closure signature = %#v, native signature = %#v", closureSignature, nativeSignature)
	}
	if got := requiredCallParameters(closureSignature); got != 2 {
		t.Fatalf("required parameter count = %d, want 2", got)
	}

	arguments := []*ast.Argument{
		{Name: &ast.Identifier{Name: "destination"}, Value: &ast.Literal{}},
		{Name: &ast.Identifier{Name: "source"}, Value: &ast.Literal{}},
	}
	values := []Value{NumberFromInt64(3), NumberFromInt64(1)}
	closureBound, err := bindClosureArguments(closureParameters, arguments, values)
	if err != nil {
		t.Fatal(err)
	}
	nativeBound, err := bindNativeArguments(nativeParameters, arguments, values)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(closureBound, nativeBound) {
		t.Fatalf("closure bound values = %v, native bound values = %v", closureBound, nativeBound)
	}
	if closureBound[1].Kind() != KindNull {
		t.Fatalf("omitted optional argument = %v, want null", closureBound[1])
	}
}

func TestClosureSignatureProjectionRejectsMalformedAndDuplicateParameters(t *testing.T) {
	if _, err := closureCallParameters([]*ast.Parameter{{Name: nil}}); !errors.Is(err, ErrInvalidClosure) {
		t.Fatalf("malformed closure parameter error = %v, want ErrInvalidClosure", err)
	}
	duplicate := []*ast.Parameter{
		{Name: &ast.Identifier{Name: "same"}},
		{Name: &ast.Identifier{Name: "same"}, Optional: true},
	}
	if _, err := closureCallParameters(duplicate); !errors.Is(err, ErrDuplicateParameter) {
		t.Fatalf("duplicate closure parameter error = %v, want ErrDuplicateParameter", err)
	}
}

func TestRuntimeRejectsPositionalArgumentsAfterNamedForAllCallableKinds(t *testing.T) {
	anyType := semantic.AnyType()
	anyFunction := &NativeFunction{
		Name:       "Text.Start",
		Parameters: []NativeParameter{{Name: "text", Type: &anyType}, {Name: "count", Type: &anyType, Optional: true}},
		ReturnType: &anyType,
		Implementation: func([]Value) (Value, error) {
			return NullValue(), nil
		},
	}
	for _, test := range []struct {
		name        string
		source      string
		installation *NativeFunction
	}{
		{
			name:   "interpreted closure",
			source: "let f = (first, second) => first in f(second = 2, 1)",
		},
		{
			name:         "native function",
			source:       "Text.Start(count = 2, \"abcd\")",
			installation: anyFunction,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			program, diagnostics := parser.Parse(test.source)
			if len(diagnostics) != 0 {
				t.Fatalf("parse %q: %v", test.source, diagnostics)
			}
			environment := NewEnvironment(nil)
			if test.installation != nil {
				if err := environment.Define(test.installation.Name, FunctionValue(test.installation)); err != nil {
					t.Fatal(err)
				}
			}
			_, err := NewEvaluator().Evaluate(program.Expression, environment)
			if err == nil || !strings.Contains(err.Error(), "positional argument cannot follow a named argument") {
				t.Fatalf("invalid mixed argument order error = %v", err)
			}
		})
	}
}
