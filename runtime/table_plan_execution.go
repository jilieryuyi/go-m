package runtime

import "fmt"

// TablePlanExecutionResult is the materialized output of executing a table's
// existing lazy operator pipeline together with the immutable plan snapshot
// that described that pipeline before consumption.
type TablePlanExecutionResult struct {
	Table                        *Table
	Plan                         TablePlanNode
	LineageGraph                 TableLineageGraph
	// LineageNodeIDsByPlanNodeID joins execution-stat node IDs to column-lineage vertices.
	LineageNodeIDsByPlanNodeID map[string][]string
	Stats                        TableExecutionStatsSnapshot
	Rows                         int
}

// ExecuteTablePlan consumes the table through its existing row-iterator
// pipeline and returns an independent materialized result. Operator semantics
// remain implemented by the table operators and their iterators; this function
// is the common plan-execution boundary, not a second implementation of them.
//
// The caller supplies the EvaluationContext so cancellation, row/byte budgets,
// nested M evaluation, and retry semantics remain shared with the operators.
// maxRows <= 0 means no additional local row cap.
func ExecuteTablePlan(table *Table, evaluation *EvaluationContext, maxRows int) (TablePlanExecutionResult, error) {
	if table == nil {
		return TablePlanExecutionResult{}, fmt.Errorf("cannot execute a nil table plan")
	}
	if evaluation == nil {
		evaluation = NewEvaluationContext()
	}
	if err := evaluation.HostContext().Err(); err != nil {
		return TablePlanExecutionResult{}, err
	}

	// Capture the plan and its column-lineage graph before consumption. This
	// preserves the original lazy operator tree and its provenance even though
	// the returned table is materialized.
	plan := table.Plan()
	lineage, err := table.TraceTableLineageGraph()
	if err != nil {
		return TablePlanExecutionResult{}, fmt.Errorf("trace table plan lineage: %w", err)
	}
	lineageIndex, err := BuildTablePlanLineageExecutionIndex(plan, lineage)
	if err != nil {
		return TablePlanExecutionResult{}, fmt.Errorf("validate table plan lineage mapping: %w", err)
	}
	lineageIDsByPlanNode := make(map[string][]string, len(lineageIndex.NodeIDsByPlanNodeID))
	for planNodeID, nodeIDs := range lineageIndex.NodeIDsByPlanNodeID {
		lineageIDsByPlanNode[planNodeID] = append([]string(nil), nodeIDs...)
	}
	materialized, _, stats, err := table.materializeWithReservationAndStats(evaluation, maxRows, true)
	if err != nil {
		return TablePlanExecutionResult{Plan: plan, LineageGraph: lineage, LineageNodeIDsByPlanNodeID: lineageIDsByPlanNode, Stats: stats}, err
	}
	return TablePlanExecutionResult{
		Table:                        materialized,
		Plan:                         plan,
		LineageGraph:                 lineage,
		LineageNodeIDsByPlanNodeID: lineageIDsByPlanNode,
		Stats:                        stats,
		Rows:                         len(materialized.rows),
	}, nil
}
