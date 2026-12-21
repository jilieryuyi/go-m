package runtime

import (
	"fmt"

	"github.com/jilieryuyi/go-m/semantic"
)

// newTableIntrinsicFunction implements M's `#table` table literal. It accepts
// the two documented column forms: a list of column names, or a table type
// whose row supplies the column schema.
func newTableIntrinsicFunction() *NativeFunction {
	return stdlibFunction("#table", []string{"columns", "rows"}, nil, tableIntrinsicLiteral)
}

// intrinsicLiteralValue resolves the intrinsic keywords that are language
// literals rather than document bindings. It deliberately excludes #shared and
// #sections, which are scope-dependent and installed by the document runtime.
func intrinsicLiteralValue(name string) (Value, bool) {
	switch name {
	case "#table":
		return FunctionValue(tableIntrinsic), true
	default:
		return Value{}, false
	}
}

var tableIntrinsic = newTableIntrinsicFunction()

func tableIntrinsicLiteral(args []Value, context *EvaluationContext) (Value, error) {
	if len(args) != 2 {
		return Value{}, fmt.Errorf("#table: expected 2 arguments, got %d", len(args))
	}
	columns, err := tableIntrinsicColumns(args[0], context)
	if err != nil {
		return Value{}, err
	}
	rows, err := tableIntrinsicRows(args[1], columns, context)
	if err != nil {
		return Value{}, err
	}
	table, err := newTableWithContext(columns, rows, context)
	if err != nil {
		return Value{}, fmt.Errorf("#table: %w", err)
	}
	return TableValue(table), nil
}

// tableIntrinsicColumns derives the column schema from either a table type or a
// list of column names. A declared column type is carried as descriptive
// metadata only: `#table` asserts the schema and does not re-validate the rows
// against it, matching how the literal is used to declare a table's shape.
func tableIntrinsicColumns(value Value, context *EvaluationContext) ([]TableColumn, error) {
	if typeInfo, ok := value.TypeInfo(); ok {
		if typeInfo.Kind != semantic.TypeTable || typeInfo.Row == nil {
			return nil, fmt.Errorf("#table: type argument must be a table type: %w", ErrTypeMismatch)
		}
		columns := make([]TableColumn, 0, len(typeInfo.Row.Fields))
		for _, field := range typeInfo.Row.Fields {
			columns = append(columns, TableColumn{
				Name:     field.Name,
				TypeName: field.Type.String(),
				Optional: field.Optional,
			})
		}
		return columns, nil
	}
	if value.Kind() != KindList {
		return nil, fmt.Errorf("#table: columns argument must be a list or a table type: %w", ErrTypeMismatch)
	}
	items, err := value.ListWithContext(context)
	if err != nil {
		return nil, fmt.Errorf("#table: columns: %w", err)
	}
	columns := make([]TableColumn, len(items))
	for index, item := range items {
		name, ok := item.Text()
		if !ok {
			return nil, fmt.Errorf("#table: column %d name must be text: %w", index, ErrTypeMismatch)
		}
		columns[index] = TableColumn{Name: name}
	}
	return columns, nil
}

// tableIntrinsicRows normalizes positional row lists and record rows into the
// record shape the table constructor requires.
func tableIntrinsicRows(value Value, columns []TableColumn, context *EvaluationContext) ([]Value, error) {
	if value.Kind() == KindTable {
		return tableIntrinsicRowsFromTable(value, context)
	}
	if value.Kind() != KindList {
		return nil, fmt.Errorf("#table: rows argument must be a list or a table: %w", ErrTypeMismatch)
	}
	items, err := value.ListWithContext(context)
	if err != nil {
		return nil, fmt.Errorf("#table: rows: %w", err)
	}
	records := make([]Value, len(items))
	for index, item := range items {
		if item.Kind() == KindRecord {
			records[index] = item
			continue
		}
		values, listErr := item.ListWithContext(context)
		if listErr != nil {
			return nil, fmt.Errorf("#table: row %d must be a list or a record: %w", index, ErrTypeMismatch)
		}
		if len(values) > len(columns) {
			return nil, fmt.Errorf("#table: row %d has %d values; expected at most %d", index, len(values), len(columns))
		}
		fields := make([]RecordField, len(values))
		for position, column := range columns[:len(values)] {
			fields[position] = RecordField{Name: column.Name, Value: values[position]}
		}
		record, recordErr := recordValueOwned(fields)
		if recordErr != nil {
			return nil, fmt.Errorf("#table: row %d: %w", index, recordErr)
		}
		records[index] = record
	}
	return records, nil
}

func tableIntrinsicRowsFromTable(value Value, context *EvaluationContext) (_ []Value, resultErr error) {
	table, ok := value.Table()
	if !ok || table == nil {
		return nil, fmt.Errorf("#table: rows argument must be a list or a table: %w", ErrTypeMismatch)
	}
	iterator, err := table.Iterate()
	if err != nil {
		return nil, fmt.Errorf("#table: rows: %w", err)
	}
	defer func() {
		if closeErr := iterator.Close(); closeErr != nil {
			resultErr = appendTableIteratorCloseError(resultErr, closeErr)
		}
	}()
	var records []Value
	for {
		row, ok, nextErr := iterator.Next(context)
		if nextErr != nil {
			return nil, fmt.Errorf("#table: rows: %w", nextErr)
		}
		if !ok {
			return records, nil
		}
		records = append(records, row)
	}
}
