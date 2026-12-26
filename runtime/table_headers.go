package runtime

import (
	"fmt"
	"strings"
)

func tablePromoteHeaders(args []Value, ctx *EvaluationContext) (Value, error) {
	if len(args) < 1 || len(args) > 2 || args[0].Kind() != KindTable {
		return Value{}, fmt.Errorf("Table.PromoteHeaders: %w", ErrTypeMismatch)
	}
	if ctx == nil { ctx = NewEvaluationContext() }
	source, _ := args[0].Table()
	promoteAllScalars := false
	culture := ""
	if len(args) == 2 && args[1].Kind() != KindNull {
		if args[1].Kind() != KindRecord { return Value{}, fmt.Errorf("Table.PromoteHeaders options must be a record") }
		options, err := args[1].FieldsWithContext(ctx)
		if err != nil { return Value{}, err }
		for _, option := range options {
			switch option.Name {
			case "PromoteAllScalars":
				value, ok := option.Value.Logical()
				if !ok { return Value{}, fmt.Errorf("Table.PromoteHeaders PromoteAllScalars must be logical") }
				promoteAllScalars = value
			case "Culture":
				var ok bool
				culture, ok = option.Value.Text()
				if !ok { return Value{}, fmt.Errorf("Table.PromoteHeaders Culture must be text") }
				if _, _, err := numberCultureSeparators(culture); err != nil { return Value{}, err }
			default:
				return Value{}, fmt.Errorf("Table.PromoteHeaders unsupported option %q", option.Name)
			}
		}
	}

	if err := ctx.HostContext().Err(); err != nil { return Value{}, err }
	staging := newRetainedByteReservation(ctx)
	defer staging.Release()
	if err := reserveTableColumnsSchema(staging, source.columns, "Table.PromoteHeaders input schema snapshot"); err != nil { return Value{}, err }
	original := source.Columns()
	if err := ctx.HostContext().Err(); err != nil { return Value{}, err }

	// Read only the first row to establish the output schema. Every result
	// traversal opens a fresh source iterator and skips that same header row.
	peek, err := source.Iterate()
	if err != nil { return Value{}, err }
	header, hasHeader, readErr := peek.Next(ctx)
	closeErr := peek.Close()
	if readErr != nil { return Value{}, fmt.Errorf("Table.PromoteHeaders header: %w", readErr) }
	if closeErr != nil { return Value{}, fmt.Errorf("Table.PromoteHeaders header iterator close: %w", closeErr) }
	if !hasHeader {
		if err := reserveLazyProjectionSchema(ctx, len(original), "Table.PromoteHeaders"); err != nil { return Value{}, err }
		result, err := NewLazyTable(original, func() (TableRowIterator, error) { return source.Iterate() })
		if err != nil { return Value{}, err }
		result.planOperation = "PromoteHeaders"
		result.planDetails = "empty source; schema unchanged"
		result.planSources = []*Table{source}
		return TableValue(result), nil
	}
	names := make([]string, len(original))
	seen := make(map[string]struct{}, len(original))
	for i, column := range original {
		value, found, fieldErr := header.FieldWithContext(column.Name, ctx)
		if fieldErr != nil { return Value{}, fieldErr }
		if !found { return Value{}, fmt.Errorf("Table.PromoteHeaders header is missing column %q", column.Name) }
		name := ""
		if text, ok := value.Text(); ok {
			name = text
		} else if promoteAllScalars && value.Kind() == KindNumber {
			name, fieldErr = formatHeaderNumber(value, culture)
			if fieldErr != nil { return Value{}, fmt.Errorf("Table.PromoteHeaders column %q: %w", column.Name, fieldErr) }
		} else if promoteAllScalars && value.Kind() == KindLogical {
			name = value.String()
		} else {
			name = fmt.Sprintf("Column%d", i+1)
		}
		if strings.TrimSpace(name) == "" { name = fmt.Sprintf("Column%d", i+1) }
		if _, duplicate := seen[name]; duplicate { return Value{}, fmt.Errorf("Table.PromoteHeaders duplicate column name %q", name) }
		seen[name] = struct{}{}
		names[i] = name
	}
	columns := cloneTableColumns(original)
	for i := range columns { columns[i].Name = names[i] }
	if err := reserveLazyProjectionSchema(ctx, len(columns), "Table.PromoteHeaders"); err != nil { return Value{}, err }
	result, err := NewLazyTable(columns, func() (TableRowIterator, error) {
		inner, openErr := source.Iterate()
		if openErr != nil { return nil, openErr }
		return &renameTableRowsIterator{inner:inner, oldNames:source.ColumnNames(), newNames:names, skipHeader:true}, nil
	})
	if err != nil { return Value{}, err }
	result.planOperation = "PromoteHeaders"
	result.planDetails = fmt.Sprintf("promoteAllScalars=%t", promoteAllScalars)
	result.planSources = []*Table{source}
	return TableValue(result), nil
}

