package runtime

import (
	"fmt"
	"strings"
	"testing"
)

// P10-823: exercise reservation ownership through the real
// Table -> nested Table -> List adapter chain. Each Next call uses a fresh
// EvaluationContext, so retained cursor charges must follow the active
// consumer while emitted rows remain charged to the context that received them.
func assertNestedListExpandTableStageReadable(t *testing.T, table *Table) Value {
	t.Helper()
	iterator, err := table.Iterate()
	if err != nil {
		t.Fatalf("ExpandTable stage Iterate: %v", err)
	}
	row, ok, nextErr := iterator.Next(NewEvaluationContext())
	// Capture the concrete expansion state before Close mutates ownership fields.
	// This is diagnostic-only: it helps distinguish an outer-row, nested-row,
	// and output-row validation failure without advancing either cursor again.
	cursorState := fmt.Sprintf("cursor=%T", iterator)
	if validation, valid := iterator.(*validatingTableIterator); valid {
		cursorState += fmt.Sprintf(
			" inner=%T childNextType=%q childNextErr=%v terminalErr=%v pendingChildErr=%v",
			validation.inner, validation.lastInnerNextType, validation.lastInnerNextErr,
			validation.terminalErr, validation.pendingChildErr,
		)
		if expand, expanded := validation.inner.(*expandTableColumnIterator); expanded {
			cursorState += fmt.Sprintf(
				" expand{column=%q fields=%v outputNames=%v hasSource=%v hasNested=%v pendingOuterKind=%d pendingOuter=%s sourceOwner=%t outerOwner=%t nestedOwner=%t nested=%T outer=%T}",
				expand.column, expand.fields, expand.outputNames,
				expand.hasPendingSourceRow, expand.hasPendingNestedRow,
				expand.pendingOuter.Kind(), expand.pendingOuter.String(),
				expand.pendingSourceOwner != nil, expand.pendingOuterOwner != nil, expand.pendingNestedOwner != nil,
				expand.nested, expand.outer,
			)
		}
	}
	closeErr := invokeTableIteratorClose(iterator)
	if nextErr != nil || !ok {
		t.Fatalf("ExpandTable stage Next=(row=%v, hasRow=%v, err=%v), Close=%v; schema=%+v; %s; want one row", row, ok, nextErr, closeErr, table.Columns(), cursorState)
	}
	if closeErr != nil {
		t.Fatalf("ExpandTable stage Close: %v; schema=%+v; row=%s", closeErr, table.Columns(), row.String())
	}
	t.Logf("ExpandTable stage schema=%+v row=%s", table.Columns(), row.String())
	return row
}

