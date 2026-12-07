package runtime

import (
	"errors"
	"testing"
)

func TestListStreamingAdaptersReleaseSourceProducersAtEOF(t *testing.T) {
	t.Run("RemoveNulls", func(t *testing.T) {
		source := &listGeneratorData{}
		source.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
			if index == 0 { return NullValue(), true, nil }
			if index == 1 { return NumberFromInt64(1), true, nil }
			return Value{}, false, nil
		}
		result, err := listRemoveNullsValue(Value{kind: KindList, listGenerator: source}, NewEvaluationContext())
		if err != nil { t.Fatal(err) }
		item, err := result.ListItem(NewEvaluationContext(), 0)
		if err != nil || item.String() != "1" { t.Fatalf("first item = %s, err=%v", item.String(), err) }
		if _, err := result.ListItem(NewEvaluationContext(), 1); !errors.Is(err, ErrListIndexOutOfRange) {
			t.Fatalf("EOF = %v, want ErrListIndexOutOfRange", err)
		}
		if source.next != nil { t.Fatal("RemoveNulls retained source producer after EOF") }
	})

	t.Run("Select", func(t *testing.T) {
		source := &listGeneratorData{}
		source.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
			if index == 0 { return NumberFromInt64(2), true, nil }
			return Value{}, false, nil
		}
		predicate := stdlibFunction("test.keep", []string{"item"}, nil, func([]Value, *EvaluationContext) (Value, error) {
			return LogicalValue(true), nil
		})
		result, err := listSelectValue(Value{kind: KindList, listGenerator: source}, FunctionValue(predicate), NewEvaluationContext())
		if err != nil { t.Fatal(err) }
		if _, err := result.ListItem(NewEvaluationContext(), 0); err != nil { t.Fatal(err) }
		if _, err := result.ListItem(NewEvaluationContext(), 1); !errors.Is(err, ErrListIndexOutOfRange) {
			t.Fatalf("EOF = %v, want ErrListIndexOutOfRange", err)
		}
		if source.next != nil { t.Fatal("Select retained source producer after EOF") }
	})

	t.Run("Distinct", func(t *testing.T) {
		source := &listGeneratorData{}
		source.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
			if index == 0 { return NumberFromInt64(3), true, nil }
			return Value{}, false, nil
		}
		result, err := listDistinctValue(Value{kind: KindList, listGenerator: source}, NewEvaluationContext())
		if err != nil { t.Fatal(err) }
		if _, err := result.ListItem(NewEvaluationContext(), 0); err != nil { t.Fatal(err) }
		if _, err := result.ListItem(NewEvaluationContext(), 1); !errors.Is(err, ErrListIndexOutOfRange) {
			t.Fatalf("EOF = %v, want ErrListIndexOutOfRange", err)
		}
		if source.next != nil { t.Fatal("Distinct retained source producer after EOF") }
	})

	t.Run("Union", func(t *testing.T) {
		inner := &listGeneratorData{}
		inner.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
			if index == 0 { return NumberFromInt64(4), true, nil }
			return Value{}, false, nil
		}
		outer := &listGeneratorData{}
		outer.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
			if index == 0 { return Value{kind: KindList, listGenerator: inner}, true, nil }
			return Value{}, false, nil
		}
		result, err := listUnionValue(Value{kind: KindList, listGenerator: outer}, NewEvaluationContext())
		if err != nil { t.Fatal(err) }
		if _, err := result.ListItem(NewEvaluationContext(), 0); err != nil { t.Fatal(err) }
		if _, err := result.ListItem(NewEvaluationContext(), 1); !errors.Is(err, ErrListIndexOutOfRange) {
			t.Fatalf("EOF = %v, want ErrListIndexOutOfRange", err)
		}
		if outer.next != nil { t.Fatal("Union retained outer producer after EOF") }
		if inner.next != nil { t.Fatal("Union retained inner producer after EOF") }
	})
}


func TestListStreamingAdaptersReleaseSourcesAfterPermanentFailure(t *testing.T) {
	permanent := errors.New("permanent source failure")
	for _, name := range []string{"RemoveNulls", "Select", "Distinct", "Union"} {
		t.Run(name, func(t *testing.T) {
			source := &listGeneratorData{}
			source.next = func(_ *EvaluationContext, _ int64) (Value, bool, error) {
				return Value{}, false, permanent
			}
			sourceValue := Value{kind: KindList, listGenerator: source}
			var result Value
			var err error
			switch name {
			case "RemoveNulls":
				result, err = listRemoveNullsValue(sourceValue, NewEvaluationContext())
			case "Select":
				predicate := stdlibFunction("test.keep", []string{"item"}, nil, func([]Value, *EvaluationContext) (Value, error) {
					return LogicalValue(true), nil
				})
				result, err = listSelectValue(sourceValue, FunctionValue(predicate), NewEvaluationContext())
			case "Distinct":
				result, err = listDistinctValue(sourceValue, NewEvaluationContext())
			case "Union":
				result, err = listUnionValue(sourceValue, NewEvaluationContext())
			}
			if err != nil { t.Fatalf("construct: %v", err) }
			if _, err := result.ListItem(NewEvaluationContext(), 0); !errors.Is(err, permanent) {
				t.Fatalf("first read = %v, want permanent source failure", err)
			}
			if source.next != nil { t.Fatal("adapter retained failed source producer") }
			if result.listGenerator.next != nil { t.Fatal("adapter retained producer after permanent failure") }
			if _, err := result.ListItem(NewEvaluationContext(), 0); !errors.Is(err, permanent) {
				t.Fatalf("memoized read = %v, want permanent source failure", err)
			}
		})
	}
}
