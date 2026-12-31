package runtime

import (
	"errors"
	"fmt"
)

func tableToRows(args []Value, ctx *EvaluationContext) (result Value, resultErr error) {
	if len(args) == 0 {
		return Value{}, fmt.Errorf("%w: Table.ToRows requires a table", ErrInvalidArity)
	}
	if args[0].Kind() != KindTable {
		return Value{}, fmt.Errorf("Table.ToRows table: %w", ErrTypeMismatch)
	}
	if ctx == nil {
		ctx = NewEvaluationContext()
	}
	table, _ := args[0].Table()
	if err := ctx.HostContext().Err(); err != nil {
		return Value{}, err
	}
	var reservation *retainedByteReservation
	var schemaStagingBytes int64
	defer func() {
		if reservation != nil && schemaStagingBytes > 0 {
			if err := reservation.ReleaseBytes(schemaStagingBytes); err != nil {
				resultErr = errors.Join(resultErr, fmt.Errorf("Table.ToRows schema snapshot release: %w", err))
			} else {
				schemaStagingBytes = 0
			}
		}
		if resultErr != nil {
			if reservation != nil {
				releaseReservationAndJoin(reservation, "Table.ToRows output reservation release", &resultErr)
			}
			result = Value{}
		} else if reservation != nil {
			reservation.Detach()
		}
	}()
	reservation = newRetainedByteReservation(ctx)
	// ToRows traverses a stable schema snapshot while consuming the source.
	// Admit the lookup index and nested type graph before cloning the schema
	// or opening a lazy source iterator, then release this temporary charge
	// after conversion because the returned rows do not retain the schema.
	beforeSchema := ctx.BytesConsumed()
	if err := reservation.ReserveSchema(int64(len(table.columns)), "Table.ToRows schema lookup"); err != nil {
		return Value{}, err
	}
	if err := reserveTableColumnsSchema(reservation, table.columns, "Table.ToRows schema snapshot"); err != nil {
		return Value{}, err
	}
	schemaStagingBytes = ctx.BytesConsumed() - beforeSchema
	columns := cloneTableColumns(table.columns)
	if err := ctx.HostContext().Err(); err != nil {
		return Value{}, err
	}
	iterator, err := table.Iterate()
	if err != nil {
		return Value{}, err
	}
	defer func() {
		if closeErr := iterator.Close(); closeErr != nil {
			closeErr = fmt.Errorf("table iterator close: %w", closeErr)
			if resultErr == nil {
				resultErr = closeErr
			} else {
				resultErr = errors.Join(resultErr, closeErr)
			}
		}
		// A conversion result is publishable only when iterator cleanup also
		// succeeds. Do not return a populated Value alongside a terminal error.
		if resultErr != nil {
			result = Value{}
		}
	}()
	// Materialized tables expose an exact row count. Reserve the outer result
	// slice once and allocate its final capacity directly; lazy/operator-backed
	// tables retain the incremental growth path below.
	materialized := table.iteratorFactory == nil &&
		table.distinctSource == nil && table.filterSource == nil &&
		table.projectionSource == nil && table.renameSource == nil && table.windowSource == nil
	const rowSlotBytes int64 = 24
	rowCapacity := 0
	if materialized {
		rowCapacity = len(table.rows)
		// This is only the outer []Value backing array, not row-record
		// storage. The generic row/cell helper also charges a 64-byte record
		// header per row, which is not allocated by this outer slice.
		if int64(rowCapacity) > int64(^uint64(0)>>1)/rowSlotBytes {
			return Value{}, fmt.Errorf("Table.ToRows output capacity size overflow")
		}
		if err := reservation.Reserve(int64(rowCapacity) * rowSlotBytes); err != nil {
			return Value{}, fmt.Errorf("Table.ToRows output capacity: %w", err)
		}
	}
	rows := make([]Value, 0, rowCapacity)
	for rowIndex := 0; ; rowIndex++ {
		if ctx != nil {
			if err := ctx.HostContext().Err(); err != nil {
				return Value{}, err
			}
		}
		// The validating iterator's normalized row is temporary input: this
		// conversion retains only the extracted cell Values. Keep its staging
		// reservation attached until extraction completes, then release it
		// rather than charging the normalized record a second time.
		row, ok, err := invokeTableIteratorNextOwned(iterator, ctx)
		if err != nil {
			return Value{}, fmt.Errorf("Table.ToRows row %d: %w", rowIndex, err)
		}
		if !ok {
			break
		}
		if err := reserveTableConversionBytesWithReservation(reservation, 1, int64(len(columns)), "Table.ToRows"); err != nil {
			return Value{}, fmt.Errorf("row %d: %w", rowIndex, err)
		}
		values := make([]Value, len(columns))
		for i, column := range columns {
			value, found, fieldErr := row.FieldWithContext(column.Name, ctx)
			if fieldErr != nil {
				return Value{}, fmt.Errorf("Table.ToRows row %d column %q: %w", rowIndex, column.Name, fieldErr)
			}
			if !found {
				if column.Optional {
					value = NullValue()
				} else {
					return Value{}, fmt.Errorf("Table.ToRows row %d missing column %q", rowIndex, column.Name)
				}
			}
			values[i] = value
		}
		if err := releaseOwnedTableIteratorRow(iterator); err != nil {
			return Value{}, fmt.Errorf("Table.ToRows row %d release normalized input: %w", rowIndex, err)
		}
		// values is newly owned by this conversion; transfer it directly
		// rather than copying the complete row through ListValue.
		rowValues := listValueOwned(values)
		// Account for the actual retained backing-array capacity, not just
		// one logical slot per append. Go's append growth can allocate nearly
		// twice the current length; grow explicitly so the byte budget tracks
		// the allocation that will remain reachable from the result.
		if !materialized && len(rows) == rowCapacity {
			newCapacity := 1
			if rowCapacity > 0 {
				if rowCapacity > int(^uint(0)>>1)/2 {
					return Value{}, fmt.Errorf("Table.ToRows row %d output capacity overflow", rowIndex)
				}
				newCapacity = rowCapacity * 2
			}
			if int64(newCapacity) > int64(^uint64(0)>>1)/rowSlotBytes {
				return Value{}, fmt.Errorf("Table.ToRows row %d output capacity size overflow", rowIndex)
			}
			newBytes := int64(newCapacity) * rowSlotBytes
			if err := reservation.Reserve(newBytes); err != nil {
				return Value{}, fmt.Errorf("Table.ToRows row %d output capacity: %w", rowIndex, err)
			}
			grown := make([]Value, len(rows), newCapacity)
			copy(grown, rows)
			rows = grown
			oldBytes := int64(rowCapacity) * rowSlotBytes
			if oldBytes > 0 {
				if err := reservation.ReleaseBytes(oldBytes); err != nil {
					return Value{}, fmt.Errorf("Table.ToRows row %d release prior capacity: %w", rowIndex, err)
				}
			}
			rowCapacity = newCapacity
		}
		rows = append(rows, rowValues)
	}
	// rows is newly owned; avoid a second full-slice copy.
	return listValueOwned(rows), nil
}

