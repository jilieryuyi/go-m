package runtime

import (
	"errors"
	"testing"
 )

func TestStandardLibraryListGenerate(t *testing.T) {
	tests := []struct{ source, want string }{
		{`List.Generate(()=>0, each _ < 5, each _ + 1)`, `{0, 1, 2, 3, 4}`},
		{`List.Generate(()=>0, each _ < 5, each _ + 1, each _ * 2)`, `{0, 2, 4, 6, 8}`},
		{`List.Generate(()=>1, each _ < 1, each _ + 1)`, `{}`},
	}
	for _, test := range tests {
		got := materializedListString(t, evalWithStandardLibrary(t, test.source))
		if got != test.want { t.Errorf("%s = %s, want %s", test.source, got, test.want) }
	}
}

func TestListGenerateIsDemandDriven(t *testing.T) {
	initialCalls, conditionCalls, nextCalls, selectorCalls := 0, 0, 0, 0
	initial := stdlibFunction("test.initial", nil, nil, func(_ []Value, _ *EvaluationContext) (Value, error) { initialCalls++; return NumberFromInt64(0), nil })
	condition := stdlibFunction("test.condition", []string{"state"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) { conditionCalls++; n, _ := a[0].Number(); return LogicalValue(n.Num().Int64() < 3), nil })
	next := stdlibFunction("test.next", []string{"state"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) { nextCalls++; n, _ := a[0].Number(); return NumberFromInt64(n.Num().Int64()+1), nil })
	selector := stdlibFunction("test.selector", []string{"state"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) { selectorCalls++; return a[0], nil })
	generated, err := listGenerate([]Value{FunctionValue(initial), FunctionValue(condition), FunctionValue(next), FunctionValue(selector)}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	if initialCalls+conditionCalls+nextCalls+selectorCalls != 0 { t.Fatal("callbacks evaluated during construction") }
	item, err := generated.ListItem(NewEvaluationContext(), 0)
	if err != nil || item.String() != "0" { t.Fatalf("first = %s, err=%v", item.String(), err) }
	if initialCalls != 1 || conditionCalls != 1 || nextCalls != 0 || selectorCalls != 1 { t.Fatalf("callback counts: initial=%d condition=%d next=%d selector=%d", initialCalls, conditionCalls, nextCalls, selectorCalls) }
}

func TestListGenerateRetriesTransientNextFailure(t *testing.T) {
	failed := false
	initial := stdlibFunction("test.initial", nil, nil, func(_ []Value, _ *EvaluationContext) (Value, error) { return NumberFromInt64(0), nil })
	condition := stdlibFunction("test.condition", []string{"state"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) { n, _ := a[0].Number(); return LogicalValue(n.Num().Int64() < 2), nil })
	next := stdlibFunction("test.next", []string{"state"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) { if !failed { failed = true; return Value{}, ErrEvaluationRowLimit }; n, _ := a[0].Number(); return NumberFromInt64(n.Num().Int64()+1), nil })
	generated, err := listGenerate([]Value{FunctionValue(initial), FunctionValue(condition), FunctionValue(next), NullValue()}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	first, err := generated.ListItem(NewEvaluationContext(), 0)
	if err != nil || first.String() != "0" { t.Fatalf("first = %s, err=%v", first.String(), err) }
	if _, err := generated.ListItem(NewEvaluationContext(), 1); !errors.Is(err, ErrEvaluationRowLimit) { t.Fatalf("transient next error = %v", err) }
	second, err := generated.ListItem(NewEvaluationContext(), 1)
	if err != nil || second.String() != "1" { t.Fatalf("retried second = %s, err=%v", second.String(), err) }
}
