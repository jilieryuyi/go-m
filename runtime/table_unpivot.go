package runtime

import (
	"errors"
	"fmt"
	"strings"

	"github.com/jilieryuyi/go-m/semantic"
)

// unpivotTableIterator emits one output record for each non-null value in the
// selected columns of the current input row. It retains only one source row.
type unpivotTableIterator struct {
	inner TableRowIterator
	keepColumns []string
	unpivotColumns []string
	attributeName string
	valueName string
	optionalColumns map[string]bool
	current []RecordField
	currentByName map[string]Value
	columnIndex int
	closed bool
	closeErr error
	closeRetryErr error
	terminalErr error
	pendingRow Value
	hasPendingRow bool
	pendingRowOwner TableRowIterator
	pendingRowReleaseErr error
	workingSet *tableWorkingSet
	workingSetReleaseErr error
	outputWorkingSet *tableWorkingSet
	outputWorkingSetReleaseErr error
	pendingOutput Value
	hasPendingOutput bool
	// pendingOutputCompletesSourceRow keeps the final output unpublished until
	// the source row's working set and owned input row have both been released.
	// A failed refund remains retryable without losing the already-built output.
	pendingOutputCompletesSourceRow bool
	sourceColumnCount int
}

func (it *unpivotTableIterator) releaseWorkingSet(operation string) error {
	if it.workingSet == nil { return nil }
	if err := it.workingSet.Release(); err != nil {
		cleanupErr := fmt.Errorf("%w: Table.Unpivot %s: %w", ErrTableWorkingSetCleanup, operation, err)
		it.workingSetReleaseErr = appendTableIteratorCloseError(it.workingSetReleaseErr, cleanupErr)
		return cleanupErr
	}
	it.workingSet = nil
	it.workingSetReleaseErr = nil
	return nil
}

func (it *unpivotTableIterator) releaseOutputWorkingSet() error {
	if it.outputWorkingSet == nil { return nil }
	if err := it.outputWorkingSet.Release(); err != nil {
		cleanupErr := fmt.Errorf("%w: Table.Unpivot output working-set cleanup: %w", ErrTableWorkingSetCleanup, err)
		it.outputWorkingSetReleaseErr = appendTableIteratorCloseError(it.outputWorkingSetReleaseErr, cleanupErr)
		return cleanupErr
	}
	it.outputWorkingSet = nil
	it.outputWorkingSetReleaseErr = nil
	return nil
}

func (it *unpivotTableIterator) releaseSourceRow() error {
	if it.pendingRowOwner == nil { return nil }
	if err := releaseOwnedTableIteratorRow(it.pendingRowOwner); err != nil {
		it.pendingRowReleaseErr = appendTableIteratorCloseError(it.pendingRowReleaseErr, fmt.Errorf("Table.Unpivot source row release: %w", err))
		return it.pendingRowReleaseErr
	}
	it.pendingRowOwner = nil
	it.pendingRowReleaseErr = nil
	it.pendingRow = Value{}
	it.hasPendingRow = false
	return nil
}

func (it *unpivotTableIterator) tableIteratorCleanupPending() bool {
	childPending, childStateErr := tableIteratorCleanupPendingSafely(it.inner)
	return childPending || childStateErr != nil || it.pendingRowOwner != nil || it.workingSet != nil ||
		it.outputWorkingSet != nil
}

func (it *unpivotTableIterator) Close() error {
	it.closed = true
	it.current = nil
	it.currentByName = nil
	it.pendingOutput = Value{}
	it.hasPendingOutput = false
	it.pendingOutputCompletesSourceRow = false
	_ = it.releaseOutputWorkingSet()
	_ = it.releaseWorkingSet("close cleanup")
	// Refund the published row before closing its child. The child may
	// report cleanup pending while the parent still owns that row, and a
	// failed refund must remain an explicit retry boundary. Closing the child
	// afterwards releases its own state; a later Close can retry the retained
	// row owner independently.
	rowReleaseErr := it.releaseSourceRow()
	it.closeRetryErr = closeTableIteratorOnceAttempt(&it.inner, &it.closeErr)
	if rowReleaseErr != nil {
		it.pendingRow = Value{}
		it.hasPendingRow = false
	}
	// A failed row refund remains owned across Close calls. Do not consume
	// a transient release failure with a second attempt in the same Close;
	// the next explicit Close is the retry boundary.
	return joinTableIteratorCloseErrors(it.closeErr, it.closeRetryErr, rowReleaseErr, it.workingSetReleaseErr, it.outputWorkingSetReleaseErr, it.pendingRowReleaseErr)
}