func tableDemoteHeaders(args []Value, ctx *EvaluationContext) (Value, error) {
	if len(args) != 1 || args[0].Kind() != KindTable {
		return Value{}, fmt.Errorf("Table.DemoteHeaders: %w", ErrTypeMismatch)
	}
	source, _ := args[0].Table()
	if ctx == nil { ctx = NewEvaluationContext() }
	if err := ctx.HostContext().Err(); err != nil { return Value{}, err }
	staging := newRetainedByteReservation(ctx)
	defer staging.Release()
	if err := reserveTableColumnsSchema(staging, source.columns, "Table.DemoteHeaders input schema snapshot"); err != nil { return Value{}, err }
	original := source.Columns()
	if err := ctx.HostContext().Err(); err != nil { return Value{}, err }
	columns := make([]TableColumn, len(original))
	newNames := make([]string, len(original))
	for i := range original {
		newNames[i] = fmt.Sprintf("Column%d", i+1)
		columns[i] = TableColumn{Name:newNames[i], TypeName:"any"}
	}
	if err := reserveLazyProjectionSchema(ctx, len(columns), "Table.DemoteHeaders"); err != nil { return Value{}, err }
	result, err := NewLazyTable(columns, func() (TableRowIterator, error) {
		inner, openErr := source.Iterate()
		if openErr != nil { return nil, openErr }
		headerFields := make([]RecordField, len(columns))
		for i := range columns { headerFields[i] = RecordField{Name:newNames[i], Value:TextValue(original[i].Name)} }
		header, recordErr := RecordValue(headerFields...)
		if recordErr != nil { _ = inner.Close(); return nil, recordErr }
		return &demoteHeadersIterator{inner:inner, header:header, oldNames:source.ColumnNames(), newNames:newNames}, nil
	})
	if err != nil { return Value{}, err }
	result.planOperation = "DemoteHeaders"
	result.planDetails = fmt.Sprintf("columns=%d", len(columns))
	result.planSources = []*Table{source}
	return TableValue(result), nil
}

type renameTableRowsIterator struct {
	inner TableRowIterator
	oldNames []string
	newNames []string
	skipHeader bool
	pendingRow Value
	hasPendingRow bool
}

func (it *renameTableRowsIterator) Next(ctx *EvaluationContext) (Value, bool, error) {
	if it.skipHeader {
		_, ok, err := it.inner.Next(ctx)
		if err != nil { return Value{}, false, err }
		if !ok { return Value{}, false, fmt.Errorf("Table.PromoteHeaders source changed between schema inspection and traversal") }
		it.skipHeader = false
	}
	var row Value
	if it.hasPendingRow {
		row = it.pendingRow
	} else {
		var ok bool
		var err error
		row, ok, err = it.inner.Next(ctx)
		if err != nil || !ok { return Value{}, ok, err }
		it.pendingRow = row
		it.hasPendingRow = true
	}
	fields := make([]RecordField, len(it.oldNames))
	for i, oldName := range it.oldNames {
		value, found, fieldErr := row.FieldWithContext(oldName, ctx)
		if fieldErr != nil { return Value{}, false, fieldErr }
		if !found { return Value{}, false, fmt.Errorf("row is missing column %q", oldName) }
		fields[i] = RecordField{Name:it.newNames[i], Value:value}
	}
	result, err := RecordValue(fields...)
	if err != nil { return Value{}, false, err }
	it.pendingRow = Value{}
	it.hasPendingRow = false
	return result, true, nil
}
func (it *renameTableRowsIterator) Close() error {
	it.pendingRow = Value{}
	it.hasPendingRow = false
	return closeHeaderTransformIterator(it.inner)
}

