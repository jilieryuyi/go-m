package runtime

import (
	"errors"
	"testing"
)

type groupCloseFailureIterator struct {
	closeErr error
	closeCalls int
}
func (it *groupCloseFailureIterator) Next(*EvaluationContext) (Value,bool,error) {
	return Value{},false,nil
}
func (it *groupCloseFailureIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func TestGroupLazyReplaysExplicitInnerCloseFailureOnNext(t *testing.T) {
	closeErr:=errors.New("group output close failure")
	inner:=&groupCloseFailureIterator{closeErr:closeErr}
	iterator:=&groupLazyIterator{
		inner:inner,
		initialized:true,
		source:&Table{},
		keys:[]string{"key"},
		aggregations:[]TableAggregation{{Name:"count"}},
	}
	if err:=iterator.Close(); !errors.Is(err,closeErr) {
		t.Fatalf("Close() = %v, want inner close failure",err)
	}
	for i:=0;i<2;i++ {
		_,ok,err:=iterator.Next(NewEvaluationContext())
		if ok||!errors.Is(err,closeErr) {
			t.Fatalf("Next #%d = (ok=%v, err=%v), want replayed close failure",i+1,ok,err)
		}
	}
	if inner.closeCalls!=1 { t.Fatalf("inner Close calls=%d, want 1",inner.closeCalls) }
	if iterator.inner!=nil||iterator.source!=nil||iterator.keys!=nil||iterator.aggregations!=nil {
		t.Fatal("GroupLazy retained owned iterator or plan references after Close")
	}
}

func TestGroupLazyExplicitCloseBeforeInitializationReleasesPlanReferences(t *testing.T) {
	source := &Table{columns: []TableColumn{{Name: "key"}}}
	aggregation := TableAggregation{
		Name: "count",
		Function: FunctionValue(NewNativeFunction("count", func([]Value, *EvaluationContext) (Value, error) {
			return NumberFromInt64(0), nil
		})),
		InputColumns: []string{"value"},
	}
	comparer := FunctionValue(NewNativeFunction("compare", func([]Value, *EvaluationContext) (Value, error) {
		return BooleanValue(true), nil
	}))
	iterator := &groupLazyIterator{
		source: source,
		keys: []string{"key"},
		aggregations: []TableAggregation{aggregation},
		kind: GroupKindGlobal,
		comparer: comparer,
		stats: &TableExecutionStats{},
		nodeID: "group-lazy-close-before-init",
	}

	if iterator.initialized {
		t.Fatal("test iterator unexpectedly initialized")
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close before initialization = %v", err)
	}
	if !iterator.closed || iterator.source != nil || iterator.keys != nil ||
		iterator.aggregations != nil || iterator.comparer.IsValid() ||
		iterator.stats != nil || iterator.nodeID != "" || iterator.inner != nil {
		t.Fatal("Close before initialization retained GroupLazy plan references")
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || err == nil {
		t.Fatalf("Next after pre-initialization Close = (ok=%t, err=%v), want closed error", ok, err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("repeated Close = %v, want idempotent success", err)
	}
}
