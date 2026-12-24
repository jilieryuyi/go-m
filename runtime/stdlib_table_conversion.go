package runtime

import (
	"errors"
	"fmt"
	"strings"
)

// tableToListTextSizes estimates the transient parts buffer and retained
// joined string before combineTextValues allocates either one.
func tableToListTextSizes(values []Value, delimiter string, quoteStyle int64) (scratchBytes, outputBytes int64, err error) {
	const fixedScratch int64 = 0
	const stringHeaderBytes int64 = 16
	maxInt64 := int64(^uint64(0) >> 1)
	count := int64(len(values))
	if count > (maxInt64-fixedScratch)/stringHeaderBytes {
		return 0, 0, fmt.Errorf("Table.ToList text combiner scratch size overflow")
	}
	scratchBytes = fixedScratch + count*stringHeaderBytes
	for i, value := range values {
		text, ok := value.Text()
		if !ok {
			return 0, 0, fmt.Errorf("cannot convert row value at index %d to text: %w", i, ErrTypeMismatch)
		}
		length := int64(len(text))
		quotedLength := length
		if quoteStyle == 1 && (strings.Contains(text, delimiter) || strings.ContainsAny(text, "\"\r\n")) {
			quoteCount := int64(strings.Count(text, "\""))
			// combineTextValues first allocates the doubled-quote result with
			// ReplaceAll, then allocates the surrounding quoted string. Both
			// strings can be live at the concatenation peak, so account for both.
			if length > maxInt64-quoteCount {
				return 0, 0, fmt.Errorf("Table.ToList text combiner scratch size overflow")
			}
			escapedLength := length + quoteCount
			if escapedLength > maxInt64-2 {
				return 0, 0, fmt.Errorf("Table.ToList text combiner output size overflow")
			}
			quotedLength = escapedLength + 2
			// ReplaceAll returns the original string when there are no
			// embedded quotes, so only charge the escaped copy when it exists.
			if quoteCount > 0 {
				if scratchBytes > maxInt64-escapedLength {
					return 0, 0, fmt.Errorf("Table.ToList text combiner scratch size overflow")
				}
				scratchBytes += escapedLength
			}
			if scratchBytes > maxInt64-quotedLength {
				return 0, 0, fmt.Errorf("Table.ToList text combiner scratch size overflow")
			}
			scratchBytes += quotedLength
		}
		if outputBytes > maxInt64-quotedLength {
			return 0, 0, fmt.Errorf("Table.ToList text combiner output size overflow")
		}
		outputBytes += quotedLength
	}
	if count > 1 {
		separators := count - 1
		delimiterBytes := int64(len(delimiter))
		if delimiterBytes != 0 && separators > maxInt64/delimiterBytes {
			return 0, 0, fmt.Errorf("Table.ToList text combiner output size overflow")
		}
		separatorBytes := separators * delimiterBytes
		if outputBytes > maxInt64-separatorBytes {
			return 0, 0, fmt.Errorf("Table.ToList text combiner output size overflow")
		}
		outputBytes += separatorBytes
	}
	return scratchBytes, outputBytes, nil
}

func reserveTableConversionBytes(ctx *EvaluationContext, rows, columns int64, function string) error {
	if rows <= 0 || columns < 0 {
		return nil
	}
	if ctx == nil {
		ctx = NewEvaluationContext()
	}
	const rowOverhead int64 = 64
	const valueSize int64 = 24
	if columns > (int64(^uint64(0)>>1)-rowOverhead)/valueSize {
		return fmt.Errorf("%s output size overflow", function)
	}
	perRow := rowOverhead + columns*valueSize
	if rows > int64(^uint64(0)>>1)/perRow {
		return fmt.Errorf("%s output size overflow", function)
	}
	if err := ctx.consumeBytes(rows * perRow); err != nil {
		return fmt.Errorf("%s output allocation: %w", function, err)
	}
	return nil
}

