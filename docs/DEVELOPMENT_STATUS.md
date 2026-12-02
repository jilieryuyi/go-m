// reserveTableConversionBytes accounts for the output row/field storage
// allocated by eager table/list conversion functions.
func reserveTableConversionBytes(ctx *EvaluationContext, rows, columns int64, function string) error {
	if rows <= 0 || columns < 0 { return nil }
	if ctx == nil { ctx = NewEvaluationContext() }
	const rowOverhead int64 = 64
	const valueSize int64 = 24
	if columns > (int64(^uint64(0)>>1)-rowOverhead)/valueSize {
		return fmt.Errorf("%s output size overflow", function)
	}
	perRow := rowOverhead + columns*valueSize
	if rows > int64(^uint64(0)>>1)/perRow {
		return fmt.Errorf("%s output size overflow", function)
	}
	if err := ctx.consumeBytes(rows*perRow); err != nil { return fmt.Errorf("%s output allocation: %w", function, err) }
	return nil
}

package runtime

import (
	"fmt"
	"strings"
)

func tableFromList(args []Value, ctx *EvaluationContext) (Value, error) {
	if len(args) == 0 || args[0].Kind() != KindList {
		return Value{}, fmt.Errorf("Table.FromList list: %w", ErrTypeMismatch)
	}
	var splitter Value
	if len(args) > 1 && args[1].Kind() != KindNull {
		if args[1].Kind() != KindFunction { return Value{}, fmt.Errorf("Table.FromList splitter: %w", ErrTypeMismatch) }
		splitter = args[1]
	}
	var columnNames []string
	columnCount := 0
	if len(args) > 2 && args[2].Kind() != KindNull {
		if count, ok := args[2].Number(); ok {
			if !count.IsInt() || !count.Num().IsInt64() || count.Sign() <= 0 || count.Num().Int64() > int64(int(^uint(0)>>1)) {
				return Value{}, fmt.Errorf("Table.FromList columns must be a positive integer or list of names")
			}
			columnCount = int(count.Num().Int64())
			columnNames = make([]string, columnCount)
			for i := range columnNames { columnNames[i] = fmt.Sprintf("Column%d", i+1) }
		} else if args[2].Kind() == KindList {
			var err error
			columnNames, err = textList(args[2], ctx)
			if err != nil { return Value{}, fmt.Errorf("Table.FromList columns: %w", err) }
			if len(columnNames) == 0 { return Value{}, fmt.Errorf("Table.FromList columns must not be empty") }
			columnCount = len(columnNames)
		} else {
			return Value{}, fmt.Errorf("Table.FromList columns must be a positive integer or list of names")
		}
	}
	defaultValue := NullValue()
	if len(args) > 3 { defaultValue = args[3] }
	extraMode := int64(1) // ExtraValues.Error
	if len(args) > 4 && args[4].Kind() != KindNull {
		n, ok := args[4].Number()
		if !ok || !n.IsInt() || !n.Num().IsInt64() { return Value{}, fmt.Errorf("Table.FromList extraValues must be an ExtraValues value") }
		extraMode = n.Num().Int64()
	}
	if extraMode < 0 || extraMode > 2 { return Value{}, fmt.Errorf("Table.FromList extraValues must be ExtraValues.List, Error or Ignore") }

	items, err := args[0].ListWithContext(ctx)
	if err != nil { return Value{}, fmt.Errorf("Table.FromList source: %w", err) }
	if err := reserveTableConversionBytes(ctx, int64(len(items)), int64(columnCount), "Table.FromList"); err != nil { return Value{}, err }
	rows := make([]Value, 0, len(items))
	for index, item := range items {
		var split Value
		if splitter.Kind() == KindFunction {
			split, err = invokeHostFunction(splitter, []Value{item}, ctx)
			if err != nil { return Value{}, fmt.Errorf("Table.FromList splitter item %d: %w", index, err) }
		} else if text, ok := item.Text(); ok {
			parts, splitErr := splitDelimitedCSV(text, ",")
			if splitErr != nil { return Value{}, fmt.Errorf("Table.FromList default splitter item %d: %w", index, splitErr) }
			values := make([]Value, len(parts))
			for i, part := range parts { values[i] = TextValue(part) }
			split = ListValue(values...)
		} else {
			split = ListValue(item)
		}
		values, splitErr := split.ListWithContext(ctx)
		if splitErr != nil { return Value{}, fmt.Errorf("Table.FromList splitter item %d must return a list: %w", index, splitErr) }
		if columnCount == 0 {
			columnCount = len(values)
			if columnCount == 0 { return Value{}, fmt.Errorf("Table.FromList splitter item %d returned no columns", index) }
			columnNames = make([]string, columnCount)
			for i := range columnNames { columnNames[i] = fmt.Sprintf("Column%d", i+1) }
		}
		if len(values) > columnCount {
			switch extraMode {
			case 1:
				return Value{}, fmt.Errorf("Table.FromList splitter item %d returned %d values for %d columns", index, len(values), columnCount)
			case 2:
				values = values[:columnCount]
			case 0:
				combined := append([]Value(nil), values[:columnCount-1]...)
				combined = append(combined, ListValue(values[columnCount-1:]...))
				values = combined
			}
		}
		if len(values) < columnCount {
			padded := make([]Value, columnCount)
			copy(padded, values)
			for i := len(values); i < columnCount; i++ { padded[i] = defaultValue }
			values = padded
		}
		fields := make([]RecordField, columnCount)
		for i, value := range values { fields[i] = RecordField{Name: columnNames[i], Value: value} }
		row, rowErr := RecordValue(fields...)
		if rowErr != nil { return Value{}, fmt.Errorf("Table.FromList item %d: %w", index, rowErr) }
		rows = append(rows, row)
	}
	if columnCount == 0 { columnCount = 1; columnNames = []string{"Column1"} }
	columns := make([]TableColumn, columnCount)
	for i, name := range columnNames { columns[i] = TableColumn{Name: name, TypeName: "any"} }
	table, err := newTableWithContext(columns, rows, ctx)
	if err != nil { return Value{}, fmt.Errorf("Table.FromList: %w", err) }
	return TableValue(table), nil
}

