package runtime

import (
	"context"
	"errors"
	"fmt"
	stdruntime "runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestTableFromRecordsValueIsLazyAndRepeatable(t *testing.T) {
	generated := 0
	forced := 0
	first := lazyRecordValue([]LazyRecordField{{
		Name: "id",
		Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			forced++
			return NumberFromInt64(1), nil
		}),
	}})
	source := Value{kind: KindList, listGenerator: &listGeneratorData{}}
	source.listGenerator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		generated++
		if index == 0 {
			return first, true, nil
		}
		return Value{}, false, errors.New("tail must not be evaluated")
	}

	table, err := TableFromRecordsValue(source, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if got := table.ColumnNames(); len(got) != 1 || got[0] != "id" {
		t.Fatalf("columns = %v, want [id]", got)
	}
	if generated != 1 {
		t.Fatalf("generated %d records during schema inference, want 1", generated)
	}
	if forced != 0 {
		t.Fatalf("forced %d field values during schema inference, want 0", forced)
	}

	iterator, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("expected first row")
	}
	value, found := row.Field("id")
	if !found || value.String() != "1" {
		t.Fatalf("first row id = %v, found=%t", value, found)
	}
	if forced != 1 {
		t.Fatalf("forced %d field values after first row, want 1", forced)
	}
	if generated != 1 {
		t.Fatalf("generated %d records after first row, want 1", generated)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}

	// A new traversal starts at index zero and reuses the generator's cache.
	second, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	_, ok, err = second.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("repeat traversal first row: ok=%t err=%v", ok, err)
	}
	if generated != 1 {
		t.Fatalf("repeat traversal regenerated cached prefix: %d", generated)
	}
	_ = second.Close()
}

func TestTableFromRecordsValueStreamsDynamicTailErrors(t *testing.T) {
	calls := 0
	source := Value{kind: KindList, listGenerator: &listGeneratorData{}}
	source.listGenerator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		calls++
		if index == 0 {
			row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(7)})
			return row, true, err
		}
		return Value{}, false, errors.New("tail failure")
	}
	table, err := TableFromRecordsValue(source, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("schema inference called producer %d times, want 1", calls)
	}
	iterator, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || !ok {
		t.Fatalf("first row: ok=%t err=%v", ok, err)
	}
	if calls != 1 {
		t.Fatalf("first row traversal called producer %d times, want cached first row", calls)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err == nil || ok {
		t.Fatalf("second row should surface deferred tail error, ok=%t err=%v", ok, err)
	}
	_ = iterator.Close()
}

func TestTableFromRecordsValueRejectsInvalidRowsWhenConsumed(t *testing.T) {
	source := ListValue(NumberFromInt64(1))
	if _, err := TableFromRecordsValue(source, NewEvaluationContext()); err == nil {
		t.Fatal("expected non-record first row to fail schema inference")
	}
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(1)})
	if err != nil {
		t.Fatal(err)
	}
	source = ListValue(row, TextValue("not a record"))
	table, err := TableFromRecordsValue(source, NewEvaluationContext())
	if err != nil {
		t.Fatalf("table construction should only inspect first row schema: %v", err)
	}
	iterator, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || !ok {
		t.Fatalf("first row: ok=%t err=%v", ok, err)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err == nil || ok {
		t.Fatalf("second non-record row should fail on demand, ok=%t err=%v", ok, err)
	}
	_ = iterator.Close()
}

func TestDynamicListCancellationDoesNotPoisonTableSource(t *testing.T) {
	calls := 0
	source := Value{kind: KindList, listGenerator: &listGeneratorData{}}
	source.listGenerator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		calls++
		row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(9)})
		return row, true, err
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := TableFromRecordsValue(source, NewEvaluationContextWithContext(cancelled)); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled table construction error = %v, want context.Canceled", err)
	}
	if calls != 0 {
		t.Fatalf("generator ran %d times after cancelled construction, want 0", calls)
	}

	table, err := TableFromRecordsValue(source, NewEvaluationContext())
	if err != nil {
		t.Fatalf("retry table construction: %v", err)
	}
	iterator, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("first row: ok=%t err=%v", ok, err)
	}
	value, found := row.Field("id")
	if !found || value.String() != "9" {
		t.Fatalf("row id = %v, found=%t, want 9", value, found)
	}
	if calls != 1 {
		t.Fatalf("generator called %d times, want 1 after retry", calls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestRecordsTableIteratorCloseIsTerminalAndDoesNotPoisonNewTraversal(t *testing.T) {
	generated := 0
	source := Value{kind: KindList, listGenerator: &listGeneratorData{}}
	source.listGenerator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		generated++
		if index > 0 {
			return Value{}, false, nil
		}
		row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(1)})
		return row, true, err
	}
	table, err := TableFromRecordsValue(source, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if generated != 1 {
		t.Fatalf("schema inference generated %d rows, want 1", generated)
	}

	first, err := table.iteratorFactory()
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("second close: %v", err)
	}
	if _, ok, err := first.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("Next after Close: ok=%t err=%v, want exhausted", ok, err)
	}
	if generated != 1 {
		t.Fatalf("closed iterator generated more rows: %d", generated)
	}

	second, err := table.iteratorFactory()
	if err != nil {
		t.Fatal(err)
	}
	row, ok, err := second.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("independent traversal: ok=%t err=%v", ok, err)
	}
	value, found := row.Field("id")
	if !found || value.String() != "1" {
		t.Fatalf("independent traversal row id=%v found=%t", value, found)
	}
	if generated != 1 {
		t.Fatalf("independent traversal regenerated cached first row: %d", generated)
	}
	if err := second.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestTableFromRecordsOptionsUseNullAndForceOnlySelectedFields(t *testing.T) {
	forced := 0
	first := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			forced++
			return NumberFromInt64(1), nil
		})},
		{Name: "ignored", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			t.Fatalf("unselected field was forced")
			return Value{}, nil
		})},
	})
	missing, err := RecordValue()
	if err != nil {
		t.Fatal(err)
	}
	table, err := TableFromRecordsValueWithOptions(ListValue(first, missing), []string{"id"}, true, missingFieldUseNull, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if forced != 0 {
		t.Fatalf("schema creation forced %d field values, want 0", forced)
	}

	iterator, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("first row: ok=%t err=%v", ok, err)
	}
	id, found := row.Field("id")
	if !found || id.String() != "1" {
		t.Fatalf("first row id=%v found=%t", id, found)
	}
	if forced != 1 {
		t.Fatalf("selected field forced %d times, want 1", forced)
	}

	row, ok, err = iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("second row: ok=%t err=%v", ok, err)
	}
	id, found = row.Field("id")
	if !found || id.Kind() != KindNull {
		t.Fatalf("missing selected field = %v found=%t, want null", id, found)
	}
	if _, ok, err = iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("end: ok=%t err=%v", ok, err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestTableFromRecordsOptionsDefaultErrorAndRejectIgnore(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "other", Value: NumberFromInt64(1)})
	if err != nil {
		t.Fatal(err)
	}
	source := ListValue(row)
	table, err := TableFromRecordsValueWithOptions(source, []string{"id"}, true, missingFieldError, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err == nil || ok {
		t.Fatalf("missing required field should fail, ok=%t err=%v", ok, err)
	}
	_ = iterator.Close()

	if _, err := TableFromRecordsValueWithOptions(source, []string{"id"}, true, missingFieldIgnore, NewEvaluationContext()); err == nil {
		t.Fatal("MissingField.Ignore should be rejected")
	}
}

