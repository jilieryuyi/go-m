package runtime

import (
	"errors"
	"math/big"
	"testing"
)

func TestDistinctLazyComposesWithLazyTransforms(t *testing.T) {
	opened:=0
	rows:=[]Value{
		mustRecord(t,RecordField{Name:"id",Value:NumberFromInt64(1)}),
		mustRecord(t,RecordField{Name:"id",Value:NumberFromInt64(1)}),
		mustRecord(t,RecordField{Name:"id",Value:NumberFromInt64(2)}),
		mustRecord(t,RecordField{Name:"id",Value:NumberFromInt64(2)}),
	}
	source,err:=NewLazyTable([]TableColumn{{Name:"id",TypeName:"number"}},func()(TableRowIterator,error){
		opened++
		return &sliceTableIterator{rows:rows},nil
	})
	if err!=nil{t.Fatal(err)}
	predicate:=FunctionValue(&NativeFunction{Name:"KeepTwo",Parameters:[]NativeParameter{{Name:"row"}},Implementation:func(args []Value)(Value,error){
		value,ok:=args[0].Field("id")
		if !ok{return Value{},ErrTypeMismatch}
		number,_:=value.Number()
		return LogicalValue(number.Cmp(new(big.Rat).SetInt64(1))>0),nil
	}})
	filtered,err:=source.SelectRowsLazy(predicate)
	if err!=nil{t.Fatal(err)}
	generator:=FunctionValue(&NativeFunction{Name:"Copy",Parameters:[]NativeParameter{{Name:"row"}},Implementation:func(args []Value)(Value,error){
		value,ok:=args[0].Field("id")
		if !ok{return Value{},ErrTypeMismatch}
		return value,nil
	}})
	added,err:=filtered.AddColumnLazy("copy",generator)
	if err!=nil{t.Fatal(err)}
	identity:=FunctionValue(&NativeFunction{Name:"Identity",Parameters:[]NativeParameter{{Name:"value"}},Implementation:func(args []Value)(Value,error){return args[0],nil}})
	transformed,err:=added.TransformColumnsLazy([]TableColumnTransform{{Column:"copy",Function:identity}},Value{})
	if err!=nil{t.Fatal(err)}
	distinct,err:=transformed.DistinctLazy()
	if err!=nil{t.Fatal(err)}
	if opened!=0{t.Fatalf("source opened before consumption: %d",opened)}
	result,err:=distinct.Materialize(NewEvaluationContext(),0)
	if err!=nil{t.Fatal(err)}
	if opened!=1{t.Fatalf("source opened %d times want 1",opened)}
	if result.RowCount()!=1{t.Fatalf("distinct rows=%d want 1",result.RowCount())}
}

func TestDistinctLazyEmitsBeforeConsumingEntireSource(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(2)}),
	}
	consumed := 0
	source, err := NewLazyTable([]TableColumn{{Name:"id"}}, func() (TableRowIterator,error) {
		return &countingDistinctIterator{rows:rows, consumed:&consumed}, nil
	})
	if err != nil { t.Fatal(err) }
	distinct, err := source.DistinctLazy(); if err != nil { t.Fatal(err) }
	iterator, err := distinct.Iterate(); if err != nil { t.Fatal(err) }
	defer iterator.Close()
	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("first Next: ok=%v err=%v",ok,err) }
	id,_ := row.Field("id"); if id.String() != "1" { t.Fatalf("first id=%s",id) }
	if consumed != 1 { t.Fatalf("source rows consumed before first output=%d want 1",consumed) }
	_, ok, err = iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("second Next: ok=%v err=%v",ok,err) }
	if consumed != 3 { t.Fatalf("source rows consumed by second output=%d want 3",consumed) }
}

type countingDistinctIterator struct { rows []Value; index int; consumed *int }
func (it *countingDistinctIterator) Next(ctx *EvaluationContext) (Value,bool,error) {
	if it.index >= len(it.rows) { return Value{},false,nil }
	row := it.rows[it.index]; it.index++; *it.consumed = it.index; return row,true,nil
}
func (it *countingDistinctIterator) Close() error { return nil }

func (it *countingDistinctIterator) tableIteratorCleanupPending() bool { return false }

