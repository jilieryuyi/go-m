package runtime

import (
    "context"
    "errors"
    "testing"

    "github.com/jilieryuyi/go-m/parser"
)

func evaluateZipExpression(t *testing.T, left, right Value) Value {
    t.Helper()
    env := NewEnvironment(nil)
    if err := InstallStandardLibrary(env); err != nil { t.Fatalf("install standard library: %v", err) }
    if err := env.Define("left", left); err != nil { t.Fatal(err) }
    if err := env.Define("right", right); err != nil { t.Fatal(err) }
    program, diagnostics := parser.Parse("List.Zip({left, right})")
    if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }
    result, err := NewEvaluator().EvaluateWithContext(program.Expression, env, NewEvaluationContext())
    if err != nil { t.Fatalf("evaluate List.Zip: %v", err) }
    return result
}

func TestListZipUsesIndependentBudgetedIteratorsAndResumesPendingRow(t *testing.T) {
    leftCalls, rightCalls := 0, 0
    left := &listGeneratorData{}
    left.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
        leftCalls++
        if index >= 2 { return Value{}, false, nil }
        return NumberFromInt64(index+1), true, nil
    }
    right := &listGeneratorData{}
    right.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
        rightCalls++
        if index >= 2 { return Value{}, false, nil }
        return NumberFromInt64((index+1)*10), true, nil
    }

    zipped := evaluateZipExpression(t,
        Value{kind: KindList, listGenerator: left},
        Value{kind: KindList, listGenerator: right},
    )
    output, err := NewListIterator(zipped, NewEvaluationContext())
    if err != nil { t.Fatal(err) }

    limited := NewEvaluationContextWithLimits(nil, 1, 1024)
    if _, _, err := output.NextWithContext(limited); !errors.Is(err, ErrEvaluationRowLimit) {
        t.Fatalf("first zip output with one-row budget = %v, want row limit while reading second input", err)
    }
    if leftCalls != 1 || rightCalls != 1 {
        t.Fatalf("source calls after failed output: left=%d right=%d, want 1 each", leftCalls, rightCalls)
    }

    healthy := NewEvaluationContextWithLimits(nil, 10, 1024)
    first, ok, err := output.NextWithContext(healthy)
    if err != nil || !ok || first.String() != "{1, 10}" {
        t.Fatalf("retried first zipped row = %s, ok=%v, err=%v; want {1, 10}", first.String(), ok, err)
    }
    second, ok, err := output.NextWithContext(healthy)
    if err != nil || !ok || second.String() != "{2, 20}" {
        t.Fatalf("second zipped row = %s, ok=%v, err=%v; want {2, 20}", second.String(), ok, err)
    }
    if leftCalls != 2 || rightCalls != 2 {
        t.Fatalf("source calls after two rows: left=%d right=%d, want 2 each", leftCalls, rightCalls)
    }
}

func TestListZipStopsAtShortestKnownInputWithoutReadingLongerInput(t *testing.T) {
    longCalls := 0
    long := &listGeneratorData{}
    long.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
        longCalls++
        return NumberFromInt64(index+10), true, nil
    }
    zipped := evaluateZipExpression(t,
        ListValue(NumberFromInt64(1)),
        Value{kind: KindList, listGenerator: long},
    )
    got, err := zipped.ListWithContext(NewEvaluationContext())
    if err != nil { t.Fatal(err) }
    if len(got) != 1 || got[0].String() != "{1, 10}" {
        t.Fatalf("zip result = %s, want {{1, 10}}", ListValue(got...).String())
    }
    if longCalls != 1 {
        t.Fatalf("long input generator calls = %d, want 1; known shortest input should prevent over-read", longCalls)
    }
}