func TestTableToRecordsIsLazyAndRepeatable(t *testing.T) {
	opened := 0
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
	}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		opened++
		return &sliceTableIterator{rows: rows}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	list, err := table.ToRecordsWithContext(NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if opened != 0 {
		t.Fatalf("ToRecords opened source %d times during construction", opened)
	}

	first, err := list.ListItem(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if value, found := first.Field("id"); !found || value.String() != "1" {
		t.Fatalf("first record id=%v found=%t", value, found)
	}
	if opened != 1 {
		t.Fatalf("first list item opened source %d times, want 1", opened)
	}

	repeated, err := list.ListItem(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if value, found := repeated.Field("id"); !found || value.String() != "1" {
		t.Fatalf("repeated record id=%v found=%t", value, found)
	}
	if opened != 1 {
		t.Fatalf("cached list item reopened source %d times", opened)
	}

	second, err := list.ListItem(NewEvaluationContext(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if value, found := second.Field("id"); !found || value.String() != "2" {
		t.Fatalf("second record id=%v found=%t", value, found)
	}
	if opened != 1 {
		t.Fatalf("second item reopened source unexpectedly: %d", opened)
	}
}

type cancelOnceTableIterator struct {
	rows   []Value
	index  int
	cancel context.CancelFunc
	fail   bool
}

func (it *cancelOnceTableIterator) Next(ctx *EvaluationContext) (Value, bool, error) {
	if it.fail {
		it.fail = false
		it.cancel()
		return Value{}, false, context.Canceled
	}
	if err := ctx.HostContext().Err(); err != nil {
		return Value{}, false, err
	}
	if it.index >= len(it.rows) {
		return Value{}, false, nil
	}
	row := it.rows[it.index]
	it.index++
	return row, true, nil
}
func (it *cancelOnceTableIterator) Close() error { return nil }

func (it *cancelOnceTableIterator) tableIteratorCleanupPending() bool { return false }

func TestTableToRecordsCanResumeAfterTransientCancellation(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(11)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(22)}),
	}
	opened := 0
	var cancel context.CancelFunc
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		opened++
		return &cancelOnceTableIterator{rows: rows, cancel: cancel, fail: opened == 1}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	list, err := table.ToRecordsWithContext(nil)
	if err != nil {
		t.Fatal(err)
	}

	cancelled, cancelFn := context.WithCancel(context.Background())
	cancel = cancelFn
	_, err = list.ListItem(NewEvaluationContextWithContext(cancelled), 0)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("first access error=%v, want context.Canceled", err)
	}

	first, err := list.ListItem(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatalf("retry first item: %v", err)
	}
	if value, found := first.Field("id"); !found || value.String() != "11" {
		t.Fatalf("first item id=%v found=%t", value, found)
	}
	second, err := list.ListItem(NewEvaluationContext(), 1)
	if err != nil {
		t.Fatalf("second item after retry: %v", err)
	}
	if value, found := second.Field("id"); !found || value.String() != "22" {
		t.Fatalf("second item id=%v found=%t", value, found)
	}
	if opened != 2 {
		t.Fatalf("source opened %d times, want initial + retry", opened)
	}
}

func TestTableFromRecordsUseNullPreservesExplicitSchemaOptionality(t *testing.T) {
	missing, err := RecordValue()
	if err != nil {
		t.Fatal(err)
	}
	source := ListValue(missing)
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	columns := []TableColumn{
		{Name: "required", TypeName: "number", Optional: false},
		{Name: "optional", TypeName: "text", Type: &textType, Optional: true},
	}
	table, err := TableFromRecordsValueWithSchema(source, columns, true, missingFieldUseNull, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	gotColumns := table.Columns()
	if len(gotColumns) != 2 {
		t.Fatalf("schema width = %d, want 2", len(gotColumns))
	}
	if gotColumns[0].Optional {
		t.Errorf("required field Optional = true, want false")
	}
	if !gotColumns[1].Optional {
		t.Errorf("optional field Optional = false, want true")
	}

	iterator, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()
	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("first row: ok=%t err=%v", ok, err)
	}
	for _, name := range []string{"required", "optional"} {
		value, found := row.Field(name)
		if !found || value.Kind() != KindNull {
			t.Errorf("field %q = %v found=%t, want explicit null", name, value, found)
		}
	}
}

