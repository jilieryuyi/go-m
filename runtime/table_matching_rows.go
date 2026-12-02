package runtime

import "fmt"

// matchingRowRule is an immutable row match/replacement rule. Columns are
// selected once so each source row can be compared without rebuilding keys.
type matchingRowRule struct {
	old Value
	new Value
	columns []string
	comparer Value
}

func matchingCriteria(value Value, fallback []string, context *EvaluationContext, operation string) ([]string, error) {
	if value.Kind() == KindFunction {
		if _, ok := value.Function(); !ok { return nil, fmt.Errorf("%s equationCriteria must be callable", operation) }
		return nil, nil
	}
	if value.Kind() == KindNull || !value.IsValid() {
		return append([]string(nil), fallback...), nil
	}
	if name, ok := value.Text(); ok {
		if name == "" { return nil, fmt.Errorf("%s equationCriteria must not be empty", operation) }
		return []string{name}, nil
	}
	names, err := textList(value, context)
	if err != nil { return nil, fmt.Errorf("%s equationCriteria: expected text or list of column names", operation) }
	if len(names) == 0 { return nil, fmt.Errorf("%s equationCriteria must contain at least one column", operation) }
	seen := make(map[string]struct{}, len(names))
	for _, name := range names {
		if name == "" { return nil, fmt.Errorf("%s equationCriteria contains an empty column name", operation) }
		if _, exists := seen[name]; exists { return nil, fmt.Errorf("%s equationCriteria repeats column %q", operation, name) }
		seen[name] = struct{}{}
	}
	return names, nil
}

func matchingRowEqual(left, right Value, columns []string, context *EvaluationContext) (bool, error) {
	for _, name := range columns {
		lv, lok, err := left.FieldWithContext(name, context)
		if err != nil { return false, err }
		rv, rok, err := right.FieldWithContext(name, context)
		if err != nil { return false, err }
		if !lok || !rok { return false, nil }
		equal, err := valuesEqualWithContext(lv, rv, context)
		if err != nil { return false, err }
		if !equal { return false, nil }
	}
	return true, nil
}


func matchingRowEqualWithComparer(left, right Value, columns []string, criteria Value, context *EvaluationContext) (bool, error) {
	if criteria.Kind() != KindFunction {
		return matchingRowEqual(left, right, columns, context)
	}
	callable, ok := criteria.Function()
	if !ok || callable == nil { return false, fmt.Errorf("equationCriteria must be callable") }
	var result Value
	var err error
	switch function := callable.(type) {
	case *NativeFunction:
		result, err = function.Invoke([]Value{left, right}, context)
	case *Closure:
		result, err = function.InvokeWithContext([]Value{left, right}, context)
	default:
		result = callable.Call([]Value{left, right})
		if result.Kind() == KindError { err = mErrorFromValue(result) }
	}
	if err != nil { return false, err }
	matched, ok := result.Logical()
	if !ok { return false, fmt.Errorf("equationCriteria comparer must return a logical value") }
	return matched, nil
}

func validateMatchingRow(row Value, columns []string, context *EvaluationContext, operation string) error {
	if row.Kind() != KindRecord { return fmt.Errorf("%s rows must contain records", operation) }
	for _, name := range columns {
		if _, found, err := row.FieldWithContext(name, context); err != nil { return err } else if !found {
			return fmt.Errorf("%s row is missing comparison column %q", operation, name)
		}
	}
	return nil
}

// RemoveMatchingRows removes every source row matching at least one supplied
// row. Column-name criteria are supported; function comparers are not yet
// supported by this runtime.
func (t *Table) RemoveMatchingRows(context *EvaluationContext, rows []Value, criteria Value) (*Table, error) {
	return t.applyMatchingRows(context, rows, criteria, false)
}

// ReplaceMatchingRows applies ordered {old,new} rules to every source row.
// The first matching rule wins, matching Power Query's replacement-list model.
func (t *Table) ReplaceMatchingRows(context *EvaluationContext, replacements []Value, criteria Value) (*Table, error) {
	return t.applyMatchingRows(context, replacements, criteria, true)
}

