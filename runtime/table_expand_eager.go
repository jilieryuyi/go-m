package runtime

import "fmt"

// ExpandRecordColumn replaces a record-valued column with its selected fields.
// The standard-library lazy operator is the single semantic implementation;
// this convenience method only materializes its result in the caller's context.
func (t *Table) ExpandRecordColumn(context *EvaluationContext, columnName string, selected, outputNames []string) (*Table, error) {
	if t == nil {
		return nil, fmt.Errorf("nil table")
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	if len(selected) == 0 {
		return nil, fmt.Errorf("Table.ExpandRecordColumn requires at least one selected field")
	}
	if len(outputNames) == 0 {
		outputNames = append([]string(nil), selected...)
	}
	if len(outputNames) != len(selected) {
		return nil, fmt.Errorf("expanded field names length mismatch")
	}
	selectedValues := make([]Value, len(selected))
	for i, name := range selected {
		selectedValues[i] = TextValue(name)
	}
	outputValues := make([]Value, len(outputNames))
	for i, name := range outputNames {
		outputValues[i] = TextValue(name)
	}
	result, err := tableExpandRecordColumn([]Value{
		TableValue(t),
		TextValue(columnName),
		ListValue(selectedValues...),
		ListValue(outputValues...),
	}, context)
	if err != nil {
		return nil, err
	}
	lazy, ok := result.Table()
	if !ok {
		return nil, fmt.Errorf("Table.ExpandRecordColumn produced a non-table result")
	}
	return lazy.Materialize(context, 0)
}

// ExpandListColumn expands one list-valued cell into one row per item. Null
// handling, iterator lifecycle, and schema propagation are delegated to the
// standard-library lazy operator to prevent eager/lazy semantic drift.
func (t *Table) ExpandListColumn(context *EvaluationContext, columnName string) (*Table, error) {
	if t == nil {
		return nil, fmt.Errorf("nil table")
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	result, err := tableExpandListColumn([]Value{TableValue(t), TextValue(columnName)}, context)
	if err != nil {
		return nil, err
	}
	lazy, ok := result.Table()
	if !ok {
		return nil, fmt.Errorf("Table.ExpandListColumn produced a non-table result")
	}
	return lazy.Materialize(context, 0)
}