func TestRecordsTableIteratorRetainsTerminalFieldError(t *testing.T) {
	fieldErr := errors.New("permanent field evaluation failure")
	calls := 0
	record := lazyRecordValue([]LazyRecordField{{
		Name: "id",
		Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			calls++
			return Value{}, fieldErr
		}),
	}})
	table, err := TableFromRecordsValueWithOptions(ListValue(record), []string{"id"}, true, missingFieldError, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	for attempt := 0; attempt < 2; attempt++ {
		_, ok, nextErr := iterator.Next(NewEvaluationContext())
		if ok || !errors.Is(nextErr, fieldErr) {
			t.Fatalf("attempt %d = (ok=%t, err=%v), want retained field error", attempt+1, ok, nextErr)
		}
	}
	if calls != 1 {
		t.Fatalf("permanent field evaluated %d times, want exactly once", calls)
	}
	if err := iterator.Close(); !errors.Is(err, fieldErr) {
		t.Fatalf("Close error = %v, want retained field error", err)
	}
	if calls != 1 {
		t.Fatalf("permanent field evaluated %d times after Close, want exactly once", calls)
	}
}

func TestRecordsTableIteratorRetriesTransientFieldErrorWithoutAdvancing(t *testing.T) {
	calls := 0
	record := lazyRecordValue([]LazyRecordField{{
		Name: "id",
		Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			calls++
			if calls == 1 {
				return Value{}, ErrEvaluationByteLimit
			}
			return NumberFromInt64(17), nil
		}),
	}})
	table, err := TableFromRecordsValueWithOptions(ListValue(record), []string{"id"}, true, missingFieldError, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	_, ok, firstErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(firstErr, ErrEvaluationByteLimit) {
		t.Fatalf("first Next = (ok=%t, err=%v), want transient byte budget error", ok, firstErr)
	}
	row, ok, retryErr := iterator.Next(NewEvaluationContext())
	if retryErr != nil || !ok {
		t.Fatalf("retry Next = (ok=%t, err=%v), want retained row", ok, retryErr)
	}
	value, found, fieldErr := row.FieldWithContext("id", NewEvaluationContext())
	if fieldErr != nil || !found || value.String() != "17" {
		t.Fatalf("retried row field = %v found=%t err=%v, want 17", value, found, fieldErr)
	}
	if calls != 2 {
		t.Fatalf("field evaluations = %d, want 2", calls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestRecordsTableIteratorReservesRowFieldsBeforeAllocation(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(1)})
	if err != nil {
		t.Fatal(err)
	}
	table, err := TableFromRecordsValue(ListValue(row), NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	// One row reserves its wrapper (64), field slot (24), record field
	// plus name index (112), and the two bytes in "id": 202 bytes total.
	ctx := NewEvaluationContextWithLimits(nil, 100, 201)
	if _, ok, err := iterator.Next(ctx); !errors.Is(err, ErrEvaluationByteLimit) || ok {
		t.Fatalf("Next = (ok=%t, err=%v), want byte budget error before row/record allocation", ok, err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed = %d, want 0 after rejected row reservation", got)
	}
}

func TestTableFromRecordsExplicitSchemaReleasesWrapperStaging(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(1)})
	if err != nil {
		t.Fatal(err)
	}
	ctx := NewEvaluationContextWithLimits(nil, 100, 256)
	table, err := TableFromRecordsValueWithOptions(ListValue(row), []string{"id"}, true, missingFieldError, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := table.ColumnNames(); len(got) != 1 || got[0] != "id" {
		t.Fatalf("columns = %v, want [id]", got)
	}
	// The wrapper's one schema slice is staging and is refunded after the
	// inner lazy table publishes its three retained schema snapshots.
	if got := ctx.BytesConsumed(); got != 192 {
		t.Fatalf("retained bytes = %d, want 192 after staging release", got)
	}
}

func TestTableFromRecordsReservesRetainedSchemaCopiesAtomically(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(1)})
	if err != nil {
		t.Fatal(err)
	}
	ctx := NewEvaluationContextWithLimits(nil, 100, 191)
	_, err = TableFromRecordsValueWithSchema(
		ListValue(row),
		[]TableColumn{{Name: "id", TypeName: "any"}},
		true,
		missingFieldError,
		ctx,
	)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("construction error = %v, want retained schema budget error", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed = %d, want 0 after atomic schema reservation rejection", got)
	}
}

func TestTableFromRecordsReservesInferredSchemaBeforeAllocation(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(1)})
	if err != nil {
		t.Fatal(err)
	}
	ctx := NewEvaluationContextWithLimits(nil, 100, 63)
	_, err = TableFromRecordsValue(ListValue(row), ctx)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("construction error = %v, want inferred schema budget error", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed = %d, want 0 after rejected inferred schema reservation", got)
	}
}

func TestRecordsTableIteratorUsesAtomicExactRowRecordBudget(t *testing.T) {
	forced := 0
	record := lazyRecordValue([]LazyRecordField{{
		Name: "id",
		Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			forced++
			return NumberFromInt64(23), nil
		}),
	}})
	table, err := TableFromRecordsValueWithOptions(ListValue(record), []string{"id"}, true, missingFieldError, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	short := NewEvaluationContextWithLimits(nil, 100, 201)
	if _, ok, err := iterator.Next(short); !errors.Is(err, ErrEvaluationByteLimit) || ok {
		t.Fatalf("one-byte-short Next = (ok=%t, err=%v), want budget error", ok, err)
	}
	if got := short.BytesConsumed(); got != 0 {
		t.Fatalf("one-byte-short reservation consumed %d bytes, want 0", got)
	}
	if forced != 0 {
		t.Fatalf("source field forced %d times before reservation succeeded", forced)
	}

	exact := NewEvaluationContextWithLimits(nil, 100, 202)
	row, ok, err := iterator.Next(exact)
	if err != nil || !ok {
		t.Fatalf("exact-budget Next = (ok=%t, err=%v)", ok, err)
	}
	if got := exact.BytesConsumed(); got != 202 {
		t.Fatalf("exact-budget bytes consumed = %d, want 202", got)
	}
	value, found := row.Field("id")
	if !found || value.String() != "23" {
		t.Fatalf("row id = %v found=%t, want 23", value, found)
	}
	if forced != 1 {
		t.Fatalf("source field forced %d times, want exactly once", forced)
	}
}

