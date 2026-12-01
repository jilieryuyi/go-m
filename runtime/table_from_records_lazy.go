package runtime

import "fmt"

// recordsTableIterator adapts an M list of records to the table row protocol.
// It reads one source item per Next call and materializes only that record's
// fields, leaving later records and their field thunks untouched.
type recordsTableIterator struct {
	records Value
	index int64
	closed bool
}

func (it *recordsTableIterator) Next(context *EvaluationContext) (Value, bool, error) {
	if it.closed { return Value{}, false, nil }
	if context == nil { context = NewEvaluationContext() }
	if err := context.HostContext().Err(); err != nil { return Value{}, false, err }
	record, err := it.records.ListItem(context, it.index)
	if err == ErrListIndexOutOfRange { return Value{}, false, nil }
	if err != nil { return Value{}, false, fmt.Errorf("Table.FromRecords item %d: %w", it.index, err) }
	if record.Kind() != KindRecord {
		return Value{}, false, fmt.Errorf("Table.FromRecords item %d: %w: expected record", it.index, ErrTypeMismatch)
	}
	fields, err := record.FieldsWithContext(context)
	if err != nil { return Value{}, false, fmt.Errorf("Table.FromRecords item %d: %w", it.index, err) }
	row, err := RecordValue(fields...)
	if err != nil { return Value{}, false, fmt.Errorf("Table.FromRecords item %d: %w", it.index, err) }
	it.index++
	return row, true, nil
}

func (it *recordsTableIterator) Close() error { it.closed = true; return nil }

// TableFromRecordsValue creates a repeatable lazy table over an M list of
// records. The first record is inspected only for field names so the table
// schema is available without forcing its values or consuming the remaining
// list. Every traversal opens a fresh positional iterator over the source.
func TableFromRecordsValue(records Value, context *EvaluationContext) (*Table, error) {
	if records.Kind() != KindList { return nil, fmt.Errorf("Table.FromRecords expects a list: %w", ErrTypeMismatch) }
	if context == nil { context = NewEvaluationContext() }

	first, err := records.ListItem(context, 0)
	if err == ErrListIndexOutOfRange {
		return NewLazyTable(nil, func() (TableRowIterator, error) {
			return &recordsTableIterator{records: records}, nil
		})
	}
	if err != nil { return nil, fmt.Errorf("Table.FromRecords first record: %w", err) }
	if first.Kind() != KindRecord { return nil, fmt.Errorf("Table.FromRecords item 0: %w: expected record", ErrTypeMismatch) }

	columns := make([]TableColumn, 0)
	if first.lazyFields != nil {
		for _, field := range first.lazyFields { columns = append(columns, TableColumn{Name: field.Name, TypeName: "any"}) }
	} else {
		for _, field := range first.record { columns = append(columns, TableColumn{Name: field.Name, TypeName: "any"}) }
	}

	return NewLazyTable(columns, func() (TableRowIterator, error) {
		return &recordsTableIterator{records: records}, nil
	})
}
