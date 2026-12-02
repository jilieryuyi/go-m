package runtime

import (
	"fmt"
	"math"
)

// AddIndexColumn appends a zero-based or caller-offset row index while keeping
// the source table lazy. The index is assigned in source order on each
// traversal; start and step are signed 64-bit integers.
func (t *Table) AddIndexColumn(context *EvaluationContext, name string, start, step int64) (*Table, error) {
	if t == nil {
		return nil, fmt.Errorf("nil table")
	}
	if name == "" {
		return nil, fmt.Errorf("Table.AddIndexColumn: column name must not be empty")
	}
	if tableColumnIndex(t.columns, name) >= 0 {
		return nil, fmt.Errorf("Table.AddIndexColumn: column %q already exists", name)
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	columns := t.Columns()
	columns = append(columns, TableColumn{Name: name, TypeName: "number"})
	next := start
	first := true
	result, err := NewLazyTable(columns, func() (TableRowIterator, error) {
		inner, openErr := t.Iterate()
		if openErr != nil {
			return nil, openErr
		}
		// Each iterator gets an independent counter. This matters because a
		// lazy table is repeatable and may be traversed more than once.
		index := start
		hasEmitted := false
		return &transformTableIterator{
			inner: inner,
			label: "Table.AddIndexColumn",
			transform: func(row Value, rowContext *EvaluationContext) (Value, error) {
				if hasEmitted && ((step > 0 && index > math.MaxInt64-step) ||
					(step < 0 && index < math.MinInt64-step)) {
					return Value{}, fmt.Errorf("Table.AddIndexColumn: index overflow")
				}
				fields, fieldErr := row.FieldsWithContext(rowContext)
				if fieldErr != nil {
					return Value{}, fieldErr
				}
				fields = append(fields, RecordField{Name: name, Value: NumberFromInt64(index)})
				if !hasEmitted {
					hasEmitted = true
				} else {
					index += step
				}
				return RecordValue(fields...)
			},
		}, nil
	})
	if err != nil {
		return nil, err
	}
	_ = next
	_ = first
	result.planOperation = "AddIndexColumn"
	result.planDetails = fmt.Sprintf("%s start=%d step=%d", name, start, step)
	result.planSources = []*Table{t}
	return result, nil
}
