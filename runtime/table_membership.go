package runtime

import "fmt"

func tableContainsRecords(table *Table, records []Value, criteria Value, requireAll bool, context *EvaluationContext) (bool, error) {
	if table == nil { return false, fmt.Errorf("table membership requires a table") }
	if context == nil { context = NewEvaluationContext() }
	// The empty-set identities are independent of the table contents. Return
	// before opening a lazy source so ContainsAny(table, {}) is false and
	// ContainsAll(table, {}) is true without triggering upstream work.
	if len(records) == 0 { return requireAll, nil }
	source, err := table.Materialize(context, 0)
	if err != nil { return false, err }
	for recordIndex, record := range records {
		fields, err := record.FieldsWithContext(context)
		if err != nil { return false, fmt.Errorf("membership record %d must be a record: %w", recordIndex, err) }
		fallback := make([]string, len(fields))
		for i, field := range fields { fallback[i] = field.Name }
		isComparer := criteria.Kind() == KindFunction
		selected, err := matchingCriteria(criteria, fallback, context, "Table membership")
		if err != nil { return false, err }
		if !isComparer && len(selected) == 0 { return false, fmt.Errorf("membership record %d has no comparison fields", recordIndex) }
		if !isComparer {
			for _, name := range selected {
				if tableColumnIndex(source.columns, name) < 0 { return false, fmt.Errorf("Table membership comparison column %q does not exist", name) }
			}
			if err := validateMatchingRow(record, selected, context, "Table membership"); err != nil { return false, err }
		} else if _, ok := criteria.Function(); !ok {
			return false, fmt.Errorf("Table membership equationCriteria must be callable")
		}
		found := false
		for rowIndex, row := range source.rows {
			equal, err := matchingRowEqualWithComparer(row, record, selected, criteria, context)
			if err != nil { return false, fmt.Errorf("source row %d: %w", rowIndex, err) }
			if equal { found = true; break }
		}
		if requireAll && !found { return false, nil }
		if !requireAll && found { return true, nil }
	}
	return requireAll, nil
}

func tableContains(args []Value, context *EvaluationContext) (Value, error) {
	if len(args) < 2 || len(args) > 3 { return Value{}, fmt.Errorf("Table.Contains expects 2 or 3 arguments") }
	table, ok := args[0].Table(); if !ok || table == nil { return Value{}, ErrTypeMismatch }
	criteria := NullValue(); if len(args) == 3 { criteria = args[2] }
	found, err := tableContainsRecords(table, []Value{args[1]}, criteria, true, context)
	if err != nil { return Value{}, err }
	return LogicalValue(found), nil
}

func tableContainsAny(args []Value, context *EvaluationContext) (Value, error) {
	if len(args) < 2 || len(args) > 3 { return Value{}, fmt.Errorf("Table.ContainsAny expects 2 or 3 arguments") }
	table, ok := args[0].Table(); if !ok || table == nil { return Value{}, ErrTypeMismatch }
	records, err := args[1].ListWithContext(context); if err != nil { return Value{}, err }
	criteria := NullValue(); if len(args) == 3 { criteria = args[2] }
	found, err := tableContainsRecords(table, records, criteria, false, context)
	if err != nil { return Value{}, err }
	return LogicalValue(found), nil
}

func tableContainsAll(args []Value, context *EvaluationContext) (Value, error) {
	if len(args) < 2 || len(args) > 3 { return Value{}, fmt.Errorf("Table.ContainsAll expects 2 or 3 arguments") }
	table, ok := args[0].Table(); if !ok || table == nil { return Value{}, ErrTypeMismatch }
	records, err := args[1].ListWithContext(context); if err != nil { return Value{}, err }
	criteria := NullValue(); if len(args) == 3 { criteria = args[2] }
	found, err := tableContainsRecords(table, records, criteria, true, context)
	if err != nil { return Value{}, err }
	return LogicalValue(found), nil
}
