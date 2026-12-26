package runtime

import (
	"context"
	"errors"
	"testing"
)

// P8-175 covers cancellation at the Filter boundary after a blocking Group
// has completed, with Project downstream of the resumable filter decision.
func TestGroupFilterProjectResumesCanceledPredicateDecision(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "department", Value: TextValue("A")}),
		mustRecord(t, RecordField{Name: "department", Value: TextValue("A")}),
		mustRecord(t, RecordField{Name: "department", Value: TextValue("B")}),
	}
	source, err := NewTable([]TableColumn{{Name: "department"}}, rows)
	if err != nil {
		t.Fatal(err)
	}
	grouped, err := source.GroupLazy([]string{"department"}, nil, GroupKindGlobal)
	if err != nil {
		t.Fatal(err)
	}

	host, cancel := context.WithCancel(context.Background())
	predicateCalls := 0
	predicate := FunctionValue(&NativeFunction{
		Name:       "KeepDepartment",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			predicateCalls++
			if predicateCalls == 1 {
				cancel()
			}
			_, found := args[0].Field("department")
			if !found {
				return Value{}, errors.New("group row is missing department")
			}
			return LogicalValue(true), nil
		},
	})
	filtered, err := grouped.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}
	projected, err := filtered.SelectColumnsLazy([]string{"department"})
	if err != nil {
		t.Fatal(err)
	}

	plan := projected.Plan()
	if plan.Operation != "SelectColumns" || len(plan.Children) != 1 ||
		plan.Children[0].Operation != "Filter" ||
		len(plan.Children[0].Children) != 1 ||
		plan.Children[0].Children[0].Operation != "Group" {
		t.Fatalf("unexpected Group -> Filter -> Project plan: %#v", plan)
	}

	iterator, err := projected.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	if _, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(host)); ok ||
		!errors.Is(nextErr, context.Canceled) {
		t.Fatalf("first Next: ok=%t err=%v, want cancellation after predicate decision", ok, nextErr)
	}
	if predicateCalls != 1 {
		t.Fatalf("predicate calls after cancellation=%d, want 1", predicateCalls)
	}

	first, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry first row: ok=%t err=%v", ok, err)
	}
	department, found := first.Field("department")
	if !found {
		t.Fatal("first projected row is missing department")
	}
	if got, _ := department.Text(); got != "A" {
		t.Fatalf("first department=%q, want A", got)
	}
	if predicateCalls != 1 {
		t.Fatalf("retry replayed completed predicate: calls=%d, want 1", predicateCalls)
	}

	second, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("second row: ok=%t err=%v", ok, err)
	}
	department, found = second.Field("department")
	if !found {
		t.Fatal("second projected row is missing department")
	}
	if got, _ := department.Text(); got != "B" {
		t.Fatalf("second department=%q, want B", got)
	}
	if predicateCalls != 2 {
		t.Fatalf("predicate calls after second row=%d, want 2", predicateCalls)
	}

	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF: ok=%t err=%v, want clean EOF", ok, err)
	}
}
