package runtime

import "fmt"

// tableSort converts the M comparisonCriteria representation
// ({{"column", Order.Ascending}, ...}) into runtime sort criteria.
func tableSort(args []Value, ctx *EvaluationContext) (Value, error) {
	if len(args) != 2 || args[0].Kind() != KindTable {
		return Value{}, fmt.Errorf("Table.Sort requires a table and comparison criteria: %w", ErrTypeMismatch)
	}
	if ctx == nil {
		ctx = NewEvaluationContext()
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
	sorted, err := table.SortBy(ctx, criteria, Value{})
	if err != nil {
		return Value{}, fmt.Errorf("Table.Sort: %w", err)
	}
	return TableValue(sorted), nil
}
