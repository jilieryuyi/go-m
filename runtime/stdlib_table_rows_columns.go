package runtime

import (
	"errors"
	"fmt"
)

func tableToRows(args []Value, ctx *EvaluationContext) (result Value, resultErr error) {
	if len(args) == 0 || args[0].Kind() != KindTable {
		return Value{}, fmt.Errorf("Table.ToRows table: %w", ErrTypeMismatch)
	}
	table, _ := args[0].Table()
	iterator, err := table.Iterate()
	if err != nil { return Value{}, err }
	defer func() {
		if closeErr := iterator.Close(); closeErr != nil {
			closeErr = fmt.Errorf("table iterator close: %w", closeErr)
			if resultErr == nil { resultErr = closeErr } else { resultErr = errors.Join(resultErr, closeErr) }
		}
	}()
	columns := table.Columns()
	rows := make([]Value, 0)
	for rowIndex := 0; ; rowIndex++ {
		if ctx != nil {
			if err := ctx.HostContext().Err(); err != nil { return Value{}, err }
		}
		row, ok, err := iterator.Next(ctx)
		if err != nil { return Value{}, fmt.Errorf("Table.ToRows row %d: %w", rowIndex, err) }
		if !ok { break }
		if err := reserveTableConversionBytes(ctx, 1, int64(len(columns)), "Table.ToRows"); err != nil { return Value{}, fmt.Errorf("row %d: %w", rowIndex, err) }
		values := make([]Value, len(columns))
		for i, column := range columns {
			value, found, fieldErr := row.FieldWithContext(column.Name, ctx)
			if fieldErr != nil { return Value{}, fmt.Errorf("Table.ToRows row %d column %q: %w", rowIndex, column.Name, fieldErr) }
			if !found { return Value{}, fmt.Errorf("Table.ToRows row %d missing column %q", rowIndex, column.Name) }
			values[i] = value
		}
		rows = append(rows, ListValue(values...))
	}
	return ListValue(rows...), nil
}

func tableToColumns(args []Value, ctx *EvaluationContext) (result Value, resultErr error) {
	if len(args) == 0 || args[0].Kind() != KindTable {
		return Value{}, fmt.Errorf("Table.ToColumns table: %w", ErrTypeMismatch)
	}
	table, _ := args[0].Table()
	columns := table.Columns()
	values := make([][]Value, len(columns))
	iterator, err := table.Iterate()
	if err != nil { return Value{}, err }
	defer func() {
		if closeErr := iterator.Close(); closeErr != nil {
			closeErr = fmt.Errorf("table iterator close: %w", closeErr)
			if resultErr == nil { resultErr = closeErr } else { resultErr = errors.Join(resultErr, closeErr) }
		}
	}()
	for rowIndex := 0; ; rowIndex++ {
		if ctx != nil {
			if err := ctx.HostContext().Err(); err != nil { return Value{}, err }
		}
		row, ok, nextErr := iterator.Next(ctx)
		if nextErr != nil { return Value{}, fmt.Errorf("Table.ToColumns row %d: %w", rowIndex, nextErr) }
		if !ok { break }
		if err := reserveTableConversionBytes(ctx, 1, int64(len(columns)), "Table.ToColumns"); err != nil { return Value{}, fmt.Errorf("row %d: %w", rowIndex, err) }
		for i, column := range columns {
			value, found, fieldErr := row.FieldWithContext(column.Name, ctx)
			if fieldErr != nil { return Value{}, fmt.Errorf("Table.ToColumns row %d column %q: %w", rowIndex, column.Name, fieldErr) }
			if !found { return Value{}, fmt.Errorf("Table.ToColumns row %d missing column %q", rowIndex, column.Name) }
			values[i] = append(values[i], value)
		}
	}
	columnLists := make([]Value, len(columns))
	for i := range columns { columnLists[i] = ListValue(values[i]...) }
	return ListValue(columnLists...), nil
}

func tableFromRows(args []Value, ctx *EvaluationContext) (Value, error) {
	if len(args) == 0 || args[0].Kind() != KindList {
		return Value{}, fmt.Errorf("Table.FromRows rows: %w", ErrTypeMismatch)
	}
	rows, err := args[0].ListWithContext(ctx)
	if err != nil { return Value{}, fmt.Errorf("Table.FromRows rows: %w", err) }

	var columns []TableColumn
	explicit := len(args) > 1 && args[1].Kind() != KindNull
	if explicit {
		columns, err = tableColumnsFromArgument(args[1], ctx, "Table.FromRows")
		if err != nil { return Value{}, err }
	}

	width := -1
	records := make([]Value, 0)
	for i, row := range rows {
		if row.Kind() != KindList {
			return Value{}, fmt.Errorf("Table.FromRows row %d: %w: expected list", i, ErrTypeMismatch)
		}
		values, listErr := row.ListWithContext(ctx)
		if listErr != nil { return Value{}, fmt.Errorf("Table.FromRows row %d: %w", i, listErr) }
		if width < 0 {
			width = len(values)
			if explicit {
				if width != len(columns) {
					return Value{}, fmt.Errorf("Table.FromRows row width %d does not match schema width %d", width, len(columns))
				}
			} else if width > 0 {
				columns = make([]TableColumn, width)
				for j := range columns {
					columns[j] = TableColumn{Name: fmt.Sprintf("Column%d", j+1), TypeName: "any"}
				}
			}
		}
		if len(values) != width {
			return Value{}, fmt.Errorf("Table.FromRows row %d has %d values; expected %d", i, len(values), width)
		}
		if width == 0 && len(columns) == 0 {
			return Value{}, fmt.Errorf("Table.FromRows does not support rows with zero columns")
		}

		// Reserve each row before allocating its RecordField and record storage.
		// This bounds peak intermediate memory instead of charging only after
		// every row has already been copied into a staging matrix.
		if err := reserveTableConversionBytes(ctx, 1, int64(len(columns)), "Table.FromRows"); err != nil {
			return Value{}, fmt.Errorf("row %d: %w", i, err)
		}
		fields := make([]RecordField, len(columns))
		for j, column := range columns {
			fields[j] = RecordField{Name: column.Name, Value: values[j]}
		}
		record, recordErr := RecordValue(fields...)
		if recordErr != nil { return Value{}, fmt.Errorf("Table.FromRows row %d: %w", i, recordErr) }
		records = append(records, record)
	}
	table, err := newTableWithContext(columns, records, ctx)
	if err != nil { return Value{}, fmt.Errorf("Table.FromRows: %w", err) }
	return TableValue(table), nil
}

