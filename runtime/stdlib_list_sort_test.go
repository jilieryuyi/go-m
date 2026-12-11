package runtime

import (
	"context"
	"errors"
	"testing"
	"unsafe"

	"github.com/jilieryuyi/go-m/parser"
)

func TestStandardLibraryListSortOrders(t *testing.T) {
	tests := []struct {
		name string
		source string
		want string
	}{
		{name: "default ascending", source: `List.Sort({3, 1, 2})`, want: "{1, 2, 3}"},
		{name: "explicit ascending", source: `List.Sort({3, 1, 2}, Order.Ascending)`, want: "{1, 2, 3}"},
		{name: "descending", source: `List.Sort({3, 1, 2}, Order.Descending)`, want: "{3, 2, 1}"},
		{name: "stable ties with key selector", source: `List.Sort({[rank = 2, id = "first"], [rank = 1, id = "middle"], [rank = 2, id = "second"]}, {each [rank], Order.Ascending})`, want: "{[rank = 1, id = \"middle\"], [rank = 2, id = \"first\"], [rank = 2, id = \"second\"]}"},
		{name: "binary comparer", source: `List.Sort({3, 1, 2}, (left, right) => if left < right then -1 else if left > right then 1 else 0)`, want: "{1, 2, 3}"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := evalWithStandardLibrary(t, test.source).String(); got != test.want {
				t.Fatalf("%s = %s, want %s", test.source, got, test.want)
			}
		})
	}
}

func TestStandardLibraryListSortRejectsInvalidComparerResult(t *testing.T) {
	for _, source := range []string{
		`List.Sort({2, 1}, (left, right) => "not a number")`,
		`List.Sort({2, 1}, (left, right) => 2)`,
		`List.Sort({2, 1}, (left, right) => 1 / 2)`,
	} {
		t.Run(source, func(t *testing.T) {
			program, diagnostics := parser.Parse(source)
			if len(diagnostics) != 0 {
				t.Fatalf("parse M source: %v", diagnostics)
			}
			env := NewEnvironment(nil)
			if err := InstallStandardLibrary(env); err != nil {
				t.Fatalf("install standard library: %v", err)
			}
			if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
				t.Fatal("expected List.Sort to reject an invalid comparer result")
			}
		})
	}
}

func TestListSortStopsWhenKeySelectorCancelsContext(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	selector := FunctionValue(&NativeFunction{
		Name: "cancelingKeySelector",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			cancel()
			return NumberFromInt64(1), nil
		},
	})
	_, err := listSortValue(ListValue(NumberFromInt64(1)), selector, NewEvaluationContextWithContext(host))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("List.Sort key selector error = %v, want context.Canceled", err)
	}
}

func TestListSortStopsWhenComparerCancelsContext(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	comparer := FunctionValue(&NativeFunction{
		Name: "cancelingComparer",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			cancel()
			return NumberFromInt64(-1), nil
		},
	})
	_, err := listSortValue(ListValue(NumberFromInt64(2), NumberFromInt64(1)), comparer, NewEvaluationContextWithContext(host))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("List.Sort comparer error = %v, want context.Canceled", err)
	}
}

func TestStandardLibraryListSortDefaultScalarOrdering(t *testing.T) {
	tests := []struct {
		name, source, want string
	}{
		{name: "null sorts first", source: `List.Sort({2, null, 1, null})`, want: "{null, null, 1, 2}"},
		{name: "logical false before true", source: `List.Sort({true, false, true})`, want: "{false, true, true}"},
		{name: "text ordinal order", source: `List.Sort({"pear", "Apple", "apple"})`, want: "{\\"Apple\\", \\"apple\\", \\"pear\\"}"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := evalWithStandardLibrary(t, test.source).String(); got != test.want {
				t.Fatalf("%s = %s, want %s", test.source, got, test.want)
			}
		})
	}
}

func TestStandardLibraryListSortRejectsMixedScalarKinds(t *testing.T) {
	program, diagnostics := parser.Parse(`List.Sort({1, "one"})`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse M source: %v", diagnostics)
	}
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatalf("install standard library: %v", err)
	}
	if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
		t.Fatal("expected mixed scalar kinds to be incomparable")
	}
}


func TestListSortBudgetsKeySelectorArgumentsBeforeInvocation(t *testing.T) {
	calls := 0
	selector := FunctionValue(&NativeFunction{
		Name: "budgetedKeySelector",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			calls++
			return args[0], nil
		},
	})
	valueBytes := int64(unsafe.Sizeof(Value{}))
	_, err := listSortValue(
		ListValue(NumberFromInt64(2), NumberFromInt64(1)),
		selector,
		NewEvaluationContextWithLimits(nil, 10, valueBytes-1),
	)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("List.Sort key selector error = %v, want byte-limit error", err)
	}
	if calls != 0 {
		t.Fatalf("key selector calls = %d, want 0", calls)
	}
}