func tableToList(args []Value, ctx *EvaluationContext) (result Value, resultErr error) {
	if len(args) == 0 || args[0].Kind() != KindTable { return Value{}, fmt.Errorf("Table.ToList table: %w", ErrTypeMismatch) }
	table, _ := args[0].Table()
	var combiner Value
	if len(args) > 1 && args[1].Kind() != KindNull {
		if args[1].Kind() != KindFunction { return Value{}, fmt.Errorf("Table.ToList combiner: %w", ErrTypeMismatch) }
		combiner = args[1]
	}
	iterator, err := table.Iterate()
	if err != nil { return Value{}, err }
	defer func() {
		if closeErr := iterator.Close(); closeErr != nil {
			if resultErr == nil { resultErr = fmt.Errorf("Table.ToList iterator close: %w", closeErr) } else { resultErr = fmt.Errorf("%w; Table.ToList iterator close: %v", resultErr, closeErr) }
		}
	}()
	out := make([]Value, 0)
	columns := table.Columns()
	for rowIndex := 0; ; rowIndex++ {
		if ctx != nil {
			if err := ctx.HostContext().Err(); err != nil { return Value{}, err }
		}
		row, ok, nextErr := iterator.Next(ctx)
		if nextErr != nil { return Value{}, nextErr }
		if !ok { break }
		fields, fieldErr := row.FieldsWithContext(ctx)
		if fieldErr != nil { return Value{}, fmt.Errorf("Table.ToList row %d: %w", rowIndex, fieldErr) }
		byName := make(map[string]Value, len(fields))
		for _, field := range fields { byName[field.Name] = field.Value }
		values := make([]Value, len(columns))
		for i, column := range columns {
			value, exists := byName[column.Name]
			if !exists { return Value{}, fmt.Errorf("Table.ToList row %d missing column %q", rowIndex, column.Name) }
			values[i] = value
		}
		if combiner.Kind() == KindFunction {
			value, callErr := invokeHostFunction(combiner, []Value{ListValue(values...)}, ctx)
			if callErr != nil { return Value{}, fmt.Errorf("Table.ToList combiner row %d: %w", rowIndex, callErr) }
			out = append(out, value)
		} else {
			combined, combineErr := combineTextValues(values, ",", 1)
			if combineErr != nil { return Value{}, fmt.Errorf("Table.ToList default combiner row %d: %w", rowIndex, combineErr) }
			out = append(out, TextValue(combined))
		}
	}
	return ListValue(out...), nil
}

