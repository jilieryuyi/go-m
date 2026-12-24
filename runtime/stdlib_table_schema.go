package runtime

import (
	"fmt"
	"strings"

	"github.com/jilieryuyi/go-m/semantic"
)

// tableColumnNames snapshots the declared schema names without opening rows.
// Reserve the retained Value slice before allocation and transfer its ownership
// directly to the result list.
func tableColumnNames(args []Value, ctx *EvaluationContext) (Value, error) {
	if len(args) == 0 {
		return Value{}, fmt.Errorf("%w: Table.ColumnNames requires a table", ErrInvalidArity)
	}
	if args[0].Kind() != KindTable {
		return Value{}, fmt.Errorf("Table.ColumnNames: %w", ErrTypeMismatch)
	}
	if ctx == nil {
		ctx = NewEvaluationContext()
	}
	if err := ctx.HostContext().Err(); err != nil {
		return Value{}, err
	}
	table := args[0].table
	if table == nil {
		return Value{}, fmt.Errorf("table schema metadata: %w", ErrTypeMismatch)
	}
	if err := reserveListOutputBytes(ctx, int64(len(table.columns)), "Table.ColumnNames"); err != nil {
		return Value{}, err
	}
	names := make([]Value, len(table.columns))
	for i, column := range table.columns {
		if err := ctx.HostContext().Err(); err != nil {
			return Value{}, fmt.Errorf("Table.ColumnNames column %d: %w", i, err)
		}
		names[i] = TextValue(column.Name)
	}
	return listValueOwned(names), nil
}

// tableHasColumns implements the schema-only Table.HasColumns operation.
// It never opens or consumes the table's row iterator.
func tableHasColumns(args []Value, ctx *EvaluationContext) (Value, error) {
	if len(args) < 2 {
		return Value{}, fmt.Errorf("%w: Table.HasColumns requires a table and columns", ErrInvalidArity)
	}
	if args[0].Kind() != KindTable {
		return Value{}, fmt.Errorf("Table.HasColumns: %w", ErrTypeMismatch)
	}
	if ctx == nil {
		ctx = NewEvaluationContext()
	}
	if err := ctx.HostContext().Err(); err != nil {
		return Value{}, err
	}
	table := args[0].table
	if table == nil {
		return Value{}, fmt.Errorf("table schema metadata: %w", ErrTypeMismatch)
	}
	names, err := textListOrSingle(args[1], ctx)
	if err != nil {
		return Value{}, fmt.Errorf("Table.HasColumns columns: %w", err)
	}
	// Avoid constructing an unbudgeted lookup map: the schema is already
	// resident, so compare names directly and keep this metadata-only operation
	// allocation-free after the requested-name snapshot.
	for nameIndex, name := range names {
		if err := ctx.HostContext().Err(); err != nil {
			return Value{}, fmt.Errorf("Table.HasColumns name %d: %w", nameIndex, err)
		}
		found := false
		for columnIndex, column := range table.columns {
			if err := ctx.HostContext().Err(); err != nil {
				return Value{}, fmt.Errorf("Table.HasColumns column %d: %w", columnIndex, err)
			}
			if column.Name == name {
				found = true
				break
			}
		}
		if !found {
			return LogicalValue(false), nil
		}
	}
	return LogicalValue(true), nil
}

