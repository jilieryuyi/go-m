package runtime

import (
	"context"
	"errors"
	"testing"
)

type p10993JoinFilterGroupSource struct {
	rows []Value
	index int
	nextCalls int
	closeCalls int
}
func (it *p10993JoinFilterGroupSource) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.index >= len(it.rows) { return Value{}, false, nil }
	row := it.rows[it.index]
	it.index++
	return row, true, nil
}
func (it *p10993JoinFilterGroupSource) Close() error { it.closeCalls++; return nil }

func (it *p10993JoinFilterGroupSource) tableIteratorCleanupPending() bool { return false }

func TestJoinFilterGroupCancellationHandsOffPendingAcceptedRow(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	source := &p10993JoinFilterGroupSource{rows: []Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(7)},
			RecordField{Name: "department", Value: TextValue("Research")},
		),
	}}
	left, err := NewLazyTable([]TableColumn{{Name:"id"}, {Name:"department"}}, func() (TableRowIterator,error) { return source,nil })
	if err != nil { t.Fatal(err) }
	right, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"key", Value:NumberFromInt64(7)}, RecordField{Name:"label", Value:TextValue("matched")}),
	})
	if err != nil { t.Fatal(err) }
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil { t.Fatal(err) }
	predicateCalls := 0
	predicate := FunctionValue(&NativeFunction{
		Name:"P10993AcceptThenCancel",
		Parameters:[]NativeParameter{{Name:"row"}},
		Contextual:func([]Value,*EvaluationContext)(Value,error) {
			predicateCalls++
			if predicateCalls == 1 { cancel() }
			return LogicalValue(true),nil
		},
	})
	filtered, err := joined.SelectRowsLazy(predicate)
	if err != nil { t.Fatal(err) }
	grouped, err := filtered.GroupLocalStreaming([]string{"department"}, nil)
	if err != nil { t.Fatal(err) }
	iterator, err := grouped.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err,context.Canceled) {
		t.Fatalf("first Next=(ok=%t, err=%v), want cancellation after predicate acceptance",ok,err)
	}
	if predicateCalls != 1 || source.nextCalls != 1 {
		t.Fatalf("after cancellation predicate calls=%d source Next=%d, want 1/1",predicateCalls,source.nextCalls)
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("retry Next=(ok=%t, err=%v), want grouped row",ok,err) }
	department, found := row.Field("department")
	if !found { t.Fatal("grouped row missing department") }
	if got,_ := department.Text(); got!="Research" { t.Fatalf("department=%q, want Research",got) }
	if predicateCalls != 1 {
		t.Fatalf("predicate calls after retry=%d, want 1; accepted pending row was evaluated again",predicateCalls)
	}
	if source.nextCalls != 2 || source.closeCalls != 1 {
		t.Fatalf("source Next/Close=%d/%d, want 2/1 (one row plus EOF)",source.nextCalls,source.closeCalls)
	}
	if _,ok,err:=iterator.Next(NewEvaluationContext());err!=nil||ok {
		t.Fatalf("EOF Next=(ok=%t, err=%v), want clean EOF",ok,err)
	}
	if source.closeCalls != 1 { t.Fatalf("source Close calls=%d, want exactly 1",source.closeCalls) }
}


// P10-2319 ensures an explicit Group close after cancellation is propagated
// through the Join/Filter pipeline without closing the original Join source twice.
func TestJoinFilterGroupCloseAfterCancellationClosesJoinSourceOnce(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	source := &p10993JoinFilterGroupSource{rows: []Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(7)},
			RecordField{Name: "department", Value: TextValue("Research")},
		),
	}}
	left, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "department"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatalf("NewLazyTable: %v", err)
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t,
			RecordField{Name: "key", Value: NumberFromInt64(7)},
			RecordField{Name: "label", Value: TextValue("matched")},
		),
	})
	if err != nil {
		t.Fatalf("TableFromRecords: %v", err)
	}
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil {
		t.Fatalf("JoinLazy: %v", err)
	}
	predicateCalls := 0
	predicate := FunctionValue(&NativeFunction{
		Name: "P2319AcceptThenCancel",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			predicateCalls++
			cancel()
			return LogicalValue(true), nil
		},
	})
	filtered, err := joined.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatalf("SelectRowsLazy: %v", err)
	}
	grouped, err := filtered.GroupLocalStreaming([]string{"department"}, nil)
	if err != nil {
		t.Fatalf("GroupLocalStreaming: %v", err)
	}
	iterator, err := grouped.Iterate()
	if err != nil {
		t.Fatalf("Iterate: %v", err)
	}

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("Next=(ok=%t, err=%v), want cancellation after Join row acceptance", ok, err)
	}
	if predicateCalls != 1 || source.closeCalls != 0 {
		t.Fatalf("before explicit Close predicate/source closes=%d/%d, want 1/0", predicateCalls, source.closeCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Group Close: %v", err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("Join source Close calls=%d, want exactly one", source.closeCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("repeated Group Close: %v", err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("repeated Group Close replayed Join source cleanup: calls=%d, want 1", source.closeCalls)
	}
}