func reserveTableFromListSplitScratch(reservation *retainedByteReservation, text string) (int64, error) {
	const fixedBytes int64 = 64
	const perPartBytes int64 = 40 // string-slice header plus Value slot
	partCount := int64(strings.Count(text, ",") + 1)
	textBytes := int64(len(text))
	maxInt64 := int64(^uint64(0) >> 1)
	if partCount > (maxInt64-fixedBytes)/perPartBytes {
		return 0, fmt.Errorf("Table.FromList splitter scratch size overflow")
	}
	scratchBytes := fixedBytes + partCount*perPartBytes
	if textBytes > maxInt64-scratchBytes {
		return 0, fmt.Errorf("Table.FromList splitter retained text size overflow")
	}
	if err := reservation.Reserve(scratchBytes + textBytes); err != nil {
		return 0, err
	}
	return scratchBytes, nil
}

func tableFromList(args []Value, ctx *EvaluationContext) (result Value, resultErr error) {
	if len(args) == 0 || args[0].Kind() != KindList {
		return Value{}, fmt.Errorf("Table.FromList list: %w", ErrTypeMismatch)
	}
	if ctx == nil {
		ctx = NewEvaluationContext()
	}
	// Empty known-length inputs never enter the item loop, so check host
	// cancellation before inspecting or constructing any output.
	if err := ctx.HostContext().Err(); err != nil {
		return Value{}, fmt.Errorf("Table.FromList: %w", err)
	}
	var splitter Value
	if len(args) > 1 && args[1].Kind() != KindNull {
		if args[1].Kind() != KindFunction {
			return Value{}, fmt.Errorf("Table.FromList splitter: %w", ErrTypeMismatch)
		}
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
			for i := range columnNames {
				columnNames[i] = fmt.Sprintf("Column%d", i+1)
			}
		} else if args[2].Kind() == KindList {
			var err error
			columnNames, err = textList(args[2], ctx)
			if err != nil {
				return Value{}, fmt.Errorf("Table.FromList columns: %w", err)
			}
			if len(columnNames) == 0 {
				return Value{}, fmt.Errorf("Table.FromList columns must not be empty")
			}
			columnCount = len(columnNames)
		} else {
			return Value{}, fmt.Errorf("Table.FromList columns must be a positive integer or list of names")
		}
	}
	defaultValue := NullValue()
	if len(args) > 3 {
		defaultValue = args[3]
	}
	extraMode := int64(1) // ExtraValues.Error
	if len(args) > 4 && args[4].Kind() != KindNull {
		n, ok := args[4].Number()
		if !ok || !n.IsInt() || !n.Num().IsInt64() {
			return Value{}, fmt.Errorf("Table.FromList extraValues must be an ExtraValues value")
		}
		extraMode = n.Num().Int64()
	}
	if extraMode < 0 || extraMode > 2 {
		return Value{}, fmt.Errorf("Table.FromList extraValues must be ExtraValues.List, Error or Ignore")
	}

	source := args[0]
	itemCount, sourceKnown := source.ListLength()
	var sourceIterator *ListIterator
	if !sourceKnown {
		// Dynamic sources must be consumed incrementally. Discovering their
		// length first would force and cache the entire generator before the
		// table constructor can enforce its row budget.
		var err error
		sourceIterator, err = NewListIterator(source, ctx)
		if err != nil {
			return Value{}, fmt.Errorf("Table.FromList source: %w", err)
		}
		defer sourceIterator.Close()
	}
	if itemCount > int64(int(^uint(0)>>1)) {
		return Value{}, ErrListTooLarge
	}
	// The source length is known before construction. Reserve the exact
	// result-row backing array up front and allocate that exact capacity;
	// appending into a zero-capacity slice would geometrically over-allocate
	// while the former per-row charge covered only logical slots.
	const resultRowSlotBytes int64 = 24
	maxInt64 := int64(^uint64(0) >> 1)
	if itemCount > maxInt64/resultRowSlotBytes {
		return Value{}, fmt.Errorf("Table.FromList result capacity size overflow")
	}
	// All output-owned charges are transactional: if any later row, splitter,
	// or table materialization fails, no partial constructor result is published.
	outputReservation := newRetainedByteReservation(ctx)
	if err := outputReservation.Reserve(itemCount * resultRowSlotBytes); err != nil {
		return Value{}, releaseReservationError(outputReservation, "Table.FromList failed reservation cleanup", fmt.Errorf("Table.FromList result capacity: %w", err))
	}
	rows := make([]Value, 0, int(itemCount))
	published := false
	defer func() {
		if !published {
			releaseReservationAndJoin(outputReservation, "Table.FromList output reservation release", &resultErr)
			if resultErr != nil {
				result = Value{}
			}
		}
	}()
	var activeSplitScratchBytes int64
	for index := int64(0); sourceKnown && index < itemCount || !sourceKnown; index++ {
		if ctx != nil {
			if err := ctx.HostContext().Err(); err != nil {
				return Value{}, fmt.Errorf("Table.FromList item %d: %w", index, err)
			}
		}
		var item Value
		var itemErr error
		if sourceKnown {
			if ctx != nil {
				if err := ctx.consumeRows(1); err != nil {
					return Value{}, fmt.Errorf("Table.FromList item %d: %w", index, err)
				}
			}
			item, itemErr = source.ListItem(ctx, index)
		} else {
			var ok bool
			item, ok, itemErr = sourceIterator.NextWithContext(ctx)
			if itemErr == nil && !ok {
				break
			}
		}
		if itemErr != nil {
			return Value{}, fmt.Errorf("Table.FromList item %d: %w", index, itemErr)
		}
		var split Value
		if splitter.Kind() == KindFunction {
			split, itemErr = invokeHostFunctionWithBudgetedArg(splitter, item, ctx, "Table.SplitColumn splitter")
			if itemErr != nil {
				return Value{}, fmt.Errorf("Table.FromList splitter item %d: %w", index, itemErr)
			}
		} else if text, ok := item.Text(); ok {
			// The default CSV splitter retains a string slice and materializes
			// one Value per part. A comma-count upper bound is safe even when
			// quoted commas are present, and lets us reserve before either
			// temporary allocation is created.
			var reserveErr error
			activeSplitScratchBytes, reserveErr = reserveTableFromListSplitScratch(outputReservation, text)
			if reserveErr != nil {
				return Value{}, fmt.Errorf("Table.FromList default splitter item %d: %w", index, reserveErr)
			}
			parts, splitErr := splitDelimitedCSV(text, ",")
			if splitErr != nil {
				return Value{}, fmt.Errorf("Table.FromList default splitter item %d: %w", index, splitErr)
			}
			values := make([]Value, len(parts))
			for i, part := range parts {
				values[i] = TextValue(part)
			}
			// The slice is newly owned here; constructing the Value directly
			// avoids ListValue's defensive copy of the complete split result.
			split = listValueOwned(values)
		} else {
			split = listValueOwned([]Value{item})
		}
		if split.Kind() != KindList {
			return Value{}, fmt.Errorf("Table.FromList splitter item %d must return a list: %w", index, ErrTypeMismatch)
		}
		splitLength, splitKnown := split.ListLength()
		if !splitKnown {
			splitLength, itemErr = split.ListLengthWithContext(ctx)
			if itemErr != nil {
				return Value{}, fmt.Errorf("Table.FromList splitter item %d: %w", index, itemErr)
			}
		}
		if splitLength > int64(int(^uint(0)>>1)) {
			return Value{}, ErrListTooLarge
		}
		if splitKnown && ctx != nil {
			// Match ListWithContext's row accounting even when ExtraValues.Ignore
			// discards trailing split values.
			if err := ctx.consumeRows(splitLength); err != nil {
				return Value{}, fmt.Errorf("Table.FromList splitter item %d: %w", index, err)
			}
		}
		if columnCount == 0 {
			columnCount = int(splitLength)
			if columnCount == 0 {
				return Value{}, fmt.Errorf("Table.FromList splitter item %d returned no columns", index)
			}
			columnNames = make([]string, columnCount)
			for i := range columnNames {
				columnNames[i] = fmt.Sprintf("Column%d", i+1)
			}
		}
		if splitLength > int64(columnCount) {
			switch extraMode {
			case 1:
				return Value{}, fmt.Errorf("Table.FromList splitter item %d returned %d values for %d columns", index, splitLength, columnCount)
			case 2:
				// Ignore values beyond the declared column count.
			case 0:
				// The final output field contains a list of all remaining values.
			}
		}
		if err := reserveTableConversionBytesWithReservation(outputReservation, 1, int64(columnCount), "Table.FromList"); err != nil {
			return Value{}, fmt.Errorf("item %d: %w", index, err)
		}
		fields := make([]RecordField, columnCount)
		for columnIndex := 0; columnIndex < columnCount; columnIndex++ {
			value := defaultValue
			if int64(columnIndex) < splitLength {
				if extraMode == 0 && columnIndex == columnCount-1 && splitLength > int64(columnCount) {
					// ExtraValues.List retains every overflow item in a nested
					// output list. Account for that storage before allocating it,
					// and build the Value directly to avoid ListValue's defensive
					// second slice copy.
					remainingCount := splitLength - int64(columnIndex)
					if err := reserveTableConversionBytesWithReservation(outputReservation, 1, remainingCount, "Table.FromList ExtraValues.List"); err != nil {
						return Value{}, fmt.Errorf("item %d: %w", index, err)
					}
					remaining := make([]Value, int(remainingCount))
					for offset := int64(0); offset < remainingCount; offset++ {
						if ctx != nil {
							if err := ctx.HostContext().Err(); err != nil {
								return Value{}, fmt.Errorf("Table.FromList splitter item %d value %d: %w", index, int64(columnIndex)+offset, err)
							}
						}
						part, partErr := split.ListItem(ctx, int64(columnIndex)+offset)
						if partErr != nil {
							return Value{}, fmt.Errorf("Table.FromList splitter item %d value %d: %w", index, int64(columnIndex)+offset, partErr)
						}
						remaining[offset] = part
					}
					value = listValueOwned(remaining)
				} else {
					value, itemErr = split.ListItem(ctx, int64(columnIndex))
					if itemErr != nil {
						return Value{}, fmt.Errorf("Table.FromList splitter item %d value %d: %w", index, columnIndex, itemErr)
					}
				}
			}
			fields[columnIndex] = RecordField{Name: columnNames[columnIndex], Value: value}
		}
		row, rowErr := RecordValue(fields...)
		if rowErr != nil {
			return Value{}, fmt.Errorf("Table.FromList item %d: %w", index, rowErr)
		}
		if len(rows) == cap(rows) {
			oldCapacity := cap(rows)
			newCapacity := 1
			if oldCapacity > 0 {
				if oldCapacity > int(^uint(0)>>1)/2 {
					return Value{}, fmt.Errorf("Table.FromList result capacity overflow")
				}
				newCapacity = oldCapacity * 2
			}
			additionalSlots := int64(newCapacity - oldCapacity)
			if additionalSlots > maxInt64/resultRowSlotBytes {
				return Value{}, fmt.Errorf("Table.FromList result capacity size overflow")
			}
			if err := outputReservation.Reserve(additionalSlots * resultRowSlotBytes); err != nil {
				return Value{}, fmt.Errorf("Table.FromList result capacity: %w", err)
			}
			grown := make([]Value, len(rows), newCapacity)
			copy(grown, rows)
			rows = grown
		}
		rows = append(rows, row)
		if activeSplitScratchBytes > 0 {
			// Split staging arrays are row-local; keep only the source text
			// bytes in the transaction because the output row retains them.
			if err := outputReservation.ReleaseBytes(activeSplitScratchBytes); err != nil {
				return Value{}, fmt.Errorf("Table.FromList item %d splitter scratch release: %w", index, err)
			}
			activeSplitScratchBytes = 0
		}
	}
	if columnCount == 0 {
		columnCount = 1
		columnNames = []string{"Column1"}
	}
	columns := make([]TableColumn, columnCount)
	for i, name := range columnNames {
		columns[i] = TableColumn{Name: name, TypeName: "any"}
	}
	table, err := newTableFromNormalizedRowsWithContext(columns, rows, ctx)
	if err != nil {
		return Value{}, fmt.Errorf("Table.FromList: %w", err)
	}
	outputReservation.Detach()
	published = true
	return TableValue(table), nil
}

