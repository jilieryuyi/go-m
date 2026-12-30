package runtime

import (
    "errors"
    "testing"

    "github.com/jilieryuyi/go-m/parser"
)

func TestStandardLibraryRegistrationHasNoDuplicateFields(t *testing.T) {
    modules, err := NewStandardLibrary()
    if err != nil { t.Fatalf("NewStandardLibrary: %v", err) }
    for moduleName, module := range modules {
        fields, ok := module.Fields()
        if !ok { t.Fatalf("module %q is not a record", moduleName) }
        seen := make(map[string]struct{}, len(fields))
        for _, field := range fields {
            if _, exists := seen[field.Name]; exists {
                t.Errorf("module %q registers duplicate function/field %q", moduleName, field.Name)
            }
            seen[field.Name] = struct{}{}
        }
    }
}

func TestListIsEmptyDynamicListUsesConsumerBudgetAndCanRetry(t *testing.T) {
    calls := 0
    source := &listGeneratorData{}
    source.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
        calls++
        if index >= 1 { return Value{}, false, nil }
        return NumberFromInt64(42), true, nil
    }
    env := NewEnvironment(nil)
    if err := InstallStandardLibrary(env); err != nil { t.Fatalf("install standard library: %v", err) }
    if err := env.Define("source", Value{kind: KindList, listGenerator: source}); err != nil { t.Fatal(err) }
    program, diagnostics := parser.Parse("List.IsEmpty(source)")
    if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }

    limited := NewEvaluationContextWithLimits(nil, 0, 1024)
    if _, err := NewEvaluator().EvaluateWithContext(program.Expression, env, limited); !errors.Is(err, ErrEvaluationRowLimit) {
        t.Fatalf("List.IsEmpty with zero row budget = %v, want row-limit error", err)
    }

    healthy := NewEvaluationContextWithLimits(nil, 2, 1024)
    got, err := NewEvaluator().EvaluateWithContext(program.Expression, env, healthy)
    if err != nil { t.Fatalf("retry List.IsEmpty: %v", err) }
    empty, ok := got.Logical()
    if !ok || empty { t.Fatalf("List.IsEmpty result = %s, want false", got.String()) }
    if calls != 1 { t.Fatalf("source generator calls = %d, want one memoized item", calls) }
}

func TestListIsEmptyDynamicEmptyList(t *testing.T) {
    source := &listGeneratorData{}
    source.next = func(_ *EvaluationContext, _ int64) (Value, bool, error) {
        return Value{}, false, nil
    }
    env := NewEnvironment(nil)
    if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
    if err := env.Define("source", Value{kind: KindList, listGenerator: source}); err != nil { t.Fatal(err) }
    program, diagnostics := parser.Parse("List.IsEmpty(source)")
    if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }
    got, err := NewEvaluator().EvaluateWithContext(program.Expression, env, NewEvaluationContext())
    if err != nil { t.Fatal(err) }
    empty, ok := got.Logical()
    if !ok || !empty { t.Fatalf("List.IsEmpty result = %s, want true", got.String()) }
}
