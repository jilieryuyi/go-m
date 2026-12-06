package runtime

import (
	"errors"
	"testing"
)

type multiSourceLifecycleIterator struct {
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
	return it.closeErr
}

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
