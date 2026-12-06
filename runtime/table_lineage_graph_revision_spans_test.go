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
			{AffectedOutputs: []string{"transient"}, OutputChanges: []TableLineageOutputChange{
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


func TestTableLineageGraphRevisionSpansPreservesPresenceGaps(t *testing.T) {
	impact := TableLineageGraphRevisionImpact{
		AffectedOutputs: []string{"out"},
		Before: TableLineageGraph{Roots: []TableLineageRoot{{OutputName: "out", NodeID: "out_v0"}}},
		After:  TableLineageGraph{Roots: []TableLineageRoot{{OutputName: "out", NodeID: "out_v2"}}},
		Transitions: []TableLineageGraphDiff{
			{AffectedOutputs: []string{"out"}, OutputChanges: []TableLineageOutputChange{{OutputName: "out", ChangeKind: "removed"}}},
			{AffectedOutputs: []string{"out"}, OutputChanges: []TableLineageOutputChange{{OutputName: "out", ChangeKind: "added"}}},
		},
		FinalStateAffectedOutputs: nil,
	}

	got := TableLineageGraphRevisionSpans(impact)
	if len(got) != 1 {
		t.Fatalf("got %d spans, want 1: %#v", len(got), got)
	}
	span := got[0]
	if span.Lifecycle != string(TableLineageOutputTransient) {
		t.Fatalf("lifecycle = %q, want transient", span.Lifecycle)
	}
	if span.FirstRevision != 0 || span.LastRevision != 2 {
		t.Fatalf("presence bounds = [%d,%d], want [0,2]", span.FirstRevision, span.LastRevision)
	}
	if !reflect.DeepEqual(span.PresentRevisions, []int{0, 2}) {
		t.Fatalf("present revisions = %v, want [0 2]", span.PresentRevisions)
	}
	if !reflect.DeepEqual(span.TouchedTransitions, []int{0, 1}) {
		t.Fatalf("touched transitions = %v, want [0 1]", span.TouchedTransitions)
	}
}

func TestTableLineageGraphRevisionSpansPresenceTimelineIsDetached(t *testing.T) {
	impact := TableLineageGraphRevisionImpact{
		AffectedOutputs: []string{"out"},
		Before: TableLineageGraph{Roots: []TableLineageRoot{{OutputName: "out", NodeID: "out"}}},
		After: TableLineageGraph{Roots: []TableLineageRoot{{OutputName: "out", NodeID: "out"}}},
		Transitions: []TableLineageGraphDiff{{AffectedOutputs: []string{"out"}}},
	}
	got := TableLineageGraphRevisionSpans(impact)
	got[0].PresentRevisions[0] = 99
	fresh := TableLineageGraphRevisionSpans(impact)
	if !reflect.DeepEqual(fresh[0].PresentRevisions, []int{0, 1}) {
		t.Fatalf("presence timeline aliases internal state: %v", fresh[0].PresentRevisions)
	}
}


func TestTableLineageGraphRevisionSpansSeparatesStructuralTouchesFromOutputChanges(t *testing.T) {
	impact := TableLineageGraphRevisionImpact{
		AffectedOutputs: []string{"structural", "semantic"},
		Before: TableLineageGraph{Roots: []TableLineageRoot{
			{OutputName: "structural", NodeID: "s"},
			{OutputName: "semantic", NodeID: "m"},
		}},
		After: TableLineageGraph{Roots: []TableLineageRoot{
			{OutputName: "structural", NodeID: "s"},
			{OutputName: "semantic", NodeID: "m2"},
		}},
		Transitions: []TableLineageGraphDiff{{
			AffectedOutputs: []string{"structural", "semantic"},
			OutputChanges: []TableLineageOutputChange{{OutputName: "semantic", ChangeKind: "changed"}},
		}},
		FinalStateAffectedOutputs: []string{"semantic"},
	}
	got := TableLineageGraphRevisionSpans(impact)
	if len(got) != 2 {
		t.Fatalf("got %d spans, want 2", len(got))
	}
	if !reflect.DeepEqual(got[0].TouchedTransitions, []int{0}) || len(got[0].OutputChangeTransitions) != 0 {
		t.Fatalf("structural-only span = %#v", got[0])
	}
	if !reflect.DeepEqual(got[1].TouchedTransitions, []int{0}) || !reflect.DeepEqual(got[1].OutputChangeTransitions, []int{0}) {
		t.Fatalf("semantic-change span = %#v", got[1])
	}
}
