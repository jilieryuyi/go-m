package runtime

import (
	"errors"
	"fmt"
)

func tableContainsRecords(table *Table, records []Value, criteria Value, requireAll bool, context *EvaluationContext) (found bool, resultErr error) {
	if table == nil {
		return false, fmt.Errorf("table membership requires a table")
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	// The empty-set identities are independent of the table contents. Return
	// before opening a lazy source so ContainsAny(table, {}) is false and
	// ContainsAll(table, {}) is true without triggering upstream work.
	if len(records) == 0 {
		return requireAll, nil
	}

	type membershipRecord struct {
		value   Value
		columns []string
		matched bool
	}
	prepared := make([]membershipRecord, len(records))
	columns := table.Columns()
	isComparer := criteria.Kind() == KindFunction
	for recordIndex, record := range records {
		fields, err := record.FieldsWithContext(context)
		if err != nil {
			return false, fmt.Errorf("membership record %d must be a record: %w", recordIndex, err)
		}
		fallback := make([]string, len(fields))
		for i, field := range fields {
			fallback[i] = field.Name
		}
		selected, err := matchingCriteria(criteria, fallback, context, "Table membership")
		if err != nil {
			return false, err
		}
		if !isComparer && len(selected) == 0 {
			return false, fmt.Errorf("membership record %d has no comparison fields", recordIndex)
		}
		if !isComparer {
			for _, name := range selected {
				if tableColumnIndex(columns, name) < 0 {
					return false, fmt.Errorf("Table membership comparison column %q does not exist", name)
				}
			}
			if err := validateMatchingRow(record, selected, context, "Table membership"); err != nil {
				return false, err
			}
		} else if callable, ok := criteria.Function(); !ok || callable == nil {
			return false, fmt.Errorf("Table membership equationCriteria must be callable")
		}
		prepared[recordIndex] = membershipRecord{value: record, columns: selected}
	}

	iterator, err := table.Iterate()
	if err != nil {
		return false, err
	}
	defer func() {
		if closeErr := iterator.Close(); closeErr != nil && !errors.Is(resultErr, closeErr) {
			resultErr = errors.Join(resultErr, fmt.Errorf("Table membership iterator close: %w", closeErr))
		}
	}()

	matchedCount := 0
	for rowIndex := 0; ; rowIndex++ {
		if err := context.HostContext().Err(); err != nil {
			return false, err
		}
		row, ok, err := iterator.Next(context)
		if err != nil {
			return false, err
		}
		if !ok {
			return requireAll && matchedCount == len(prepared), nil
		}
		for recordIndex := range prepared {
			candidate := &prepared[recordIndex]
			if candidate.matched {
				continue
			}
			equal, compareErr := matchingRowEqualWithComparer(row, candidate.value, candidate.columns, criteria, context)
			if compareErr != nil {
				return false, fmt.Errorf("source row %d against membership record %d: %w", rowIndex, recordIndex, compareErr)
			}
			if !equal {
				continue
			}
			candidate.matched = true
			matchedCount++
			if !requireAll {
				return true, nil
			}
			if matchedCount == len(prepared) {
				return true, nil
			}
		}
	}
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
