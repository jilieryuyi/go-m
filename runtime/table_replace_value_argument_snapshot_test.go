package runtime

import "testing"

func TestTableReplaceValueSnapshotsArgumentsForLazyTraversal(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name: "value"}}, []Value{
		mustRecord(t, RecordField{Name: "value", Value: NumberFromInt64(1)}),
	})
	if err != nil {
		t.Fatal(err)
	}

	args := []Value{
		TableValue(source),
		NumberFromInt64(1),
		NumberFromInt64(2),
		FunctionValue(&NativeFunction{
			Name: "SnapshotReplacer",
			Parameters: []NativeParameter{{Name: "current"}, {Name: "old"}, {Name: "new"}},
			Contextual: func(values []Value, _ *EvaluationContext) (Value, error) {
				if mValuesEqual(values[0], values[1]) {
					return values[2], nil
				}
				return values[0], nil
			},
		}),
		TextValue("value"),
	}
	result, err := tableReplaceValue(args, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	// Reuse and mutate the caller's argument slice after the lazy table has
	// been constructed. Its semantics must remain bound to the original args.
	args[1] = NumberFromInt64(100)
	args[2] = NumberFromInt64(200)

	table, ok := result.Table()
	if !ok {
		t.Fatalf("result kind = %v, want table", result.Kind())
	}
	rows, err := table.ToRecords().ListWithContext(NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	got, found := rows[0].Field("value")
	if !found || got.String() != "2" {
		t.Fatalf("replaced value = %v (found=%v), want original replacement value 2", got, found)
	}
}
