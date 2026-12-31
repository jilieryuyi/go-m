package runtime

import "fmt"

// tableSort converts the M comparisonCriteria representation
// ({{"column", Order.Ascending}, ...}) into runtime sort criteria.
func tableSort(args []Value, ctx *EvaluationContext) (Value, error) {
	if len(args) < 2 || len(args) > 3 {
		return Value{}, fmt.Errorf("%w: Table.Sort requires a table, comparison criteria, and optional default comparer", ErrInvalidArity)
	}
	if args[0].Kind() != KindTable {
		return Value{}, fmt.Errorf("Table.Sort table: %w", ErrTypeMismatch)
	}
	if ctx == nil {
		ctx = NewEvaluationContext()
	}
	comparer := Value{}
	if len(args) == 3 && args[2].Kind() != KindNull {
		if args[2].Kind() != KindFunction {
			return Value{}, fmt.Errorf("Table.Sort defaultComparer must be a function or null: %w", ErrTypeMismatch)
		}
		comparer = args[2]
	}
	criteriaValues, err := args[1].ListWithContext(ctx)
	if err != nil {
		return Value{}, fmt.Errorf("Table.Sort comparisonCriteria: %w", err)
	}
	// An empty criteria list contains no ordering keys, so the input table
	// is already in the requested order. Preserve its lazy execution plan.
	if len(criteriaValues) == 0 {
		return args[0], nil
	}
	criteria := make([]SortCriterion, 0, len(criteriaValues))
	for index, item := range criteriaValues {
		pair, pairErr := item.ListWithContext(ctx)
		if pairErr != nil {
			return Value{}, fmt.Errorf("Table.Sort comparisonCriteria item %d must be {column, order}: %w", index, pairErr)
		}
		if len(pair) != 2 {
			return Value{}, fmt.Errorf("Table.Sort comparisonCriteria item %d must contain exactly a column and order", index)
		}
		column, ok := pair[0].Text()
		if !ok || column == "" {
			return Value{}, fmt.Errorf("Table.Sort comparisonCriteria item %d column must be non-empty text", index)
		}
		order, ok := pair[1].Number()
		if !ok || !order.IsInt() {
			return Value{}, fmt.Errorf("Table.Sort comparisonCriteria item %d order must be Order.Ascending or Order.Descending", index)
		}
		descending := false
		switch order.RatString() {
		case "0":
		case "1":
			descending = true
		default:
			return Value{}, fmt.Errorf("Table.Sort comparisonCriteria item %d has unsupported order %s", index, order.RatString())
		}
		criteria = append(criteria, SortCriterion{Column: column, Descending: descending})
	}
	table, _ := args[0].Table()
	viewCriteria := make([]Value, 0, len(criteria))
	for _, criterion := range criteria {
		order := int64(0)
		if criterion.Descending { order = 1 }
		record, recordErr := RecordValue(
			RecordField{Name: "Name", Value: TextValue(criterion.Column)},
			RecordField{Name: "Order", Value: NumberFromInt64(order)},
		)
		if recordErr != nil { return Value{}, recordErr }
		viewCriteria = append(viewCriteria, record)
	}
	viewArgument := ListValue(viewCriteria...)
	sorted, err := tableViewApplyOperation(table, tableViewHandlerValue(table, "OnSort"), viewArgument, ctx, func() (*Table, error) {
		return table.SortBy(ctx, criteria, comparer)
	})
	if err != nil {
		return Value{}, fmt.Errorf("Table.Sort: %w", err)
	}
	return TableValue(sorted), nil
}
