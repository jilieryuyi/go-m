package runtime

import (
	"fmt"
	"math"

	"github.com/jilieryuyi/go-m/semantic"
)

// AddIndexColumn appends a numeric row index while keeping the source table
// lazy. Each traversal starts at start and advances by step in source order.
func (t *Table) AddIndexColumn(context *EvaluationContext, name string, start, step int64) (*Table, error) {
	return t.AddIndexColumnWithType(context, name, start, step, nil)
}

// AddIndexColumnWithType appends an index column with an optional declared
// output type. A nil columnType keeps the default numeric representation.
func (t *Table) AddIndexColumnWithType(context *EvaluationContext, name string, start, step int64, columnType *semantic.Type) (resultTable *Table, resultErr error) {
	if t == nil {
		return nil, fmt.Errorf("nil table")
	}
	if name == "" {
		return nil, fmt.Errorf("Table.AddIndexColumn: column name must not be empty")
	}
	if tableColumnIndex(t.columns, name) >= 0 {
		return nil, fmt.Errorf("Table.AddIndexColumn: column %q already exists", name)
	}
	indexColumn := TableColumn{Name: name, TypeName: "number"}
	if columnType != nil {
		copied := cloneType(*columnType)
		if copied.Kind == semantic.TypeUnknown || copied.Kind == semantic.TypeNull {
			return nil, fmt.Errorf("Table.AddIndexColumn columnType must be a known non-null type")
		}
		indexColumn.Type = &copied
		indexColumn.TypeName = copied.String()
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	if err := context.HostContext().Err(); err != nil {
		return nil, err
	}
	staging := newRetainedByteReservation(context)
	defer releaseReservationAndInvalidate(staging, "Table.AddIndexColumn staging cleanup", &resultErr, func() { resultTable = nil })
	if err := reserveTableColumnsSchema(staging, t.columns, "Table.AddIndexColumn input schema snapshot"); err != nil {
		return nil, err
	}
	columns := t.Columns()
	if err := context.HostContext().Err(); err != nil {
		return nil, err
	}
	if err := reserveLazyProjectionSchema(context, len(columns)+1, "Table.AddIndexColumn"); err != nil {
		return nil, err
	}
	outputColumns := make([]TableColumn, len(columns), len(columns)+1)
	copy(outputColumns, columns)
	outputColumns = append(outputColumns, indexColumn)
	columns = outputColumns
	result, err := NewLazyTable(columns, func() (TableRowIterator, error) {
		inner, openErr := t.Iterate()
		if openErr != nil {
			return nil, openErr
		}
		index := start
		emitted := false
		return &transformTableIterator{
			inner: inner,
			label: "Table.AddIndexColumn",
			transform: func(row Value, rowContext *EvaluationContext) (Value, error) {
				if emitted {
					if (step > 0 && index > math.MaxInt64-step) ||
						(step < 0 && index < math.MinInt64-step) {
						return Value{}, fmt.Errorf("Table.AddIndexColumn: index overflow")
					}
					index += step
				}
				fields, fieldErr := row.FieldsWithContext(rowContext)
				if fieldErr != nil {
					return Value{}, fieldErr
				}
				fields = append(fields, RecordField{Name: name, Value: NumberFromInt64(index)})
				emitted = true
				return RecordValue(fields...)
			},
		}, nil
	})
	if err != nil {
		return nil, err
	}
	result.planOperation = "AddIndexColumn"
	result.planDetails = fmt.Sprintf("%s start=%d step=%d", name, start, step)
	result.planSources = []*Table{t}

	// Existing columns pass through unchanged. The generated index column is
	// derived from row position rather than an input field, so it deliberately
	// has no source-column lineage entry.
	sourceOperation := t.planNode().Operation
	result.columnLineage = make([]ColumnLineage, len(t.columns))
	for i, column := range t.columns {
		result.columnLineage[i] = ColumnLineage{
			OutputName:      column.Name,
			SourceName:      column.Name,
			SourceOperation: sourceOperation,
		}
	}
	return result, nil
}