func (it *unpivotTableIterator) finish(err error) error {
	closeErr := it.Close()
	if err != nil && closeErr != nil {
		// Preserve both causes and cache the complete terminal result. A
		// repeated Next after failure must not lose the cleanup error.
		err = errors.Join(err, fmt.Errorf("unpivot iterator close: %w", closeErr))
	} else if err == nil {
		err = closeErr
	}
	if err != nil {
		it.terminalErr = err
	}
	return err
}

func (it *unpivotTableIterator) Next(ctx *EvaluationContext) (Value, bool, error) {
	if ctx == nil { ctx = NewEvaluationContext() }
	if it.closed {
		return Value{}, false, tableIteratorClosedNext(ctx, true, it.terminalErr, joinTableIteratorCloseErrors(it.closeErr, it.closeRetryErr), errors.Join(it.workingSetReleaseErr, it.outputWorkingSetReleaseErr, it.pendingRowReleaseErr))
	}
	if it.hasPendingOutput {
		if err := it.releaseOutputWorkingSet(); err != nil { return Value{}, false, err }
		if it.pendingOutputCompletesSourceRow {
			if err := it.releaseWorkingSet("completed source row cleanup"); err != nil {
				return Value{}, false, err
			}
			it.current = nil
			it.currentByName = nil
			if err := it.releaseSourceRow(); err != nil {
				return Value{}, false, err
			}
			it.pendingOutputCompletesSourceRow = false
		}
		result := it.pendingOutput
		it.pendingOutput = Value{}
		it.hasPendingOutput = false
		return result, true, nil
	}
	for {
		if it.current == nil || it.columnIndex >= len(it.unpivotColumns) {
			if err := it.releaseWorkingSet("source row boundary cleanup"); err != nil { return Value{}, false, err }
			if !it.hasPendingRow {
				if err := it.releaseSourceRow(); err != nil { return Value{}, false, err }
			}
			var row Value
			if it.hasPendingRow {
				row = it.pendingRow
			} else {
				var ok bool
				var err error
				row, ok, err = invokeTableIteratorNextOwned(it.inner, ctx)
				if err == nil && ok { it.pendingRowOwner = it.inner }
				if err != nil {
					if isTransientEvaluationError(err) { return Value{}, false, err }
					return Value{}, false, it.finish(err)
				}
				if !ok { return Value{}, false, it.finish(nil) }
			}
			workingSet := newTableWorkingSet(ctx)
			it.workingSet = workingSet
			if err := workingSet.Reserve(48); err != nil {
				it.pendingRow = row
				it.hasPendingRow = true
				return Value{}, false, fmt.Errorf("Table.Unpivot working set: %w", err)
			}
			if err := workingSet.ReserveItems(it.sourceColumnCount, 24); err != nil {
				it.pendingRow = row
				it.hasPendingRow = true
				return Value{}, false, fmt.Errorf("Table.Unpivot schema working set: %w", err)
			}
			fields, err := row.FieldsWithContext(ctx)
			if err != nil {
				if releaseErr := it.releaseWorkingSet("field extraction cleanup"); releaseErr != nil { return Value{}, false, errors.Join(err, releaseErr) }
				if isTransientEvaluationError(err) {
					it.pendingRow = row
					it.hasPendingRow = true
					return Value{}, false, err
				}
				return Value{}, false, it.finish(err)
			}
			if len(fields) > it.sourceColumnCount {
				if err := workingSet.ReserveItems(len(fields)-it.sourceColumnCount, 24); err != nil {
					releaseErr := it.releaseWorkingSet("dynamic field cleanup")
					it.pendingRow = row
					it.hasPendingRow = true
					return Value{}, false, errors.Join(fmt.Errorf("Table.Unpivot dynamic field working set: %w", err), releaseErr)
				}
			}
			if err := workingSet.ReserveItems(len(fields), 32); err != nil {
				releaseErr := it.releaseWorkingSet("field index cleanup")
				it.pendingRow = row
				it.hasPendingRow = true
				return Value{}, false, errors.Join(fmt.Errorf("Table.Unpivot field index working set: %w", err), releaseErr)
			}
			it.pendingRow = Value{}
			it.hasPendingRow = false
			it.current = fields
			it.currentByName = make(map[string]Value, len(fields))
			for _, field := range fields { it.currentByName[field.Name] = field.Value }
			it.columnIndex = 0
		}
		for it.columnIndex < len(it.unpivotColumns) {
			name := it.unpivotColumns[it.columnIndex]
			it.columnIndex++
			value, exists := it.currentByName[name]
			if !exists {
				if it.optionalColumns[name] { continue }
				return Value{}, false, it.finish(fmt.Errorf("unpivot source row is missing column %q", name))
			}
			// Power Query's unpivot operations omit null-valued attribute rows.
			if value.Kind() == KindNull { continue }
			outputWorkingSet := newTableWorkingSet(ctx)
			it.outputWorkingSet = outputWorkingSet
			if err := outputWorkingSet.Reserve(32 + int64(len(it.keepColumns)+2)*24); err != nil {
				it.columnIndex--
				releaseErr := it.releaseOutputWorkingSet()
				return Value{}, false, errors.Join(fmt.Errorf("Table.Unpivot output working set: %w", err), releaseErr)
			}
			out := make([]RecordField, 0, len(it.keepColumns)+2)
			for _, keep := range it.keepColumns {
				keepValue, found := it.currentByName[keep]
				if !found {
					if it.optionalColumns[keep] { continue }
					return Value{}, false, it.finish(fmt.Errorf("unpivot source row is missing key column %q", keep))
				}
				// The validating table iterator canonicalizes an omitted
				// optional field to null. Keep Unpivot's sparse-row behavior:
				// an optional retained key with that canonical null is still
				// absent from the emitted record.
				if it.optionalColumns[keep] && keepValue.Kind() == KindNull {
					continue
				}
				out = append(out, RecordField{Name: keep, Value: keepValue})
			}
			out = append(out,
				RecordField{Name: it.attributeName, Value: TextValue(name)},
				RecordField{Name: it.valueName, Value: value},
			)
			record, err := RecordValue(out...)
			if err != nil { return Value{}, false, it.finish(err) }
			it.pendingOutput = record
			it.hasPendingOutput = true
			it.pendingOutputCompletesSourceRow = it.columnIndex >= len(it.unpivotColumns)
			if err := it.releaseOutputWorkingSet(); err != nil { return Value{}, false, err }
			if it.pendingOutputCompletesSourceRow {
				if err := it.releaseWorkingSet("completed source row cleanup"); err != nil {
					return Value{}, false, err
				}
				it.current = nil
				it.currentByName = nil
				if err := it.releaseSourceRow(); err != nil {
					return Value{}, false, err
				}
				it.pendingOutputCompletesSourceRow = false
			}
			it.pendingOutput = Value{}
			it.hasPendingOutput = false
			return record, true, nil
		}
		it.current = nil
		it.currentByName = nil
		if err := it.releaseWorkingSet("completed source row cleanup"); err != nil { return Value{}, false, err }
		if err := it.releaseSourceRow(); err != nil { return Value{}, false, err }
	}
}


 
// commonUnpivotColumnType preserves a precise value-column annotation when
// every selected source column has the same declared type. Mixed or partially
// unknown inputs intentionally widen to any rather than advertising an
// unsound narrow type.
func commonUnpivotColumnType(columns []TableColumn, names []string) (string, *semantic.Type) {
	if len(names) == 0 { return "any", &semantic.Type{Kind: semantic.TypeAny} }
	var typeName string
	var typ *semantic.Type
	initialized := false
	for _, name := range names {
		index := tableColumnIndex(columns, name)
		if index < 0 { return "any", &semantic.Type{Kind: semantic.TypeAny} }
		column := columns[index]
		currentName := column.TypeName
		var currentType *semantic.Type
		if column.Type != nil {
			copied := cloneType(*column.Type)
			// Unpivot drops null-valued cells, so nullable source annotations do
			// not make the emitted value column nullable.
			if copied.Kind == semantic.TypeNullable && copied.Item != nil {
				copied = cloneType(*copied.Item)
			}
			currentType = &copied
			currentName = copied.String()
		} else {
			// Legacy schemas may carry only the canonical TypeName. Recover
			// primitive annotations after removing the nullable suffix so
			// the generated value column exposes the same semantic metadata
			// as schemas that already carry a structured Type.
			currentName = strings.TrimSuffix(currentName, "?")
			switch currentName {
			case "any":
				currentType = &semantic.Type{Kind: semantic.TypeAny}
			case "unknown":
				currentType = &semantic.Type{Kind: semantic.TypeUnknown}
			case "null":
				currentType = &semantic.Type{Kind: semantic.TypeNull}
			case "number", "text", "logical", "date", "time", "datetime", "datetimezone", "duration", "binary":
				currentType = &semantic.Type{Kind: semantic.TypePrimitive, Name: currentName}
			}
		}
		if !initialized {
			typeName, typ, initialized = currentName, currentType, true
			continue
		}
		if typeName != currentName || !sameSemanticType(typ, currentType) {
			return "any", &semantic.Type{Kind: semantic.TypeAny}
		}
	}
	if typ != nil {
		if typeName == "" { typeName = typ.String() }
		return typeName, typ
	}
	if typeName == "" { typeName = "any" }
	return typeName, nil
}

