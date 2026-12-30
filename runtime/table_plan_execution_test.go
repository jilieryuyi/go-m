package runtime

import "testing"

func TestExecuteTablePlanMaterializesLazyPipelineAndPreservesPlanSnapshot(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "keep", Value: LogicalValue(true)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "keep", Value: LogicalValue(false)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}, RecordField{Name: "keep", Value: LogicalValue(true)}),
	}
	consumed := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "keep"}}, func() (TableRowIterator, error) {
		return &countingDistinctIterator{rows: rows, consumed: &consumed}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	predicate := FunctionValue(&NativeFunction{
		Name: "KeepRows",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func(args []Value) (Value, error) {
			value, found := args[0].Field("keep")
			if !found {
				return Value{}, ErrTypeMismatch
			}
			keep, ok := value.Logical()
			if !ok {
				return Value{}, ErrTypeMismatch
			}
			return LogicalValue(keep), nil
		},
	})
	filtered, err := source.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}
	projected, err := filtered.SelectColumnsLazy([]string{"id"})
	if err != nil {
		t.Fatal(err)
	}

	result, err := ExecuteTablePlan(projected, NewEvaluationContext(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if result.Stats.RowsReturned != 2 || !result.Stats.Closed {
		t.Fatalf("execution stats = %#v", result.Stats)
	}
	if len(result.Stats.PhysicalNodes) == 0 {
		t.Fatalf("expected physical iterator mapping in execution stats: %#v", result.Stats)
	}
	if result.Rows != 2 || len(result.Table.Rows()) != 2 {
		t.Fatalf("materialized rows = %d, result rows = %d", result.Rows, len(result.Table.Rows()))
	}
	if len(result.LineageGraph.Roots) != 1 || len(result.LineageGraph.Nodes) == 0 {
		t.Fatalf("execution lineage graph = %#v", result.LineageGraph)
	}
	rootLineageID := result.LineageGraph.Roots[0].NodeID
	var rootLineage *ColumnLineageGraphNode
	for i := range result.LineageGraph.Nodes {
		if result.LineageGraph.Nodes[i].ID == rootLineageID {
			rootLineage = &result.LineageGraph.Nodes[i]
			break
		}
	}
	if rootLineage == nil || rootLineage.Operation != "SelectColumns" || rootLineage.PlanNodeID != "n0" {
		t.Fatalf("root lineage mapping = %#v", rootLineage)
	}
	if got := result.LineageNodeIDsByPlanNodeID["n0"]; len(got) != 1 || got[0] != rootLineageID {
		t.Fatalf("root plan-to-lineage index = %#v, want [%q]", got, rootLineageID)
	}
	if _, ok := result.Stats.NodeOperations["n0"]; !ok {
		t.Fatalf("execution stats lack root plan node operation: %#v", result.Stats.NodeOperations)
	}
	result.LineageNodeIDsByPlanNodeID["n0"][0] = "mutated"
	if result.LineageGraph.Roots[0].NodeID == "mutated" {
		t.Fatal("plan-to-lineage index must be detached from lineage graph")
	}
	if result.Plan.Operation != "SelectColumns" || len(result.Plan.Children) != 1 || result.Plan.Children[0].Operation != "Filter" {
		t.Fatalf("execution plan snapshot = %#v", result.Plan)
	}
	if result.Plan.Children[0].Children[0].Operation != "LazySource" {
		t.Fatalf("source plan was not preserved: %#v", result.Plan)
	}
	if consumed != 3 {
		t.Fatalf("source rows consumed = %d, want 3", consumed)
	}
	if projected.Rows() != nil {
		t.Fatal("executing the plan must not mutate or materialize the original lazy table")
	}
}

func TestExecuteTablePlanHonorsMaterializationRowLimit(t *testing.T) {
	table, err := NewTable(
		[]TableColumn{{Name: "id"}},
		[]Value{
			mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
			mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	result, err := ExecuteTablePlan(table, NewEvaluationContext(), 1)
	if err != ErrTableMaterializationLimit {
		t.Fatalf("row limit error = %v, want %v", err, ErrTableMaterializationLimit)
	}
	if result.Stats.RowsReturned != 1 || !result.Stats.Closed {
		t.Fatalf("partial execution stats = %#v", result.Stats)
	}
}

func TestExecuteTablePlanRejectsNilTable(t *testing.T) {
	if _, err := ExecuteTablePlan(nil, NewEvaluationContext(), 0); err == nil {
		t.Fatal("expected nil table rejection")
	}
}

func TestExecuteTablePlanRetriesFusedEOFSourceCleanup(t *testing.T) {
	builders := []struct {
		name string
		build func(TableRowIterator) TableRowIterator
	}{
		{"filter-project-distinct", func(child TableRowIterator) TableRowIterator {
			return &filterThenProjectDistinctTableIterator{inner: &validatingTableIterator{inner: child}}
		}},
		{"project-filter-distinct", func(child TableRowIterator) TableRowIterator {
			return &filterProjectDistinctTableIterator{inner: &validatingTableIterator{inner: child}}
		}},
	}

	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			child := &p103704NilClosePendingIterator{pending: true}
			table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
				return builder.build(child), nil
			})
			if err != nil {
				t.Fatal(err)
			}

			result, err := ExecuteTablePlan(table, NewEvaluationContext(), 0)
			if err != nil {
				t.Fatalf("ExecuteTablePlan=%v, want successful empty materialization", err)
			}
			if result.Rows != 0 || result.Table == nil || len(result.Table.Rows()) != 0 {
				t.Fatalf("materialized result rows=%d table=%#v, want empty snapshot", result.Rows, result.Table)
			}
			if child.calls != 2 || child.pending {
				t.Fatalf("source Close calls=%d pending=%t, want 2/false", child.calls, child.pending)
			}
			if !result.Stats.Closed {
				t.Fatalf("execution stats did not report closed iterator: %#v", result.Stats)
			}
		})
	}
}