func TestRecordsTableIteratorReleasesUnpublishedRowBudgetOnTransientFieldFailure(t *testing.T) {
	var firstCalls, secondCalls int
	record := lazyRecordValue([]LazyRecordField{
		{Name: "first", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			firstCalls++
			return NumberFromInt64(1), nil
		})},
		{Name: "second", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			secondCalls++
			if secondCalls == 1 {
				return Value{}, ErrEvaluationByteLimit
			}
			return NumberFromInt64(2), nil
		})},
	})
	table, err := TableFromRecordsValueWithOptions(
		ListValue(record), []string{"first", "second"}, true,
		missingFieldError, NewEvaluationContext(),
	)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	// Row storage: wrapper 64 + two slots (48) + two field/index entries
	// (224) + copied field names (11) = 347 bytes.
	firstContext := NewEvaluationContextWithLimits(nil, 100, 347)
	if _, more, err := iterator.Next(firstContext); !errors.Is(err, ErrEvaluationByteLimit) || more {
		t.Fatalf("first Next = more %v, err %v; want transient field budget error", more, err)
	}
	if got := firstContext.BytesConsumed(); got != 0 {
		t.Fatalf("unpublished row retained %d budget bytes after failure, want 0", got)
	}
	if firstCalls != 1 || secondCalls != 1 {
		t.Fatalf("field calls after failed row: first=%d second=%d, want 1, 1", firstCalls, secondCalls)
	}

	retryContext := NewEvaluationContextWithLimits(nil, 100, 347)
	row, more, err := iterator.Next(retryContext)
	if err != nil || !more {
		t.Fatalf("retry Next = more %v, err %v", more, err)
	}
	if got := retryContext.BytesConsumed(); got != 347 {
		t.Fatalf("successful row consumed %d bytes, want 347", got)
	}
	for name, want := range map[string]string{"first": "1", "second": "2"} {
		value, found, fieldErr := row.FieldWithContext(name, NewEvaluationContext())
		if fieldErr != nil || !found || value.String() != want {
			t.Errorf("row field %q = %v found=%v err=%v, want %s", name, value, found, fieldErr, want)
		}
	}
	if firstCalls != 1 || secondCalls != 2 {
		t.Fatalf("field calls after retry: first=%d second=%d, want 1, 2", firstCalls, secondCalls)
	}
}

func TestRecordsTableIteratorReleasesUnpublishedRowBudgetOnPermanentFieldFailure(t *testing.T) {
	fieldErr := errors.New("permanent second field failure")
	record := lazyRecordValue([]LazyRecordField{
		{Name: "first", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(1), nil
		})},
		{Name: "second", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return Value{}, fieldErr
		})},
	})
	table, err := TableFromRecordsValueWithOptions(
		ListValue(record), []string{"first", "second"}, true,
		missingFieldError, NewEvaluationContext(),
	)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	ctx := NewEvaluationContextWithLimits(nil, 100, 347)
	if _, more, err := iterator.Next(ctx); more || !errors.Is(err, fieldErr) {
		t.Fatalf("Next = more %v, err %v; want permanent field error", more, err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("unpublished row retained %d budget bytes after permanent failure, want 0", got)
	}
}

func TestRecordsTableIteratorPreCanceledReadDoesNotPoisonRetry(t *testing.T) {
	generated := 0
	source := Value{kind: KindList, listGenerator: &listGeneratorData{}}
	source.listGenerator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		generated++
		if index > 0 {
			return Value{}, false, nil
		}
		row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(31)})
		return row, true, err
	}
	// Explicit schema keeps table construction independent of the source.
	table, err := TableFromRecordsValueWithOptions(source, []string{"id"}, true, missingFieldError, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	host, cancel := context.WithCancel(context.Background())
	cancel()
	_, ok, err := iterator.Next(NewEvaluationContextWithContext(host))
	if ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-canceled Next = (ok=%t, err=%v), want context.Canceled", ok, err)
	}
	if generated != 0 {
		t.Fatalf("source generated %d records before cancellation was cleared, want 0", generated)
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("healthy retry = (ok=%t, err=%v), want first row", ok, err)
	}
	value, found := row.Field("id")
	if !found || value.String() != "31" {
		t.Fatalf("retried row id=%v found=%t, want 31", value, found)
	}
	if generated != 1 {
		t.Fatalf("source generated %d records after retry, want 1", generated)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestRecordsTableIteratorSkipsDuplicateRowNormalization(t *testing.T) {
	sourceRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(41)})
	table, err := TableFromRecordsValueWithOptions(
		ListValue(sourceRow), []string{"id"}, true, missingFieldError, NewEvaluationContext(),
	)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	validating, ok := iterator.(*validatingTableIterator)
	if !ok {
		t.Fatalf("iterator type = %T, want *validatingTableIterator", iterator)
	}
	if validating.normalizeRows {
		t.Fatal("Table.FromRecords source should not be normalized a second time")
	}

	ctx := NewEvaluationContextWithLimits(nil, 100, 202)
	row, more, err := iterator.Next(ctx)
	if err != nil || !more {
		t.Fatalf("Next = (more=%t, err=%v), want one normalized row", more, err)
	}
	if got := ctx.BytesConsumed(); got != 202 {
		t.Fatalf("row bytes consumed = %d, want source row reservation only (202)", got)
	}
	value, found := row.Field("id")
	if !found || value.String() != "41" {
		t.Fatalf("row id = %v, found=%t, want 41", value, found)
	}
}

