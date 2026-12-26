package runtime

import (
	"encoding/json"
	"fmt"
	"math/big"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestTablePlanDescribesProjectionAndFusedFilters(t *testing.T) {
	row := mustRecord(t,
		RecordField{Name: "id", Value: NumberFromInt64(1)},
		RecordField{Name: "name", Value: TextValue("one")},
	)
	source, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "name"}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{rows: []Value{row}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	projected, err := source.SelectColumnsLazy([]string{"id"})
	if err != nil {
		t.Fatal(err)
	}
	predicate := FunctionValue(&NativeFunction{Name: "Keep", Parameters: []NativeParameter{{Name: "row"}}, Implementation: func([]Value) (Value, error) {
		return LogicalValue(true), nil
	}})
	filtered, err := projected.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}
	filtered, err = filtered.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}

	plan := filtered.Plan()
	if plan.Operation != "Filter" || plan.Details != "predicates=2" {
		t.Fatalf("filter plan = %#v", plan)
	}
	if len(plan.Children) != 1 || plan.Children[0].Operation != "SelectColumns" {
		t.Fatalf("filter child = %#v", plan.Children)
	}
	projectNode := plan.Children[0]
	if projectNode.Details != "columns=id" {
		t.Fatalf("projection details = %q", projectNode.Details)
	}
	if len(projectNode.OutputColumns) != 1 || projectNode.OutputColumns[0] != "id" {
		t.Fatalf("projection output schema = %#v", projectNode.OutputColumns)
	}
	if len(projectNode.Children) != 1 || projectNode.Children[0].Operation != "LazySource" {
		t.Fatalf("source child = %#v", projectNode.Children)
	}
	// The source node describes the source's own schema. It is expected to
	// retain "name"; only the SelectColumns node describes the narrowed row shape.
	sourceNode := projectNode.Children[0]
	if len(sourceNode.OutputColumns) != 2 || sourceNode.OutputColumns[0] != "id" || sourceNode.OutputColumns[1] != "name" {
		t.Fatalf("source schema = %#v", sourceNode.OutputColumns)
	}
	if len(projectNode.ColumnLineage) != 1 ||
		projectNode.ColumnLineage[0].OutputName != "id" ||
		projectNode.ColumnLineage[0].SourceName != "id" {
		t.Fatalf("projection column lineage = %#v", projectNode.ColumnLineage)
	}
	if got := filtered.Explain(); got != "Filter (predicates=2) [id]\n  SelectColumns (columns=id) [id] {lineage: id<-id}\n    LazySource (repeatable iterator factory) [id, name]" {
		t.Fatalf("unexpected Explain output:\n%s", got)
	}
}

func TestTablePlanProjectionDetailsUseLogicalOutputNames(t *testing.T) {
	row := mustRecord(t,
		RecordField{Name: "id", Value: NumberFromInt64(1)},
		RecordField{Name: "name", Value: TextValue("one")},
	)
	source, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "name"}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{rows: []Value{row}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	renamed, err := source.RenameColumnsLazy([][2]string{{"name", "label"}})
	if err != nil {
		t.Fatal(err)
	}
	projected, err := renamed.SelectColumnsLazy([]string{"label"})
	if err != nil {
		t.Fatal(err)
	}
	plan := projected.Plan()
	if plan.Operation != "SelectColumns" || plan.Details != "columns=label" {
		t.Fatalf("logical projection plan = %#v, want SelectColumns columns=label", plan)
	}
	if len(projected.projectionNames) != 1 || projected.projectionNames[0] != "name" {
		t.Fatalf("physical projection fields = %#v, want [name]", projected.projectionNames)
	}
}

func TestTablePlanExplicitOperationOverridesLazyProjection(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{rows: []Value{row}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	projected, err := source.SelectColumnsLazy([]string{"id"})
	if err != nil {
		t.Fatal(err)
	}
	if projected.Plan().Operation != "SelectColumns" {
		t.Fatalf("projection plan operation = %q, want SelectColumns", projected.Plan().Operation)
	}

	// Eager wrappers may retain the wrapped table's projection fields while
	// publishing a detached logical child snapshot. Their explicit operation
	// must not be hidden by the retained projectionSource pointer.
	projectionPlan := projected.Plan()
	snapshot := *projected
	snapshot.planOperation = "ExpandTableColumn"
	snapshot.planDetails = "nested snapshot"
	snapshot.planSources = nil
	snapshot.planSourceNodes = projectionPlan.Children

	plan := snapshot.Plan()
	if plan.Operation != "ExpandTableColumn" || plan.Details != "nested snapshot" {
		t.Fatalf("explicit wrapper plan = %#v, want ExpandTableColumn snapshot", plan)
	}
	if len(plan.Children) != 1 || plan.Children[0].Operation != "LazySource" {
		t.Fatalf("explicit wrapper children = %#v, want retained projection source snapshot", plan.Children)
	}
}

func TestTablePlanIsDetachedAndHandlesMaterializedTables(t *testing.T) {
	table, err := NewTable([]TableColumn{{Name: "x"}}, []Value{mustRecord(t, RecordField{Name: "x", Value: NumberFromInt64(7)})})
	if err != nil {
		t.Fatal(err)
	}
	plan := table.Plan()
	if plan.Operation != "Materialized" || plan.Details != "rows=1" {
		t.Fatalf("plan=%#v", plan)
	}
	plan.OutputColumns[0] = "mutated"
	if table.Plan().OutputColumns[0] != "x" {
		t.Fatal("Plan returned aliased column storage")
	}
	if got := table.Explain(); got != "Materialized (rows=1) [x]" {
		t.Fatalf("Explain=%q", got)
	}
}

func TestTablePlanNodeIDsAreStableAndExplainAnalyzeIncludesObservedTotals(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name: "id"}}, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}),
	})
	if err != nil { t.Fatal(err) }
	predicate := FunctionValue(&NativeFunction{
		Name: "KeepEven", Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func(args []Value) (Value, error) {
			value, _ := args[0].Field("id")
			number, _ := value.Number()
			return LogicalValue(number.Num().Int64()%2 == 0), nil
		},
	})
	filtered, err := source.SelectRowsLazy(predicate)
	if err != nil { t.Fatal(err) }
	windowed, err := filtered.SliceRowsLazy(0, 1)
	if err != nil { t.Fatal(err) }

	firstPlan := windowed.Plan()
	secondPlan := windowed.Plan()
	if firstPlan.ID != "n0" || firstPlan.Children[0].ID != "n0.0" ||
		firstPlan.Children[0].Children[0].ID != "n0.0.0" {
		t.Fatalf("unexpected node IDs: %#v", firstPlan)
	}
	if firstPlan.Children[0].ID != secondPlan.Children[0].ID {
		t.Fatal("plan node IDs changed between equivalent plan snapshots")
	}

	iterator, stats, err := windowed.IterateWithStats()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()
	if _, ok, nextErr := iterator.Next(NewEvaluationContext()); nextErr != nil || !ok {
		t.Fatalf("first row: ok=%v err=%v", ok, nextErr)
	}
	if _, ok, nextErr := iterator.Next(NewEvaluationContext()); nextErr != nil || ok {
		t.Fatalf("end: ok=%v err=%v", ok, nextErr)
	}
	explain := windowed.ExplainAnalyze(stats)
	for _, expected := range []string{
		"Execution plan:",
		"n0 Window",
		"n0.0 Filter",
		"n0.0.0 Materialized",
		"Observed operator totals (aggregated by kind):",
		"Observed plan-node totals (unambiguous mappings):",
		"n0 Window: in=1 out=1",
		"n0.0 Filter: in=2 out=1",
		"Filter: in=2 out=1 rejected=1 skipped=0 predicates=2",
		"Window: in=1 out=1 rejected=0 skipped=0",
		"Traversal: calls=2 rows=1 errors=0",
	} {
		if !strings.Contains(explain, expected) {
			t.Fatalf("ExplainAnalyze missing %q:\n%s", expected, explain)
		}
	}
}