func tableFromColumns(args []Value, ctx *EvaluationContext) (Value, error) {
	if len(args) == 0 || args[0].Kind() != KindList {
		return Value{}, fmt.Errorf("Table.FromColumns columns: %w", ErrTypeMismatch)
	}
	inputColumns, err := args[0].ListWithContext(ctx)
	if err != nil { return Value{}, fmt.Errorf("Table.FromColumns columns: %w", err) }
	columnValues := make([][]Value, len(inputColumns))
	rowCount := 0
	for i, column := range inputColumns {
		if column.Kind() != KindList { return Value{}, fmt.Errorf("Table.FromColumns column %d: %w: expected list", i, ErrTypeMismatch) }
		values, listErr := column.ListWithContext(ctx)
		if listErr != nil { return Value{}, fmt.Errorf("Table.FromColumns column %d: %w", i, listErr) }
		columnValues[i] = values
		if len(values) > rowCount { rowCount = len(values) }
	}
	var columns []TableColumn
	explicit := len(args) > 1 && args[1].Kind() != KindNull
	if explicit {
		columns, err = tableColumnsFromArgument(args[1], ctx, "Table.FromColumns")
		if err != nil { return Value{}, err }
		if len(columns) != len(columnValues) { return Value{}, fmt.Errorf("Table.FromColumns received %d columns for schema width %d", len(columnValues), len(columns)) }
		if args[1].Kind() == KindList {
			// Only columns that are actually padded with synthesized null values
			// need Optional metadata. Marking every column optional weakens the
			// resulting schema and can hide invalid nulls in complete columns.
			for i, values := range columnValues {
				if len(values) < rowCount {
					columns[i].Optional = true
				}
			}
		}
	} else {
		columns = make([]TableColumn, len(columnValues))
		for i := range columns {
			// Inferred columns are optional only when FromColumns must synthesize
			// nulls to pad that specific source column to the table row count.
			columns[i] = TableColumn{
				Name:     fmt.Sprintf("Column%d", i+1),
				TypeName: "any",
				Optional: len(columnValues[i]) < rowCount,
			}
		}
	}
	// Build output incrementally: reserve each row before allocating its
	// RecordField slice and record, rather than charging only after all source
	// columns have already been materialized.
	rows := make([]Value, 0)
	for rowIndex := 0; rowIndex < rowCount; rowIndex++ {
		if err := reserveTableConversionBytes(ctx, 1, int64(len(columns)), "Table.FromColumns"); err != nil {
			return Value{}, fmt.Errorf("row %d: %w", rowIndex, err)
		}
		fields := make([]RecordField, len(columns))
		fieldCount := 0
		for columnIndex, column := range columns {
			if rowIndex >= len(columnValues[columnIndex]) && column.Optional {
				// Preserve Optional as field absence. NewTable normalizes the
				// omitted field to null in its row representation, but the
				// declared non-nullable type is not weakened.
				continue
			}
			value := NullValue()
			if rowIndex < len(columnValues[columnIndex]) { value = columnValues[columnIndex][rowIndex] }
			fields[fieldCount] = RecordField{Name: column.Name, Value: value}
			fieldCount++
		}
		fields = fields[:fieldCount]
		record, recordErr := RecordValue(fields...)
		if recordErr != nil { return Value{}, fmt.Errorf("Table.FromColumns row %d: %w", rowIndex, recordErr) }
		rows = append(rows, record)
	}
	// Unequal source columns are padded with null, so the inferred schema must
	// allow those synthesized values even when a typed schema was not supplied.
	table, err := newTableWithContext(columns, rows, ctx)
	if err != nil { return Value{}, fmt.Errorf("Table.FromColumns: %w", err) }
	return TableValue(table), nil
}

func tableColumnsFromArgument(value Value, ctx *EvaluationContext, function string) ([]TableColumn, error) {
	if value.Kind() == KindType {
		columns, err := tableColumnsFromTypeValue(value)
		if err != nil { return nil, fmt.Errorf("%s schema: %w", function, err) }
		return columns, nil
	}
	if value.Kind() != KindList { return nil, fmt.Errorf("%s schema must be a list of column names or a table type: %w", function, ErrTypeMismatch) }
	names, err := textList(value, ctx)
	if err != nil { return nil, fmt.Errorf("%s column names: %w", function, err) }
	if len(names) == 0 { return nil, fmt.Errorf("%s schema must contain at least one column", function) }
	columns := make([]TableColumn, len(names))
	for i, name := range names { columns[i] = TableColumn{Name: name, TypeName: "any"} }
	// NewTable performs duplicate and empty-name validation.
	return columns, nil
}