func TestRecordsTableIteratorValidatesExplicitSemanticTypes(t *testing.T) {
	textRow := mustRecord(t, RecordField{Name: "id", Value: TextValue("not a number")})
	numberType := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	table, err := TableFromRecordsValueWithSchema(
		ListValue(textRow),
		[]TableColumn{{Name: "id", TypeName: "number", Type: &numberType}},
		true,
		missingFieldError,
		NewEvaluationContext(),
	)
	if err != nil {
		t.Fatalf("construct lazy table: %v", err)
	}
	iterator, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	if _, more, err := iterator.Next(NewEvaluationContext()); more || !errors.Is(err, ErrTypeMismatch) {
		t.Fatalf("Next = (more=%t, err=%v), want semantic type mismatch", more, err)
	}
}

func TestRecordsTableIteratorWideSchemaChargesOnlyRetainedRows(t *testing.T) {
	const rowCount = 64
	columnNames := []string{"a", "b", "c", "d", "e", "f", "g", "h"}
	records := make([]Value, rowCount)
	for rowIndex := range records {
		fields := make([]RecordField, len(columnNames))
		for columnIndex, name := range columnNames {
			fields[columnIndex] = RecordField{
				Name:  name,
				Value: NumberFromInt64(int64(rowIndex*len(columnNames) + columnIndex)),
			}
		}
		row, err := RecordValue(fields...)
		if err != nil {
			t.Fatalf("construct source row %d: %v", rowIndex, err)
		}
		records[rowIndex] = row
	}

	table, err := TableFromRecordsValueWithOptions(
		listValueOwned(records), columnNames, true, missingFieldError, NewEvaluationContext(),
	)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	// Retained row storage consists of its wrapper, field slots, record fields
	// plus name index, and the copied one-byte column names. Schema lookup and
	// snapshot storage belong to the iterator/table lifetime, not each row.
	const rowBytes int64 = 64 + 8*24 + 8*112 + 8
	ctx := NewEvaluationContextWithLimits(nil, rowCount+1, rowBytes*rowCount)
	for rowIndex := 0; rowIndex < rowCount; rowIndex++ {
		row, more, nextErr := iterator.Next(ctx)
		if nextErr != nil || !more {
			t.Fatalf("row %d Next = (more=%t, err=%v)", rowIndex, more, nextErr)
		}
		if got, want := ctx.BytesConsumed(), rowBytes*int64(rowIndex+1); got != want {
			t.Fatalf("after row %d retained bytes = %d, want %d (row storage only)", rowIndex, got, want)
		}
		for columnIndex, name := range columnNames {
			value, found := row.Field(name)
			want := int64(rowIndex*len(columnNames) + columnIndex)
			if !found || value.String() != NumberFromInt64(want).String() {
				t.Fatalf("row %d column %q = %v found=%t, want %d", rowIndex, name, value, found, want)
			}
		}
	}
	if _, more, err := iterator.Next(ctx); err != nil || more {
		t.Fatalf("EOF Next = (more=%t, err=%v), want clean EOF", more, err)
	}
	if got, want := ctx.BytesConsumed(), rowBytes*rowCount; got != want {
		t.Fatalf("bytes after EOF = %d, want retained rows only %d", got, want)
	}
}

func TestRecordsTableIteratorRejectsExplicitNullForNonNullableField(t *testing.T) {
	nullRow, err := RecordValue(RecordField{Name: "value", Value: NullValue()})
	if err != nil {
		t.Fatal(err)
	}
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	table, err := TableFromRecordsValueWithSchema(
		ListValue(nullRow),
		[]TableColumn{{Name: "value", TypeName: "text", Type: &textType, Optional: true}},
		true,
		missingFieldUseNull,
		NewEvaluationContext(),
	)
	if err != nil {
		t.Fatalf("construct lazy table: %v", err)
	}
	iterator, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	if _, more, err := iterator.Next(NewEvaluationContext()); more || !errors.Is(err, ErrTypeMismatch) {
		t.Fatalf("Next = (more=%t, err=%v), want explicit-null type mismatch", more, err)
	}
}

func TestRecordsTableIteratorRetriesTransientNestedTypeValidation(t *testing.T) {
	numberType := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	listType := semantic.Type{Kind: semantic.TypeList, Item: &numberType}
	sourceRow := mustRecord(t, RecordField{
		Name:  "items",
		Value: ListValue(NumberFromInt64(1), NumberFromInt64(2)),
	})
	table, err := TableFromRecordsValueWithSchema(
		ListValue(sourceRow),
		[]TableColumn{{Name: "items", TypeName: "list", Type: &listType}},
		true,
		missingFieldError,
		NewEvaluationContext(),
	)
	if err != nil {
		t.Fatalf("construct lazy table: %v", err)
	}
	iterator, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	// Force normalization to fail on its byte budget. The outer row must
	// not be charged merely because the source has yielded it: publication has
	// not happened yet, and the pending row must remain retryable.
	short := NewEvaluationContextWithLimits(nil, 10, 1)
	if _, more, err := iterator.Next(short); more || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("short-budget Next = (more=%t, err=%v), want transient normalization byte-budget error", more, err)
	}
	if got := short.BytesConsumed(); got != 0 {
		t.Fatalf("bytes retained after failed normalization = %d, want 0", got)
	}
	if got := short.RowsConsumed(); got != 0 {
		t.Fatalf("rows consumed before publication = %d, want 0", got)
	}

	// Retry with enough budget for both nested items and the outer table row.
	retry := NewEvaluationContextWithLimits(nil, 3, 10_000)
	row, more, err := iterator.Next(retry)
	if err != nil || !more {
		t.Fatalf("retry Next = (more=%t, err=%v), want validated row", more, err)
	}
	if got := retry.RowsConsumed(); got != 3 {
		t.Fatalf("retry rows consumed = %d, want two nested items plus one published table row (3)", got)
	}
	if got, want := retry.BytesConsumed(), int64(64+24+112+len("items")); got != want {
		t.Fatalf("retry retained bytes = %d, want exactly one published row (%d)", got, want)
	}
	items, found, err := row.FieldWithContext("items", NewEvaluationContext())
	if err != nil || !found || items.Kind() != KindList {
		t.Fatalf("retried items = %v found=%t err=%v, want list", items, found, err)
	}
	for index, want := range []string{"1", "2"} {
		value, itemErr := items.ListItem(NewEvaluationContext(), int64(index))
		if itemErr != nil || value.String() != want {
			t.Fatalf("retried items[%d] = %v err=%v, want %s", index, value, itemErr, want)
		}
	}
}