func tableToColumns(args []Value, ctx *EvaluationContext) (result Value, resultErr error) {
	if len(args) == 0 {
		return Value{}, fmt.Errorf("%w: Table.ToColumns requires a table", ErrInvalidArity)
	}
	if args[0].Kind() != KindTable {
		return Value{}, fmt.Errorf("Table.ToColumns table: %w", ErrTypeMismatch)
	}
	if ctx == nil {
		ctx = NewEvaluationContext()
	}
	table, _ := args[0].Table()
	if err := ctx.HostContext().Err(); err != nil {
		return Value{}, err
	}
	var reservation *retainedByteReservation
	var schemaStagingBytes int64
	defer func() {
		if reservation != nil && schemaStagingBytes > 0 {
			if err := reservation.ReleaseBytes(schemaStagingBytes); err != nil {
				resultErr = errors.Join(resultErr, fmt.Errorf("Table.ToColumns schema snapshot release: %w", err))
			} else {
				schemaStagingBytes = 0
			}
		}
		if resultErr != nil {
			if reservation != nil {
				releaseReservationAndJoin(reservation, "Table.ToColumns output reservation release", &resultErr)
			}
			result = Value{}
		} else if reservation != nil {
			reservation.Detach()
		}
	}()
	reservation = newRetainedByteReservation(ctx)
	// ToColumns needs an independent schema snapshot while traversing and
	// resolving columns. Admit both its lookup index and nested type graph
	// before allocating the clone or opening the lazy source iterator.
	beforeSchema := ctx.BytesConsumed()
	if err := reservation.ReserveSchema(int64(len(table.columns)), "Table.ToColumns schema lookup"); err != nil {
		return Value{}, err
	}
	if err := reserveTableColumnsSchema(reservation, table.columns, "Table.ToColumns schema snapshot"); err != nil {
		return Value{}, err
	}
	schemaStagingBytes = ctx.BytesConsumed() - beforeSchema
	columns := cloneTableColumns(table.columns)
	if err := ctx.HostContext().Err(); err != nil {
		return Value{}, err
	}
	// A plain materialized table has an exact row count. Reserve both the
	// outer column-list slots and all retained cell slots atomically, then
	// allocate exact-capacity inner slices. This avoids append's geometric
	// capacity growth allocating more backing storage than the budget covers.
	materialized := table.iteratorFactory == nil &&
		table.distinctSource == nil && table.filterSource == nil &&
		table.projectionSource == nil && table.renameSource == nil && table.windowSource == nil
	if materialized {
		if err := reserveTableConversionBytesWithReservation(reservation, int64(len(table.rows))+1, int64(len(columns)), "Table.ToColumns output"); err != nil {
			return Value{}, err
		}
	} else if err := reserveTableConversionBytesWithReservation(reservation, 1, int64(len(columns)), "Table.ToColumns output columns"); err != nil {
		return Value{}, err
	}
	values := make([][]Value, len(columns))
	if materialized {
		for i := range values {
			values[i] = make([]Value, 0, len(table.rows))
		}
	}
	// Lazy sources do not expose a trustworthy row count. Grow each output
	// column explicitly so the reservation tracks actual retained capacity,
	// rather than charging one logical row while append may double capacity.
	dynamicCapacity := 0
	cellBytesPerRow := int64(len(columns))
	const valueSlotBytes int64 = 24
	if cellBytesPerRow > int64(^uint64(0)>>1)/valueSlotBytes {
		return Value{}, fmt.Errorf("Table.ToColumns output capacity size overflow")
	}
	cellBytesPerRow *= valueSlotBytes
	iterator, err := table.Iterate()
	if err != nil {
		return Value{}, err
	}
	defer func() {
		if closeErr := iterator.Close(); closeErr != nil {
			closeErr = fmt.Errorf("table iterator close: %w", closeErr)
			if resultErr == nil {
				resultErr = closeErr
			} else {
				resultErr = errors.Join(resultErr, closeErr)
			}
		}
		if resultErr != nil {
			result = Value{}
		}
	}()
	for rowIndex := 0; ; rowIndex++ {
		if ctx != nil {
			if err := ctx.HostContext().Err(); err != nil {
				return Value{}, err
			}
		}
		// The validating iterator's normalized row is temporary input: the
		// conversion copies only its cell Values into the retained columns.
		// Keep its row reservation owned until extraction completes, then
		// release it instead of charging every transient normalized record to
		// the result's retained-byte budget.
		row, ok, nextErr := invokeTableIteratorNextOwned(iterator, ctx)
		if nextErr != nil {
			return Value{}, fmt.Errorf("Table.ToColumns row %d: %w", rowIndex, nextErr)
		}
		if !ok {
			break
		}
		if !materialized && rowIndex == dynamicCapacity {
			newCapacity := 1
			if dynamicCapacity > 0 {
				if dynamicCapacity > int(^uint(0)>>1)/2 {
					return Value{}, fmt.Errorf("Table.ToColumns row %d output capacity overflow", rowIndex)
				}
				newCapacity = dynamicCapacity * 2
			}
			maxInt64 := int64(^uint64(0) >> 1)
			if cellBytesPerRow > 0 && int64(newCapacity) > maxInt64/cellBytesPerRow {
				return Value{}, fmt.Errorf("Table.ToColumns row %d output capacity size overflow", rowIndex)
			}
			newBytes := int64(newCapacity) * cellBytesPerRow
			if err := reservation.Reserve(newBytes); err != nil {
				return Value{}, fmt.Errorf("Table.ToColumns row %d output capacity: %w", rowIndex, err)
			}
			for i := range values {
				grown := make([]Value, len(values[i]), newCapacity)
				copy(grown, values[i])
				values[i] = grown
			}
			oldBytes := int64(dynamicCapacity) * cellBytesPerRow
			if oldBytes > 0 {
				if err := reservation.ReleaseBytes(oldBytes); err != nil {
					return Value{}, fmt.Errorf("Table.ToColumns row %d release prior capacity: %w", rowIndex, err)
				}
			}
			dynamicCapacity = newCapacity
		}
		for i, column := range columns {
			value, found, fieldErr := row.FieldWithContext(column.Name, ctx)
			if fieldErr != nil {
				return Value{}, fmt.Errorf("Table.ToColumns row %d column %q: %w", rowIndex, column.Name, fieldErr)
			}
			if !found {
				if column.Optional {
					value = NullValue()
				} else {
					return Value{}, fmt.Errorf("Table.ToColumns row %d missing column %q", rowIndex, column.Name)
				}
			}
			values[i] = append(values[i], value)
		}
		if err := releaseOwnedTableIteratorRow(iterator); err != nil {
			return Value{}, fmt.Errorf("Table.ToColumns row %d release normalized input: %w", rowIndex, err)
		}
	}
	columnLists := make([]Value, len(columns))
	for i := range columns {
		// Each inner slice was built by this function and is transferred
		// directly to its list Value without another defensive copy.
		columnLists[i] = listValueOwned(values[i])
	}
	return listValueOwned(columnLists), nil
}