func TestProjectDistinctUsesFusedIteratorAndPreservesProjectedSemantics(t *testing.T) {
	rows:=[]Value{
		mustRecord(t,RecordField{Name:"id",Value:NumberFromInt64(1)},RecordField{Name:"label",Value:TextValue("a")}),
		mustRecord(t,RecordField{Name:"id",Value:NumberFromInt64(1)},RecordField{Name:"label",Value:TextValue("b")}),
		mustRecord(t,RecordField{Name:"id",Value:NumberFromInt64(2)},RecordField{Name:"label",Value:TextValue("c")}),
	}
	consumed:=0
	source,err:=NewLazyTable([]TableColumn{{Name:"id"},{Name:"label"}},func()(TableRowIterator,error){
		return &countingDistinctIterator{rows:rows,consumed:&consumed},nil
	})
	if err!=nil{t.Fatal(err)}
	projected,err:=source.SelectColumnsLazy([]string{"id"})
	if err!=nil{t.Fatal(err)}
	distinct,err:=projected.DistinctLazy()
	if err!=nil{t.Fatal(err)}
	plan:=distinct.Plan()
	if plan.Operation!="Distinct"||len(plan.Children)!=1||plan.Children[0].Operation!="Project"{
		t.Fatalf("unexpected plan: %#v",plan)
	}
	iterator,stats,err:=distinct.IterateWithStats()
	if err!=nil{t.Fatal(err)}
	defer iterator.Close()
	first,ok,err:=iterator.Next(NewEvaluationContext())
	if err!=nil||!ok{t.Fatalf("first Next ok=%v err=%v",ok,err)}
	if consumed!=1{t.Fatalf("source consumed=%d after first result, want 1",consumed)}
	id,_:=first.Field("id");if id.String()!="1"{t.Fatalf("first projected id=%s",id)}
	second,ok,err:=iterator.Next(NewEvaluationContext())
	if err!=nil||!ok{t.Fatalf("second Next ok=%v err=%v",ok,err)}
	id,_=second.Field("id");if id.String()!="2"{t.Fatalf("second projected id=%s",id)}
	if consumed!=3{t.Fatalf("source consumed=%d after second result, want 3",consumed)}
	got:=stats.Snapshot().Operators
	if got["Project"].RowsIn!=3||got["Project"].RowsOut!=3||got["Distinct"].RowsIn!=3||got["Distinct"].RowsOut!=2{
		t.Fatalf("unexpected fused operator stats: %#v",got)
	}
}


func TestDistinctCloseReleasesRetainedIndexesAndClosesSourceOnce(t *testing.T) {
	closed := 0
	source := &distinctCloseCountingIterator{closed: &closed}
	iterator := &distinctTableIterator{
		inner: source,
		seen: map[string]struct{}{"scalar-key": {}},
		fallback: []Value{ListValue(NumberFromInt64(1))},
		initialized: true,
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("first Close: %v", err)
	}
	if iterator.seen != nil || iterator.fallback != nil {
		t.Fatal("Distinct retained duplicate-detection state after Close")
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if closed != 1 {
		t.Fatalf("upstream Close calls=%d want 1", closed)
	}
}

type distinctCloseCountingIterator struct {
	closed *int
}

func (it *distinctCloseCountingIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *distinctCloseCountingIterator) Close() error {
	*it.closed++
	return nil
}

func (it *distinctCloseCountingIterator) tableIteratorCleanupPending() bool { return false }



func TestFusedDistinctCloseReleasesRetainedIndexes(t *testing.T) {
	t.Run("project-filter-distinct", func(t *testing.T) {
		inner := &distinctCloseCountingIterator{closed: new(int)}
		iterator := &filterProjectDistinctTableIterator{
			inner: inner,
			distinct: distinctTableIterator{
				seen: map[string]struct{}{"key": {}},
				fallback: []Value{ListValue(NumberFromInt64(1))},
				initialized: true,
			},
		}
		if err := iterator.Close(); err != nil { t.Fatalf("Close: %v", err) }
		if iterator.distinct.seen != nil || iterator.distinct.fallback != nil {
			t.Fatal("fused Close retained Distinct duplicate-detection state")
		}
		if *inner.closed != 1 { t.Fatalf("upstream Close calls=%d want 1", *inner.closed) }
	})
	t.Run("filter-project-distinct", func(t *testing.T) {
		inner := &distinctCloseCountingIterator{closed: new(int)}
		iterator := &filterThenProjectDistinctTableIterator{
			inner: inner,
			distinct: distinctTableIterator{
				seen: map[string]struct{}{"key": {}},
				fallback: []Value{ListValue(NumberFromInt64(1))},
				initialized: true,
			},
		}
		if err := iterator.Close(); err != nil { t.Fatalf("Close: %v", err) }
		if iterator.distinct.seen != nil || iterator.distinct.fallback != nil {
			t.Fatal("fused Close retained Distinct duplicate-detection state")
		}
		if *inner.closed != 1 { t.Fatalf("upstream Close calls=%d want 1", *inner.closed) }
	})
}


func TestFusedDistinctTerminalExhaustionReleasesRetainedIndexes(t *testing.T) {
	predicate := FunctionValue(&NativeFunction{
		Name: "Keep",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func([]Value) (Value, error) { return LogicalValue(true), nil },
	})
	rows := []Value{mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})}
	columns := []TableColumn{{Name: "id"}}
	tests := []struct {
		name string
		iterator TableRowIterator
		distinct func(TableRowIterator) *distinctTableIterator
	}{
		{
			name: "project-filter-distinct",
			iterator: &filterProjectDistinctTableIterator{
				inner: &sliceTableIterator{rows: rows},
				names: []string{"id"},
				predicates: []Value{predicate},
				indexes: []int{0},
				distinct: distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{})},
			},
			distinct: func(it TableRowIterator) *distinctTableIterator {
				return &it.(*filterProjectDistinctTableIterator).distinct
			},
		},
		{
			name: "filter-project-distinct",
			iterator: &filterThenProjectDistinctTableIterator{
				inner: &sliceTableIterator{rows: rows},
				names: []string{"id"},
				predicates: []Value{predicate},
				indexes: []int{0},
				distinct: distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{})},
			},
			distinct: func(it TableRowIterator) *distinctTableIterator {
				return &it.(*filterThenProjectDistinctTableIterator).distinct
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			validating := &validatingTableIterator{inner: test.iterator, columns: columns}
			if _, ok, err := validating.Next(NewEvaluationContext()); err != nil || !ok {
				t.Fatalf("first Next: ok=%v err=%v", ok, err)
			}
			if _, ok, err := validating.Next(NewEvaluationContext()); err != nil || ok {
				t.Fatalf("terminal Next: ok=%v err=%v", ok, err)
			}
			distinct := test.distinct(test.iterator)
			if distinct.seen != nil || distinct.fallback != nil {
				t.Fatal("terminal exhaustion did not release Distinct retained state")
			}
		})
	}
}