func TestRecordsTableIteratorRetriesCancellationDuringNestedTypeValidation(t *testing.T) {
	numberType := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	listType := semantic.Type{Kind: semantic.TypeList, Item: &numberType}
	items := make([]Value, 32)
	for index := range items {
		items[index] = NumberFromInt64(int64(index))
	}
	sourceRow := mustRecord(t, RecordField{Name: "items", Value: ListValue(items...)})
	table, err := TableFromRecordsValueWithSchema(
		ListValue(sourceRow),
		[]TableColumn{{Name: "items", TypeName: "list", Type: &listType}},
		true,
		missingFieldError,
		NewEvaluationContext(),
	)
	if err != nil {
		t.Fatalf("construct lazy table: %v", err)
	}
	iterator, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	base, cancel := context.WithCancel(context.Background())
	defer cancel()
	host := &p10485CancelAfterChecksContext{
		Context:  base,
		cancel:   cancel,
		cancelAt: 10,
	}
	cancelled := NewEvaluationContextWithContext(host)
	if _, more, err := iterator.Next(cancelled); more || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled Next = (more=%t, err=%v), want context cancellation", more, err)
	}
	// Nested iterator and type-validation layers may observe the same
	// cancellation again while unwinding. The contract is that cancellation
	// was triggered and returned, not that Err was called exactly once at the
	// configured threshold.
	if host.checks < host.cancelAt || host.Context.Err() == nil {
		t.Fatalf("context checks = %d, cancellation threshold = %d, context error = %v; want cancellation during nested validation", host.checks, host.cancelAt, host.Context.Err())
	}
	if got := cancelled.BytesConsumed(); got != 0 {
		t.Fatalf("bytes retained after cancelled nested validation = %d, want 0", got)
	}
	if got := cancelled.RowsConsumed(); got != 0 {
		t.Fatalf("rows consumed before validated row publication = %d, want 0", got)
	}

	retry := NewEvaluationContextWithLimits(nil, 64, 10_000)
	row, more, err := iterator.Next(retry)
	if err != nil || !more {
		t.Fatalf("retry after cancellation = (more=%t, err=%v), want row", more, err)
	}
	if got, want := retry.BytesConsumed(), int64(64+24+112+len("items")); got != want {
		t.Fatalf("retry retained bytes = %d, want exactly one published row (%d)", got, want)
	}
	value, found, err := row.FieldWithContext("items", NewEvaluationContext())
	if err != nil || !found || value.Kind() != KindList {
		t.Fatalf("retried items = %v found=%t err=%v, want list", value, found, err)
	}
	for index := range items {
		got, itemErr := value.ListItem(NewEvaluationContext(), int64(index))
		if itemErr != nil || got.String() != NumberFromInt64(int64(index)).String() {
			t.Fatalf("retried items[%d] = %v err=%v, want %d", index, got, itemErr, index)
		}
	}
}

func TestRecordsTableIteratorRetriesWrappedFieldCancellation(t *testing.T) {
	calls := 0
	sourceRow := lazyRecordValue([]LazyRecordField{{
		Name: "id",
		Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			calls++
			if calls == 1 {
				return Value{}, fmt.Errorf("field callback: %w", context.Canceled)
			}
			return NumberFromInt64(7), nil
		}),
	}})
	table, err := TableFromRecordsValueWithSchema(
		ListValue(sourceRow),
		[]TableColumn{{Name: "id"}},
		true,
		missingFieldError,
		NewEvaluationContext(),
	)
	if err != nil {
		t.Fatalf("construct lazy table: %v", err)
	}
	iterator, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	failedContext := NewEvaluationContext()
	if _, more, err := iterator.Next(failedContext); more || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (more=%t, err=%v), want wrapped context cancellation", more, err)
	}
	if got := failedContext.BytesConsumed(); got != 0 {
		t.Fatalf("bytes retained after wrapped cancellation = %d, want 0", got)
	}
	if got := failedContext.RowsConsumed(); got != 0 {
		t.Fatalf("rows consumed before wrapped-cancellation retry = %d, want 0", got)
	}

	retryContext := NewEvaluationContext()
	row, more, err := iterator.Next(retryContext)
	if err != nil || !more {
		t.Fatalf("retry Next = (more=%t, err=%v), want row", more, err)
	}
	value, found := row.Field("id")
	if !found || value.String() != "7" {
		t.Fatalf("retried row id = %v, found=%t, want 7", value, found)
	}
	if calls != 2 {
		t.Fatalf("field thunk calls = %d, want one failed attempt and one successful retry", calls)
	}
	if _, more, err := iterator.Next(retryContext); err != nil || more {
		t.Fatalf("EOF Next = (more=%t, err=%v), want clean exhaustion", more, err)
	}
}