func TestTableExplainAnalyzeJSONContainsDetachedPlanAndStats(t *testing.T) {
	table, err := NewTable([]TableColumn{{Name: "value"}}, []Value{
		mustRecord(t, RecordField{Name: "value", Value: NumberFromInt64(9)}),
	})
	if err != nil { t.Fatal(err) }
	iterator, stats, err := table.IterateWithStats()
	if err != nil { t.Fatal(err) }
	if _, ok, nextErr := iterator.Next(NewEvaluationContext()); nextErr != nil || !ok {
		t.Fatalf("row: ok=%v err=%v", ok, nextErr)
	}
	if _, ok, nextErr := iterator.Next(NewEvaluationContext()); nextErr != nil || ok {
		t.Fatalf("EOF: ok=%v err=%v", ok, nextErr)
	}
	report, err := table.ExplainAnalyzeJSON(stats)
	if err != nil { t.Fatal(err) }
	if !json.Valid(report) { t.Fatalf("invalid JSON: %s", report) }
	for _, expected := range []string{ `"schemaVersion": 1`, `"id": "n0"`, `"operation": "Materialized"`, `"rowsReturned": 1`, `"closed": true` } {
		if !strings.Contains(string(report), expected) {
			t.Fatalf("JSON report missing %s: %s", expected, report)
		}
	}
}

func TestExplainAnalyzeTextIncludesResourceAndTimingCounters(t *testing.T) {
	table,err:=NewTable([]TableColumn{{Name:"id"}},nil)
	if err!=nil { t.Fatal(err) }
	stats:=newTableExecutionStats()
	stats.addOperator("Distinct",TableOperatorStats{
		RowsIn:3,RowsOut:2,DistinctHashIndexBytes:264,
		DistinctFallbackBytes:72,ElapsedNanoseconds:1234,
	})
	report:=table.ExplainAnalyze(stats)
	for _,want:=range []string{"Distinct: in=3 out=2","distinct_hash_bytes=264","distinct_fallback_bytes=72","elapsed_ns=1234"} {
		if !strings.Contains(report,want) { t.Fatalf("ExplainAnalyze missing %q:\n%s",want,report) }
	}
}

func TestTableExplainAnalyzeJSONIncludesNodeStatsAndUnattributedKinds(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name: "id"}}, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
	})
	if err != nil { t.Fatal(err) }
	distinct, err := source.DistinctLazy()
	if err != nil { t.Fatal(err) }
	iterator, stats, err := distinct.IterateWithStats()
	if err != nil { t.Fatal(err) }
	for {
		_, ok, nextErr := iterator.Next(NewEvaluationContext())
		if nextErr != nil { t.Fatal(nextErr) }
		if !ok { break }
	}
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	report, err := distinct.ExplainAnalyzeJSON(stats)
	if err != nil { t.Fatal(err) }
	var decoded TableExplainAnalyzeReport
	if err := json.Unmarshal(report, &decoded); err != nil { t.Fatal(err) }
	if decoded.SchemaVersion != 1 { t.Fatalf("schema version = %d", decoded.SchemaVersion) }
	if decoded.Stats.NodeOperations["n0"] != "Distinct" {
		t.Fatalf("node operation metadata = %#v", decoded.Stats.NodeOperations)
	}
	node := decoded.Stats.Nodes["n0"]
	if node.RowsIn != 3 || node.RowsOut != 2 {
		t.Fatalf("Distinct node stats = %#v", node)
	}
	if decoded.Stats.Operators["Distinct"].RowsIn != 3 {
		t.Fatalf("aggregate stats missing: %#v", decoded.Stats.Operators)
	}

	ambiguous := newTableExecutionStats(TablePlanNode{
		ID: "n0", Operation: "Filter",
		Children: []TablePlanNode{{ID: "n0.0", Operation: "Filter"}},
	})
	ambiguous.addOperator("Filter", TableOperatorStats{RowsIn: 9, RowsOut: 7})
	snapshot := ambiguous.Snapshot()
	if len(snapshot.Nodes) != 0 || len(snapshot.UnattributedOperators) != 1 {
		t.Fatalf("ambiguous attribution = %#v", snapshot)
	}
}


func TestJoinAndGroupPlansExposeSemanticOptions(t *testing.T) {
	left := joinTestTable(t, []TableColumn{{Name: "id"}, {Name: "region"}})
	right := joinTestTable(t, []TableColumn{{Name: "key"}, {Name: "zone"}})
	joined, err := left.JoinLazy(right, []string{"id", "region"}, []string{"key", "zone"}, JoinKindFullOuter)
	if err != nil {
		t.Fatal(err)
	}
	joinPlan := joined.Plan()
	if joinPlan.Operation != "Join" || joinPlan.Details != "kind=full-outer, leftKeys=[id,region], rightKeys=[key,zone]" {
		t.Fatalf("Join plan details = %q", joinPlan.Details)
	}
	if len(joinPlan.Children) != 2 || joinPlan.Children[0].Operation != "Materialized" || joinPlan.Children[1].Operation != "Materialized" {
		t.Fatalf("Join plan inputs = %#v", joinPlan.Children)
	}

	grouped, err := left.GroupLazy([]string{"id"}, nil, GroupKindGlobal)
	if err != nil {
		t.Fatal(err)
	}
	groupPlan := grouped.Plan()
	if groupPlan.Operation != "Group" || groupPlan.Details != "kind=global, keys=[id], aggregations=0" {
		t.Fatalf("Group plan details = %q", groupPlan.Details)
	}
	if len(groupPlan.Children) != 1 || groupPlan.Children[0].Operation != "Materialized" {
		t.Fatalf("Group plan input = %#v", groupPlan.Children)
	}
}

func TestJoinKindPlanLabelsAreStable(t *testing.T) {
	cases := []struct {
		kind JoinKind
		want string
	}{
		{JoinKindInner, "inner"},
		{JoinKindLeftOuter, "left-outer"},
		{JoinKindRightOuter, "right-outer"},
		{JoinKindFullOuter, "full-outer"},
		{JoinKindLeftAnti, "left-anti"},
		{JoinKindRightAnti, "right-anti"},
	}
	for _, tc := range cases {
		if got := joinKindName(tc.kind); got != tc.want {
			t.Errorf("joinKindName(%d) = %q, want %q", tc.kind, got, tc.want)
		}
	}
}


