package runtime

import (
	"strings"
	"testing"
)

func TestSelectRowsLazyPredicatePanicReturnsEvaluationError(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	})
	if err != nil { t.Fatalf("source table: %v", err) }
	lazy, err := source.SelectRowsLazy(panickingTableComparer("P101908SelectRows", "predicate failure"))
	if err != nil { t.Fatalf("SelectRowsLazy: %v", err) }
	_, err = lazy.Materialize(NewEvaluationContext(), 0)
	if err == nil || !strings.Contains(err.Error(), "Table.SelectRows predicate panicked") {
		t.Fatalf("SelectRows error = %v, want contained predicate panic", err)
	}
}

func TestAddColumnLazyGeneratorPanicReturnsEvaluationError(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	})
	if err != nil { t.Fatalf("source table: %v", err) }
	lazy, err := source.AddColumnLazy("computed", panickingTableComparer("P101908AddColumn", "generator failure"))
	if err != nil { t.Fatalf("AddColumnLazy: %v", err) }
	_, err = lazy.Materialize(NewEvaluationContext(), 0)
	if err == nil || !strings.Contains(err.Error(), "Table.AddColumn generator panicked") {
		t.Fatalf("AddColumn error = %v, want contained generator panic", err)
	}
}