func tableFromRows(args []Value, ctx *EvaluationContext) (result Value, resultErr error) {
	if len(args) == 0 {
		return Value{}, fmt.Errorf("%w: Table.FromRows requires rows", ErrInvalidArity)
	}
	if args[0].Kind() != KindList {
		return Value{}, fmt.Errorf("Table.FromRows rows: %w", ErrTypeMismatch)
	}
	if ctx == nil {
		ctx = NewEvaluationContext()
	}
	// Empty inputs bypass the row loop; observe cancellation before length resolution.
	if err := ctx.HostContext().Err(); err != nil {
		return Value{}, fmt.Errorf("Table.FromRows: %w", err)
	}

	// Resolve the outer length without copying the complete input into a
	// staging slice. Generated lists are memoized by ListLengthWithContext;
	// known-length lists can be consumed directly by index.
	outer := args[0]
	rowCount, outerKnown := outer.ListLength()
	if !outerKnown {
		var err error
		rowCount, err = outer.ListLengthWithContext(ctx)
		if err != nil {
			return Value{}, fmt.Errorf("Table.FromRows rows: %w", err)
		}
	}
	if rowCount > int64(int(^uint(0)>>1)) {
		return Value{}, ErrListTooLarge
	}

	reservation := newRetainedByteReservation(ctx)
	published := false
	defer func() {
		if !published {
			releaseReservationAndJoin(reservation, "Table.FromRows output reservation release", &resultErr)
			if resultErr != nil {
				result = Value{}
			}
		}
	}()

	var columns []TableColumn
	var schemaStagingBytes int64
	explicit := len(args) > 1 && args[1].Kind() != KindNull
	if explicit {
		var err error
		columns, schemaStagingBytes, err = tableColumnsFromArgument(args[1], ctx, reservation, "Table.FromRows")
		if err != nil {
			return Value{}, err
		}
	}

	width := -1
	if err := reserveTableResultSlotsWithReservation(reservation, rowCount, "Table.FromRows"); err != nil {
		return Value{}, err
	}
	records := make([]Value, 0, int(rowCount))
	for rowIndex := int64(0); rowIndex < rowCount; rowIndex++ {
		if ctx != nil {
			if err := ctx.HostContext().Err(); err != nil {
				return Value{}, fmt.Errorf("Table.FromRows row %d: %w", rowIndex, err)
			}
		}
		if outerKnown && ctx != nil {
			if err := ctx.consumeRows(1); err != nil {
				return Value{}, fmt.Errorf("Table.FromRows row %d: %w", rowIndex, err)
			}
		}
		row, itemErr := outer.ListItem(ctx, rowIndex)
		if itemErr != nil {
			return Value{}, fmt.Errorf("Table.FromRows row %d: %w", rowIndex, itemErr)
		}
		if row.Kind() != KindList {
			return Value{}, fmt.Errorf("Table.FromRows row %d: %w: expected list", rowIndex, ErrTypeMismatch)
		}
		rowWidth, rowWidthKnown := row.ListLength()
		if !rowWidthKnown {
			rowWidth, itemErr = row.ListLengthWithContext(ctx)
			if itemErr != nil {
				return Value{}, fmt.Errorf("Table.FromRows row %d: %w", rowIndex, itemErr)
			}
		}
		if rowWidth > int64(int(^uint(0)>>1)) {
			return Value{}, ErrListTooLarge
		}
		if width < 0 {
			width = int(rowWidth)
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
		if rowWidth != int64(width) {
			return Value{}, fmt.Errorf("Table.FromRows row %d has %d values; expected %d", rowIndex, rowWidth, width)
		}
		if width == 0 && len(columns) == 0 {
			return Value{}, fmt.Errorf("Table.FromRows does not support rows with zero columns")
		}

		if err := reserveTableConversionBytesWithReservation(reservation, 1, int64(len(columns)), "Table.FromRows"); err != nil {
			return Value{}, fmt.Errorf("row %d: %w", rowIndex, err)
		}
		fields := make([]RecordField, width)
		for columnIndex, column := range columns {
			if ctx != nil {
				if err := ctx.HostContext().Err(); err != nil {
					return Value{}, fmt.Errorf("Table.FromRows row %d column %q: %w", rowIndex, column.Name, err)
				}
				if rowWidthKnown {
					if err := ctx.consumeRows(1); err != nil {
						return Value{}, fmt.Errorf("Table.FromRows row %d column %q: %w", rowIndex, column.Name, err)
					}
				}
			}
			value, valueErr := row.ListItem(ctx, int64(columnIndex))
			if valueErr != nil {
				return Value{}, fmt.Errorf("Table.FromRows row %d column %q: %w", rowIndex, column.Name, valueErr)
			}
			fields[columnIndex] = RecordField{Name: column.Name, Value: value}
		}
		record, recordErr := RecordValue(fields...)
		if recordErr != nil {
			return Value{}, fmt.Errorf("Table.FromRows row %d: %w", rowIndex, recordErr)
		}
		records = append(records, record)
	}
	table, err := newTableFromNormalizedRowsWithContext(columns, records, ctx)
	if err != nil {
		return Value{}, fmt.Errorf("Table.FromRows: %w", err)
	}
	if schemaStagingBytes > 0 {
		if err := reservation.ReleaseBytes(schemaStagingBytes); err != nil {
			return Value{}, fmt.Errorf("Table.FromRows schema staging release: %w", err)
		}
	}
	reservation.Detach()
	published = true
	return TableValue(table), nil
}

func tableFromColumns(args []Value, ctx *EvaluationContext) (result Value, resultErr error) {
	if len(args) == 0 {
		return Value{}, fmt.Errorf("%w: Table.FromColumns requires columns", ErrInvalidArity)
	}
	if args[0].Kind() != KindList {
		return Value{}, fmt.Errorf("Table.FromColumns columns: %w", ErrTypeMismatch)
	}
	if ctx == nil {
		ctx = NewEvaluationContext()
	}
	// Empty column sets skip all per-column and per-row checks.
	if err := ctx.HostContext().Err(); err != nil {
		return Value{}, fmt.Errorf("Table.FromColumns: %w", err)
	}

	reservation := newRetainedByteReservation(ctx)
	published := false
	defer func() {
		if !published {
			releaseReservationAndJoin(reservation, "Table.FromColumns output reservation release", &resultErr)
			if resultErr != nil {
				result = Value{}
			}
		}
	}()

	// The constructor retains three parallel staging arrays while it reads
	// source columns. Reserve their combined logical storage before allocating
	// any of them, and reject multiplication overflow deterministically.

	// Keep only one Value per source column. Do not materialize every source
	// column into [][]Value: indexed access lets us fetch each cell while
	// constructing its output row.
	outer := args[0]
	outerLength, outerKnown := outer.ListLength()
	if !outerKnown {
		var err error
		outerLength, err = outer.ListLengthWithContext(ctx)
		if err != nil {
			return Value{}, fmt.Errorf("Table.FromColumns columns: %w", err)
		}
	}
	if outerLength > int64(int(^uint(0)>>1)) {
		return Value{}, ErrListTooLarge
	}
	const stagingBytesPerColumn int64 = 24 + 8 + 1 // Value + int64 + bool
	if outerLength > int64(^uint64(0)>>1)/stagingBytesPerColumn {
		return Value{}, fmt.Errorf("Table.FromColumns staging size overflow")
	}
	if err := reservation.Reserve(outerLength * stagingBytesPerColumn); err != nil {
		return Value{}, fmt.Errorf("Table.FromColumns staging allocation: %w", err)
	}
	inputColumns := make([]Value, int(outerLength))
	columnLengths := make([]int64, int(outerLength))
	columnLengthsKnown := make([]bool, int(outerLength))
	rowCount := int64(0)
	for i := int64(0); i < outerLength; i++ {
		if ctx != nil {
			if err := ctx.HostContext().Err(); err != nil {
				return Value{}, fmt.Errorf("Table.FromColumns column %d: %w", i, err)
			}
		}
		if !outerKnown && ctx != nil {
			// ListLengthWithContext already charged each generated outer item.
		} else if ctx != nil {
			if err := ctx.consumeRows(1); err != nil {
				return Value{}, fmt.Errorf("Table.FromColumns column %d: %w", i, err)
			}
		}
		column, itemErr := outer.ListItem(ctx, i)
		if itemErr != nil {
			return Value{}, fmt.Errorf("Table.FromColumns column %d: %w", i, itemErr)
		}
		if column.Kind() != KindList {
			return Value{}, fmt.Errorf("Table.FromColumns column %d: %w: expected list", i, ErrTypeMismatch)
		}
		length, known := column.ListLength()
		if !known {
			length, itemErr = column.ListLengthWithContext(ctx)
			if itemErr != nil {
				return Value{}, fmt.Errorf("Table.FromColumns column %d: %w", i, itemErr)
			}
		}
		inputColumns[int(i)] = column
		columnLengths[int(i)] = length
		columnLengthsKnown[int(i)] = known
		if length > rowCount {
			rowCount = length
		}
	}

	var columns []TableColumn
	var schemaStagingBytes int64
	explicit := len(args) > 1 && args[1].Kind() != KindNull
	if explicit {
		var err error
		columns, schemaStagingBytes, err = tableColumnsFromArgument(args[1], ctx, reservation, "Table.FromColumns")
		if err != nil {
			return Value{}, err
		}
		if len(columns) != len(inputColumns) {
			return Value{}, fmt.Errorf("Table.FromColumns received %d columns for schema width %d", len(inputColumns), len(columns))
		}
		if args[1].Kind() == KindList {
			for i, length := range columnLengths {
				if length < rowCount {
					columns[i].Optional = true
				}
			}
		}
	} else {
		columns = make([]TableColumn, len(inputColumns))
		for i := range columns {
			columns[i] = TableColumn{
				Name:     fmt.Sprintf("Column%d", i+1),
				TypeName: "any",
				Optional: columnLengths[i] < rowCount,
			}
		}
	}

	if err := reserveTableResultSlotsWithReservation(reservation, rowCount, "Table.FromColumns"); err != nil {
		return Value{}, err
	}
	rows := make([]Value, 0, int(rowCount))
	for rowIndex := int64(0); rowIndex < rowCount; rowIndex++ {
		if ctx != nil {
			if err := ctx.HostContext().Err(); err != nil {
				return Value{}, fmt.Errorf("Table.FromColumns row %d: %w", rowIndex, err)
			}
		}
		if err := reserveTableConversionBytesWithReservation(reservation, 1, int64(len(columns)), "Table.FromColumns"); err != nil {
			return Value{}, fmt.Errorf("row %d: %w", rowIndex, err)
		}
		fields := make([]RecordField, len(columns))
		fieldCount := 0
		for columnIndex, column := range columns {
			if ctx != nil {
				if err := ctx.HostContext().Err(); err != nil {
					return Value{}, fmt.Errorf("Table.FromColumns row %d column %q: %w", rowIndex, column.Name, err)
				}
			}
			if rowIndex >= columnLengths[columnIndex] && column.Optional {
				// Preserve optional absence in the normalized-row fast path;
				// consumers synthesize the corresponding null cell.
				continue
			}
			value := NullValue()
			if rowIndex < columnLengths[columnIndex] {
				if !columnLengthsKnown[columnIndex] {
					// Dynamic source lists were fully consumed by
					// ListLengthWithContext, which charged their items.
				} else if ctx != nil {
					if err := ctx.consumeRows(1); err != nil {
						return Value{}, fmt.Errorf("row %d column %q: %w", rowIndex, column.Name, err)
					}
				}
				var itemErr error
				value, itemErr = inputColumns[columnIndex].ListItem(ctx, rowIndex)
				if itemErr != nil {
					return Value{}, fmt.Errorf("row %d column %q: %w", rowIndex, column.Name, itemErr)
				}
			}
			fields[fieldCount] = RecordField{Name: column.Name, Value: value}
			fieldCount++
		}
		fields = fields[:fieldCount]
		record, recordErr := RecordValue(fields...)
		if recordErr != nil {
			return Value{}, fmt.Errorf("Table.FromColumns row %d: %w", rowIndex, recordErr)
		}
		rows = append(rows, record)
	}
	// Source descriptors and parallel length arrays are no longer needed.
	if err := reservation.ReleaseBytes(outerLength * stagingBytesPerColumn); err != nil {
		return Value{}, fmt.Errorf("Table.FromColumns staging release: %w", err)
	}
	table, err := newTableFromNormalizedRowsWithContext(columns, rows, ctx)
	if err != nil {
		return Value{}, fmt.Errorf("Table.FromColumns: %w", err)
	}
	if schemaStagingBytes > 0 {
		if err := reservation.ReleaseBytes(schemaStagingBytes); err != nil {
			return Value{}, fmt.Errorf("Table.FromColumns schema staging release: %w", err)
		}
	}
	reservation.Detach()
	published = true
	return TableValue(table), nil
}

func tableColumnsFromArgument(value Value, ctx *EvaluationContext, reservation *retainedByteReservation, function string) ([]TableColumn, int64, error) {
	if value.Kind() == KindType {
		columns, stagingBytes, err := tableColumnsFromTypeValueWithReservation(value, reservation)
		if err != nil {
			return nil, 0, fmt.Errorf("%s schema: %w", function, err)
		}
		return columns, stagingBytes, nil
	}
	if value.Kind() != KindList {
		return nil, 0, fmt.Errorf("%s schema must be a list of column names or a table type: %w", function, ErrTypeMismatch)
	}
	if ctx == nil {
		ctx = NewEvaluationContext()
	}
	length, known := value.ListLength()
	if !known {
		var err error
		length, err = value.ListLengthWithContext(ctx)
		if err != nil {
			return nil, 0, fmt.Errorf("%s column names: %w", function, err)
		}
	}
	if length == 0 {
		return nil, 0, fmt.Errorf("%s schema must contain at least one column", function)
	}
	if length > int64(int(^uint(0)>>1)) {
		return nil, 0, ErrListTooLarge
	}
	stagingBytesBefore := reservation.Bytes()
	if err := reservation.ReserveSchema(length, function+" schema staging"); err != nil {
		return nil, 0, err
	}
	// Report the exact amount charged by ReserveSchema. Keep release accounting
	// coupled to the reservation implementation rather than duplicating its
	// per-column estimate in tableSchemaColumnBudgetBytes.
	schemaStagingBytes := reservation.Bytes() - stagingBytesBefore
	columns := make([]TableColumn, int(length))
	for i := int64(0); i < length; i++ {
		if err := ctx.HostContext().Err(); err != nil {
			return nil, 0, fmt.Errorf("%s column name %d: %w", function, i, err)
		}
		if known {
			if err := ctx.consumeRows(1); err != nil {
				return nil, 0, fmt.Errorf("%s column name %d: %w", function, i, err)
			}
		}
		item, err := value.ListItem(ctx, i)
		if err != nil {
			return nil, 0, fmt.Errorf("%s column names: %w", function, err)
		}
		name, ok := item.Text()
		if !ok {
			return nil, 0, fmt.Errorf("%s column names: %w: expected text at list index %d", function, ErrTypeMismatch, i)
		}
		columns[int(i)] = TableColumn{Name: name, TypeName: "any"}
	}
	// Read the schema list by index rather than materializing []Value and
	// []string intermediates. Only the owned TableColumn staging is charged.
	return columns, schemaStagingBytes, nil
}
