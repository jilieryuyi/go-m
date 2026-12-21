package runtime

import (
	"errors"
	"strings"
	"testing"
)

type closeMatrixAccumulator struct {
	addCalls int
	resultCalls int
	closeCalls int
	closeErr error
	closePanic any
}
func (a *closeMatrixAccumulator) Add(Value,*EvaluationContext) error {
	a.addCalls++
	return nil
}
func (a *closeMatrixAccumulator) Result(*EvaluationContext)(Value,error) {
	a.resultCalls++
	return NumberFromInt64(1),nil
}
func (a *closeMatrixAccumulator) Close() error {
	a.closeCalls++
	if a.closePanic != nil {
		panic(a.closePanic)
	}
	return a.closeErr
}

func TestGroupIncrementalAggregatesEveryAccumulatorAndSourceCloseFailure(t *testing.T) {
	row:=mustRecord(t,RecordField{Name:"key",Value:TextValue("group")})
	sourceCloseErr:=errors.New("source iterator cleanup failed")
	firstCloseErr:=errors.New("first accumulator cleanup failed")
	secondCloseErr:=errors.New("second accumulator cleanup failed")
	sourceIterator:=&lifecycleGroupIterator{rows:[]Value{row},closeErr:sourceCloseErr}
	source,err:=NewLazyTable([]TableColumn{{Name:"key",TypeName:"text"}},func()(TableRowIterator,error){
		return sourceIterator,nil
	})
	if err!=nil { t.Fatal(err) }

	first:=&closeMatrixAccumulator{closeErr:firstCloseErr}
	second:=&closeMatrixAccumulator{closeErr:secondCloseErr}
	result,gotErr:=source.GroupIncremental(NewEvaluationContext(),[]string{"key"},[]IncrementalTableAggregation{
		{Name:"first",NewAccumulator:func()TableAccumulator{return first}},
		{Name:"second",NewAccumulator:func()TableAccumulator{return second}},
	},GroupKindLocal)

	if result!=nil { t.Fatalf("result=%#v, want nil after cleanup failures",result) }
	for name,want:=range map[string]error{
		"source":sourceCloseErr,
		"first accumulator":firstCloseErr,
		"second accumulator":secondCloseErr,
	} {
		if !errors.Is(gotErr,want) { t.Errorf("error %s (%v) missing from aggregate error: %v",name,want,gotErr) }
	}
	for name,acc:=range map[string]*closeMatrixAccumulator{"first":first,"second":second} {
		if acc.addCalls!=1||acc.resultCalls!=1||acc.closeCalls!=1 {
			t.Errorf("%s lifecycle Add=%d Result=%d Close=%d, want 1/1/1",name,acc.addCalls,acc.resultCalls,acc.closeCalls)
		}
	}
	if sourceIterator.closeCalls!=1 {
		t.Fatalf("source Close calls=%d, want exactly once",sourceIterator.closeCalls)
	}
}

func TestGroupIncrementalContinuesClosingAccumulatorsAfterEarlierCloseFailure(t *testing.T) {
	row:=mustRecord(t,RecordField{Name:"key",Value:TextValue("group")})
	firstCloseErr:=errors.New("first reverse-order close failed")
	sourceIterator:=&lifecycleGroupIterator{rows:[]Value{row}}
	source,err:=NewLazyTable([]TableColumn{{Name:"key"}},func()(TableRowIterator,error){return sourceIterator,nil})
	if err!=nil { t.Fatal(err) }

	created:=make([]*closeMatrixAccumulator,0,3)
	aggregations:=make([]IncrementalTableAggregation,0,3)
	for i:=0;i<3;i++ {
		index:=i
		aggregations=append(aggregations,IncrementalTableAggregation{
			Name:[]string{"a","b","c"}[i],
			NewAccumulator:func()TableAccumulator{
				acc:=&closeMatrixAccumulator{}
				if index==2 { acc.closeErr=firstCloseErr }
				created=append(created,acc)
				return acc
			},
		})
	}
	result,gotErr:=source.GroupIncremental(NewEvaluationContext(),[]string{"key"},aggregations,GroupKindLocal)
	if result!=nil { t.Fatalf("result=%#v, want nil after accumulator close failure",result) }
	if !errors.Is(gotErr,firstCloseErr) { t.Fatalf("error=%v, want %v",gotErr,firstCloseErr) }
	if len(created)!=3 { t.Fatalf("created accumulators=%d, want 3",len(created)) }
	for i,acc:=range created {
		if acc.closeCalls!=1 { t.Errorf("accumulator %d Close calls=%d, want exactly once",i,acc.closeCalls) }
	}
}