func TestDistinctLazyThenGroupLazyPreservesFirstSeenGroups(t *testing.T) {
	opened := 0
	rows := []Value{
		mustRecord(t, RecordField{Name: "team", Value: TextValue("B")}, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "team", Value: TextValue("A")}, RecordField{Name: "id", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "team", Value: TextValue("B")}, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "team", Value: TextValue("A")}, RecordField{Name: "id", Value: NumberFromInt64(3)}),
		mustRecord(t, RecordField{Name: "team", Value: TextValue("C")}, RecordField{Name: "id", Value: NumberFromInt64(4)}),
	}
	source, err := NewLazyTable([]TableColumn{{Name: "team", TypeName: "text"}, {Name: "id", TypeName: "number"}}, func() (TableRowIterator, error) {
		opened++
		return &sliceTableIterator{rows: rows}, nil
	})
	if err != nil { t.Fatal(err) }

	distinct, err := source.DistinctLazy()
	if err != nil { t.Fatalf("DistinctLazy: %v", err) }
	grouped, err := distinct.GroupLazy([]string{"team"}, nil, GroupKindGlobal)
	if err != nil { t.Fatalf("GroupLazy: %v", err) }
	if opened != 0 { t.Fatalf("source opened during planning: %d", opened) }
	plan := grouped.Plan()
	if plan.Operation != "Group" || len(plan.Children) != 1 || plan.Children[0].Operation != "Distinct" {
		t.Fatalf("unexpected Distinct -> Group plan: %#v", plan)
	}

	result, err := grouped.Materialize(NewEvaluationContextWithRowLimit(nil, 128), 0)
	if err != nil { t.Fatalf("materialize Distinct -> Group: %v", err) }
	if opened != 1 { t.Fatalf("source opens = %d, want one", opened) }
	if result.RowCount() != 3 { t.Fatalf("group rows = %d, want 3", result.RowCount()) }
	want := []string{"B", "A", "C"}
	for i, expected := range want {
		value, found := result.rows[i].Field("team")
		text, isText := value.Text()
		if !found || !isText || text != expected {
			t.Fatalf("group %d key = %v found=%t text=%q, want %q", i, value, found, text, expected)
		}
	}
}

func TestDistinctLazyThenGroupLazyBudgetFailureCanRetry(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "team", Value: TextValue("A")}, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "team", Value: TextValue("A")}, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "team", Value: TextValue("B")}, RecordField{Name: "id", Value: NumberFromInt64(2)}),
	}
	source, err := NewLazyTable([]TableColumn{{Name: "team"}, {Name: "id"}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{rows: rows}, nil
	})
	if err != nil { t.Fatal(err) }
	distinct, err := source.DistinctLazy()
	if err != nil { t.Fatal(err) }
	grouped, err := distinct.GroupLazy([]string{"team"}, nil, GroupKindGlobal)
	if err != nil { t.Fatal(err) }

	small := NewEvaluationContextWithRowLimit(nil, 1)
	if _, err := grouped.Materialize(small, 0); !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("small-budget materialization error = %v, want row limit", err)
	}

	large := NewEvaluationContextWithRowLimit(nil, 128)
	result, err := grouped.Materialize(large, 0)
	if err != nil { t.Fatalf("retry with larger context: %v", err) }
	if result.RowCount() != 2 { t.Fatalf("retry group rows = %d, want 2", result.RowCount()) }
}