// tableColumnsOfType returns columns whose declared schema type exactly matches
// one of the requested M types. It deliberately does not infer types by reading
// rows: an untyped/unknown column is not treated as any concrete type.
func tableColumnsOfType(args []Value, ctx *EvaluationContext) (Value, error) {
	if len(args) < 2 {
		return Value{}, fmt.Errorf("%w: Table.ColumnsOfType requires a table and types", ErrInvalidArity)
	}
	if args[0].Kind() != KindTable {
		return Value{}, fmt.Errorf("Table.ColumnsOfType: %w", ErrTypeMismatch)
	}
	if ctx == nil {
		ctx = NewEvaluationContext()
	}
	if err := ctx.HostContext().Err(); err != nil {
		return Value{}, err
	}
	// Snapshot a concrete list only after charging its exact retained slice.
	// ListWithContext also materializes known-length lists, but its temporary
	// allocation accounting is not suitable here: the requested type snapshot
	// remains live while the output is counted and reserved, including when
	// that later output reservation is rejected.
	var requested []Value
	if length, known := args[1].ListLength(); known {
		if length > int64(int(^uint(0)>>1)) {
			return Value{}, ErrListTooLarge
		}
		if values, ok := args[1].List(); ok {
			const valueSlotBytes int64 = 24
			if length > int64(^uint64(0)>>1)/valueSlotBytes {
				return Value{}, fmt.Errorf("Table.ColumnsOfType requested type snapshot size overflow")
			}
			if err := ctx.consumeBytes(length * valueSlotBytes); err != nil {
				return Value{}, fmt.Errorf("Table.ColumnsOfType types: %w", err)
			}
			requested = values
		}
	}
	if requested == nil {
		var err error
		requested, err = args[1].ListWithContext(ctx)
		if err != nil {
			return Value{}, fmt.Errorf("Table.ColumnsOfType types: %w", err)
		}
	}
	for i, value := range requested {
		if _, ok := value.TypeInfo(); !ok {
			return Value{}, fmt.Errorf("Table.ColumnsOfType type %d must be a type value", i)
		}
	}
	table := args[0].table
	if table == nil {
		return Value{}, fmt.Errorf("table schema metadata: %w", ErrTypeMismatch)
	}
	matches := func(column TableColumn) (bool, error) {
		columnType := semanticTypeFromName(column.TypeName)
		if column.Type != nil {
			columnType = *column.Type
		}
		columnTypeName := columnType.String()
		for _, requestedType := range requested {
			if err := ctx.HostContext().Err(); err != nil {
				return false, err
			}
			typeInfo, _ := requestedType.TypeInfo()
			if typeInfo.String() == columnTypeName {
				return true, nil
			}
		}
		return false, nil
	}
	// Count first so the retained result slice can be admitted before allocation.
	// This avoids an unbudgeted target map and avoids growing an output slice
	// whose final cardinality is not yet known.
	count := 0
	for i, column := range table.columns {
		if err := ctx.HostContext().Err(); err != nil {
			return Value{}, fmt.Errorf("Table.ColumnsOfType column %d: %w", i, err)
		}
		matched, err := matches(column)
		if err != nil {
			return Value{}, fmt.Errorf("Table.ColumnsOfType column %d: %w", i, err)
		}
		if matched {
			count++
		}
	}
	if err := reserveListOutputBytes(ctx, int64(count), "Table.ColumnsOfType"); err != nil {
		return Value{}, err
	}
	result := make([]Value, count)
	outputIndex := 0
	for i, column := range table.columns {
		if err := ctx.HostContext().Err(); err != nil {
			return Value{}, fmt.Errorf("Table.ColumnsOfType column %d: %w", i, err)
		}
		matched, err := matches(column)
		if err != nil {
			return Value{}, fmt.Errorf("Table.ColumnsOfType column %d: %w", i, err)
		}
		if matched {
			result[outputIndex] = TextValue(column.Name)
			outputIndex++
		}
	}
	return listValueOwned(result), nil
}