func combinerTextByDelimiter(args []Value, _ *EvaluationContext) (Value, error) {
	delimiter, ok := args[0].Text()
	if !ok { return Value{}, fmt.Errorf("Combiner.CombineTextByDelimiter delimiter: %w", ErrTypeMismatch) }
	quoteStyle := int64(1)
	if len(args) > 1 && args[1].Kind() != KindNull {
		n, valid := args[1].Number()
		if !valid || !n.IsInt() || !n.Num().IsInt64() { return Value{}, fmt.Errorf("Combiner quoteStyle must be QuoteStyle.Csv or QuoteStyle.None") }
		quoteStyle = n.Num().Int64()
	}
	if quoteStyle != 0 && quoteStyle != 1 { return Value{}, fmt.Errorf("Combiner quoteStyle must be QuoteStyle.Csv or QuoteStyle.None") }
	return FunctionValue(stdlibFunction("Combiner.CombineTextByDelimiter.result", []string{"values"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
		values, err := a[0].ListWithContext(ctx)
		if err != nil { return Value{}, err }
		combined, err := combineTextValues(values, delimiter, quoteStyle)
		if err != nil { return Value{}, err }
		return TextValue(combined), nil
	})), nil
}

func combineTextValues(values []Value, delimiter string, quoteStyle int64) (string, error) {
	parts := make([]string, len(values))
	for i, value := range values {
		text, ok := value.Text()
		if !ok { return "", fmt.Errorf("cannot convert row value at index %d to text: %w", i, ErrTypeMismatch) }
		if quoteStyle == 1 && (strings.Contains(text, delimiter) || strings.ContainsAny(text, "\"\r\n")) {
			text = "\"" + strings.ReplaceAll(text, "\"", "\"\"") + "\""
		}
		parts[i] = text
	}
	return strings.Join(parts, delimiter), nil
}


## P4-xx — Eager list/table conversion byte budgets (2026-12-02)

- `List.Buffer` now charges 24 bytes per copied `Value` before appending to its independent backing slice; a rejected reservation does not grow the buffer.
- `Table.FromRows` and `Table.FromColumns` reserve estimated row/field storage before allocating output records.
- `Table.FromList` reserves output storage incrementally after the splitter determines each row's actual width, including inferred schemas.
- The estimate is intentionally conservative and deterministic (64 bytes of row overhead plus 24 bytes per field); it is a runtime budget estimate, not an allocator-exact measurement.
- Regression tests cover byte-budget exhaustion and verify atomic reservation behavior for table conversions.
- Exact-HEAD CI remains unverified; Actions runner startup failures have prevented Go tests from executing.


## P4-xx — Table conversion output budgets (2026-12-02)

- Corrected runtime/stdlib_table_conversion.go so its package declaration precedes imports and declarations; source review caught this before considering the work complete.
- Table.FromRows and Table.FromColumns reserve estimated row/field storage before allocating output records.
- Table.ToRows, Table.ToColumns, and Table.ToList reserve output storage incrementally per row before building results.
- Regression coverage verifies all three Table.To paths reject output allocations when the byte budget is insufficient.
- Estimates are deterministic conservative accounting, not exact Go heap measurements.
- CI remains unverified until a runner actually executes the workflow; runner allocation failures are not test results.


## P4-xx — Native invocation cancellation preflight (2026-12-02)

- Both eager and lazy NativeFunction invocation paths now check the shared EvaluationContext host cancellation before invoking user-provided Go callbacks.
- Legacy implementations remain source-compatible; they cannot observe the context during execution, but a call already canceled at invocation time is rejected before entering the callback.
- Added direct tests covering legacy, contextual, and lazy native implementations with a canceled host context.