func (t *Table) applyMatchingRows(context *EvaluationContext, entries []Value, criteria Value, replace bool) (*Table, error) {
	if t == nil { return nil, fmt.Errorf("matching-row operation requires a table") }
	if context == nil { context = NewEvaluationContext() }
	source, err := t.Materialize(context, 0)
	if err != nil { return nil, err }
	rules := make([]matchingRowRule, 0, len(entries))
	for index, entry := range entries {
		old := entry
		var replacement Value
		if replace {
			pair, listErr := entry.ListWithContext(context)
			if listErr != nil || len(pair) != 2 { return nil, fmt.Errorf("Table.ReplaceMatchingRows replacement %d must be a two-item list", index) }
			old, replacement = pair[0], pair[1]
			if replacement.Kind() != KindRecord { return nil, fmt.Errorf("Table.ReplaceMatchingRows replacement %d new row must be a record", index) }
		}
		fields, fieldErr := old.FieldsWithContext(context)
		if fieldErr != nil { return nil, fmt.Errorf("matching row %d: %w", index, fieldErr) }
		fallback := make([]string, len(fields))
		for i, field := range fields { fallback[i] = field.Name }
		isComparer := criteria.Kind() == KindFunction
		selected, criteriaErr := matchingCriteria(criteria, fallback, context, "Table matching rows")
		if criteriaErr != nil { return nil, criteriaErr }
		if !isComparer && len(selected) == 0 { return nil, fmt.Errorf("matching row %d has no comparison fields", index) }
		if !isComparer {
			for _, name := range selected {
				if tableColumnIndex(source.columns, name) < 0 {
					return nil, fmt.Errorf("Table matching rows comparison column %q does not exist in the source table", name)
				}
			}
			if err := validateMatchingRow(old, selected, context, "Table matching rows"); err != nil { return nil, err }
		}
		if replace {
			normalized, normalizeErr := newTableWithContext(source.columns, []Value{replacement}, context)
			if normalizeErr != nil { return nil, fmt.Errorf("replacement %d: %w", index, normalizeErr) }
			replacement = normalized.rows[0]
		}
		rules = append(rules, matchingRowRule{old: old, new: replacement, columns: selected, comparer: criteria})
	}
	resultRows := make([]Value, 0, len(source.rows))
	for rowIndex, row := range source.rows {
		matched := false
		for _, rule := range rules {
			equal, compareErr := matchingRowEqualWithComparer(row, rule.old, rule.columns, rule.comparer, context)
			if compareErr != nil { return nil, fmt.Errorf("source row %d: %w", rowIndex, compareErr) }
			if equal {
				matched = true
				if replace { resultRows = append(resultRows, rule.new) }
				break
			}
		}
		if !matched { resultRows = append(resultRows, row) }
	}
	if err := context.consumeRows(int64(len(resultRows))); err != nil { return nil, err }
	result, err := newTableWithContext(source.columns, resultRows, context)
	if err != nil { return nil, err }
	if replace { result.planOperation = "ReplaceMatchingRows" } else { result.planOperation = "RemoveMatchingRows" }
	result.planDetails = fmt.Sprintf("rules=%d", len(rules))
	result.planSources = []*Table{t}
	return result, nil
}

func tableRemoveMatchingRows(args []Value, context *EvaluationContext) (Value, error) {
	if len(args) < 2 || len(args) > 3 { return Value{}, fmt.Errorf("Table.RemoveMatchingRows expects 2 or 3 arguments") }
	table, ok := args[0].Table(); if !ok || table == nil { return Value{}, ErrTypeMismatch }
	rows, err := args[1].ListWithContext(context); if err != nil { return Value{}, err }
	criteria := NullValue(); if len(args) == 3 { criteria = args[2] }
	result, err := table.RemoveMatchingRows(context, rows, criteria); if err != nil { return Value{}, err }
	return TableValue(result), nil
}

func tableReplaceMatchingRows(args []Value, context *EvaluationContext) (Value, error) {
	if len(args) < 2 || len(args) > 3 { return Value{}, fmt.Errorf("Table.ReplaceMatchingRows expects 2 or 3 arguments") }
	table, ok := args[0].Table(); if !ok || table == nil { return Value{}, ErrTypeMismatch }
	replacements, err := args[1].ListWithContext(context); if err != nil { return Value{}, err }
	criteria := NullValue(); if len(args) == 3 { criteria = args[2] }
	result, err := table.ReplaceMatchingRows(context, replacements, criteria); if err != nil { return Value{}, err }
	return TableValue(result), nil
}