func TestNestedTableListReservationsFollowContextsAndReleaseOnClose(t *testing.T) {
	generator := &listGeneratorData{}
	generatorCalls := 0
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		generatorCalls++
		switch index {
		case 0:
			return NumberFromInt64(11), true, nil
		case 1:
			return NumberFromInt64(22), true, nil
		default:
			return Value{}, false, nil
		}
	}

	nested, err := NewLazyTable(
		[]TableColumn{{Name: "items"}, {Name: "extra"}},
		func() (TableRowIterator, error) {
			// Deliberately return fields out of schema order so the validating
			// iterator must allocate and retain an owned normalized row token.
			return &sliceTableIterator{rows: []Value{mustRecord(t,
				RecordField{Name: "extra", Value: NumberFromInt64(99)},
				RecordField{Name: "items", Value: Value{kind: KindList, listGenerator: generator}},
			)}}, nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	outer, err := NewLazyTable(
		[]TableColumn{{Name: "id"}, {Name: "child"}},
		func() (TableRowIterator, error) {
			return &sliceTableIterator{rows: []Value{mustRecord(t,
				// Reverse the schema order to force an owned normalized row.
				RecordField{Name: "child", Value: TableValue(nested)},
				RecordField{Name: "id", Value: NumberFromInt64(1)},
			)}}, nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	expandedTableValue, err := tableExpandTableColumn([]Value{
		TableValue(outer), TextValue("child"), ListValue(TextValue("items")),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	expandedTable, ok := expandedTableValue.Table()
	if !ok {
		t.Fatal("Table.ExpandTableColumn did not return a table")
	}
	expandTableProbeRow := assertNestedListExpandTableStageReadable(t, expandedTable)
	expandedListValue, err := tableExpandListColumn([]Value{
		TableValue(expandedTable), TextValue("items"),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	expandedList, ok := expandedListValue.Table()
	if !ok {
		t.Fatal("Table.ExpandListColumn did not return a table")
	}
	t.Logf("ExpandList output schema=%+v", expandedList.Columns())
	cursor, err := expandedList.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	firstContext := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	secondContext := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	eofContext := NewEvaluationContextWithLimits(nil, 100, 1<<20)

	outerValidation, ok := cursor.(*validatingTableIterator)
	if !ok {
		t.Fatalf("expanded-list cursor type=%T, want validatingTableIterator", cursor)
	}
	expandList, ok := outerValidation.inner.(*expandListColumnIterator)
	if !ok {
		t.Fatalf("expanded-list inner type=%T, want expandListColumnIterator", outerValidation.inner)
	}
	expandedTableValidation, ok := expandList.inner.(*validatingTableIterator)
	if !ok {
		t.Fatalf("expanded-table validator type=%T, want validatingTableIterator", expandList.inner)
	}
	expandTable, ok := expandedTableValidation.inner.(*expandTableColumnIterator)
	if !ok {
		t.Fatalf("ExpandTable inner type=%T, want expandTableColumnIterator", expandedTableValidation.inner)
	}
	nestedValidation, nestedOK := expandTable.nested.(*validatingTableIterator)
	outerSourceValidation, sourceOK := expandTable.outer.(*validatingTableIterator)
	reservationSummary := func() string {
		parts := make([]string, 0, 4)
		appendState := func(name string, validation *validatingTableIterator) {
			if validation == nil {
				return
			}
			var indexBytes, pendingBytes, publishedBytes int64
			indexOwner := "none"
			if validation.indexReservation != nil {
				indexBytes = validation.indexReservation.bytes
				switch validation.indexReservation.Context() {
				case firstContext:
					indexOwner = "first"
				case secondContext:
					indexOwner = "second"
				case eofContext:
					indexOwner = "eof"
				default:
					indexOwner = "other"
				}
			}
			if validation.pendingRowReservation != nil {
				pendingBytes = validation.pendingRowReservation.bytes
			}
			if validation.publishedRowReservation != nil {
				publishedBytes = validation.publishedRowReservation.bytes
			}
			parts = append(parts, fmt.Sprintf("%s(index=%d@%s,pending=%d,published=%d)", name, indexBytes, indexOwner, pendingBytes, publishedBytes))
		}
		appendState("expanded-list", outerValidation)
		appendState("expanded-table", expandedTableValidation)
		if nestedOK {
			appendState("nested-table", nestedValidation)
		}
		if sourceOK {
			appendState("outer-source", outerSourceValidation)
		}
		var listWorkingBytes, tableWorkingBytes int64
		if expandList.workingSet != nil && expandList.workingSet.reservation != nil {
			listWorkingBytes = expandList.workingSet.reservation.bytes
		}
		if expandTable.workingSet != nil && expandTable.workingSet.reservation != nil {
			tableWorkingBytes = expandTable.workingSet.reservation.bytes
		}
		listOwner, tableOwner := "none", "none"
		if expandList.workingSet != nil && expandList.workingSet.reservation != nil {
			switch expandList.workingSet.reservation.Context() {
			case firstContext:
				listOwner = "first"
			case secondContext:
				listOwner = "second"
			case eofContext:
				listOwner = "eof"
			default:
				listOwner = "other"
			}
		}
		if expandTable.workingSet != nil && expandTable.workingSet.reservation != nil {
			switch expandTable.workingSet.reservation.Context() {
			case firstContext:
				tableOwner = "first"
			case secondContext:
				tableOwner = "second"
			case eofContext:
				tableOwner = "eof"
			default:
				tableOwner = "other"
			}
		}
		parts = append(parts, fmt.Sprintf("ExpandListWorkingSet=%d@%s ExpandTableWorkingSet=%d@%s", listWorkingBytes, listOwner, tableWorkingBytes, tableOwner))
		return strings.Join(parts, " ")
	}
	logReservations := func(stage string) {
		for name, validation := range map[string]*validatingTableIterator{
			"expanded-list":  outerValidation,
			"expanded-table": expandedTableValidation,
		} {
			if validation == nil {
				continue
			}
			var indexBytes, pendingBytes, publishedBytes int64
			if validation.indexReservation != nil {
				indexBytes = validation.indexReservation.bytes
			}
			if validation.pendingRowReservation != nil {
				pendingBytes = validation.pendingRowReservation.bytes
			}
			if validation.publishedRowReservation != nil {
				publishedBytes = validation.publishedRowReservation.bytes
			}
			t.Logf("%s %s reservations: index=%d pending-row=%d published-row=%d", stage, name, indexBytes, pendingBytes, publishedBytes)
		}
		if nestedOK {
			var indexBytes int64
			if nestedValidation.indexReservation != nil {
				indexBytes = nestedValidation.indexReservation.bytes
			}
			t.Logf("%s nested-table index reservation=%d", stage, indexBytes)
		}
		if sourceOK {
			var indexBytes int64
			if outerSourceValidation.indexReservation != nil {
				indexBytes = outerSourceValidation.indexReservation.bytes
			}
			t.Logf("%s outer-source index reservation=%d", stage, indexBytes)
		}
	}
	for i, test := range []struct {
		ctx  *EvaluationContext
		want string
	}{
		{ctx: firstContext, want: "11"},
		{ctx: secondContext, want: "22"},
	} {
		row, hasRow, nextErr := cursor.Next(test.ctx)
		if nextErr != nil || !hasRow {
			t.Fatalf("Next #%d = (hasRow=%v, err=%v), want row; ExpandTable schema=%+v probe-row=%s; ExpandList schema=%+v; generator calls=%d",
				i+1, hasRow, nextErr, expandedTable.Columns(), expandTableProbeRow.String(), expandedList.Columns(), generatorCalls)
		}
		if !expandTable.publishedOutputRequiresReservation {
			t.Fatalf("ExpandTable output #%d did not preserve the owned child-row reservation marker", i+1)
		}
		logReservations(fmt.Sprintf("after Next #%d", i+1))
		t.Logf("after Next #%d context bytes=%d", i+1, test.ctx.BytesConsumed())
		item, found, fieldErr := row.FieldWithContext("items", test.ctx)
		t.Logf("after FieldWithContext #%d context bytes=%d", i+1, test.ctx.BytesConsumed())

		if fieldErr != nil || !found || item.String() != test.want {
			t.Fatalf("row #%d items=(%v, found=%v, err=%v), want %s", i+1, item, found, fieldErr, test.want)
		}
	}

	if _, hasRow, nextErr := cursor.Next(eofContext); nextErr != nil || hasRow {
		t.Fatalf("EOF = (hasRow=%v, err=%v), want clean EOF", hasRow, nextErr)
	}
	if generatorCalls != 3 {
		t.Fatalf("list generator calls=%d, want two items plus one EOF", generatorCalls)
	}

	// The two emitted records have escaped to their respective callers.
	// The validating table boundary accounts each published normalized row
	// with the shared conversion estimate: 64 bytes of row overhead plus
	// 24 bytes per field. Intermediate/nested cursor reservations are separate
	// and must be reclaimed.
	const emittedRowBytes int64 = 64 + 2*24
	if got := firstContext.BytesConsumed(); got != emittedRowBytes {
		t.Fatalf("first context bytes before Close=%d, want emitted row charge %d; reservations: %s", got, emittedRowBytes, reservationSummary())
	}
	if got := secondContext.BytesConsumed(); got != emittedRowBytes {
		t.Fatalf("second context bytes before Close=%d, want emitted row charge %d; reservations: %s", got, emittedRowBytes, reservationSummary())
	}
	if got := eofContext.BytesConsumed(); got != 0 {
		t.Fatalf("EOF context retained %d bytes, want 0", got)
	}

	t.Logf("after EOF contexts bytes: first=%d second=%d eof=%d", firstContext.BytesConsumed(), secondContext.BytesConsumed(), eofContext.BytesConsumed())
	if err := cursor.Close(); err != nil {
		t.Fatalf("Close after EOF: %v", err)
	}
	if err := cursor.Close(); err != nil {
		t.Fatalf("repeated Close: %v", err)
	}
	if got := firstContext.BytesConsumed(); got != emittedRowBytes {
		t.Fatalf("first context bytes after Close=%d, want caller-owned output charge %d", got, emittedRowBytes)
	}
	if got := secondContext.BytesConsumed(); got != emittedRowBytes {
		t.Fatalf("second context bytes after Close=%d, want caller-owned output charge %d", got, emittedRowBytes)
	}
	if got := eofContext.BytesConsumed(); got != 0 {
		t.Fatalf("EOF context bytes after Close=%d, want 0", got)
	}
}

func TestNestedTableListEarlyCloseReclaimsOnlyCursorReservations(t *testing.T) {
	generator := &listGeneratorData{}
	generatorCalls := 0
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		generatorCalls++
		if index == 0 {
			return NumberFromInt64(31), true, nil
		}
		return Value{}, false, nil
	}

	nested, err := NewLazyTable(
		[]TableColumn{{Name: "items"}, {Name: "extra"}},
		func() (TableRowIterator, error) {
			// Deliberately return fields out of schema order so the validating
			// iterator must allocate and retain an owned normalized row token.
			return &sliceTableIterator{rows: []Value{mustRecord(t,
				RecordField{Name: "extra", Value: NumberFromInt64(99)},
				RecordField{Name: "items", Value: Value{kind: KindList, listGenerator: generator}},
			)}}, nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	outer, err := NewLazyTable(
		[]TableColumn{{Name: "id"}, {Name: "child"}},
		func() (TableRowIterator, error) {
			return &sliceTableIterator{rows: []Value{mustRecord(t,
				// Reverse the schema order to force an owned normalized row.
				RecordField{Name: "child", Value: TableValue(nested)},
				RecordField{Name: "id", Value: NumberFromInt64(2)},
			)}}, nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	expandedTableValue, err := tableExpandTableColumn([]Value{
		TableValue(outer), TextValue("child"), ListValue(TextValue("items")),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	expandedTable, _ := expandedTableValue.Table()
	expandTableProbeRow := assertNestedListExpandTableStageReadable(t, expandedTable)
	expandedListValue, err := tableExpandListColumn([]Value{
		TableValue(expandedTable), TextValue("items"),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	expandedList, _ := expandedListValue.Table()
	t.Logf("ExpandList output schema=%+v", expandedList.Columns())
	cursor, err := expandedList.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	row, hasRow, err := cursor.Next(ctx)
	if err != nil || !hasRow {
		t.Fatalf("first Next = (hasRow=%v, err=%v), want row; ExpandTable schema=%+v probe-row=%s; ExpandList schema=%+v; generator calls=%d",
			hasRow, err, expandedTable.Columns(), expandTableProbeRow.String(), expandedList.Columns(), generatorCalls)
	}
	t.Logf("early Close test after Next context bytes=%d", ctx.BytesConsumed())
	item, found, err := row.FieldWithContext("items", ctx)
	t.Logf("early Close test after FieldWithContext context bytes=%d", ctx.BytesConsumed())
	if err != nil || !found || item.String() != "31" {
		t.Fatalf("first output item=(%v, found=%v, err=%v), want 31", item, found, err)
	}
	if generatorCalls != 1 {
		t.Fatalf("generator calls before early Close=%d, want 1 (do not prefetch the next item)", generatorCalls)
	}

	// Capture each validating wrapper that can own a 64-byte-per-column
	// schema lookup reservation (ReserveSchema's current accounting unit). The outer chain is deliberately nested:
	// expanded-list validator -> ExpandList -> expanded-table validator ->
	// ExpandTable -> nested/outer source validators.
	outerValidation, ok := cursor.(*validatingTableIterator)
	if !ok {
		t.Fatalf("expanded-list cursor type=%T, want validatingTableIterator", cursor)
	}
	expandList, ok := outerValidation.inner.(*expandListColumnIterator)
	if !ok {
		t.Fatalf("expanded-list inner type=%T, want expandListColumnIterator", outerValidation.inner)
	}
	expandedTableValidation, ok := expandList.inner.(*validatingTableIterator)
	if !ok {
		t.Fatalf("expanded-table validator type=%T, want validatingTableIterator", expandList.inner)
	}
	expandTable, ok := expandedTableValidation.inner.(*expandTableColumnIterator)
	if !ok {
		t.Fatalf("ExpandTable inner type=%T, want expandTableColumnIterator", expandedTableValidation.inner)
	}
	if !expandTable.publishedOutputRequiresReservation {
		t.Fatalf("ExpandTable did not mark detached output requiring reservation; nested=%d outer=%d tableValidatorPublished=%d",
			tableIteratorPublishedRowReservationBytes(expandTable.nested),
			tableIteratorPublishedRowReservationBytes(expandTable.outer),
			tableIteratorPublishedRowReservationBytes(expandedTableValidation))
	}
	if !expandList.publishedOutputRequiresReservation {
		t.Fatalf("ExpandList did not forward detached output reservation; tableValidatorPublished=%d listChildPublished=%d",
			tableIteratorPublishedRowReservationBytes(expandedTableValidation),
			tableIteratorPublishedRowReservationBytes(expandList.inner))
	}
	nestedValidation, nestedOK := expandTable.nested.(*validatingTableIterator)
	outerSourceValidation, sourceOK := expandTable.outer.(*validatingTableIterator)
	cursorOwnerSummary := func() string {
		validationState := func(validation *validatingTableIterator) string {
			if validation == nil {
				return "nil"
			}
			var indexBytes, pendingBytes, publishedBytes int64
			if validation.indexReservation != nil {
				indexBytes = validation.indexReservation.bytes
			}
			if validation.pendingRowReservation != nil {
				pendingBytes = validation.pendingRowReservation.bytes
			}
			if validation.publishedRowReservation != nil {
				publishedBytes = validation.publishedRowReservation.bytes
			}
			return fmt.Sprintf("index=%d pending=%d published=%d child=%T", indexBytes, pendingBytes, publishedBytes, validation.inner)
		}
		var listWorkingBytes, tableWorkingBytes int64
		if expandList.workingSet != nil && expandList.workingSet.reservation != nil {
			listWorkingBytes = expandList.workingSet.reservation.bytes
		}
		if expandTable.workingSet != nil && expandTable.workingSet.reservation != nil {
			tableWorkingBytes = expandTable.workingSet.reservation.bytes
		}
		generator.mu.Lock()
		cacheLen, cacheCap, pendingCache := len(generator.items), cap(generator.items), generator.hasPendingValue
		generator.mu.Unlock()
		return fmt.Sprintf("bytes=%d generatorCache=%d/%d pendingCache=%t list(items=%t,pendingOwner=%t,working=%d) table(nested=%t,outer=%t,sourceOwner=%t,outerOwner=%t,nestedOwner=%t,working=%d) validators[list:{%s},table:{%s},nested:{%s},source:{%s}]",
			ctx.BytesConsumed(), cacheLen, cacheCap, pendingCache,
			expandList.items != nil, expandList.pendingRowOwner != nil, listWorkingBytes,
			expandTable.nested != nil, expandTable.outer != nil, expandTable.pendingSourceOwner != nil, expandTable.pendingOuterOwner != nil, expandTable.pendingNestedOwner != nil, tableWorkingBytes,
			validationState(outerValidation), validationState(expandedTableValidation), validationState(nestedValidation), validationState(outerSourceValidation))
	}

	if err := cursor.Close(); err != nil {
		t.Fatalf("early Close: %v", err)
	}
	if err := cursor.Close(); err != nil {
		t.Fatalf("repeated Close: %v", err)
	}
	for name, validation := range map[string]*validatingTableIterator{
		"expanded-list":  outerValidation,
		"expanded-table": expandedTableValidation,
	} {
		if validation.indexReservation != nil {
			t.Errorf("%s validator retained schema index reservation after Close", name)
		}
		if validation.pendingRowReservation != nil {
			t.Errorf("%s validator retained pending row reservation (%d bytes) after Close", name, validation.pendingRowReservation.bytes)
		}
		if validation.publishedRowReservation != nil {
			t.Errorf("%s validator retained published row reservation (%d bytes) after Close", name, validation.publishedRowReservation.bytes)
		}
	}
	if nestedOK {
		if nestedValidation.indexReservation != nil {
			t.Errorf("nested-table validator retained schema index reservation after Close")
		}
		if nestedValidation.pendingRowReservation != nil {
			t.Errorf("nested-table validator retained pending row reservation (%d bytes) after Close", nestedValidation.pendingRowReservation.bytes)
		}
		if nestedValidation.publishedRowReservation != nil {
			t.Errorf("nested-table validator retained published row reservation (%d bytes) after Close", nestedValidation.publishedRowReservation.bytes)
		}
	}
	if sourceOK {
		if outerSourceValidation.indexReservation != nil {
			t.Errorf("outer-source validator retained schema index reservation after Close")
		}
		if outerSourceValidation.pendingRowReservation != nil {
			t.Errorf("outer-source validator retained pending row reservation (%d bytes) after Close", outerSourceValidation.pendingRowReservation.bytes)
		}
		if outerSourceValidation.publishedRowReservation != nil {
			t.Errorf("outer-source validator retained published row reservation (%d bytes) after Close", outerSourceValidation.publishedRowReservation.bytes)
		}
	}
	// A normalized two-column table row retains the table conversion estimate:
	// 64 bytes of row overhead plus 24 bytes per field.
	const emittedRowBytes int64 = 64 + 2*24
	if got := ctx.BytesConsumed(); got != emittedRowBytes {
		t.Fatalf("bytes after early Close=%d, want only caller-owned output charge %d; cursor owners: %s (nested validator present=%v source validator present=%v)",
			got, emittedRowBytes, cursorOwnerSummary(), nestedOK, sourceOK)
	}
	if generatorCalls != 1 {
		t.Fatalf("early Close advanced the generator: calls=%d, want 1", generatorCalls)
	}
}