func TestListSortBudgetsComparerArgumentsBeforeInvocation(t *testing.T) {
	calls := 0
	comparer := FunctionValue(&NativeFunction{
		Name: "budgetedComparer",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			calls++
			return NumberFromInt64(-1), nil
		},
	})
	valueBytes := int64(unsafe.Sizeof(Value{}))
	_, err := listSortValue(
		ListValue(NumberFromInt64(2), NumberFromInt64(1)),
		comparer,
		NewEvaluationContextWithLimits(nil, 10, 2*valueBytes-1),
	)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("List.Sort comparer error = %v, want byte-limit error", err)
	}
	if calls != 0 {
		t.Fatalf("comparer calls = %d, want 0", calls)
	}
}


// P10-2147: List.Sort, Min/Max, and TopN use DateTimeZone instant ordering.
// Equivalent instants retain their original stable order when a list is sorted.
func TestDateTimeZoneListOrderingFunctionsShareInstantSemantics(t *testing.T) {
	tests := []struct {
		name, source, want string
	}{
		{
			name: "sort compares instants and preserves equivalent input order",
			source: `List.Sort({DateTimeZone.FromText("2024-01-01T05:00:00Z"), DateTimeZone.FromText("2024-01-01T12:00:00+08:00"), DateTimeZone.FromText("2024-01-01T09:00:00+05:00")})`,
			want: `{2024-01-01T12:00:00+08:00, 2024-01-01T09:00:00+05:00, 2024-01-01T05:00:00Z}`,
		},
		{
			name: "descending sort orders by instant",
			source: `List.Sort({DateTimeZone.FromText("2024-01-01T05:00:00Z"), DateTimeZone.FromText("2024-01-01T12:00:00+08:00")}, Order.Descending)`,
			want: `{2024-01-01T05:00:00Z, 2024-01-01T12:00:00+08:00}`,
		},
		{
			name: "minimum returns first representation of earliest instant",
			source: `List.Min({DateTimeZone.FromText("2024-01-01T05:00:00Z"), DateTimeZone.FromText("2024-01-01T12:00:00+08:00"), DateTimeZone.FromText("2024-01-01T09:00:00+05:00")})`,
			want: `2024-01-01T12:00:00+08:00`,
		},
		{
			name: "maximum returns latest instant",
			source: `List.Max({DateTimeZone.FromText("2024-01-01T05:00:00Z"), DateTimeZone.FromText("2024-01-01T12:00:00+08:00"), DateTimeZone.FromText("2024-01-01T09:00:00+05:00")})`,
			want: `2024-01-01T05:00:00Z`,
		},
		{
			name: "MinN retains equivalent instants stably",
			source: `List.MinN({DateTimeZone.FromText("2024-01-01T05:00:00Z"), DateTimeZone.FromText("2024-01-01T12:00:00+08:00"), DateTimeZone.FromText("2024-01-01T09:00:00+05:00")}, 2)`,
			want: `{2024-01-01T12:00:00+08:00, 2024-01-01T09:00:00+05:00}`,
		},
		{
			name: "MaxN chooses latest instants",
			source: `List.MaxN({DateTimeZone.FromText("2024-01-01T05:00:00Z"), DateTimeZone.FromText("2024-01-01T12:00:00+08:00"), DateTimeZone.FromText("2024-01-01T09:00:00+05:00")}, 2)`,
			want: `{2024-01-01T05:00:00Z, 2024-01-01T12:00:00+08:00}`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := evalWithStandardLibrary(t, test.source).String(); got != test.want {
				t.Fatalf("%s = %s, want %s", test.source, got, test.want)
			}
		})
	}
}

func TestDateTimeZoneListOrderingRejectsMixedTemporalDomains(t *testing.T) {
	for _, source := range []string{
		`List.Sort({DateTime.FromText("2024-01-01 12:00:00"), DateTimeZone.FromText("2024-01-01T12:00:00Z")})`,
		`List.Min({Date.FromText("2024-01-01"), DateTimeZone.FromText("2024-01-01T00:00:00Z")})`,
	} {
		t.Run(source, func(t *testing.T) {
			program, diagnostics := parser.Parse(source)
			if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", source, diagnostics) }
			env := NewEnvironment(nil)
			if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
			if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
				t.Fatalf("%s unexpectedly accepted mixed temporal domains", source)
			}
		})
	}
}