func tableToList(args []Value, ctx *EvaluationContext) (result Value, resultErr error) {
	if len(args) == 0 || args[0].Kind() != KindTable {
		return Value{}, fmt.Errorf("Table.ToList table: %w", ErrTypeMismatch)
	}
	if ctx == nil {
		ctx = NewEvaluationContext()
	}
	table, _ := args[0].Table()
	if err := ctx.HostContext().Err(); err != nil {
		return Value{}, err
	}
	// Table.Columns deep-copies the schema, including nested semantic type
	// graphs. Admit that temporary snapshot before opening the source iterator.
	staging := newRetainedByteReservation(ctx)
	defer func() {
		releaseReservationAndInvalidate(staging, "Table.ToList schema snapshot release", &resultErr, func() {
			result = Value{}
		})
	}()
	// Match the validating iterator's temporary schema lookup index as well
	// as the detached deep schema clone. Both allocations happen before the
	// source iterator is opened.
	if err := staging.ReserveSchema(int64(len(table.columns)), "Table.ToList schema lookup"); err != nil {
		return Value{}, err
	}
	if err := reserveTableColumnsSchema(staging, table.columns, "Table.ToList input schema snapshot"); err != nil {
		return Value{}, err
	}
	columns := table.Columns()
	if err := ctx.HostContext().Err(); err != nil {
		return Value{}, err
	}
	var combiner Value
	if len(args) > 1 && args[1].Kind() != KindNull {
		if args[1].Kind() != KindFunction {
			return Value{}, fmt.Errorf("Table.ToList combiner: %w", ErrTypeMismatch)
		}
		combiner = args[1]
	}
	if err := ctx.HostContext().Err(); err != nil {
		return Value{}, err
	}
	var reservation *retainedByteReservation
	defer func() {
		if resultErr != nil {
			if reservation != nil {
				releaseReservationAndJoin(reservation, "Table.ToList output reservation release", &resultErr)
			}
			result = Value{}
		} else if reservation != nil {
			reservation.Detach()
		}
	}()
	if err := ctx.HostContext().Err(); err != nil {
		return Value{}, err
	}
	reservation = newRetainedByteReservation(ctx)
	// Plain materialized tables expose their exact row count. Reserve the
	// result-list backing array before iteration and avoid geometric growth;
	// lazy/operator-backed tables keep the incremental capacity path below.
	materialized := table.iteratorFactory == nil &&
		table.distinctSource == nil && table.filterSource == nil &&
		table.projectionSource == nil && table.renameSource == nil && table.windowSource == nil
	outCapacity := 0
	const outputSlotBytes int64 = 24
	if materialized {
		outCapacity = len(table.rows)
		if int64(outCapacity) > int64(^uint64(0)>>1)/outputSlotBytes {
			return Value{}, fmt.Errorf("Table.ToList output capacity size overflow")
		}
		if err := reservation.Reserve(int64(outCapacity) * outputSlotBytes); err != nil {
			return Value{}, fmt.Errorf("Table.ToList output capacity: %w", err)
		}
	}
	iterator, err := table.Iterate()
	if err != nil {
		return Value{}, err
	}
	defer func() {
		if closeErr := iterator.Close(); closeErr != nil {
			closeErr = fmt.Errorf("Table.ToList iterator close: %w", closeErr)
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
	out := make([]Value, 0, outCapacity)
	for rowIndex := 0; ; rowIndex++ {
		if ctx != nil {
			if err := ctx.HostContext().Err(); err != nil {
				return Value{}, err
			}
		}
		// The default combiner consumes each normalized source row only
		// while extracting its column values. Keep the iterator's row charge
		// owned until extraction completes, then release it instead of
		// detaching a temporary normalized row into the caller's context.
		row, ok, nextErr := invokeTableIteratorNextOwned(iterator, ctx)
		if nextErr != nil {
			return Value{}, nextErr
		}
		if !ok {
			break
		}
		var rowScratchReservation *retainedByteReservation
		if combiner.Kind() == KindFunction {
			// A callback may retain its argument, so account for this row's
			// values as part of the published evaluation result.
			if err := reserveTableConversionBytesWithReservation(reservation, 1, int64(len(columns)), "Table.ToList"); err != nil {
				return Value{}, fmt.Errorf("row %d: %w", rowIndex, err)
			}
		} else {
			// The default text combiner consumes this Value slice only for
			// the duration of the current row.
			rowScratchReservation = newRetainedByteReservation(ctx)
			if err := reserveTableConversionBytesWithReservation(rowScratchReservation, 1, int64(len(columns)), "Table.ToList values scratch"); err != nil {
				return Value{}, releaseReservationError(rowScratchReservation, "Table.ToList values scratch release", fmt.Errorf("Table.ToList row %d values scratch: %w", rowIndex, err))
			}
		}
		// Resolve only schema-selected fields. Building FieldsWithContext plus
		// a name map duplicated the row's field storage and allocated an
		// unbudgeted hash table for every converted row.
		values := make([]Value, len(columns))
		for i, column := range columns {
			value, exists, fieldErr := row.FieldWithContext(column.Name, ctx)
			if fieldErr != nil {
				return Value{}, releaseReservationError(rowScratchReservation, "Table.ToList values scratch release", fmt.Errorf("Table.ToList row %d column %q: %w", rowIndex, column.Name, fieldErr))
			}
			if !exists {
				if column.Optional {
					value = NullValue()
				} else {
					return Value{}, releaseReservationError(rowScratchReservation, "Table.ToList values scratch release", fmt.Errorf("Table.ToList row %d missing column %q", rowIndex, column.Name))
				}
			}
			values[i] = value
		}
		var output Value
		if combiner.Kind() == KindFunction {
			// values is newly allocated for this row and is not mutated after
			// invocation. Transfer ownership directly instead of making the
			// defensive second copy performed by ListValue.
			rowValues := listValueOwned(values)
			value, callErr := invokeHostFunctionWithBudgetedArg(combiner, rowValues, ctx, "Table.CombineColumns combiner")
			if callErr != nil {
				return Value{}, fmt.Errorf("Table.ToList combiner row %d: %w", rowIndex, callErr)
			}
			output = value
		} else {
			// The parts slice and quoted intermediate strings are temporary;
			// the joined string is retained in the result list. Keep their
			// budget ownership separate.
			scratchBytes, outputBytes, sizeErr := tableToListTextSizes(values, ",", 1)
			if sizeErr != nil {
				return Value{}, releaseReservationError(rowScratchReservation, "Table.ToList values scratch release", fmt.Errorf("Table.ToList default combiner row %d: %w", rowIndex, sizeErr))
			}
			if err := reservation.Reserve(outputBytes); err != nil {
				return Value{}, releaseReservationError(rowScratchReservation, "Table.ToList values scratch release", fmt.Errorf("Table.ToList default combiner row %d output: %w", rowIndex, err))
			}
			if err := rowScratchReservation.Reserve(scratchBytes); err != nil {
				return Value{}, releaseReservationError(rowScratchReservation, "Table.ToList values scratch release", fmt.Errorf("Table.ToList default combiner row %d scratch: %w", rowIndex, err))
			}
			combined, combineErr := combineTextValues(values, ",", 1)
			if releaseErr := releaseReservationError(rowScratchReservation, "Table.ToList values scratch release", nil); releaseErr != nil {
				return Value{}, fmt.Errorf("Table.ToList row %d: %w", rowIndex, releaseErr)
			}
			if combineErr != nil {
				return Value{}, fmt.Errorf("Table.ToList default combiner row %d: %w", rowIndex, combineErr)
			}
			output = TextValue(combined)
		}
		// Keep the normalized source row owned through combiner execution:
		// extracted Values may still reference nested normalized allocations.
		// Once the callback/text conversion has consumed them, release the
		// temporary input row before publishing the output item.
		if err := releaseOwnedTableIteratorRow(iterator); err != nil {
			return Value{}, fmt.Errorf("Table.ToList row %d normalized input release: %w", rowIndex, err)
		}
		// Account for the retained result-list backing capacity, not only
		// the next logical slot. Explicit growth makes the budget match the
		// storage retained by Go's geometrically expanded slice.
		if !materialized && len(out) == outCapacity {
			newCapacity := 1
			if outCapacity > 0 {
				if outCapacity > int(^uint(0)>>1)/2 {
					return Value{}, fmt.Errorf("Table.ToList row %d output capacity overflow", rowIndex)
				}
				newCapacity = outCapacity * 2
			}
			if int64(newCapacity) > int64(^uint64(0)>>1)/outputSlotBytes {
				return Value{}, fmt.Errorf("Table.ToList row %d output capacity size overflow", rowIndex)
			}
			newBytes := int64(newCapacity) * outputSlotBytes
			if err := reservation.Reserve(newBytes); err != nil {
				return Value{}, fmt.Errorf("Table.ToList row %d output capacity: %w", rowIndex, err)
			}
			grown := make([]Value, len(out), newCapacity)
			copy(grown, out)
			out = grown
			oldBytes := int64(outCapacity) * outputSlotBytes
			if oldBytes > 0 {
				if err := reservation.ReleaseBytes(oldBytes); err != nil {
					return Value{}, fmt.Errorf("Table.ToList row %d release prior capacity: %w", rowIndex, err)
				}
			}
			outCapacity = newCapacity
		}
		out = append(out, output)
	}
	// out is a newly owned slice; transfer it without ListValue's extra copy.
	return listValueOwned(out), nil
}

func combinerTextByDelimiter(args []Value, _ *EvaluationContext) (Value, error) {
	if len(args) < 1 {
		return Value{}, fmt.Errorf("Combiner.CombineTextByDelimiter requires delimiter")
	}
	delimiter, ok := args[0].Text()
	if !ok {
		return Value{}, fmt.Errorf("Combiner.CombineTextByDelimiter delimiter: %w", ErrTypeMismatch)
	}
	quoteStyle := int64(1)
	if len(args) > 1 && args[1].Kind() != KindNull {
		n, valid := args[1].Number()
		if !valid || !n.IsInt() || !n.Num().IsInt64() {
			return Value{}, fmt.Errorf("Combiner quoteStyle must be QuoteStyle.Csv or QuoteStyle.None")
		}
		quoteStyle = n.Num().Int64()
	}
	if quoteStyle != 0 && quoteStyle != 1 {
		return Value{}, fmt.Errorf("Combiner quoteStyle must be QuoteStyle.Csv or QuoteStyle.None")
	}
	return FunctionValue(stdlibFunction("Combiner.CombineTextByDelimiter.result", []string{"values"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
		if len(a) < 1 {
			return Value{}, fmt.Errorf("Combiner.CombineTextByDelimiter result requires values")
		}
		values, err := a[0].ListWithContext(ctx)
		if err != nil {
			return Value{}, err
		}
		combined, err := combineTextValues(values, delimiter, quoteStyle)
		if err != nil {
			return Value{}, err
		}
		return TextValue(combined), nil
	})), nil
}

func combineTextValues(values []Value, delimiter string, quoteStyle int64) (string, error) {
	parts := make([]string, len(values))
	for i, value := range values {
		text, ok := value.Text()
		if !ok {
			return "", fmt.Errorf("cannot convert row value at index %d to text: %w", i, ErrTypeMismatch)
		}
		if quoteStyle == 1 && (strings.Contains(text, delimiter) || strings.ContainsAny(text, "\"\r\n")) {
			text = "\"" + strings.ReplaceAll(text, "\"", "\"\"") + "\""
		}
		parts[i] = text
	}
	return strings.Join(parts, delimiter), nil
}
