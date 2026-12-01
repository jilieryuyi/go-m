package runtime

import (
	"errors"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
	"github.com/jilieryuyi/go-m/semantic"
)

func TestEvaluatorFirstClassTypeValues(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{`type number`, "number"},
		{`type nullable text`, "text?"},
		{`type {number}`, "list<number>"},
		{`type [Name = text, optional Age = nullable number]`, "record{Name: text, optional Age: number?}"},
		{`type table [ID = number]`, "table<record{ID: number}>"},
	}
	for _, test := range tests {
		program, diagnostics := parser.Parse(test.source)
		if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", test.source, diagnostics) }
		value, err := NewEvaluator().Evaluate(program.Expression, NewEnvironment(nil))
		if err != nil { t.Fatalf("evaluate %q: %v", test.source, err) }
		info, ok := value.TypeInfo()
		if !ok { t.Fatalf("%q did not produce a type value", test.source) }
		if got := info.String(); got != test.want { t.Errorf("%q type = %q, want %q", test.source, got, test.want) }
	}
	if !semantic.IsAssignable(semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}, semantic.Type{Kind: semantic.TypeAny}) {
		t.Fatal("sanity check: number should be assignable to any")
	}
}

func TestStandardLibraryListTakeSkipRange(t *testing.T) {
	tests := []struct { source, want string }{
		{`List.Take({1, 2, 3, 4}, 2)`, `{1, 2}`},
		{`List.Take({1, 2}, 9)`, `{1, 2}`},
		{`List.Take({1, 2}, 0)`, `{}`},
		{`List.Skip({1, 2, 3, 4}, 2)`, `{3, 4}`},
		{`List.Skip({1, 2}, 9)`, `{}`},
		{`List.Range({1, 2, 3, 4}, 1)`, `{2, 3, 4}`},
		{`List.Range({1, 2, 3, 4}, 1, 2)`, `{2, 3}`},
		{`List.Range({1, 2, 3, 4}, 4, 0)`, `{}`},
	}
	for _, test := range tests {
		if got := evalWithStandardLibrary(t, test.source).String(); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryListTakeSkipRangeRejectInvalidArguments(t *testing.T) {
	for _, source := range []string{
		`List.Take({1, 2}, -1)`,
		`List.Skip({1, 2}, 1/2)`,
		`List.Range({1, 2}, -1)`,
		`List.Range({1, 2}, 3)`,
		`List.Range({1, 2}, 0, -1)`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", source, diagnostics) }
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
			t.Errorf("%s: expected error", source)
		}
	}
}

func TestListLastNUsesCallerContextForDynamicLength(t *testing.T) {
	calls := 0
	newDynamic := func() Value {
		generator := &listGeneratorData{}
		generator.next = func(ctx *EvaluationContext, index int64) (Value, bool, error) {
			calls++
			if index >= 3 { return Value{}, false, nil }
			if err := ctx.consumeBytes(64); err != nil { return Value{}, false, err }
			return NumberFromInt64(index + 1), true, nil
		}
		return Value{kind: KindList, listGenerator: generator}
	}

	zeroProgram, diagnostics := parser.Parse(`List.LastN(dynamic, 0)`)
	if len(diagnostics) != 0 { t.Fatalf("parse zero count: %v", diagnostics) }
	zeroEnv := NewEnvironment(nil)
	if err := InstallStandardLibrary(zeroEnv); err != nil { t.Fatal(err) }
	if err := zeroEnv.Define("dynamic", newDynamic()); err != nil { t.Fatal(err) }
	zero, err := NewEvaluator().EvaluateWithContext(zeroProgram.Expression, zeroEnv, NewEvaluationContextWithLimits(nil, 10, 0))
	if err != nil || zero.String() != "{}" { t.Fatalf("zero-count LastN = %s, %v", zero.String(), err) }
	if calls != 0 { t.Fatalf("zero-count LastN forced dynamic source %d times", calls) }

	program, diagnostics := parser.Parse(`List.LastN(dynamic, 2)`)
	if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
	if err := env.Define("dynamic", newDynamic()); err != nil { t.Fatal(err) }

	limited := NewEvaluationContextWithLimits(nil, 10, 128)
	if _, err := NewEvaluator().EvaluateWithContext(program.Expression, env, limited); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("low-budget LastN error = %v, want byte limit", err)
	}

	// Retry the exact same source after the failed evaluation. The two
	// successfully generated prefix items remain cached, while the transient
	// byte-limit failure must not poison the remaining suffix.
	unlimited := NewEvaluationContextWithLimits(nil, 10, 256)
	got, err := NewEvaluator().EvaluateWithContext(program.Expression, env, unlimited)
	if err != nil { t.Fatalf("LastN with sufficient budget: %v", err) }
	if got.String() != "{2, 3}" { t.Fatalf("LastN = %s, want {2, 3}", got) }
}
