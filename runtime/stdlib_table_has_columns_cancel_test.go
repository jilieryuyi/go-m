package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestTableHasColumnsObservesCancellationBeforeSchemaScan(t *testing.T) {
	table, err := NewTable([]TableColumn{{Name: "id"}, {Name: "name"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	host, cancel := context.WithCancel(context.Background())
	cancel()
	ctx := NewEvaluationContextWithLimits(host, 100, 1<<20)

	_, err = tableHasColumns([]Value{
		TableValue(table),
		ListValue(TextValue("id"), TextValue("name")),
	}, ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Table.HasColumns error = %v, want context cancellation", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("canceled Table.HasColumns retained %d bytes, want 0", got)
	}
}

func TestTableHasColumnsHandlesEmptyAndRepeatedNames(t *testing.T) {
	table, err := NewTable([]TableColumn{{Name: "id"}, {Name: "name"}}, nil)
	if err != nil {
		t.Fatal(err)
	}

	for _, test := range []struct {
		name string
		requested Value
		want bool
	}{
		{name: "empty request", requested: ListValue(), want: true},
		{name: "repeated existing name", requested: ListValue(TextValue("id"), TextValue("id")), want: true},
		{name: "missing name", requested: ListValue(TextValue("id"), TextValue("missing")), want: false},
	} {
		t.Run(test.name, func(t *testing.T) {
			result, err := tableHasColumns([]Value{TableValue(table), test.requested}, NewEvaluationContext())
			if err != nil {
				t.Fatalf("Table.HasColumns: %v", err)
			}
			got, ok := result.Logical()
			if !ok || got != test.want {
				t.Fatalf("Table.HasColumns = %v, want %v", result, test.want)
			}
		})
	}
}