type demoteHeadersIterator struct {
	inner TableRowIterator
	header Value
	headerPending bool
	oldNames []string
	newNames []string
	pendingRow Value
	hasPendingRow bool
}

func (it *demoteHeadersIterator) Next(ctx *EvaluationContext) (Value, bool, error) {
	if !it.headerPending {
		it.headerPending = true
		return it.header, true, nil
	}
	var row Value
	if it.hasPendingRow {
		row = it.pendingRow
	} else {
		var ok bool
		var err error
		row, ok, err = it.inner.Next(ctx)
		if err != nil || !ok { return Value{}, ok, err }
		it.pendingRow = row
		it.hasPendingRow = true
	}
	fields := make([]RecordField, len(it.oldNames))
	for i, oldName := range it.oldNames {
		value, found, fieldErr := row.FieldWithContext(oldName, ctx)
		if fieldErr != nil { return Value{}, false, fieldErr }
		if !found { return Value{}, false, fmt.Errorf("row is missing column %q", oldName) }
		fields[i] = RecordField{Name:it.newNames[i], Value:value}
	}
	result, err := RecordValue(fields...)
	if err != nil { return Value{}, false, err }
	it.pendingRow = Value{}
	it.hasPendingRow = false
	return result, true, nil
}
func (it *demoteHeadersIterator) Close() error {
	it.pendingRow = Value{}
	it.hasPendingRow = false
	return closeHeaderTransformIterator(it.inner)
}

func closeHeaderTransformIterator(inner TableRowIterator) error {
	if inner == nil {
		return nil
	}
	closeErr := inner.Close()
	pending, stateErr := tableIteratorCleanupPendingSafely(inner)
	if pending || stateErr != nil {
		diagnostic := error(tableIteratorDeferredCleanupError{})
		if stateErr != nil {
			diagnostic = joinTableIteratorCloseErrors(diagnostic, stateErr)
		}
		return joinTableIteratorCloseErrors(closeErr, diagnostic)
	}
	return closeErr
}

func (it *demoteHeadersIterator) tableIteratorCleanupPending() bool {
	childPending, stateErr := tableIteratorCleanupPendingSafely(it.inner)
	return childPending || stateErr != nil || it.hasPendingRow
}

// Header transformation wrappers retain the source iterator across repeated
// traversals. Forward child cleanup state so an outer validating iterator can
// distinguish a completed Close from a child that still owns EOF resources.
func (it *renameTableRowsIterator) tableIteratorCleanupPending() bool {
	childPending, stateErr := tableIteratorCleanupPendingSafely(it.inner)
	return childPending || stateErr != nil || it.hasPendingRow
}

func formatHeaderNumber(value Value, culture string) (string, error) {
	number, ok := value.Number()
	if !ok { return "", fmt.Errorf("expected numeric header") }
	decimalSeparator, groupingSeparator, err := numberCultureSeparators(culture)
	if err != nil { return "", err }
	formatted := number.FloatString(15)
	if strings.Contains(formatted, ".") {
		formatted = strings.TrimRight(formatted, "0")
		formatted = strings.TrimRight(formatted, ".")
	}
	sign := ""
	if strings.HasPrefix(formatted, "-") { sign, formatted = "-", formatted[1:] }
	parts := strings.SplitN(formatted, ".", 2)
	integer := parts[0]
	for i := len(integer)-3; i > 0; i -= 3 {
		integer = integer[:i] + string(groupingSeparator) + integer[i:]
	}
	if len(parts) == 2 { return sign + integer + string(decimalSeparator) + parts[1], nil }
	return sign + integer, nil
}