func TestLazyAndMaterializedTableIteratorsHaveDistinctStorageOwnership(t *testing.T) {
	columns := []TableColumn{{Name: "id"}, {Name: "label"}}
	records := []Value{
		mustRecord(t,
			RecordField{Name: "label", Value: TextValue("first")},
			RecordField{Name: "id", Value: NumberFromInt64(1)},
		),
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(2)},
			RecordField{Name: "label", Value: TextValue("second")},
		),
	}

	// The lazy source publishes normalized row records as it is consumed.
	lazyTable, err := TableFromRecordsValueWithOptions(
		listValueOwned(records), []string{"id", "label"}, true, missingFieldError, NewEvaluationContext(),
	)
	if err != nil {
		t.Fatalf("construct lazy table: %v", err)
	}
	lazyIterator, err := lazyTable.Iterate()
	if err != nil {
		t.Fatalf("open lazy iterator: %v", err)
	}
	defer lazyIterator.Close()

	// A materialized table owns its schema and row storage at construction
	// time. Its consumer iterator must not charge those already-owned bytes
	// again; it only accounts for rows consumed in the new evaluation scope.
	constructionContext := NewEvaluationContext()
	materialized, err := newTableWithContext(columns, records, constructionContext)
	if err != nil {
		t.Fatalf("construct materialized table: %v", err)
	}
	if got := constructionContext.BytesConsumed(); got == 0 {
		t.Fatal("materialized table construction did not account for owned storage")
	}
	materializedIterator, err := materialized.Iterate()
	if err != nil {
		t.Fatalf("open materialized iterator: %v", err)
	}
	defer materializedIterator.Close()

	lazyContext := NewEvaluationContext()
	materializedContext := NewEvaluationContext()
	for index := 0; index < len(records); index++ {
		lazyRow, lazyMore, lazyErr := lazyIterator.Next(lazyContext)
		if lazyErr != nil || !lazyMore {
			t.Fatalf("lazy row %d = (more=%t, err=%v)", index, lazyMore, lazyErr)
		}
		materializedRow, materializedMore, materializedErr := materializedIterator.Next(materializedContext)
		if materializedErr != nil || !materializedMore {
			t.Fatalf("materialized row %d = (more=%t, err=%v)", index, materializedMore, materializedErr)
		}
		for _, name := range []string{"id", "label"} {
			lazyValue, lazyFound := lazyRow.Field(name)
			materializedValue, materializedFound := materializedRow.Field(name)
			if !lazyFound || !materializedFound || lazyValue.String() != materializedValue.String() {
				t.Fatalf("row %d column %q differs: lazy=%v/%t materialized=%v/%t", index, name, lazyValue, lazyFound, materializedValue, materializedFound)
			}
		}
		if got, want := lazyContext.RowsConsumed(), int64(index+1); got != want {
			t.Fatalf("lazy rows consumed = %d, want %d", got, want)
		}
		if got, want := materializedContext.RowsConsumed(), int64(index+1); got != want {
			t.Fatalf("materialized rows consumed = %d, want %d", got, want)
		}
	}

	if got, want := lazyContext.BytesConsumed(), int64(len(records)*(64+2*24+2*112+len("id")+len("label"))); got != want {
		t.Fatalf("lazy iterator bytes = %d, want retained normalized rows %d", got, want)
	}
	if got := materializedContext.BytesConsumed(); got != 0 {
		t.Fatalf("materialized iterator recharged table storage: %d bytes", got)
	}
	if _, more, err := lazyIterator.Next(lazyContext); err != nil || more {
		t.Fatalf("lazy EOF = (more=%t, err=%v)", more, err)
	}
	if _, more, err := materializedIterator.Next(materializedContext); err != nil || more {
		t.Fatalf("materialized EOF = (more=%t, err=%v)", more, err)
	}
}

// Terminal completion must release the source list and schema retained by the
// iterator. Published rows own their detached record storage independently.
func TestRecordsTableIteratorReleasesSourceOnEOFAndClose(t *testing.T) {
	newIterator := func(t *testing.T) *recordsTableIterator {
		t.Helper()
		row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
		return &recordsTableIterator{
			records: ListValue(row),
			columns: []TableColumn{{Name: "id"}},
		}
	}

	t.Run("eof", func(t *testing.T) {
		iterator := newIterator(t)
		if _, more, err := iterator.Next(NewEvaluationContext()); err != nil || !more {
			t.Fatalf("first Next = (more=%t, err=%v), want row", more, err)
		}
		if _, more, err := iterator.Next(NewEvaluationContext()); err != nil || more {
			t.Fatalf("EOF Next = (more=%t, err=%v)", more, err)
		}
		if iterator.records.IsValid() || iterator.columns != nil {
			t.Fatal("EOF retained source records or schema")
		}
	})

	t.Run("explicit close", func(t *testing.T) {
		iterator := newIterator(t)
		if err := iterator.Close(); err != nil {
			t.Fatal(err)
		}
		if iterator.records.IsValid() || iterator.columns != nil {
			t.Fatal("Close retained source records or schema")
		}
		if err := iterator.Close(); err != nil {
			t.Fatalf("repeated Close: %v", err)
		}
	})

	t.Run("terminal row error", func(t *testing.T) {
		iterator := newIterator(t)
		iterator.records = ListValue(NumberFromInt64(1))
		if _, more, err := iterator.Next(NewEvaluationContext()); more || !errors.Is(err, ErrTypeMismatch) {
			t.Fatalf("invalid row Next = (more=%t, err=%v), want type mismatch", more, err)
		}
		if iterator.records.IsValid() || iterator.columns != nil {
			t.Fatal("terminal row error retained source records or schema")
		}
	})
}


// Closing a partially consumed iterator must release the remaining source
// without invalidating rows that have already been published.
func TestRecordsTableIteratorCloseStopsSourceAndPreservesPublishedRows(t *testing.T) {
	generated := 0
	source := Value{kind: KindList, listGenerator: &listGeneratorData{}}
	source.listGenerator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		generated++
		if index > 0 {
			return Value{}, false, nil
		}
		row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(73)})
		return row, true, err
	}
	iterator := &recordsTableIterator{
		records: source,
		columns: []TableColumn{{Name: "id"}},
	}
	published, more, err := iterator.Next(NewEvaluationContext())
	if err != nil || !more {
		t.Fatalf("first Next = (more=%t, err=%v), want row", more, err)
	}
	if generated != 1 {
		t.Fatalf("source generated %d rows before Close, want 1", generated)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if _, more, err := iterator.Next(NewEvaluationContext()); err != nil || more {
		t.Fatalf("Next after Close = (more=%t, err=%v), want EOF", more, err)
	}
	if generated != 1 {
		t.Fatalf("source generated %d rows after Close, want no additional generation", generated)
	}
	value, found := published.Field("id")
	if !found || value.String() != "73" {
		t.Fatalf("published row id=%v found=%t after Close, want 73", value, found)
	}
	if iterator.records.IsValid() || iterator.columns != nil {
		t.Fatal("Close retained source records or schema")
	}
}