// tableSchema exposes stable schema metadata. All values are derived from the
// declared table schema; no source rows are read to guess missing metadata.
func tableSchema(args []Value, ctx *EvaluationContext) (resultValue Value, resultErr error) {
	if len(args) == 0 {
		return Value{}, fmt.Errorf("%w: Table.Schema requires a table", ErrInvalidArity)
	}
	if args[0].Kind() != KindTable {
		return Value{}, fmt.Errorf("Table.Schema: %w", ErrTypeMismatch)
	}
	// This operation reads immutable schema metadata only. Table() would
	// deep-clone every row as well as the schema before any resource budget is
	// reserved, defeating the purpose of a schema-only query.
	table := args[0].table
	if table == nil {
		return Value{}, fmt.Errorf("Table.Schema: %w", ErrTypeMismatch)
	}
	if ctx == nil {
		ctx = NewEvaluationContext()
	}
	if err := ctx.HostContext().Err(); err != nil {
		return Value{}, err
	}
	// Table.Columns returns a detached schema snapshot, including deep copies
	// of nested semantic types. Account for that temporary snapshot before
	// cloning it; the result constructor separately accounts for its retained
	// output schema and rows.
	staging := newRetainedByteReservation(ctx)
	defer releaseReservationAndInvalidate(staging, "Table.Schema staging cleanup", &resultErr, func() { resultValue = Value{} })
	if err := reserveTableColumnsSchema(staging, table.columns, "Table.Schema input schema snapshot"); err != nil {
		return Value{}, err
	}
	columns := table.Columns()
	schemaColumns := []TableColumn{
		{Name: "Name", TypeName: "text"},
		{Name: "Position", TypeName: "number"},
		{Name: "TypeName", TypeName: "text"},
		{Name: "Kind", TypeName: "text"},
		{Name: "IsNullable", TypeName: "logical"},
		{Name: "NumericPrecisionBase", TypeName: "number", Optional: true},
		{Name: "NumericPrecision", TypeName: "number", Optional: true},
		{Name: "NumericScale", TypeName: "number", Optional: true},
		{Name: "DateTimePrecision", TypeName: "number", Optional: true},
		{Name: "MaxLength", TypeName: "number", Optional: true},
		{Name: "IsVariableLength", TypeName: "logical", Optional: true},
		{Name: "NativeTypeName", TypeName: "text", Optional: true},
	}
	// The schema rows are built eagerly before the table constructor can
	// take ownership. Admit both the outer row slots and per-row record
	// working set first, so a large input schema cannot trigger unbudgeted
	// intermediate allocations.
	if err := reserveTableResultSlotsWithReservation(staging, int64(len(columns)), "Table.Schema row staging"); err != nil {
		return Value{}, err
	}
	if err := reserveTableConversionBytesWithReservation(staging, int64(len(columns)), int64(len(schemaColumns)), "Table.Schema"); err != nil {
		return Value{}, err
	}
	rows := make([]Value, len(columns))
	for i, column := range columns {
		if err := ctx.HostContext().Err(); err != nil {
			return Value{}, fmt.Errorf("Table.Schema column %d: %w", i, err)
		}
		typeInfo := semanticTypeFromName(column.TypeName)
		if column.Type != nil {
			typeInfo = *column.Type
		}
		typeName := column.TypeName
		if typeName == "" || typeInfo.Kind != semantic.TypeUnknown {
			typeName = typeInfo.String()
		}
		kind, nullable := schemaKind(typeInfo)
		fields := []RecordField{
			{Name: "Name", Value: TextValue(column.Name)},
			{Name: "Position", Value: NumberFromInt64(int64(i))},
			{Name: "TypeName", Value: TextValue(typeName)},
			{Name: "Kind", Value: TextValue(kind)},
			{Name: "IsNullable", Value: LogicalValue(nullable)},
			{Name: "NumericPrecisionBase", Value: NullValue()},
			{Name: "NumericPrecision", Value: NullValue()},
			{Name: "NumericScale", Value: NullValue()},
			{Name: "DateTimePrecision", Value: NullValue()},
			{Name: "MaxLength", Value: NullValue()},
			{Name: "IsVariableLength", Value: NullValue()},
			{Name: "NativeTypeName", Value: NullValue()},
		}
		row, recordErr := recordValueOwned(fields)
		if recordErr != nil {
			return Value{}, fmt.Errorf("Table.Schema row %d: %w", i, recordErr)
		}
		rows[i] = row
	}
	result, err := newTableWithContext(schemaColumns, rows, ctx)
	if err != nil {
		return Value{}, fmt.Errorf("Table.Schema: %w", err)
	}
	// The constructor returned a fresh table whose rows and schema are owned
	// exclusively by this function. Transfer it directly instead of cloning
	// the complete table through TableValue (which would duplicate the just-
	// budgeted schema and row storage outside this operation's reservation).
	return tableValueOwned(result), nil
}

func schemaKind(valueType semantic.Type) (string, bool) {
	// NullableType normally flattens wrappers, but TableColumn is a public
	// host-facing structure and callers can construct semantic.Type directly.
	// Unwrap iteratively so externally supplied nested nullable types retain
	// their underlying primitive kind without risking recursive traversal.
	nullable := false
	for valueType.Kind == semantic.TypeNullable {
		nullable = true
		if valueType.Item == nil {
			return "Any", true
		}
		valueType = *valueType.Item
	}
	if valueType.Kind == semantic.TypeAny || valueType.Kind == semantic.TypeUnknown || valueType.Kind == semantic.TypeNull {
		return "Any", true
	}
	if valueType.Kind != semantic.TypePrimitive {
		return "Any", nullable
	}
	switch strings.ToLower(valueType.Name) {
	case "number":
		return "Number", nullable
	case "text":
		return "Text", nullable
	case "logical":
		return "Logical", nullable
	case "date":
		return "Date", nullable
	case "time":
		return "Time", nullable
	case "datetime":
		return "DateTime", nullable
	case "datetimezone":
		return "DateTimeZone", nullable
	case "duration":
		return "Duration", nullable
	case "binary":
		return "Binary", nullable
	default:
		return "Any", nullable
	}
}