func (t *Table) UnpivotLazy(columns []string, attributeName, valueName string, otherColumns bool) (*Table, error) {
	if t == nil { return nil, fmt.Errorf("nil table") }
	if attributeName == "" || valueName == "" || attributeName == valueName {
		return nil, fmt.Errorf("unpivot attribute and value column names must be non-empty and distinct")
	}
	seen := make(map[string]struct{}, len(columns))
	for _, name := range columns {
		if name == "" { return nil, fmt.Errorf("unpivot column name must not be empty") }
		if _, duplicate := seen[name]; duplicate { return nil, fmt.Errorf("unpivot column %q is duplicated", name) }
		seen[name] = struct{}{}
		if tableColumnIndex(t.columns, name) < 0 { return nil, fmt.Errorf("unpivot column %q not found", name) }
	}
	var keep, unpivot []string
	for _, column := range t.columns {
		_, selected := seen[column.Name]
		if otherColumns { selected = !selected }
		if selected { unpivot = append(unpivot, column.Name) } else { keep = append(keep, column.Name) }
	}
	for _, name := range keep {
		if name == attributeName || name == valueName {
			return nil, fmt.Errorf("unpivot output column name %q conflicts with a retained column", name)
		}
	}
	outputColumns := make([]TableColumn, 0, len(keep)+2)
	for _, name := range keep {
		outputColumns = append(outputColumns, t.columns[tableColumnIndex(t.columns, name)])
	}
	valueTypeName, valueType := commonUnpivotColumnType(t.columns, unpivot)
	outputColumns = append(outputColumns,
		TableColumn{Name: attributeName, TypeName: "text", Type: &semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}},
		TableColumn{Name: valueName, TypeName: valueTypeName, Type: valueType},
	)
	optionalColumns := make(map[string]bool)
	for _, column := range t.columns {
		if column.Optional { optionalColumns[column.Name] = true }
	}
	source := t
	result, err := NewLazyTable(outputColumns, func() (TableRowIterator, error) {
		inner, openErr := source.Iterate()
		if openErr != nil { return nil, openErr }
		return &unpivotTableIterator{
			inner: inner, keepColumns: append([]string(nil), keep...),
			unpivotColumns: append([]string(nil), unpivot...),
			attributeName: attributeName, valueName: valueName,
			optionalColumns: optionalColumns,
			sourceColumnCount: len(source.columns),
		}, nil
	})
	if err != nil { return nil, err }
	operation := "Unpivot"
	if otherColumns { operation = "UnpivotOtherColumns" }
	result.planOperation = operation
	result.planDetails = fmt.Sprintf("keep=%s, unpivot=%s", strings.Join(keep, ","), strings.Join(unpivot, ","))
	result.planSources = []*Table{source}
	sourceOperation := source.planNode().Operation
	for _, name := range keep {
		result.columnLineage = append(result.columnLineage, directColumnLineage(name, name, sourceOperation))
	}
	// Both generated columns depend on the selected source columns: the
	// attribute records which source field supplied a value, while value
	// carries the selected field value itself.
	if len(unpivot) > 0 {
		result.columnLineage = append(result.columnLineage,
			ColumnLineage{OutputName: attributeName, SourceOperation: operation, SourceColumns: append([]string(nil), unpivot...)},
			ColumnLineage{OutputName: valueName, SourceOperation: operation, SourceColumns: append([]string(nil), unpivot...)},
		)
	}
	return result, nil
}

func tableUnpivot(args []Value, ctx *EvaluationContext, otherColumns bool) (Value, error) {
	if len(args) != 4 || args[0].Kind() != KindTable { return Value{}, fmt.Errorf("Table.Unpivot: %w", ErrTypeMismatch) }
	table, _ := args[0].Table()
	columns, err := textList(args[1], ctx)
	if err != nil { return Value{}, err }
	attributeName, ok := args[2].Text()
	if !ok { return Value{}, fmt.Errorf("unpivot attributeColumn must be text") }
	valueName, ok := args[3].Text()
	if !ok { return Value{}, fmt.Errorf("unpivot valueColumn must be text") }
	result, err := table.UnpivotLazy(columns, attributeName, valueName, otherColumns)
	if err != nil { return Value{}, err }
	return TableValue(result), nil
}