// tableRecordsRetryCloseIterator models a source whose first Close fails
// while retaining resources and whose next Close completes cleanup.
type tableRecordsRetryCloseIterator struct {
	closeCalls int
	failFirst  bool
	pending    bool
}

func (it *tableRecordsRetryCloseIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *tableRecordsRetryCloseIterator) Close() error {
	it.closeCalls++
	if it.failFirst {
		it.failFirst = false
		return errors.New("records source cleanup pending")
	}
	it.pending = false
	return nil
}

func (it *tableRecordsRetryCloseIterator) tableIteratorCleanupPending() bool {
	return it.pending
}

func TestTableRecordsListStateRetriesPendingSourceClose(t *testing.T) {
	child := &tableRecordsRetryCloseIterator{failFirst: true, pending: true}
	state := &tableRecordsListState{iterator: child, closed: true}

	if _, more, err := state.next(NewEvaluationContext(), 0); more || err == nil {
		t.Fatalf("first closed Next = (more=%t, err=%v), want pending cleanup error", more, err)
	}
	if state.iterator != child || child.closeCalls != 1 || !child.pending {
		t.Fatalf("first cleanup lost child: iterator=%p calls=%d pending=%t", state.iterator, child.closeCalls, child.pending)
	}
	// Simulate the source's underlying cleanup condition becoming retryable.
	child.pending = false

	if _, more, err := state.next(NewEvaluationContext(), 0); err != nil || more {
		t.Fatalf("retry closed Next = (more=%t, err=%v), want clean EOF", more, err)
	}
	if state.iterator != nil || child.closeCalls != 2 {
		t.Fatalf("successful retry retained child: iterator=%p calls=%d", state.iterator, child.closeCalls)
	}
}


func TestTableToRecordsListRetriesCleanupAfterCachedGeneratorFailure(t *testing.T) {
	child := &tableRecordsRetryCloseIterator{failFirst: true, pending: true}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return child, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	list, err := table.ToRecordsWithContext(NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}

	if _, err := list.ListItem(NewEvaluationContext(), 0); err == nil {
		t.Fatal("first list access succeeded, want source cleanup failure")
	}
	if child.closeCalls != 1 || !child.pending {
		t.Fatalf("first cleanup: calls=%d pending=%t, want one pending close", child.closeCalls, child.pending)
	}

	// The generator has cached the terminal error and discarded its callback.
	// A later list access must still retry the separately-owned source cleanup.
	if _, err := list.ListItem(NewEvaluationContext(), 0); err == nil {
		t.Fatal("second list access succeeded, want the cached terminal error")
	}
	if child.closeCalls != 2 || child.pending {
		t.Fatalf("retry cleanup: calls=%d pending=%t, want second close and released source", child.closeCalls, child.pending)
	}

	if _, err := list.ListItem(NewEvaluationContext(), 0); err == nil {
		t.Fatal("third list access succeeded, want the stable cached terminal error")
	}
	if child.closeCalls != 2 {
		t.Fatalf("source Close called %d times after cleanup completed, want 2", child.closeCalls)
	}
}


// tableRecordsBlockingCloseIterator lets concurrent cleanup attempts overlap
// at the adapter boundary while recording how many times the child is closed.
type tableRecordsBlockingCloseIterator struct {
	mu         sync.Mutex
	closeCalls int
	started    chan struct{}
	release    chan struct{}
	once       sync.Once
}

func (it *tableRecordsBlockingCloseIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *tableRecordsBlockingCloseIterator) Close() error {
	it.mu.Lock()
	it.closeCalls++
	it.mu.Unlock()
	it.once.Do(func() { close(it.started) })
	<-it.release
	return nil
}

func waitForTableRecordsCleanupLockWaiter(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	stack := make([]byte, 1<<20)
	for time.Now().Before(deadline) {
		n := stdruntime.Stack(stack, true)
		for _, goroutine := range strings.Split(string(stack[:n]), "\n\n") {
			if strings.Contains(goroutine, "closeIterator") &&
				strings.Contains(goroutine, "sync.(*Mutex).Lock") {
				return
			}
		}
		stdruntime.Gosched()
	}
	t.Fatal("second cleanup goroutine did not block on the adapter cleanup mutex")
}

func TestTableRecordsListConcurrentCleanupPathsCloseChildOnce(t *testing.T) {
	child := &tableRecordsBlockingCloseIterator{
		started: make(chan struct{}),
		release: make(chan struct{}),
	}
	state := &tableRecordsListState{iterator: child, closed: true}

	results := make(chan error, 2)
	go func() { results <- state.retryPendingClose() }()
	<-child.started

	// Wait until the ordinary adapter cleanup path is demonstrably blocked
	// on the same mutex, rather than merely signaling that its goroutine started.
	go func() { results <- state.closeIterator() }()
	waitForTableRecordsCleanupLockWaiter(t)
	close(child.release)

	for i := 0; i < 2; i++ {
		if err := <-results; err != nil {
			t.Fatalf("cleanup retry %d: %v", i+1, err)
		}
	}
	child.mu.Lock()
	closeCalls := child.closeCalls
	child.mu.Unlock()
	if closeCalls != 1 {
		t.Fatalf("child Close called %d times, want exactly once", closeCalls)
	}
	if state.iterator != nil {
		t.Fatal("successful concurrent cleanup retained the child iterator")
	}
}
