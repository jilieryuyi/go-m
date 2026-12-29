package runtime

import (
	"errors"
	"testing"
)

type recordFromTableLifecycleIterator struct {
	rows       []Value
	index      int
	closeCalls int
	closeErr   error
}

func (it *recordFromTableLifecycleIterator) Next(ctx *EvaluationContext) (Value, bool, error) {
	if it.index >= len(it.rows) {
		return Value{}, false, nil
	}
	row := it.rows[it.index]
	it.index++
	return row, true, nil
}

func (it *recordFromTableLifecycleIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *recordFromTableLifecycleIterator) tableIteratorCleanupPending() bool { return false }

func TestRecordFromTableFailureRollsBackAllOutputReservations(t *testing.T) {
	first := mustRecord(t,
		RecordField{Name: "Name", Value: TextValue("first")},
		RecordField{Name: "Value", Value: NumberFromInt64(1)},
	)
	duplicate := mustRecord(t,
		RecordField{Name: "Name", Value: TextValue("first")},
		RecordField{Name: "Value", Value: NumberFromInt64(2)},
	)
	closeErr := errors.New("record source close failed")
	var source *recordFromTableLifecycleIterator
	table, err := NewLazyTable(
		[]TableColumn{{Name: "Name", TypeName: "text"}, {Name: "Value", TypeName: "any"}},
		func() (TableRowIterator, error) {
			source = &recordFromTableLifecycleIterator{
				rows: []Value{first, duplicate},
				closeErr: closeErr,
			}
			return source, nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	ctx := NewEvaluationContext()
	// Build each source record's field lookup index before measuring the
	// conversion transaction. These indexes belong to the input rows, not to
	// the output Record, and remain charged independently of output rollback.
	for _, row := range []Value{first, duplicate} {
		if _, found, fieldErr := row.FieldWithContext("Name", ctx); fieldErr != nil || !found {
			t.Fatalf("prepare source row Name lookup: found=%v err=%v", found, fieldErr)
		}
	}
	inputBytes := ctx.BytesConsumed()
	_, err = recordFromTable([]Value{TableValue(table)}, ctx)
	if err == nil || !errors.Is(err, closeErr) {
		t.Fatalf("Record.FromTable error = %v, want duplicate-name and close errors", err)
	}
	if source == nil {
		t.Fatal("source iterator was not opened")
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls = %d, want exactly one", source.closeCalls)
	}
	if got := ctx.BytesConsumed(); got != inputBytes {
		t.Fatalf("failed conversion retained %d bytes, want input-owned baseline %d after output rollback", got, inputBytes)
	}
}

func TestRecordFromTableMissingValueRollsBackMaterializedReservation(t *testing.T) {
	valid := mustRecord(t,
		RecordField{Name: "Name", Value: TextValue("valid")},
		RecordField{Name: "Value", Value: NumberFromInt64(1)},
	)
	missingValue := mustRecord(t,
		RecordField{Name: "Name", Value: TextValue("broken")},
	)
	table, err := NewLazyTable(
		[]TableColumn{{Name: "Name", TypeName: "text"}, {Name: "Value", TypeName: "any"}},
		func() (TableRowIterator, error) {
			return &sliceTableIterator{rows: []Value{valid, missingValue}}, nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	ctx := NewEvaluationContext()
	// Normalize the source Records before measuring output rollback. Their
	// field views/indexes are input-owned allocations and survive a failed
	// table conversion.
	for _, row := range []Value{valid, missingValue} {
		if _, fieldErr := row.FieldsWithContext(ctx); fieldErr != nil {
			t.Fatalf("prepare source row fields: %v", fieldErr)
		}
	}
	inputBytes := ctx.BytesConsumed()
	_, err = recordFromTable([]Value{TableValue(table)}, ctx)
	if err == nil {
		t.Fatal("Record.FromTable succeeded with a row missing Value")
	}
	if got := ctx.BytesConsumed(); got != inputBytes {
		t.Fatalf("failed materialized conversion retained %d bytes, want input-owned baseline %d after output rollback", got, inputBytes)
	}
}

func TestRecordFromTableSuccessfulConversionRetainsOutputReservation(t *testing.T) {
	row := mustRecord(t,
		RecordField{Name: "answer", Value: NumberFromInt64(42)},
	)
	tableValue, err := recordToTable([]Value{row}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}

	ctx := NewEvaluationContext()
	result, err := recordFromTable([]Value{tableValue}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := result.String(), row.String(); got != want {
		t.Fatalf("Record.FromTable = %s, want %s", got, want)
	}
	if got := ctx.BytesConsumed(); got <= 0 {
		t.Fatalf("successful conversion retained %d bytes, want positive output charge", got)
	}
}


func TestRecordTableIteratorReleasesSourceRecordOnCloseAndEOF(t *testing.T) {
	record := mustRecord(t, RecordField{Name: "payload", Value: ListValue(TextValue("retained"))})

	closed := &recordTableIterator{record: record}
	if err := closed.Close(); err != nil {
		t.Fatal(err)
	}
	if closed.record.IsValid() {
		t.Fatal("explicit Close retained the source record")
	}
	if _, more, err := closed.Next(NewEvaluationContext()); err != nil || more {
		t.Fatalf("Next after Close: more=%v err=%v, want clean EOF", more, err)
	}

	eof := &recordTableIterator{record: record, index: 1}
	if _, more, err := eof.Next(NewEvaluationContext()); err != nil || more {
		t.Fatalf("Next at EOF: more=%v err=%v, want clean EOF", more, err)
	}
	if eof.record.IsValid() {
		t.Fatal("EOF retained the source record")
	}
	if _, more, err := eof.Next(NewEvaluationContext()); err != nil || more {
		t.Fatalf("repeated Next after EOF: more=%v err=%v, want clean EOF", more, err)
	}
}


// Record.FromTable's required-fields adapter owns the Close diagnostic
// returned by closeTableIteratorOnceAttempt. Diagnostic traversal must expose
// that completed history to an outer validating iterator.
func TestRecordFromTableRequiredFieldsIteratorExposesCompletedCloseDiagnostic(t *testing.T) {
	closeErr := errors.New("required-fields source close failed")
	source := &recordFromTableLifecycleIterator{closeErr: closeErr}
	iterator := &recordFromTableRequiredFieldsIterator{inner: source}

	if err := iterator.Close(); err != nil {
		t.Fatalf("Close returned %v, want completed diagnostic to remain separately observable", err)
	}
	if !errors.Is(tableIteratorCompletedCloseDiagnostic(iterator), closeErr) {
		t.Fatalf("completed close diagnostic = %v, want source error", tableIteratorCompletedCloseDiagnostic(iterator))
	}
}
