package runtime

import (
	"strings"
	"fmt"
	"testing"

	"github.com/jilieryuyi/go-m/ast"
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
	middle, err := ordered[1].Force(NewEvaluationContext())
	if err != nil || middle.Kind() != KindNull { t.Fatalf("omitted optional = %v, %v", middle, err) }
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
