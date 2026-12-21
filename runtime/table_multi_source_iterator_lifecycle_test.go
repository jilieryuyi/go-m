package runtime

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type multiSourceLifecycleIterator struct {
	cleanupPending bool
	closeFailures int
	rows []Value
	nextErr error
	closeErr error
	nextCalls int
	closeCalls int
}

func (it *multiSourceLifecycleIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.nextErr != nil { return Value{}, false, it.nextErr }
	if len(it.rows)==0 { return Value{}, false, nil }
	row:=it.rows[0]
	it.rows=it.rows[1:]
	return row,true,nil
}
func (it *multiSourceLifecycleIterator) Close() error {
	it.closeCalls++
	if it.closeFailures > 0 {
		if it.closeCalls <= it.closeFailures {
			it.cleanupPending = true
			return it.closeErr
		}
		it.cleanupPending = false
		return nil
	}
	it.cleanupPending = false
	return it.closeErr
}

func (it *multiSourceLifecycleIterator) tableIteratorCleanupPending() bool { return it.cleanupPending }

func TestExpandTableColumnClosesNestedAndOuterExactlyOnce(t *testing.T) {
	nestedClose:=errors.New("nested close")
	outerClose:=errors.New("outer close")
	nested:=&multiSourceLifecycleIterator{closeErr:nestedClose}
	outer:=&multiSourceLifecycleIterator{closeErr:outerClose}
	it:=&expandTableColumnIterator{
		outer:outer,
		nested:nested,
		column:"nested",
		fields:[]string{"value"},
		outputNames:[]string{"value"},
		optionalFields:map[string]bool{"value":true},
		pendingOuter:retryTestRow(1),
		pendingNestedRow:retryTestRow(2),
		hasPendingNestedRow:true,
	}
	for i:=0;i<2;i++ {
		err:=it.Close()
		if !errors.Is(err,nestedClose)||!errors.Is(err,outerClose) {
			t.Fatalf("Close #%d = %v, want both close failures",i+1,err)
		}
	}
	if nested.closeCalls!=1||outer.closeCalls!=1 {
		t.Fatalf("close calls nested=%d outer=%d, want 1 each",nested.closeCalls,outer.closeCalls)
	}
	if it.nested!=nil||it.outer!=nil||it.fields!=nil||it.outputNames!=nil||it.optionalFields!=nil||
		it.pendingOuter.IsValid()||it.pendingNestedRow.IsValid()||it.hasPendingNestedRow {
		t.Fatal("ExpandTableColumn retained owned cursor or row/schema references after Close")
	}
}

func TestExpandTableColumnAggregatesNestedReadAndBothCloseFailures(t *testing.T) {
	readFailure:=errors.New("nested read failure")
	nestedClose:=errors.New("nested close failure")
	outerClose:=errors.New("outer close failure")
	nested:=&multiSourceLifecycleIterator{nextErr:readFailure,closeErr:nestedClose}
	outer:=&multiSourceLifecycleIterator{closeErr:outerClose}
	it:=&expandTableColumnIterator{outer:outer,nested:nested}
	for i:=0;i<2;i++ {
		_,ok,err:=it.Next(NewEvaluationContext())
		if ok||!errors.Is(err,readFailure)||!errors.Is(err,nestedClose)||!errors.Is(err,outerClose) {
			t.Fatalf("Next #%d = (ok=%v, err=%v), want read and both close failures",i+1,ok,err)
		}
	}
	if nested.closeCalls!=1||outer.closeCalls!=1 {
		t.Fatalf("close calls nested=%d outer=%d, want 1 each",nested.closeCalls,outer.closeCalls)
	}
}

func TestTableCombineClosesCurrentInputOnceAndReleasesReferences(t *testing.T) {
	closeFailure:=errors.New("combine input close failure")
	source:=&multiSourceLifecycleIterator{closeErr:closeFailure}
	it:=&tableCombineIterator{
		tables:[]*Table{{}},
		columns:[]TableColumn{{Name:"id"}},
		current:source,
		pendingRow:retryTestRow(1),
		hasPendingRow:true,
	}
	for i:=0;i<2;i++ {
		err:=it.Close()
		if !errors.Is(err,closeFailure) { t.Fatalf("Close #%d = %v, want input close failure",i+1,err) }
	}
	if source.closeCalls!=1 { t.Fatalf("current input Close calls=%d, want 1",source.closeCalls) }
	if it.current!=nil||it.tables!=nil||it.columns!=nil||it.pendingRow.IsValid()||it.hasPendingRow {
		t.Fatal("Combine retained current cursor, schema, tables, or pending row after Close")
	}
}


