package runtime

import (
	"errors"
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

// tableRowsAlreadyNormalized marks the internal source as responsible for
// publishing schema-ordered, type-checked immutable records. The outer
// validating iterator still accounts for rows and owns lifecycle semantics,
// but can avoid rebuilding each row through a one-row Table constructor.
func (*recordsTableIterator) tableRowsAlreadyNormalized() {}

// tableIteratorCleanupPending reports whether this source still retains its
// record list or schema. The iterator is a leaf, but its owning validator must
// be able to distinguish a live source from the completed EOF/Close state.
func (it *recordsTableIterator) tableIteratorCleanupPending() bool {
	return it.records.IsValid() || it.columns != nil
}

func (it *recordsTableIterator) releaseSource() {
	it.records = Value{}
	it.columns = nil
}

func (it *recordsTableIterator) fail(err error) (Value, bool, error) {
	if isTransientEvaluationError(err) {
		return Value{}, false, err
	}
	it.closed = true
	it.terminalErr = err
	it.releaseSource()
	return Value{}, false, err
}

func (it *recordsTableIterator) Next(context *EvaluationContext) (Value, bool, error) {
	if it.closed {
		if it.terminalErr != nil { return Value{}, false, it.terminalErr }
		return Value{}, false, nil
	}
	if context == nil { context = NewEvaluationContext() }
	if err := context.HostContext().Err(); err != nil {
		// The caller canceled before this iterator performed any work.
		// Do not turn a transient request-level cancellation into a
		// terminal source failure; the same iterator can be retried with
		// a live context, just like other lazy table adapters.
		return Value{}, false, err
	}
	record, err := it.records.ListItem(context, it.index)
	if err == ErrListIndexOutOfRange {
		it.closed = true
		it.releaseSource()
		return Value{}, false, nil
	}
	if err != nil {
		return it.fail(fmt.Errorf("Table.FromRecords item %d: %w", it.index, err))
	}
	if record.Kind() != KindRecord {
		return it.fail(fmt.Errorf("Table.FromRecords item %d: %w: expected record", it.index, ErrTypeMismatch))
	}

	// Reserve the row wrapper, field slots, record-name index, and copied
	// field-name bytes in one operation. Transfer this owned slice directly
	// into the record to avoid RecordValue's defensive second copy.
	var fieldNameBytes int64
	for _, column := range it.columns {
		nameBytes := int64(len(column.Name))
		if nameBytes > int64(^uint64(0)>>1)-fieldNameBytes {
			return Value{}, false, fmt.Errorf("Table.FromRecords item %d allocation size overflow", it.index)
		}
		fieldNameBytes += nameBytes
	}
	fieldCount := int64(len(it.columns))
	reservationBytes, err := recordOperationStorageBytes("Table.FromRecords row",
		1, 64,
		fieldCount, 24,
		fieldCount, 112,
		1, fieldNameBytes)
	if err != nil { return Value{}, false, err }
	if err := context.consumeBytes(reservationBytes); err != nil {
		return Value{}, false, fmt.Errorf("Table.FromRecords item %d allocation: %w", it.index, err)
	}
	// The row is not retained until every selected field has been evaluated.
	// Roll back its reservation on any failure so transient errors can retry
	// without accumulating charges for unpublished row buffers.
	published := false
	defer func() {
		if !published { context.releaseBytes(reservationBytes) }
	}()
	fields := make([]RecordField, len(it.columns))
	for columnIndex, column := range it.columns {
		value, found, fieldErr := record.FieldWithContext(column.Name, context)
		if fieldErr != nil {
			return it.fail(fmt.Errorf("Table.FromRecords item %d field %q: %w", it.index, column.Name, fieldErr))
		}
		if !found {
			if it.missingField != missingFieldUseNull {
				return it.fail(fmt.Errorf("Table.FromRecords item %d: missing required field %q", it.index, column.Name))
			}
			// MissingField.UseNull synthesizes null for an absent field. It
			// must not be confused with an explicitly supplied null when
			// validating a non-nullable declared field type.
			value = NullValue()
		}
		if found && column.Type != nil {
			matches, typeErr := valueMatchesType(value, *column.Type, context)
			if typeErr != nil {
				return it.fail(fmt.Errorf("Table.FromRecords item %d field %q: %w", it.index, column.Name, typeErr))
			}
			if !matches {
				return it.fail(fmt.Errorf("Table.FromRecords item %d field %q: value does not conform to %s: %w", it.index, column.Name, column.Type.String(), ErrTypeMismatch))
			}
		}
		fields[columnIndex] = RecordField{Name: column.Name, Value: value}
	}
	row, err := recordValueOwned(fields)
	if err != nil { return it.fail(fmt.Errorf("Table.FromRecords item %d: %w", it.index, err)) }
	published = true
	it.index++
	return row, true, nil
}

func (it *recordsTableIterator) Close() error {
	it.closed = true
	it.releaseSource()
	return nil
}

// TableFromRecordsValue preserves the original one-argument API and uses the
// M default MissingField.Error behavior.
func TableFromRecordsValue(records Value, context *EvaluationContext) (*Table, error) {
	return TableFromRecordsValueWithOptions(records, nil, false, missingFieldError, context)
}

// TableFromRecordsValueWithOptions creates a repeatable lazy table. When
// explicitColumns is false, the first record supplies the ordered schema.
// With explicit columns, schema creation does not evaluate the records list.
// MissingField.UseNull synthesizes nulls; MissingField.Ignore is unsupported.
func TableFromRecordsValueWithOptions(records Value, columnNames []string, explicitColumns bool, missingField int64, context *EvaluationContext) (result *Table, resultErr error) {
	if context == nil { context = NewEvaluationContext() }
	reservation := newRetainedByteReservation(context)
	published := false
	defer func() { if !published { releaseReservationAndJoin(reservation, "Table.FromRecords wrapper reservation release", &resultErr); if resultErr != nil { result = nil } } }()
	if err := reservation.ReserveSchema(int64(len(columnNames)), "Table.FromRecords explicit schema"); err != nil {
		return nil, err
	}
	columns := make([]TableColumn, len(columnNames))
	for i, name := range columnNames {
		columns[i] = TableColumn{Name: name, TypeName: "any", Optional: missingField == missingFieldUseNull}
	}
	table, err := tableFromRecordsValueWithSchema(records, columns, explicitColumns, missingField, context)
	if err != nil { return nil, err }
	// The wrapper's explicit-name TableColumn slice is only staging; the
	// inner builder has cloned and published its own schema snapshots.
	if len(columns) > 0 {
		if err := reservation.ReleaseBytes(int64(len(columns)) * tableSchemaColumnBudgetBytes); err != nil {
			return nil, fmt.Errorf("Table.FromRecords explicit schema staging release: %w", err)
		}
	}
	reservation.Detach()
	published = true
	return table, nil
}

// TableFromRecordsValueWithSchema accepts an explicit runtime schema. It is
// used by the M intrinsic when columns is a table type value.
func TableFromRecordsValueWithSchema(records Value, columns []TableColumn, explicitColumns bool, missingField int64, context *EvaluationContext) (*Table, error) {
	return tableFromRecordsValueWithSchema(records, columns, explicitColumns, missingField, context)
}

func tableFromRecordsValueWithSchema(records Value, explicitColumnsSchema []TableColumn, explicitColumns bool, missingField int64, context *EvaluationContext) (result *Table, resultErr error) {
	if records.Kind() != KindList { return nil, fmt.Errorf("Table.FromRecords expects a list: %w", ErrTypeMismatch) }
	if missingField != missingFieldError && missingField != missingFieldUseNull {
		if missingField == missingFieldIgnore {
			return nil, fmt.Errorf("Table.FromRecords does not support MissingField.Ignore")
		}
		return nil, fmt.Errorf("Table.FromRecords invalid missingField value %d", missingField)
	}
	if context == nil { context = NewEvaluationContext() }
	reservation := newRetainedByteReservation(context)
	published := false
	defer func() { if !published { releaseReservationAndJoin(reservation, "Table.FromRecords schema reservation release", &resultErr); if resultErr != nil { result = nil } } }()

	columns := explicitColumnsSchema
	if !explicitColumns {
		first, err := records.ListItem(context, 0)
		if err == ErrListIndexOutOfRange {
			return NewLazyTable(nil, func() (TableRowIterator, error) {
				return &recordsTableIterator{records: records, missingField: missingField}, nil
			})
		}
		if err != nil { return nil, fmt.Errorf("Table.FromRecords first record: %w", err) }
		if first.Kind() != KindRecord { return nil, fmt.Errorf("Table.FromRecords item 0: %w: expected record", ErrTypeMismatch) }
		fieldCount := len(first.record)
		if first.lazyFields != nil { fieldCount = len(first.lazyFields) }
		if err := reservation.ReserveSchema(int64(fieldCount), "Table.FromRecords inferred schema"); err != nil {
			return nil, err
		}
		columns = make([]TableColumn, fieldCount)
		if first.lazyFields != nil {
			for i, field := range first.lazyFields {
				columns[i] = TableColumn{Name: field.Name, TypeName: "any", Optional: missingField == missingFieldUseNull}
			}
		} else {
			for i, field := range first.record {
				columns[i] = TableColumn{Name: field.Name, TypeName: "any", Optional: missingField == missingFieldUseNull}
			}
		}
	}
	// Reserve all three retained schema snapshots atomically: the iterator
	// factory's detached schema plus NewLazyTable's validation and table copies.
	// Structured field types are included, not just the outer column slots.
	for snapshot := 0; snapshot < 3; snapshot++ {
		if err := reserveTableColumnsSchema(reservation, columns, fmt.Sprintf("Table.FromRecords retained schema snapshot %d", snapshot+1)); err != nil {
			return nil, err
		}
	}
	columnCopy := cloneTableColumns(columns)
	table, err := NewLazyTable(columnCopy, func() (TableRowIterator, error) {
		// columnCopy is immutable after construction and safely shared by
		// independent iterators; avoid cloning it on every traversal.
		return &recordsTableIterator{records: records, columns: columnCopy, missingField: missingField}, nil
	})
	if err != nil { return nil, err }
	reservation.Detach()
	published = true
	return table, nil
}

// tableColumnsFromTypeValue converts type table[record[...]] into the stable
// table schema used by Table.FromRecords.
func tableColumnsFromTypeValue(value Value) ([]TableColumn, error) {
	return tableColumnsFromTypeValueWithContext(value, nil)
}

// tableColumnsFromTypeValueWithContext detaches the structural field types
// before exposing them as a mutable TableColumn slice.
func tableColumnsFromTypeValueWithContext(value Value, context *EvaluationContext) ([]TableColumn, error) {
	if context == nil { context = NewEvaluationContext() }
	reservation := newRetainedByteReservation(context)
	columns, _, err := tableColumnsFromTypeValueWithReservation(value, reservation)
	if err != nil {
		if releaseErr := reservation.Release(); releaseErr != nil {
			return nil, errors.Join(err, fmt.Errorf("Table.FromRecords type schema reservation release: %w", releaseErr))
		}
		return nil, err
	}
	reservation.Detach()
	return columns, nil
}

// tableColumnsFromTypeValueWithReservation builds a detached schema under the
// caller's constructor transaction. The caller commits or rolls back the
// schema charge together with the rows and final Table allocation.
func tableColumnsFromTypeValueWithReservation(value Value, reservation *retainedByteReservation) ([]TableColumn, int64, error) {
	if value.kind != KindType {
		return nil, 0, fmt.Errorf("Table.FromRecords columns must be a list of names or a table type: %w", ErrTypeMismatch)
	}
	if reservation == nil { return nil, 0, fmt.Errorf("nil table schema reservation") }
	// TypeValue owns an immutable, detached type graph. Read that graph
	// directly instead of calling TypeInfo, which would clone the entire
	// graph before each field is cloned again into the TableColumn snapshot.
	typ := value.typeInfo
	if typ.Kind != semantic.TypeTable || typ.Row == nil || typ.Row.Kind != semantic.TypeRecord {
		return nil, 0, fmt.Errorf("Table.FromRecords columns must be a list of names or a table type: %w", ErrTypeMismatch)
	}
	context := reservation.Context()
	// Reserve each schema slot and nested graph node before growing the
	// staging stack or allocating/cloning the TableColumn slice.
	stagingBytes, err := reserveTableTypeFieldsSchema(typ.Row.Fields, reservation)
	if err != nil {
		return nil, 0, fmt.Errorf("Table type schema budget: %w", err)
	}
	columns := make([]TableColumn, len(typ.Row.Fields))
	for i, field := range typ.Row.Fields {
		if context != nil {
			if err := context.HostContext().Err(); err != nil {
				return nil, 0, fmt.Errorf("Table type schema field %q: %w", field.Name, err)
			}
		}
		fieldType := cloneType(field.Type)
		columns[i] = TableColumn{Name: field.Name, TypeName: fieldType.String(), Type: &fieldType, Optional: field.Optional}
	}
	return columns, stagingBytes, nil
}

// Semantic type graphs are budgeted using deterministic logical allocation
// units rather than architecture-dependent unsafe.Sizeof values. String data
// is counted conservatively even though immutable Go strings may be shared.
const (
	tableSchemaTypeNodeBudgetBytes int64 = 64
	tableSchemaTypeFieldBudgetBytes int64 = 48
	tableSchemaTypeParameterBudgetBytes int64 = 48
)

type tableSchemaTypeTask struct {
	typ *semantic.Type
}

func addTableSchemaBudget(total *int64, amount int64) error {
	const maxInt64 = int64(^uint64(0) >> 1)
	if amount < 0 || *total > maxInt64-amount {
		return fmt.Errorf("schema allocation size overflow")
	}
	*total += amount
	return nil
}

// walkSemanticTypeGraph accounts for each inline node and each pointed node
// once. The callback runs before child work items are appended, allowing the
// caller to reserve memory before the traversal grows its stack.
func walkSemanticTypeGraph(root semantic.Type, account func(int64) error) error {
	accountNode := func(typ *semantic.Type) error {
		if err := account(tableSchemaTypeNodeBudgetBytes); err != nil {
			return err
		}
		return account(int64(len(typ.Name)))
	}
	if err := accountNode(&root); err != nil {
		return err
	}
	stack := []tableSchemaTypeTask{{typ: &root}}
	visited := make(map[*semantic.Type]struct{})
	for len(stack) > 0 {
		last := len(stack) - 1
		typ := *stack[last].typ
		stack = stack[:last]

		if err := addTableSchemaProductCallback(account, len(typ.Fields), tableSchemaTypeFieldBudgetBytes); err != nil {
			return err
		}
		if err := addTableSchemaProductCallback(account, len(typ.Parameters), tableSchemaTypeParameterBudgetBytes); err != nil {
			return err
		}
		for _, field := range typ.Fields {
			if err := account(int64(len(field.Name))); err != nil {
				return err
			}
			fieldType := field.Type
			if err := accountNode(&fieldType); err != nil {
				return err
			}
			stack = append(stack, tableSchemaTypeTask{typ: &fieldType})
		}
		for _, parameter := range typ.Parameters {
			if err := account(int64(len(parameter.Name))); err != nil {
				return err
			}
			parameterType := parameter.Type
			if err := accountNode(&parameterType); err != nil {
				return err
			}
			stack = append(stack, tableSchemaTypeTask{typ: &parameterType})
		}
		pointers := [3]*semantic.Type{typ.Item, typ.Return, typ.Row}
		for _, pointer := range pointers {
			if pointer == nil {
				continue
			}
			if _, exists := visited[pointer]; exists {
				continue
			}
			if err := accountNode(pointer); err != nil {
				return err
			}
			visited[pointer] = struct{}{}
			stack = append(stack, tableSchemaTypeTask{typ: pointer})
		}
	}
	return nil
}

func addTableSchemaProductCallback(account func(int64) error, count int, unit int64) error {
	const maxInt64 = int64(^uint64(0) >> 1)
	if count < 0 || unit < 0 || int64(count) > maxInt64/unit {
		return fmt.Errorf("schema allocation size overflow")
	}
	return account(int64(count) * unit)
}

// semanticTypeGraphBudgetBytes exposes the deterministic estimate for tests
// and diagnostics without charging an EvaluationContext.
func semanticTypeGraphBudgetBytes(root semantic.Type, context *EvaluationContext) (int64, error) {
	total := int64(0)
	err := walkSemanticTypeGraph(root, func(amount int64) error {
		if context != nil {
			if err := context.HostContext().Err(); err != nil {
				return err
			}
		}
		return addTableSchemaBudget(&total, amount)
	})
	return total, err
}

func reserveSemanticTypeGraph(root semantic.Type, reservation *retainedByteReservation) (int64, error) {
	if reservation == nil {
		return 0, fmt.Errorf("nil table schema reservation")
	}
	total := int64(0)
	err := walkSemanticTypeGraph(root, func(amount int64) error {
		if context := reservation.Context(); context != nil {
			if err := context.HostContext().Err(); err != nil {
				return err
			}
		}
		if err := reservation.Reserve(amount); err != nil {
			return err
		}
		return addTableSchemaBudget(&total, amount)
	})
	return total, err
}

func reserveTableTypeFieldsSchema(fields []semantic.TypeField, reservation *retainedByteReservation) (int64, error) {
	if reservation == nil {
		return 0, fmt.Errorf("nil table schema reservation")
	}
	if err := reservation.ReserveSchema(int64(len(fields)), "Table type schema columns"); err != nil {
		return 0, err
	}
	total := int64(len(fields)) * tableSchemaColumnBudgetBytes
	for _, field := range fields {
		typeBytes, err := reserveSemanticTypeGraph(field.Type, reservation)
		if err != nil {
			return 0, err
		}
		if err := addTableSchemaBudget(&total, typeBytes); err != nil {
			return 0, err
		}
	}
	return total, nil
}

func reserveTableColumnsSchema(reservation *retainedByteReservation, columns []TableColumn, operation string) error {
	if reservation == nil {
		return fmt.Errorf("nil table schema reservation")
	}
	if err := reservation.ReserveSchema(int64(len(columns)), operation); err != nil {
		return err
	}
	for _, column := range columns {
		if column.Type == nil {
			continue
		}
		if _, err := reserveSemanticTypeGraph(*column.Type, reservation); err != nil {
			return fmt.Errorf("%s: %w", operation, err)
		}
	}
	return nil
}

const tableSchemaColumnBudgetBytes int64 = 64

// reserveTableSchemaBytes accounts only for the outer TableColumn slots.
// Call reserveTableColumnsSchema when the columns may carry semantic types.
func reserveTableSchemaBytes(context *EvaluationContext, columns int64, operation string) error {
	if context == nil { context = NewEvaluationContext() }
	if columns < 0 || columns > int64(^uint64(0)>>1)/tableSchemaColumnBudgetBytes {
		return fmt.Errorf("%s size overflow", operation)
	}
	if err := context.consumeBytes(columns * tableSchemaColumnBudgetBytes); err != nil {
		return fmt.Errorf("%s: %w", operation, err)
	}
	return nil
}