func TestTableValueSnapshotPreservesDistinctPlanSource(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name: "id"}}, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	distinct, err := source.DistinctLazy()
	if err != nil {
		t.Fatal(err)
	}
	if got := distinct.Plan().Operation; got != "Distinct" {
		t.Fatalf("source plan operation = %q, want Distinct", got)
	}

	wrapped := TableValue(distinct)
	snapshot, ok := wrapped.Table()
	if !ok {
		t.Fatal("TableValue snapshot could not be read back")
	}
	plan := snapshot.Plan()
	if plan.Operation != "Distinct" {
		t.Fatalf("snapshot plan operation = %q, want Distinct", plan.Operation)
	}
	if len(plan.Children) != 1 || plan.Children[0].Operation != "Materialized" {
		t.Fatalf("snapshot distinct source = %#v, want one materialized child", plan.Children)
	}
}

func TestMaterializeDetachesSourceTableWhilePreservingPlan(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(5)})
	opens := 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		opens++
		return &sliceTableIterator{rows: []Value{row}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	source.planOperation = "Filter"
	source.planDetails = "predicates=1"

	materialized, err := source.Materialize(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatalf("Materialize: %v", err)
	}
	if opens != 1 || materialized.RowCount() != 1 {
		t.Fatalf("opens=%d rows=%d, want 1 and 1", opens, materialized.RowCount())
	}
	if len(materialized.planSources) != 0 {
		t.Fatalf("materialized table retains %d source Table pointers, want none", len(materialized.planSources))
	}
	if len(materialized.planSourceNodes) != 1 {
		t.Fatalf("detached plan children=%d, want one", len(materialized.planSourceNodes))
	}
	// The materialized plan is a point-in-time snapshot, not a live view of
	// subsequent source metadata changes.
	source.planOperation = "MutatedSource"
	source.planDetails = "changed after materialization"
	plan := materialized.Plan()
	if plan.Operation != "Materialize" || len(plan.Children) != 1 ||
		plan.Children[0].Operation != "Filter" || plan.Children[0].Details != "predicates=1" {
		t.Fatalf("materialized plan lost source metadata: %+v", plan)
	}

	clone := materialized.clone()
	if len(clone.planSources) != 0 || len(clone.planSourceNodes) != 1 {
		t.Fatal("Table.clone did not preserve detached plan metadata independently")
	}
	plan.Children[0].Operation = "Mutated"
	clone.planSourceNodes[0].Operation = "Mutated clone"
	if got := materialized.Plan().Children[0].Operation; got != "Filter" {
		t.Fatalf("plan snapshot was aliased through returned Plan or clone: %q", got)
	}
	// The clone owns its detached nodes, so mutating them is visible only
	// through the clone's own plan; the original snapshot stays intact.
	if got := clone.Plan().Children[0].Operation; got != "Mutated clone" {
		t.Fatalf("clone plan metadata was not independently copied: %q", got)
	}
}

func TestEagerOperatorsDetachSourceTablesButKeepPlanSnapshots(t *testing.T) {
	left, err := NewTable([]TableColumn{{Name: "id"}, {Name: "label"}}, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "label", Value: TextValue("one")}),
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := NewTable([]TableColumn{{Name: "key"}, {Name: "value"}}, []Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}, RecordField{Name: "value", Value: TextValue("matched")}),
	})
	if err != nil {
		t.Fatal(err)
	}
	left.planOperation, left.planDetails = "LeftInput", "left metadata"
	right.planOperation, right.planDetails = "RightInput", "right metadata"

	renamed, err := left.RenameColumns([][2]string{{"label", "name"}})
	if err != nil {
		t.Fatalf("RenameColumns: %v", err)
	}
	projected, err := renamed.SelectColumns([]string{"id"})
	if err != nil {
		t.Fatalf("SelectColumns: %v", err)
	}
	grouped, err := left.Group(NewEvaluationContext(), []string{"id"}, nil, GroupKindGlobal)
	if err != nil {
		t.Fatalf("Group: %v", err)
	}
	joined, err := left.NestedJoin(NewEvaluationContext(), right, []string{"id"}, []string{"key"}, "matches", JoinKindLeftOuter)
	if err != nil {
		t.Fatalf("NestedJoin: %v", err)
	}

	for name, result := range map[string]*Table{
		"RenameColumns": renamed,
		"SelectColumns": projected,
		"Group": grouped,
		"NestedJoin": joined,
	} {
		if len(result.planSources) != 0 {
			t.Errorf("%s retained %d live source tables", name, len(result.planSources))
		}
		if len(result.planSourceNodes) == 0 {
			t.Errorf("%s did not retain detached plan metadata", name)
		}
		if len(result.Plan().Children) == 0 {
			t.Errorf("%s plan lost its input nodes: %+v", name, result.Plan())
		}
	}

	joinPlan := joined.Plan()
	if len(joinPlan.Children) != 2 || joinPlan.Children[0].Details != "left metadata" ||
		joinPlan.Children[1].Details != "right metadata" {
		t.Fatalf("NestedJoin input plans not preserved in order: %+v", joinPlan.Children)
	}
	groupPlan := grouped.Plan()
	if len(groupPlan.Children) != 1 || groupPlan.Children[0].Details != "left metadata" {
		t.Fatalf("Group input plan not preserved: %+v", groupPlan.Children)
	}
}


func TestLazyOperatorKeepsExecutionSourceAliveAcrossDetachedBoundary(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name: "id"}}, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(7)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	source.planOperation = "SourceMarker"
	source.planDetails = "source snapshot"

	eager, err := source.Materialize(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatalf("Materialize: %v", err)
	}
	if len(eager.planSources) != 0 || len(eager.planSourceNodes) != 1 {
		t.Fatalf("materialized ownership = live:%d detached:%d", len(eager.planSources), len(eager.planSourceNodes))
	}

	// AddIndexColumn is lazy and must retain its execution input.
	lazy, err := eager.AddIndexColumn(NewEvaluationContext(), "index", 10, 2)
	if err != nil {
		t.Fatalf("AddIndexColumn: %v", err)
	}
	if len(lazy.planSources) != 1 || lazy.planSources[0] != eager {
		t.Fatal("lazy operator did not retain its required execution source")
	}
	plan := lazy.Plan()
	if len(plan.Children) != 1 || plan.Children[0].Operation != "Materialize" {
		t.Fatalf("lazy plan lost detached eager boundary: %+v", plan)
	}
	count, err := lazy.CountRows(NewEvaluationContext())
	if err != nil || count != 1 {
		t.Fatalf("CountRows = %d, %v; want 1, nil", count, err)
	}
	iterator, err := lazy.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("Next = %v, %v, %v", row, ok, err)
	}
	index, found, err := row.FieldWithContext("index", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("index field = %v, %v, %v", index, found, err)
	}
	wantTen := big.NewRat(10, 1)
	if got, _ := index.Number(); got.Cmp(wantTen) != 0 {
		t.Fatalf("index = %v, want 10", index)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
}


