package runtime

import "fmt"

// tableStopFolding marks an explicit query-folding boundary while preserving
// the table's schema, row order, and lazy execution. The runtime currently has
// no remote folding planner; the plan marker is retained so future connector
// planners can stop pushdown at this node without changing the M surface API.
func tableStopFolding(args []Value, _ *EvaluationContext) (Value, error) {
	if len(args) != 1 {
		return Value{}, fmt.Errorf("Table.StopFolding requires exactly one table")
	}
	source, ok := args[0].Table()
	if !ok || source == nil {
		return Value{}, fmt.Errorf("Table.StopFolding table: %w", ErrTypeMismatch)
	}
	result, err := NewLazyTable(source.Columns(), func() (TableRowIterator, error) {
		return source.Iterate()
	})
	if err != nil {
		return Value{}, err
	}
	result.planOperation = "StopFolding"
	result.planDetails = "query-folding barrier"
	result.planSources = []*Table{source}
	result.columnLineage = cloneColumnLineage(source.columnLineage)
	return TableValue(result), nil
}