func TestGroupIncrementalClosesPreviouslyAcceptedAccumulatorsWhenFactoryPanics(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "key", Value: TextValue("group")})
	sourceIterator := &lifecycleGroupIterator{rows: []Value{row}}
	source, err := NewLazyTable([]TableColumn{{Name: "key", TypeName: "text"}}, func() (TableRowIterator, error) {
		return sourceIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	accepted := &closeMatrixAccumulator{}
	result, gotErr := source.GroupIncremental(NewEvaluationContext(), []string{"key"}, []IncrementalTableAggregation{
		{Name: "accepted", NewAccumulator: func() TableAccumulator { return accepted }},
		{Name: "panics", NewAccumulator: func() TableAccumulator { panic("factory boom") }},
	}, GroupKindLocal)

	if result != nil {
		t.Fatalf("result=%#v, want nil after factory panic", result)
	}
	if gotErr == nil || !strings.Contains(gotErr.Error(), "factory panicked: factory boom") {
		t.Fatalf("error=%v, want recovered factory panic", gotErr)
	}
	if accepted.closeCalls != 1 {
		t.Fatalf("accepted accumulator Close calls=%d, want exactly one", accepted.closeCalls)
	}
	if accepted.addCalls != 0 || accepted.resultCalls != 0 {
		t.Fatalf("accepted accumulator Add=%d Result=%d, want neither callback after factory panic", accepted.addCalls, accepted.resultCalls)
	}
	if sourceIterator.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want exactly one", sourceIterator.closeCalls)
	}
}

func TestGroupIncrementalClosesPreviouslyAcceptedAccumulatorsWhenLaterFactoryReturnsNil(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "key", Value: TextValue("group")})
	sourceIterator := &lifecycleGroupIterator{rows: []Value{row}}
	source, err := NewLazyTable([]TableColumn{{Name: "key", TypeName: "text"}}, func() (TableRowIterator, error) {
		return sourceIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	accepted := &closeMatrixAccumulator{}
	result, gotErr := source.GroupIncremental(NewEvaluationContext(), []string{"key"}, []IncrementalTableAggregation{
		{Name: "accepted", NewAccumulator: func() TableAccumulator { return accepted }},
		{Name: "nil", NewAccumulator: func() TableAccumulator { return nil }},
	}, GroupKindLocal)

	if result != nil {
		t.Fatalf("result=%#v, want nil after nil factory result", result)
	}
	if gotErr == nil || !strings.Contains(gotErr.Error(), "factory returned nil") {
		t.Fatalf("error=%v, want nil-factory error", gotErr)
	}
	if accepted.closeCalls != 1 {
		t.Fatalf("accepted accumulator Close calls=%d, want exactly one", accepted.closeCalls)
	}
	if sourceIterator.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want exactly one", sourceIterator.closeCalls)
	}
}


func TestGroupIncrementalClosesEarlierGroupAccumulatorsWhenLaterFactoryPanics(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("first")}),
		mustRecord(t, RecordField{Name: "key", Value: TextValue("second")}),
	})
	if err != nil {
		t.Fatal(err)
	}

	accepted := &closeMatrixAccumulator{}
	factoryCalls := 0
	result, gotErr := source.GroupIncremental(NewEvaluationContext(), []string{"key"}, []IncrementalTableAggregation{{
		Name: "value",
		NewAccumulator: func() TableAccumulator {
			factoryCalls++
			if factoryCalls == 1 {
				return accepted
			}
			panic("second group factory boom")
		},
	}}, GroupKindLocal)

	if result != nil {
		t.Fatalf("result=%#v, want nil after later-group factory panic", result)
	}
	if gotErr == nil || !strings.Contains(gotErr.Error(), "factory panicked: second group factory boom") {
		t.Fatalf("error=%v, want recovered later-group factory panic", gotErr)
	}
	if factoryCalls != 2 {
		t.Fatalf("factory calls=%d, want 2", factoryCalls)
	}
	if accepted.addCalls != 1 || accepted.resultCalls != 0 || accepted.closeCalls != 1 {
		t.Fatalf("earlier group accumulator Add=%d Result=%d Close=%d, want 1/0/1", accepted.addCalls, accepted.resultCalls, accepted.closeCalls)
	}
}


func TestGroupIncrementalContinuesClosingAfterAccumulatorClosePanic(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "key", Value: TextValue("group")})
	sourceIterator := &lifecycleGroupIterator{rows: []Value{row}}
	source, err := NewLazyTable([]TableColumn{{Name: "key", TypeName: "text"}}, func() (TableRowIterator, error) {
		return sourceIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	first := &closeMatrixAccumulator{}
	second := &closeMatrixAccumulator{closePanic: "second accumulator close boom"}
	result, gotErr := source.GroupIncremental(NewEvaluationContext(), []string{"key"}, []IncrementalTableAggregation{
		{Name: "first", NewAccumulator: func() TableAccumulator { return first }},
		{Name: "second", NewAccumulator: func() TableAccumulator { return second }},
	}, GroupKindLocal)

	if result != nil {
		t.Fatalf("result=%#v, want nil after accumulator Close panic", result)
	}
	if gotErr == nil || !strings.Contains(gotErr.Error(), "Close panicked: second accumulator close boom") {
		t.Fatalf("error=%v, want recovered accumulator Close panic", gotErr)
	}
	if first.closeCalls != 1 || second.closeCalls != 1 {
		t.Fatalf("accumulator Close calls first/second=%d/%d, want 1/1 despite panic", first.closeCalls, second.closeCalls)
	}
	if sourceIterator.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want exactly one", sourceIterator.closeCalls)
	}
}