func TestTablePlanCloneAndIDsHandleDeepTreesIteratively(t *testing.T) {
	const depth = 2048
	root := TablePlanNode{
		Operation:     "root",
		OutputColumns: []string{"root-column"},
		ColumnLineage: []ColumnLineage{{OutputName: "root-output", SourcePath: []string{"root-path"}}},
	}
	current := &root
	for i := 0; i < depth; i++ {
		current.Children = []TablePlanNode{{
			Operation:     "node",
			OutputColumns: []string{"column"},
			ColumnLineage: []ColumnLineage{{OutputName: "output", SourcePath: []string{"path"}}},
		}}
		current = &current.Children[0]
	}

	cloned := cloneTablePlanNode(root)
	assignTablePlanNodeIDs(&cloned, "n0")
	if cloned.ID != "n0" {
		t.Fatalf("root ID = %q, want n0", cloned.ID)
	}
	leaf := &cloned
	for i := 0; i < depth; i++ {
		if len(leaf.Children) != 1 {
			t.Fatalf("depth %d has %d children, want 1", i, len(leaf.Children))
		}
		leaf = &leaf.Children[0]
	}
	if leaf.ID == "" || leaf.Operation != "node" {
		t.Fatalf("deep leaf was not cloned/identified: %+v", *leaf)
	}

	cloned.OutputColumns[0] = "changed"
	cloned.ColumnLineage[0].SourcePath[0] = "changed"
	if root.OutputColumns[0] != "root-column" || root.ColumnLineage[0].SourcePath[0] != "root-path" {
		t.Fatal("clone shares mutable root metadata with source")
	}
}


func TestTablePlanBuildAndExplainHandleDeepLiveSourceChains(t *testing.T) {
	const depth = 1200
	root := &Table{planOperation: "SyntheticRoot"}
	current := root
	for i := 0; i < depth; i++ {
		child := &Table{planOperation: "SyntheticNode"}
		current.planSources = []*Table{child}
		current = child
	}

	plan := root.Plan()
	if plan.Operation != "SyntheticRoot" || len(plan.Children) != 1 {
		t.Fatalf("unexpected plan root: operation=%q children=%d", plan.Operation, len(plan.Children))
	}
	node := plan
	for i := 0; i < depth; i++ {
		if len(node.Children) != 1 {
			t.Fatalf("plan chain ended at depth %d", i)
		}
		node = node.Children[0]
	}
	if node.Operation != "SyntheticNode" || node.ID == "" {
		t.Fatalf("deep plan leaf = operation %q ID %q", node.Operation, node.ID)
	}

	explain := root.Explain()
	if got := strings.Count(explain, "SyntheticNode"); got != depth {
		t.Fatalf("Explain rendered %d synthetic nodes, want %d", got, depth)
	}
	analyzed := root.ExplainAnalyze(nil)
	if !strings.Contains(analyzed, "Execution plan:") ||
		strings.Count(analyzed, "SyntheticNode") != depth ||
		!strings.Contains(analyzed, "Observed operator totals: unavailable") {
		t.Fatal("ExplainAnalyze did not render the complete deep plan")
	}
}



func TestTablePlanNodeIDsPreserveWideAndNestedPaths(t *testing.T) {
	root := TablePlanNode{Operation: "Root", Children: make([]TablePlanNode, 12)}
	for i := range root.Children {
		root.Children[i] = TablePlanNode{
			Operation: "Branch",
			Children: []TablePlanNode{{Operation: "Leaf"}},
		}
	}
	assignTablePlanNodeIDs(&root, "custom")
	if root.ID != "custom" {
		t.Fatalf("root ID = %q", root.ID)
	}
	for i := range root.Children {
		want := "custom." + strconv.Itoa(i)
		branch := &root.Children[i]
		if branch.ID != want {
			t.Errorf("branch %d ID = %q, want %q", i, branch.ID, want)
		}
		if len(branch.Children) != 1 || branch.Children[0].ID != want+".0" {
			t.Errorf("branch %d leaf = %#v, want ID %q", i, branch.Children, want+".0")
		}
	}
	if got := tablePlanChildNodeID("n0.10", 11); got != "n0.10.11" {
		t.Fatalf("child ID = %q, want n0.10.11", got)
	}
}

func BenchmarkTablePlanNodeIDFormatting(b *testing.B) {
	parent := "n0.12.345.6789"
	b.Run("BuilderAppendInt", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			_ = tablePlanChildNodeID(parent, i%1000)
		}
	})
	b.Run("FmtSprintfBaseline", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			_ = fmt.Sprintf("%s.%d", parent, i%1000)
		}
	})
}


func TestCloneTablePlanNodeDetachesWideChildMetadata(t *testing.T) {
	root := TablePlanNode{
		Operation: "Root",
		Children: []TablePlanNode{{
			Operation:     "Child",
			OutputColumns: []string{"id", "value"},
			ColumnLineage: []ColumnLineage{{
				OutputName:    "value",
				SourceName:    "input",
				SourcePath:    []string{"nested", "value"},
				SourceColumns: []string{"left", "right"},
				Sources: []ColumnLineageSource{{
					InputIndex: 1,
					ColumnName: "value",
					Path:       []string{"record", "value"},
				}},
			}},
		}},
	}
	clone := cloneTablePlanNode(root)
	clone.Children[0].OutputColumns[0] = "changed"
	lineage := &clone.Children[0].ColumnLineage[0]
	lineage.SourcePath[0] = "changed"
	lineage.SourceColumns[0] = "changed"
	lineage.Sources[0].Path[0] = "changed"

	original := &root.Children[0]
	if original.OutputColumns[0] != "id" ||
		original.ColumnLineage[0].SourcePath[0] != "nested" ||
		original.ColumnLineage[0].SourceColumns[0] != "left" ||
		original.ColumnLineage[0].Sources[0].Path[0] != "record" {
		t.Fatalf("clone mutation leaked into source: %+v", *original)
	}
}

func BenchmarkCloneTablePlanNodeWide(b *testing.B) {
	const width = 128
	root := TablePlanNode{
		Operation: "Root",
		Children:  make([]TablePlanNode, width),
	}
	for i := range root.Children {
		root.Children[i] = TablePlanNode{
			ID:            "n0." + strconv.Itoa(i),
			Operation:     "Branch",
			OutputColumns: []string{"id", "name", "value"},
			ColumnLineage: []ColumnLineage{{
				OutputName:   "value",
				SourceName:   "source",
				SourcePath:   []string{"nested", "value"},
				SourceColumns: []string{"a", "b"},
			}},
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = cloneTablePlanNode(root)
	}
}


func BenchmarkTablePlanMaterializedAndWideSources(b *testing.B) {
	materialized := &Table{planOperation: "Materialized"}
	sources := make([]*Table, 128)
	for i := range sources {
		sources[i] = &Table{planOperation: "Input"}
	}
	wide := &Table{planOperation: "Wide", planSources: sources}

	b.Run("MaterializedNoLiveSources", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			_ = materialized.Plan()
		}
	})
	b.Run("WideLiveSources", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			_ = wide.Plan()
		}
	})
}

func BenchmarkCloneTablePlanNodeDeep(b *testing.B) {
	const depth = 256
	root := TablePlanNode{Operation: "Root"}
	current := &root
	for i := 0; i < depth; i++ {
		current.Children = []TablePlanNode{{Operation: "Node"}}
		current = &current.Children[0]
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = cloneTablePlanNode(root)
	}
}

