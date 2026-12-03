package runtime

import (
	"fmt"

	"github.com/jilieryuyi/go-m/semantic"
)

const (
	missingFieldError int64 = iota
	missingFieldIgnore
	missingFieldUseNull
)

// recordsTableIterator adapts an M list of records to the table row protocol.
// It reads one source item per Next call and forces only fields selected by
// the table schema. Later records and unselected field thunks remain untouched.
type recordsTableIterator struct {
	records Value
	columns []TableColumn
	missingField int64
	index int64
	closed bool
	terminalErr error
}

func (it *recordsTableIterator) fail(err error) (Value, bool, error) {
	if isTransientEvaluationError(err) {
		return Value{}, false, err
	}
	it.closed = true
	it.terminalErr = err
	return Value{}, false, err
}

func (it *recordsTableIterator) Next(context *EvaluationContext) (Value, bool, error) {
	if it.closed {
		if it.terminalErr != nil { return Value{}, false, it.terminalErr }
		return Value{}, false, nil
	}
	if context == nil { context = NewEvaluationContext() }
	if err := context.HostContext().Err(); err != nil {
		return it.fail(err)
	}
	record, err := it.records.ListItem(context, it.index)
	if err == ErrListIndexOutOfRange {
		it.closed = true
		return Value{}, false, nil
	}
	if err != nil {
		return it.fail(fmt.Errorf("Table.FromRecords item %d: %w", it.index, err))
	}
	if record.Kind() != KindRecord {
		return it.fail(fmt.Errorf("Table.FromRecords item %d: %w: expected record", it.index, ErrTypeMismatch))
	}

	fields := make([]RecordField, 0, len(it.columns))
	for _, column := range it.columns {
		value, found, fieldErr := record.FieldWithContext(column.Name, context)
		if fieldErr != nil {
			return it.fail(fmt.Errorf("Table.FromRecords item %d field %q: %w", it.index, column.Name, fieldErr))
		}
		if !found {
			if it.missingField != missingFieldUseNull {
				return it.fail(fmt.Errorf("Table.FromRecords item %d: missing required field %q", it.index, column.Name))
			}
			// MissingField.UseNull synthesizes an explicit null regardless
			// of whether the declared field is optional.
			value = NullValue()
		}
		fields = append(fields, RecordField{Name: column.Name, Value: value})
	}
	row, err := RecordValue(fields...)
	if err != nil { return it.fail(fmt.Errorf("Table.FromRecords item %d: %w", it.index, err)) }
	it.index++
	return row, true, nil
}

func (it *recordsTableIterator) Close() error { it.closed = true; return nil }

// TableFromRecordsValue preserves the original one-argument API and uses the
// M default MissingField.Error behavior.
func TableFromRecordsValue(records Value, context *EvaluationContext) (*Table, error) {
	return TableFromRecordsValueWithOptions(records, nil, false, missingFieldError, context)
}

// TableFromRecordsValueWithOptions creates a repeatable lazy table. When
// explicitColumns is false, the first record supplies the ordered schema.
// With explicit columns, schema creation does not evaluate the records list.
// MissingField.UseNull synthesizes nulls; MissingField.Ignore is unsupported.
func TableFromRecordsValueWithOptions(records Value, columnNames []string, explicitColumns bool, missingField int64, context *EvaluationContext) (*Table, error) {
	columns := make([]TableColumn, len(columnNames))
	for i, name := range columnNames {
		columns[i] = TableColumn{Name: name, TypeName: "any", Optional: missingField == missingFieldUseNull}
	}
	return tableFromRecordsValueWithSchema(records, columns, explicitColumns, missingField, context)
}

// TableFromRecordsValueWithSchema accepts an explicit runtime schema. It is
// used by the M intrinsic when columns is a table type value.
func TableFromRecordsValueWithSchema(records Value, columns []TableColumn, explicitColumns bool, missingField int64, context *EvaluationContext) (*Table, error) {
	return tableFromRecordsValueWithSchema(records, columns, explicitColumns, missingField, context)
}

func tableFromRecordsValueWithSchema(records Value, explicitColumnsSchema []TableColumn, explicitColumns bool, missingField int64, context *EvaluationContext) (*Table, error) {
	if records.Kind() != KindList { return nil, fmt.Errorf("Table.FromRecords expects a list: %w", ErrTypeMismatch) }
	if missingField != missingFieldError && missingField != missingFieldUseNull {
		if missingField == missingFieldIgnore {
			return nil, fmt.Errorf("Table.FromRecords does not support MissingField.Ignore")
		}
		return nil, fmt.Errorf("Table.FromRecords invalid missingField value %d", missingField)
	}
	if context == nil { context = NewEvaluationContext() }

	columns := cloneTableColumns(explicitColumnsSchema)
	if !explicitColumns {
		first, err := records.ListItem(context, 0)
		if err == ErrListIndexOutOfRange {
			return NewLazyTable(nil, func() (TableRowIterator, error) {
				return &recordsTableIterator{records: records, missingField: missingField}, nil
			})
		}
		if err != nil { return nil, fmt.Errorf("Table.FromRecords first record: %w", err) }
		if first.Kind() != KindRecord { return nil, fmt.Errorf("Table.FromRecords item 0: %w: expected record", ErrTypeMismatch) }
		if first.lazyFields != nil {
			for _, field := range first.lazyFields {
				columns = append(columns, TableColumn{Name: field.Name, TypeName: "any", Optional: missingField == missingFieldUseNull})
			}
		} else {
			for _, field := range first.record {
				columns = append(columns, TableColumn{Name: field.Name, TypeName: "any", Optional: missingField == missingFieldUseNull})
			}
		}
	}
	columnCopy := cloneTableColumns(columns)
	return NewLazyTable(columnCopy, func() (TableRowIterator, error) {
		return &recordsTableIterator{records: records, columns: cloneTableColumns(columnCopy), missingField: missingField}, nil
	})
}

// tableColumnsFromTypeValue converts type table[record[...]] into the stable
// table schema used by Table.FromRecords.
func tableColumnsFromTypeValue(value Value) ([]TableColumn, error) {
	typ, ok := value.TypeInfo()
	if !ok || typ.Kind != semantic.TypeTable || typ.Row == nil || typ.Row.Kind != semantic.TypeRecord {
		return nil, fmt.Errorf("Table.FromRecords columns must be a list of names or a table type: %w", ErrTypeMismatch)
	}
	columns := make([]TableColumn, len(typ.Row.Fields))
	for i, field := range typ.Row.Fields {
		fieldType := cloneType(field.Type)
		columns[i] = TableColumn{Name: field.Name, TypeName: fieldType.String(), Type: &fieldType, Optional: field.Optional}
	}
	return columns, nil
}