func TestTableCombineReleasesEachConsumedInputTable(t *testing.T) {
	columns := []TableColumn{{Name: "id"}}
	first, err := NewLazyTable(columns, func() (TableRowIterator, error) {
		return &multiSourceLifecycleIterator{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	row := retryTestRow(12)
	second, err := NewLazyTable(columns, func() (TableRowIterator, error) {
		return &multiSourceLifecycleIterator{rows: []Value{row}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	iterator := &tableCombineIterator{
		tables:  []*Table{first, second},
		columns: columns,
	}
	got, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok || got.String() != row.String() {
		t.Fatalf("Next() = (%s, %t, %v), want second input row", got.String(), ok, err)
	}
	if iterator.tables[0] != nil {
		t.Fatal("Table.Combine retained the first input Table after its iterator reached EOF")
	}
	if iterator.tables[1] != second {
		t.Fatal("Table.Combine released the active second input prematurely")
	}

	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("final Next() = (ok=%t, err=%v), want clean EOF", ok, err)
	}
	if iterator.tables != nil {
		t.Fatal("Table.Combine retained input table slice after completion")
	}
}


func TestMultiSourceIteratorsReplayCloseFailuresBeforeCancellation(t *testing.T) {
	closeFailure := errors.New("multi-source explicit close failure")
	tests := []struct {
		name string
		build func(TableRowIterator) TableRowIterator
	}{
		{
			name: "Table.Combine",
			build: func(source TableRowIterator) TableRowIterator {
				return &tableCombineIterator{
					tables: []*Table{{}},
					columns: []TableColumn{{Name: "id"}},
					current: source,
				}
			},
		},
		{
			name: "Table.ExpandTableColumn",
			build: func(source TableRowIterator) TableRowIterator {
				return &expandTableColumnIterator{outer: source}
			},
		},
		{
			name: "Table.ExpandListColumn",
			build: func(source TableRowIterator) TableRowIterator {
				return &expandListColumnIterator{inner: source}
			},
		},
		{
			name: "Table.Join",
			build: func(source TableRowIterator) TableRowIterator {
				return &streamJoinIterator{left: source}
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			source := &multiSourceLifecycleIterator{closeErr: closeFailure}
			iterator := test.build(source)
			if err := iterator.Close(); !errors.Is(err, closeFailure) {
				t.Fatalf("Close()=%v, want source close failure", err)
			}

			hostContext, cancel := context.WithCancel(context.Background())
			cancel()
			evaluationContext := NewEvaluationContextWithContext(hostContext)
			for attempt := 1; attempt <= 2; attempt++ {
				_, ok, err := iterator.Next(evaluationContext)
				if ok || !errors.Is(err, closeFailure) {
					t.Fatalf("Next #%d=(ok=%t, err=%v), want stable source close failure", attempt, ok, err)
				}
				if errors.Is(err, context.Canceled) {
					t.Fatalf("Next #%d allowed cancellation to mask close failure: %v", attempt, err)
				}
			}
			if source.closeCalls != 1 {
				t.Fatalf("upstream Close calls=%d, want exactly once", source.closeCalls)
			}
		})
	}
}


func TestExpandTableColumnDoesNotDuplicateNestedCloseFailure(t *testing.T) {
	nestedClose := errors.New("nested cursor close failed")
	outerClose := errors.New("outer cursor close failed")
	nested := &multiSourceLifecycleIterator{closeErr: nestedClose}
	outer := &multiSourceLifecycleIterator{closeErr: outerClose}
	iterator := &expandTableColumnIterator{outer: outer, nested: nested}

	_, ok, err := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(err, nestedClose) || !errors.Is(err, outerClose) {
		t.Fatalf("Next() = (ok=%v, err=%v), want both nested and outer close failures", ok, err)
	}
	if count := strings.Count(err.Error(), "nested iterator close:"); count != 1 {
		t.Fatalf("nested close context appears %d times in terminal error %q, want exactly once", count, err)
	}
	if nested.closeCalls != 1 || outer.closeCalls != 1 {
		t.Fatalf("close calls nested=%d outer=%d, want exactly once each", nested.closeCalls, outer.closeCalls)
	}
	_, ok, repeatedErr := iterator.Next(NewEvaluationContext())
	// EOF-driven child cleanup failures are cleanup-only, so terminalErr stays
	// nil; the stable observable is the cached closeErr composition.
	if ok || repeatedErr == nil || repeatedErr.Error() != err.Error() {
		t.Fatalf("repeated Next() = (ok=%v, err=%v), want stable cached terminal error %v", ok, repeatedErr, err)
	}
}


func TestTableCombineRetainsRetryableChildCleanupAcrossClosedNext(t *testing.T) {
	cleanupErr := errors.New("combine child cleanup remains pending")
	source := &multiSourceLifecycleIterator{
		closeErr: cleanupErr,
		closeFailures: 1,
	}
	iterator := &tableCombineIterator{
		tables: []*Table{{}},
		columns: []TableColumn{{Name: "id"}},
		current: source,
	}

	if err := iterator.Close(); !errors.Is(err, cleanupErr) {
		t.Fatalf("first Close() = %v, want pending child cleanup", err)
	}
	if iterator.current != source || !source.cleanupPending {
		t.Fatal("Combine detached child while its cleanup remained pending")
	}

	hostContext, cancel := context.WithCancel(context.Background())
	cancel()
	cancelled := NewEvaluationContextWithContext(hostContext)
	_, ok, firstNextErr := iterator.Next(cancelled)
	if ok || !errors.Is(firstNextErr, cleanupErr) {
		t.Fatalf("closed Next() = (ok=%t, err=%v), want pending cleanup diagnostic", ok, firstNextErr)
	}
	_, ok, repeatedNextErr := iterator.Next(cancelled)
	if ok || repeatedNextErr != firstNextErr {
		t.Fatalf("repeated closed Next() error = %v, want stable cached identity %v", repeatedNextErr, firstNextErr)
	}
	if source.closeCalls != 1 {
		t.Fatalf("closed Next retried child cleanup: Close calls=%d", source.closeCalls)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("Close retry = %v, want successful child cleanup", err)
	}
	if iterator.current != nil || source.cleanupPending {
		t.Fatal("Combine retained child ownership after successful cleanup retry")
	}
	if source.closeCalls != 2 {
		t.Fatalf("child Close calls after retry=%d, want 2", source.closeCalls)
	}
	_, ok, err := iterator.Next(cancelled)
	if ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("clean closed Next() = (ok=%t, err=%v), want caller cancellation after cleanup completes", ok, err)
	}
}


func TestExpandListRetainsRetryableChildCleanupAcrossClosedNext(t *testing.T) {
	cleanupErr := errors.New("ExpandList child cleanup remains pending")
	source := &multiSourceLifecycleIterator{
		closeErr: cleanupErr,
		closeFailures: 1,
	}
	iterator := &expandListColumnIterator{inner: source}

	if err := iterator.Close(); !errors.Is(err, cleanupErr) {
		t.Fatalf("first Close() = %v, want pending child cleanup", err)
	}
	if iterator.inner != source || iterator.closeRetryErr == nil {
		t.Fatal("ExpandList discarded child ownership or retry diagnostic while cleanup remained pending")
	}

	hostContext, cancel := context.WithCancel(context.Background())
	cancel()
	cancelled := NewEvaluationContextWithContext(hostContext)
	_, ok, firstNextErr := iterator.Next(cancelled)
	if ok || !errors.Is(firstNextErr, cleanupErr) {
		t.Fatalf("closed Next() = (ok=%t, err=%v), want pending cleanup before cancellation", ok, firstNextErr)
	}
	_, ok, repeatedNextErr := iterator.Next(cancelled)
	if ok || repeatedNextErr != firstNextErr {
		t.Fatalf("repeated closed Next() error = %v, want stable cached identity %v", repeatedNextErr, firstNextErr)
	}
	if source.closeCalls != 1 {
		t.Fatalf("closed Next retried child cleanup: Close calls=%d", source.closeCalls)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("Close retry = %v, want successful child cleanup", err)
	}
	if iterator.inner != nil || iterator.closeRetryErr != nil || source.cleanupPending {
		t.Fatal("ExpandList retained retry diagnostic or child ownership after successful cleanup")
	}
	if source.closeCalls != 2 {
		t.Fatalf("child Close calls after retry=%d, want 2", source.closeCalls)
	}
	_, ok, err := iterator.Next(cancelled)
	if ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("clean closed Next() = (ok=%t, err=%v), want caller cancellation after cleanup completes", ok, err)
	}
}