func TestListZipResumesAfterOutputAllocationBudgetFailure(t *testing.T) {
    leftCalls, rightCalls := 0, 0
    left := &listGeneratorData{}
    left.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
        leftCalls++
        if index >= 1 { return Value{}, false, nil }
        return NumberFromInt64(7), true, nil
    }
    right := &listGeneratorData{}
    right.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
        rightCalls++
        if index >= 1 { return Value{}, false, nil }
        return NumberFromInt64(9), true, nil
    }
    zipped := evaluateZipExpression(t,
        Value{kind: KindList, listGenerator: left},
        Value{kind: KindList, listGenerator: right},
    )
    output, err := NewListIterator(zipped, NewEvaluationContext())
    if err != nil { t.Fatal(err) }

    limited := NewEvaluationContextWithLimits(nil, 10, 0)
    if _, _, err := output.NextWithContext(limited); !errors.Is(err, ErrEvaluationByteLimit) {
        t.Fatalf("zip output with zero byte budget = %v, want byte limit", err)
    }
    if leftCalls != 1 || rightCalls != 1 {
        t.Fatalf("source calls after allocation failure: left=%d right=%d, want 1 each", leftCalls, rightCalls)
    }

    healthy := NewEvaluationContextWithLimits(nil, 10, 1024)
    first, ok, err := output.NextWithContext(healthy)
    if err != nil || !ok || first.String() != "{7, 9}" {
        t.Fatalf("retried zipped row = %s, ok=%v, err=%v; want {7, 9}", first.String(), ok, err)
    }
    if leftCalls != 1 || rightCalls != 1 {
        t.Fatalf("retry regenerated input values: left=%d right=%d, want 1 each", leftCalls, rightCalls)
    }
}


func TestListZipCanceledConsumerDoesNotAffectIndependentConsumer(t *testing.T) {
	left := ListValue(NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3))
	right := ListValue(NumberFromInt64(10), NumberFromInt64(20), NumberFromInt64(30))
	zipped := evaluateZipExpression(t, left, right)

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	canceledIterator, err := NewListIterator(zipped, NewEvaluationContextWithContext(canceled))
	if err != nil { t.Fatal(err) }
	if _, _, err := canceledIterator.Next(); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled consumer read = %v; want context cancellation", err)
	}

	healthy, err := NewListIterator(zipped, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	defer healthy.Close()
	want := []string{"{1, 10}", "{2, 20}", "{3, 30}"}
	for index, expected := range want {
		item, ok, nextErr := healthy.Next()
		if nextErr != nil || !ok || item.String() != expected {
			t.Fatalf("healthy consumer item %d = %v, ok:%t err:%v; want %s", index, item, ok, nextErr, expected)
		}
	}
	if _, ok, err := healthy.Next(); err != nil || ok {
		t.Fatalf("healthy consumer EOF = ok:%t err:%v; want EOF", ok, err)
	}
}


func TestListZipCancellationDuringSourceProductionPreservesIndependentConsumer(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	leftCalls := 0
	left := &listGeneratorData{}
	left.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		leftCalls++
		if index == 0 {
			cancel()
			return NumberFromInt64(5), true, nil
		}
		return Value{}, false, nil
	}
	zipped := evaluateZipExpression(t,
		Value{kind: KindList, listGenerator: left},
		ListValue(NumberFromInt64(8)),
	)
	canceledIterator, err := NewListIterator(zipped, NewEvaluationContextWithContext(host))
	if err != nil { t.Fatal(err) }
	if _, _, err := canceledIterator.Next(); !errors.Is(err, context.Canceled) {
		t.Fatalf("Zip consumer read = %v; want context cancellation", err)
	}

	healthyIterator, err := NewListIterator(zipped, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	defer healthyIterator.Close()
	item, ok, err := healthyIterator.Next()
	if err != nil || !ok || item.String() != "{5, 8}" {
		t.Fatalf("independent Zip consumer read = %v, ok:%t err:%v; want {5, 8}", item, ok, err)
	}
	if leftCalls != 2 {
		t.Fatalf("left source calls = %d; want 2 (canceled production is retried by the healthy consumer)", leftCalls)
	}
}
