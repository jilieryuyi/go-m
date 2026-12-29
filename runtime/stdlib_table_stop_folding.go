package runtime

import "fmt"

// tableStopFolding marks an explicit query-folding boundary while preserving
// the table's schema, row order, and lazy execution. The runtime currently has
// no remote folding planner; the plan marker is retained so future connector
// planners can stop pushdown at this node without changing the M surface API.
func tableStopFolding(args []Value, context *EvaluationContext) (Value, error) {
	if len(args) != 1 {
		return Value{}, fmt.Errorf("%w: Table.StopFolding requires exactly one table", ErrInvalidArity)
	}
	source, ok := args[0].Table()
	if !ok || source == nil {
		return Value{}, fmt.Errorf("Table.StopFolding table: %w", ErrTypeMismatch)
	}
	if context == nil { context = NewEvaluationContext() }
	if err := context.HostContext().Err(); err != nil { return Value{}, err }
	staging := newRetainedByteReservation(context)
	defer staging.Release()
	if err := reserveTableColumnsSchema(staging, source.columns, "Table.StopFolding input schema snapshot"); err != nil { return Value{}, err }
	columns := source.Columns()
	if err := context.HostContext().Err(); err != nil { return Value{}, err }
	if err := reserveLazyProjectionSchema(context, len(columns), "Table.StopFolding"); err != nil { return Value{}, err }
	result, err := NewLazyTable(columns, func() (TableRowIterator, error) {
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
