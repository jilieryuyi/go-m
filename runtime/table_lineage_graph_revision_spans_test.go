package runtime

import (
	"reflect"
	"testing"
)

func TestTableLineageGraphRevisionSpansClassifiesEndpointAndTransientChanges(t *testing.T) {
	impact := TableLineageGraphRevisionImpact{
		AffectedOutputs: []string{"stable", "added", "removed", "transient"},
		Before: TableLineageGraph{Roots: []TableLineageRoot{
			{OutputName:"stable",NodeID:"s"},{OutputName:"removed",NodeID:"r"},{OutputName:"transient",NodeID:"t"},
		}},
		After: TableLineageGraph{Roots: []TableLineageRoot{
			{OutputName:"stable",NodeID:"s"},{OutputName:"added",NodeID:"a"},{OutputName:"transient",NodeID:"t"},
		}},
		Transitions: []TableLineageGraphDiff{
			{AffectedOutputs: []string{"stable","added","removed","transient"}, OutputChanges: []TableLineageOutputChange{
				{OutputName:"stable",ChangeKind:"changed"},
				{OutputName:"added",ChangeKind:"added"},
				{OutputName:"removed",ChangeKind:"removed"},
				{OutputName:"transient",ChangeKind:"changed"},
			}},
			{AffectedOutputs: []string{"transient"}, OutputChanges: []TableLineageGraphOutputChange{
				{OutputName:"transient",ChangeKind:"changed"},
			}},
		},
		FinalStateAffectedOutputs: []string{"stable"},
	}
	got := TableLineageGraphRevisionSpans(impact)
	if len(got) != 4 { t.Fatalf("got %d spans: %#v",len(got),got) }
	wantNames := []string{"stable","added","removed","transient"}
	wantLifecycle := []string{"changed","added","removed","transient"}
	for i := range got {
		if got[i].OutputName != wantNames[i] || got[i].Lifecycle != wantLifecycle[i] {
			t.Fatalf("span %d = %#v, want %q / %q",i,got[i],wantNames[i],wantLifecycle[i])
		}
		if !reflect.DeepEqual(got[i].TouchedTransitions, []int{0}) && got[i].OutputName != "transient" {
			t.Fatalf("unexpected touched transitions for %q: %v",got[i].OutputName,got[i].TouchedTransitions)
		}
	}
	if !reflect.DeepEqual(got[3].TouchedTransitions, []int{0,1}) {
		t.Fatalf("transient transition indexes = %v, want [0 1]",got[3].TouchedTransitions)
	}
}

func TestTableLineageGraphRevisionSpansReturnsDetachedSlices(t *testing.T) {
	impact := TableLineageGraphRevisionImpact{
		AffectedOutputs: []string{"out"},
		Before: TableLineageGraph{Roots: []TableLineageRoot{{OutputName:"out",NodeID:"n"}}},
		After: TableLineageGraph{Roots: []TableLineageRoot{{OutputName:"out",NodeID:"n"}}},
		Transitions: []TableLineageGraphDiff{{AffectedOutputs:[]string{"out"}}},
	}
	got := TableLineageGraphRevisionSpans(impact)
	got[0].TouchedTransitions[0] = 99
	fresh := TableLineageGraphRevisionSpans(impact)
	if !reflect.DeepEqual(fresh[0].TouchedTransitions, []int{0}) {
		t.Fatalf("result aliases input-derived state: %#v",fresh[0])
	}
}

func TestTableLineageGraphRevisionSpansEmptyImpact(t *testing.T) {
	if got := TableLineageGraphRevisionSpans(TableLineageGraphRevisionImpact{}); len(got) != 0 {
		t.Fatalf("empty impact spans = %#v",got)
	}
}