func TestTablePlanDeepJSONRoundTrip(t *testing.T) {
	const depth = 1200
	root := &Table{planOperation: "JSONRoot"}
	current := root
	for i := 0; i < depth; i++ {
		child := &Table{planOperation: "JSONNode"}
		current.planSources = []*Table{child}
		current = child
	}

	plan := root.Plan()
	encoded, err := json.Marshal(plan)
	if err != nil {
		t.Fatalf("Marshal deep plan: %v", err)
	}
	var decoded TablePlanNode
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("Unmarshal deep plan: %v", err)
	}
	if decoded.Operation != "JSONRoot" || len(decoded.Children) != 1 {
		t.Fatalf("decoded root = operation %q children %d", decoded.Operation, len(decoded.Children))
	}
	node := decoded
	wantID := "n0"
	for i := 0; i < depth; i++ {
		if len(node.Children) != 1 {
			t.Fatalf("decoded plan ended at depth %d", i)
		}
		node = node.Children[0]
		wantID += ".0"
	}
	if node.Operation != "JSONNode" || node.ID != wantID {
		t.Fatalf("decoded leaf = operation %q ID %q, want JSONNode %q", node.Operation, node.ID, wantID)
	}
}


func TestTablePlanCycleDetectionIsPathScopedAndHandlesSelfLoops(t *testing.T) {
	leaf := &Table{planOperation: "Leaf"}
	shared := &Table{planOperation: "Shared", planSources: []*Table{leaf}}
	left := &Table{planOperation: "Left", planSources: []*Table{shared}}
	right := &Table{planOperation: "Right", planSources: []*Table{shared}}
	root := &Table{planOperation: "Root", planSources: []*Table{left, right}}

	plan := root.Plan()
	if len(plan.Children) != 2 {
		t.Fatalf("root children = %d, want 2", len(plan.Children))
	}
	for i, branch := range plan.Children {
		if len(branch.Children) != 1 || branch.Children[0].Operation != "Shared" {
			t.Fatalf("branch %d shared subtree = %#v", i, branch.Children)
		}
		if len(branch.Children[0].Children) != 1 || branch.Children[0].Children[0].Operation != "Leaf" {
			t.Fatalf("branch %d leaf subtree = %#v", i, branch.Children[0].Children)
		}
	}

	self := &Table{planOperation: "Self"}
	self.planSources = []*Table{self}
	selfPlan := self.Plan()
	if len(selfPlan.Children) != 1 || selfPlan.Children[0].Operation != "Cycle" ||
		selfPlan.Children[0].ID != "n0.0" {
		t.Fatalf("self-cycle plan child = %#v", selfPlan.Children)
	}
	encoded, err := json.Marshal(selfPlan)
	if err != nil {
		t.Fatalf("marshal self-cycle plan: %v", err)
	}
	var decoded TablePlanNode
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("unmarshal self-cycle plan: %v", err)
	}
	if len(decoded.Children) != 1 || decoded.Children[0].Operation != "Cycle" {
		t.Fatalf("JSON cycle marker = %#v", decoded.Children)
	}
}

func TestTablePlanDetectsCycleAtEndOfDeepLiveSourceChain(t *testing.T) {
	const depth = 1200
	root := &Table{planOperation: "Root"}
	current := root
	for i := 0; i < depth; i++ {
		child := &Table{planOperation: "Node"}
		current.planSources = []*Table{child}
		current = child
	}
	current.planSources = []*Table{root}

	plan := root.Plan()
	node := plan
	for i := 0; i < depth; i++ {
		if len(node.Children) != 1 || node.Children[0].Operation != "Node" {
			t.Fatalf("source chain ended or changed at depth %d: %#v", i, node.Children)
		}
		node = node.Children[0]
	}
	if len(node.Children) != 1 || node.Children[0].Operation != "Cycle" {
		t.Fatalf("deep back-edge = %#v, want terminal Cycle node", node.Children)
	}
}

func BenchmarkTablePlanDeepOperations(b *testing.B) {
	const depth = 256
	root := &Table{planOperation: "BenchmarkRoot"}
	current := root
	for i := 0; i < depth; i++ {
		child := &Table{planOperation: "BenchmarkNode"}
		current.planSources = []*Table{child}
		current = child
	}
	b.Run("Plan", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ { _ = root.Plan() }
	})
	b.Run("Explain", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ { _ = root.Explain() }
	})
	b.Run("JSON", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			encoded, err := json.Marshal(root.Plan())
			if err != nil { b.Fatal(err) }
			_ = encoded
		}
	})
}


func TestTablePlanDetectsCyclesWithoutCollapsingSharedSources(t *testing.T) {
	shared := &Table{planOperation: "Shared"}
	root := &Table{planOperation: "Root", planSources: []*Table{shared, shared}}
	rootPlan := root.Plan()
	if len(rootPlan.Children) != 2 {
		t.Fatalf("shared source edges = %d, want 2", len(rootPlan.Children))
	}
	for i, child := range rootPlan.Children {
		if child.Operation != "Shared" {
			t.Fatalf("shared child %d operation = %q, want Shared", i, child.Operation)
		}
	}

	cycleRoot := &Table{planOperation: "CycleRoot"}
	cycleChild := &Table{planOperation: "CycleChild"}
	cycleRoot.planSources = []*Table{cycleChild}
	cycleChild.planSources = []*Table{cycleRoot}
	plan := cycleRoot.Plan()
	if len(plan.Children) != 1 || plan.Children[0].Operation != "CycleChild" {
		t.Fatalf("cycle child = %#v", plan.Children)
	}
	if len(plan.Children[0].Children) != 1 ||
		plan.Children[0].Children[0].Operation != "Cycle" ||
		plan.Children[0].Children[0].Details != "source table cycle" {
		t.Fatalf("cycle marker = %#v", plan.Children[0].Children)
	}
	if got := strings.Count(cycleRoot.Explain(), "Cycle (source table cycle)"); got != 1 {
		t.Fatalf("Explain cycle marker count = %d, want 1", got)
	}
}


func TestCloneTablePlanNodeBatchesLineageAcrossTree(t *testing.T) {
	source := TablePlanNode{
		Operation: "Root",
		ColumnLineage: []ColumnLineage{{
			OutputName: "root", SourcePath: []string{"root", "field"},
			SourceColumns: []string{"root_source"},
			Sources: []ColumnLineageSource{{Path: []string{"root_path"}}},
		}},
		Children: []TablePlanNode{
			{Operation: "ChildA", ColumnLineage: []ColumnLineage{
				{OutputName: "a", SourcePath: []string{"a", "field"}, References: []ColumnDependencyReference{{Column: "a"}}},
				{OutputName: "b", SourceColumns: []string{"b_source"}},
			}},
			{Operation: "ChildB", Children: []TablePlanNode{{
				Operation: "Leaf",
				ColumnLineage: []ColumnLineage{{OutputName: "leaf", Sources: []ColumnLineageSource{{Path: []string{"leaf_path"}}}}},
			}}},
		},
	}
	clone := cloneTablePlanNode(source)
	if len(clone.ColumnLineage) != 1 || len(clone.Children[0].ColumnLineage) != 2 ||
		len(clone.Children[1].Children[0].ColumnLineage) != 1 {
		t.Fatalf("cloned plan lineage shape = %#v", clone)
	}
	rootLineage := clone.ColumnLineage
	childLineage := clone.Children[0].ColumnLineage
	leafLineage := clone.Children[1].Children[0].ColumnLineage
	if cap(rootLineage) != len(rootLineage) || cap(childLineage) != len(childLineage) ||
		cap(leafLineage) != len(leafLineage) {
		t.Fatalf("node lineage slices must have clipped capacities: root=%d child=%d leaf=%d",
			cap(rootLineage), cap(childLineage), cap(leafLineage))
	}
	clone.ColumnLineage[0].SourcePath[0] = "changed"
	clone.Children[0].ColumnLineage[0].References[0].Column = "changed"
	clone.Children[1].Children[0].ColumnLineage[0].Sources[0].Path[0] = "changed"
	clone.Children[0].ColumnLineage = append(clone.Children[0].ColumnLineage, ColumnLineage{OutputName: "appended"})
	if source.ColumnLineage[0].SourcePath[0] != "root" ||
		source.Children[0].ColumnLineage[0].References[0].Column != "a" ||
		source.Children[1].Children[0].ColumnLineage[0].Sources[0].Path[0] != "leaf_path" {
		t.Fatal("cloned plan tree aliases source lineage storage")
	}
	if clone.ColumnLineage[0].SourcePath[0] != "changed" ||
		clone.Children[1].Children[0].ColumnLineage[0].Sources[0].Path[0] != "changed" {
		t.Fatal("mutating one node's lineage corrupted another node's storage")
	}
}

