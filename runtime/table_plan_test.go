package runtime

import (
	"strings"
	"testing"
)

func TestTablePlanDescribesProjectionAndFusedFilters(t *testing.T) {
	row := mustRecord(t,
		RecordField{Name:"id", Value:NumberFromInt64(1)},
		RecordField{Name:"name", Value:TextValue("one")},
	)
	source, err := NewLazyTable([]TableColumn{{Name:"id"},{Name:"name"}}, func()(TableRowIterator,error) {
		return &sliceTableIterator{rows:[]Value{row}},nil
	})
	if err != nil { t.Fatal(err) }
	projected, err := source.SelectColumnsLazy([]string{"id"})
	if err != nil { t.Fatal(err) }
	predicate := FunctionValue(&NativeFunction{Name:"Keep",Parameters:[]NativeParameter{{Name:"row"}},Implementation:func([]Value)(Value,error) {
		return LogicalValue(true),nil
	}})
	filtered, err := projected.SelectRowsLazy(predicate)
	if err != nil { t.Fatal(err) }
	filtered, err = filtered.SelectRowsLazy(predicate)
	if err != nil { t.Fatal(err) }

	plan := filtered.Plan()
	if plan.Operation != "Filter" || plan.Details != "predicates=2" { t.Fatalf("filter plan = %#v",plan) }
	if len(plan.Children)!=1 || plan.Children[0].Operation!="Project" { t.Fatalf("filter child = %#v",plan.Children) }
	if got:=plan.Children[0].Details; got!="columns=id" { t.Fatalf("projection details = %q",got) }
	if len(plan.Children[0].Children)!=1 || plan.Children[0].Children[0].Operation!="LazySource" { t.Fatalf("source child = %#v",plan.Children[0].Children) }
	if got:=filtered.Explain(); !strings.Contains(got,"Filter (predicates=2)") || !strings.Contains(got,"Project (columns=id)") || !strings.Contains(got,"LazySource") {
		t.Fatalf("Explain output missing operators:\n%s",got)
	}
	if strings.Contains(filtered.Explain(),"name") { t.Fatalf("removed column leaked into plan:\n%s",filtered.Explain()) }
}

func TestTablePlanIsDetachedAndHandlesMaterializedTables(t *testing.T) {
	table, err := NewTable([]TableColumn{{Name:"x"}}, []Value{mustRecord(t,RecordField{Name:"x",Value:NumberFromInt64(7)})})
	if err != nil { t.Fatal(err) }
	plan:=table.Plan()
	if plan.Operation!="Materialized" || plan.Details!="rows=1" { t.Fatalf("plan=%#v",plan) }
	plan.OutputColumns[0]="mutated"
	if table.Plan().OutputColumns[0]!="x" { t.Fatal("Plan returned aliased column storage") }
	if got:=table.Explain(); got!="Materialized (rows=1) [x]" { t.Fatalf("Explain=%q",got) }
}