func BenchmarkCloneTablePlanNodeWideLineageTree(b *testing.B) {
	const width = 128
	root := TablePlanNode{Operation: "Root", Children: make([]TablePlanNode, width)}
	for i := range root.Children {
		child := &root.Children[i]
		child.Operation = "Project"
		child.ColumnLineage = make([]ColumnLineage, 8)
		for j := range child.ColumnLineage {
			child.ColumnLineage[j] = ColumnLineage{
				OutputName: "output",
				SourcePath: []string{"record", "nested", "field"},
				SourceColumns: []string{"source_a", "source_b"},
				References: []ColumnDependencyReference{{Column: "source_a", AccessKind: "direct_row"}},
				Sources: []ColumnLineageSource{{InputIndex: 0, ColumnName: "source_a", Path: []string{"input", "field"}}},
				}
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = cloneTablePlanNode(root)
	}
}


func TestCloneTablePlanNodeBatchesOutputColumnsAcrossTree(t *testing.T) {
	source := TablePlanNode{
		Operation: "Root",
		OutputColumns: []string{"root_a", "root_b"},
		Children: []TablePlanNode{
			{Operation: "Child", OutputColumns: []string{"child_a", "child_b", "child_c"}},
			{Operation: "Empty"},
			{Operation: "Leaf", OutputColumns: []string{"leaf"}},
		},
	}
	clone := cloneTablePlanNode(source)
	if len(clone.OutputColumns) != 2 || len(clone.Children[0].OutputColumns) != 3 ||
		clone.Children[1].OutputColumns != nil || len(clone.Children[2].OutputColumns) != 1 {
		t.Fatalf("cloned output columns = %#v", clone)
	}
	for name, columns := range map[string][]string{
		"root": clone.OutputColumns,
		"child": clone.Children[0].OutputColumns,
		"leaf": clone.Children[2].OutputColumns,
	} {
		if cap(columns) != len(columns) {
			t.Errorf("%s output columns capacity = %d, length = %d", name, cap(columns), len(columns))
		}
	}
	clone.OutputColumns[0] = "changed_root"
	clone.Children[0].OutputColumns[0] = "changed_child"
	clone.Children[2].OutputColumns[0] = "changed_leaf"
	clone.Children[0].OutputColumns = append(clone.Children[0].OutputColumns, "appended")
	if source.OutputColumns[0] != "root_a" || source.Children[0].OutputColumns[0] != "child_a" ||
		source.Children[2].OutputColumns[0] != "leaf" {
		t.Fatal("cloned output columns alias source slices")
	}
	if clone.OutputColumns[0] != "changed_root" || clone.Children[2].OutputColumns[0] != "changed_leaf" {
		t.Fatal("mutating one node's output columns corrupted another node")
	}
}

func BenchmarkCloneTablePlanNodeWideSchemaTree(b *testing.B) {
	const width = 128
	root := TablePlanNode{Operation: "Root", OutputColumns: make([]string, 64), Children: make([]TablePlanNode, width)}
	for i := range root.OutputColumns {
		root.OutputColumns[i] = "root_column"
	}
	for i := range root.Children {
		child := &root.Children[i]
		child.Operation = "Project"
		child.OutputColumns = make([]string, 64)
		for j := range child.OutputColumns {
			child.OutputColumns[j] = "projected_column"
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = cloneTablePlanNode(root)
	}
}


func TestCloneTablePlanNodePreservesEmptyLineageRangesBetweenPopulatedNodes(t *testing.T) {
	source := TablePlanNode{
		Children: []TablePlanNode{
			{ColumnLineage: []ColumnLineage{{OutputName: "first"}}},
			{},
			{ColumnLineage: []ColumnLineage{{OutputName: "last"}}},
		},
	}
	clone := cloneTablePlanNode(source)
	if len(clone.Children[0].ColumnLineage) != 1 ||
		clone.Children[1].ColumnLineage != nil ||
		len(clone.Children[2].ColumnLineage) != 1 {
		t.Fatalf("lineage ranges = %#v", clone.Children)
	}
	clone.Children[0].ColumnLineage[0].OutputName = "changed"
	clone.Children[2].ColumnLineage[0].OutputName = "changed_last"
	if source.Children[0].ColumnLineage[0].OutputName != "first" ||
		source.Children[2].ColumnLineage[0].OutputName != "last" {
		t.Fatal("lineage ranges alias the source plan")
	}
}

func TestCloneTablePlanNodeUsesDetachedSharedNodeStorage(t *testing.T) {
	source := TablePlanNode{
		Operation: "Root",
		Children: []TablePlanNode{
			{Operation: "Left", Children: []TablePlanNode{{Operation: "LeftLeaf"}}},
			{Operation: "Right", Children: []TablePlanNode{{Operation: "RightLeaf"}, {Operation: "RightLeaf2"}}},
			{Operation: "Empty"},
		},
	}
	clone := cloneTablePlanNode(source)
	if len(clone.Children) != 3 || len(clone.Children[0].Children) != 1 || len(clone.Children[1].Children) != 2 || clone.Children[2].Children != nil {
		t.Fatalf("cloned tree shape = %#v", clone)
	}
	if cap(clone.Children) != len(clone.Children) || cap(clone.Children[0].Children) != len(clone.Children[0].Children) || cap(clone.Children[1].Children) != len(clone.Children[1].Children) {
		t.Fatal("child slices must have capacity clipped to their own ranges")
	}
	clone.Children[0].Operation = "ChangedLeft"
	clone.Children[1].Operation = "ChangedRight"
	clone.Children[0].Children[0].Operation = "ChangedLeftLeaf"
	if source.Children[0].Operation != "Left" || source.Children[1].Operation != "Right" || source.Children[0].Children[0].Operation != "LeftLeaf" {
		t.Fatal("cloned node storage aliases source tree")
	}
	clone.Children[0].Children = append(clone.Children[0].Children, TablePlanNode{Operation: "Appended"})
	if len(clone.Children[1].Children) != 2 || clone.Children[1].Children[0].Operation != "RightLeaf" {
		t.Fatal("appending to one child range corrupted a sibling range")
	}
}

func BenchmarkCloneTablePlanNodeWideAndDeepTree(b *testing.B) {
	const width = 64
	const depth = 8
	root := TablePlanNode{Operation: "Root", Children: make([]TablePlanNode, width)}
	for i := range root.Children {
		current := &root.Children[i]
		current.Operation = "Branch"
		for level := 0; level < depth; level++ {
			current.Children = []TablePlanNode{{Operation: "Node"}}
			current = &current.Children[0]
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ { _ = cloneTablePlanNode(root) }
}

func TestCloneTablePlanNodeHandlesVeryDeepTreeIteratively(t *testing.T) {
	const depth = 8192
	var source TablePlanNode
	current := &source
	for i := 0; i < depth; i++ {
		current.Children = []TablePlanNode{{Operation: "Node"}}
		current = &current.Children[0]
	}
	current.Operation = "Leaf"
	clone := cloneTablePlanNode(source)
	currentClone := &clone
	for i := 0; i < depth; i++ {
		if len(currentClone.Children) != 1 {
			t.Fatalf("depth %d has %d children, want 1", i, len(currentClone.Children))
		}
		currentClone = &currentClone.Children[0]
	}
	if currentClone.Operation != "Leaf" || len(currentClone.Children) != 0 {
		t.Fatalf("deepest cloned node = %#v", currentClone)
	}
	currentClone.Operation = "Changed"
	if current.Operation != "Leaf" {
		t.Fatal("deep clone aliases source node storage")
	}
}

func TestCloneTablePlanNodePreservesBreadthFirstChildRanges(t *testing.T) {
	source := TablePlanNode{Children: []TablePlanNode{
		{Operation: "A", Children: []TablePlanNode{{Operation: "A1"}, {Operation: "A2"}}},
		{Operation: "B", Children: []TablePlanNode{{Operation: "B1"}}},
		{Operation: "C"},
	}}
	clone := cloneTablePlanNode(source)
	got := []string{
		clone.Children[0].Children[0].Operation,
		clone.Children[0].Children[1].Operation,
		clone.Children[1].Children[0].Operation,
	}
	want := []string{"A1", "A2", "B1"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("child range %d = %q, want %q", i, got[i], want[i])
		}
	}
	clone.Children[0].Children[0].Operation = "changed"
	if clone.Children[1].Children[0].Operation != "B1" {
		t.Fatal("mutating one parent's child range corrupted another parent's range")
	}
}

func TestCloneTablePlanNodePreservesMixedBranchingTree(t *testing.T) {
	source := TablePlanNode{Operation: "Root", Children: []TablePlanNode{
		{Operation: "A", Children: []TablePlanNode{
			{Operation: "A1", Children: []TablePlanNode{{Operation: "A1a"}, {Operation: "A1b"}}},
			{Operation: "A2"},
		}},
		{Operation: "B", Children: []TablePlanNode{
			{Operation: "B1", Children: []TablePlanNode{{Operation: "B1a"}}},
			{Operation: "B2"},
		}},
		{Operation: "C"},
	}}
	clone := cloneTablePlanNode(source)
	if len(clone.Children) != 3 || len(clone.Children[0].Children) != 2 ||
		len(clone.Children[1].Children) != 2 || len(clone.Children[2].Children) != 0 {
		t.Fatalf("root/branch shape was not preserved: %#v", clone)
	}
	if got := clone.Children[0].Children[0].Children; len(got) != 2 ||
		got[0].Operation != "A1a" || got[1].Operation != "A1b" {
		t.Fatalf("A1 descendants = %#v", got)
	}
	if got := clone.Children[1].Children[0].Children; len(got) != 1 || got[0].Operation != "B1a" {
		t.Fatalf("B1 descendants = %#v", got)
	}
	clone.Children[0].Children[0].Children[0].Operation = "changed-A"
	clone.Children[1].Children[0].Children[0].Operation = "changed-B"
	if source.Children[0].Children[0].Children[0].Operation != "A1a" ||
		source.Children[1].Children[0].Children[0].Operation != "B1a" {
		t.Fatal("mixed-branch clone aliases source descendants")
	}
	if clone.Children[0].Children[0].Children[0].Operation != "changed-A" ||
		clone.Children[1].Children[0].Children[0].Operation != "changed-B" {
		t.Fatal("mutating one branch corrupted another branch")
	}
}

func TestCloneTablePlanNodeStagesOutputColumnsAndLineageTogether(t *testing.T) {
	source := TablePlanNode{
		Operation: "Root",
		OutputColumns: []string{"root_a", "root_b"},
		ColumnLineage: []ColumnLineage{{OutputName: "root_a", SourcePath: []string{"root", "a"}}},
		Children: []TablePlanNode{
			{Operation: "A", OutputColumns: []string{"a_only"}, ColumnLineage: []ColumnLineage{{OutputName: "a_only", SourceColumns: []string{"source_a"}}}},
			{Operation: "B", Children: []TablePlanNode{{
				Operation: "B1",
				OutputColumns: []string{"b1_x", "b1_y"},
				ColumnLineage: []ColumnLineage{{OutputName: "b1_x", Sources: []ColumnLineageSource{{Path: []string{"b1", "x"}}}}},
			}}},
			{Operation: "Empty"},
		},
	}
	clone := cloneTablePlanNode(source)
	if !reflect.DeepEqual(clone.OutputColumns, source.OutputColumns) ||
		!reflect.DeepEqual(clone.Children[0].OutputColumns, source.Children[0].OutputColumns) ||
		!reflect.DeepEqual(clone.Children[1].Children[0].OutputColumns, source.Children[1].Children[0].OutputColumns) {
		t.Fatalf("output columns were not preserved: %#v", clone)
	}
	if len(clone.ColumnLineage) != 1 || len(clone.Children[0].ColumnLineage) != 1 ||
		len(clone.Children[1].Children[0].ColumnLineage) != 1 || clone.Children[2].ColumnLineage != nil {
		t.Fatalf("lineage ranges were not preserved: %#v", clone)
	}
	if cap(clone.OutputColumns) != len(clone.OutputColumns) ||
		cap(clone.Children[0].OutputColumns) != len(clone.Children[0].OutputColumns) ||
		cap(clone.Children[1].Children[0].OutputColumns) != len(clone.Children[1].Children[0].OutputColumns) {
		t.Fatal("output column slices must have clipped capacities")
	}
	clone.OutputColumns[0] = "changed-root"
	clone.Children[0].OutputColumns[0] = "changed-a"
	clone.Children[1].Children[0].ColumnLineage[0].Sources[0].Path[0] = "changed-b1"
	if source.OutputColumns[0] != "root_a" || source.Children[0].OutputColumns[0] != "a_only" ||
		source.Children[1].Children[0].ColumnLineage[0].Sources[0].Path[0] != "b1" {
		t.Fatal("combined metadata staging aliases source slices")
	}
	if clone.Children[0].OutputColumns[0] != "changed-a" || clone.Children[1].Children[0].OutputColumns[0] != "b1_x" {
		t.Fatal("mutating one output-column range corrupted another node")
	}
}

func BenchmarkCloneTablePlanNodeMetadataHeavy(b *testing.B) {
	const branches = 48
	const depth = 6
	var source TablePlanNode
	for i := 0; i < branches; i++ {
		child := TablePlanNode{Operation: "Branch", OutputColumns: []string{"id", "value"}, ColumnLineage: []ColumnLineage{{OutputName: "value", SourcePath: []string{"input", "value"}}}}
		current := &child
		for level := 0; level < depth; level++ {
			current.Children = []TablePlanNode{{Operation: "Nested", OutputColumns: []string{"nested"}, ColumnLineage: []ColumnLineage{{OutputName: "nested", SourceColumns: []string{"value"}}}}}
			current = &current.Children[0]
		}
		source.Children = append(source.Children, child)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = cloneTablePlanNode(source)
	}
}

func TestCloneTablePlanNodeWritesLineageDirectlyToDetachedRanges(t *testing.T) {
	source := TablePlanNode{
		Operation: "Root",
		ColumnLineage: []ColumnLineage{{
			OutputName: "root", SourcePath: []string{"root", "field"},
			SourceColumns: []string{"root_source"},
			Sources: []ColumnLineageSource{{Path: []string{"root_source_path"}}},
			References: []ColumnDependencyReference{{Column: "root_ref"}},
		}},
		Children: []TablePlanNode{
			{Operation: "Empty"},
			{Operation: "Left", ColumnLineage: []ColumnLineage{{
				OutputName: "left", SourcePath: []string{"left", "field"},
				SourceColumns: []string{"left_source"},
				Sources: []ColumnLineageSource{{Path: []string{"left_source_path"}}},
				References: []ColumnDependencyReference{{Column: "left_ref"}},
			}}},
			{Operation: "Right", Children: []TablePlanNode{{
				Operation: "Leaf", ColumnLineage: []ColumnLineage{{
					OutputName: "leaf", SourcePath: []string{"leaf", "field"},
					SourceColumns: []string{"leaf_source"},
					Sources: []ColumnLineageSource{{Path: []string{"leaf_source_path"}}},
					References: []ColumnDependencyReference{{Column: "leaf_ref"}},
				}},
			}}},
		},
	}

	clone := cloneTablePlanNode(source)
	if clone.Children[0].ColumnLineage != nil {
		t.Fatal("empty node lineage must remain nil")
	}
	root := clone.ColumnLineage[0]
	left := clone.Children[1].ColumnLineage[0]
	leaf := clone.Children[2].Children[0].ColumnLineage[0]
	root.SourcePath[0] = "changed_root"
	root.SourceColumns[0] = "changed_root_column"
	root.Sources[0].Path[0] = "changed_root_source"
	root.References[0].Column = "changed_root_reference"
	left.SourcePath[0] = "changed_left"
	left.SourceColumns[0] = "changed_left_column"
	left.Sources[0].Path[0] = "changed_left_source"
	left.References[0].Column = "changed_left_reference"
	leaf.SourcePath[0] = "changed_leaf"
	leaf.SourceColumns[0] = "changed_leaf_column"
	leaf.Sources[0].Path[0] = "changed_leaf_source"
	leaf.References[0].Column = "changed_leaf_reference"

	if source.ColumnLineage[0].SourcePath[0] != "root" ||
		source.ColumnLineage[0].SourceColumns[0] != "root_source" ||
		source.ColumnLineage[0].Sources[0].Path[0] != "root_source_path" ||
		source.ColumnLineage[0].References[0].Column != "root_ref" ||
		source.Children[1].ColumnLineage[0].SourcePath[0] != "left" ||
		source.Children[2].Children[0].ColumnLineage[0].SourcePath[0] != "leaf" {
		t.Fatal("direct lineage cloning retained references to source metadata")
	}
	if clone.Children[1].ColumnLineage[0].SourcePath[0] != "changed_left" ||
		clone.Children[2].Children[0].ColumnLineage[0].SourcePath[0] != "changed_leaf" {
		t.Fatal("mutating one node's lineage range corrupted another node")
	}
}

func TestCloneTablePlanNodeHandlesVeryWidePreallocatedStorage(t *testing.T) {
	const width = 2048
	source := TablePlanNode{Operation: "Root", Children: make([]TablePlanNode, width)}
	for i := range source.Children {
		source.Children[i] = TablePlanNode{
			ID:        strconv.Itoa(i),
			Operation: "Branch",
			Children: []TablePlanNode{{Operation: "Leaf"}},
		}
	}

	clone := cloneTablePlanNode(source)
	if len(clone.Children) != width || cap(clone.Children) != width {
		t.Fatalf("root child range len/cap = %d/%d, want %d/%d", len(clone.Children), cap(clone.Children), width, width)
	}
	for i := range clone.Children {
		child := &clone.Children[i]
		if child.ID != strconv.Itoa(i) || len(child.Children) != 1 || child.Children[0].Operation != "Leaf" {
			t.Fatalf("cloned branch %d is incomplete: %#v", i, child)
		}
		if cap(child.Children) != len(child.Children) {
			t.Fatalf("branch %d child range capacity = %d, want %d", i, cap(child.Children), len(child.Children))
		}
	}
	clone.Children[0].Children[0].Operation = "changed"
	if source.Children[0].Children[0].Operation != "Leaf" || clone.Children[1].Children[0].Operation != "Leaf" {
		t.Fatal("wide clone child ranges are not independently detached")
	}
}

func BenchmarkCloneTablePlanNodeVeryWide(b *testing.B) {
	const width = 4096
	root := TablePlanNode{Operation: "Root", Children: make([]TablePlanNode, width)}
	for i := range root.Children {
		root.Children[i] = TablePlanNode{ID: strconv.Itoa(i), Operation: "Branch"}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = cloneTablePlanNode(root)
	}
}

func TestCloneTablePlanNodePreservesBalancedWideTree(t *testing.T) {
	const width = 17
	const depth = 5
	root := TablePlanNode{Operation: "Root", Children: make([]TablePlanNode, width)}
	for i := range root.Children {
		current := &root.Children[i]
		for level := 0; level < depth; level++ {
			current.Operation = "Branch"
			current.ID = strconv.Itoa(i) + "." + strconv.Itoa(level)
			current.Children = make([]TablePlanNode, width)
			current = &current.Children[0]
		}
		current.Operation = "Leaf"
	}

	clone := cloneTablePlanNode(root)
	for i := range clone.Children {
		current := &clone.Children[i]
		for level := 0; level < depth; level++ {
			if current.Operation != "Branch" || len(current.Children) != width {
				t.Fatalf("branch %d at level %d was not cloned correctly", i, level)
			}
			current = &current.Children[0]
		}
		if current.Operation != "Leaf" {
			t.Fatalf("branch %d leaf operation = %q, want Leaf", i, current.Operation)
		}
	}
	clone.Children[0].Children[0].Operation = "changed"
	if root.Children[0].Children[0].Operation == "changed" || clone.Children[1].Children[0].Operation == "changed" {
		t.Fatal("balanced wide tree clone ranges are not detached")
	}
}

func BenchmarkCloneTablePlanNodeBalancedWideTree(b *testing.B) {
	const width = 16
	const depth = 5
	root := TablePlanNode{Operation: "Root", Children: make([]TablePlanNode, width)}
	for i := range root.Children {
		current := &root.Children[i]
		for level := 0; level < depth; level++ {
			current.Operation = "Branch"
			current.Children = make([]TablePlanNode, width)
			current = &current.Children[0]
		}
		current.Operation = "Leaf"
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = cloneTablePlanNode(root)
	}
}
