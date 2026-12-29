package runtime

import (
	"reflect"
	"testing"
)

func TestTableLineageGraphRevisionEventsPreservesOrderedLifecycle(t *testing.T) {
	impact := TableLineageGraphRevisionImpact{
		AffectedOutputs: []string{"kept", "transient", "new"},
		Before: TableLineageGraph{Roots: []TableLineageRoot{
			{OutputName: "kept", NodeID: "kept"},
			{OutputName: "transient", NodeID: "transient"},
		}},
		After: TableLineageGraph{Roots: []TableLineageRoot{
			{OutputName: "kept", NodeID: "kept"},
			{OutputName: "new", NodeID: "new"},
		}},
		Transitions: []TableLineageGraphDiff{
			{
				AffectedOutputs: []string{"kept", "transient", "new"},
				OutputChanges: []TableLineageOutputChange{
					{OutputName: "transient", ChangeKind: "removed"},
					{OutputName: "new", ChangeKind: "added"},
				},
			},
			{
				AffectedOutputs: []string{"kept", "transient"},
				OutputChanges: []TableLineageOutputChange{
					{OutputName: "kept", ChangeKind: "changed"},
					{OutputName: "transient", ChangeKind: "added"},
				},
			},
		},
	}
	got := TableLineageGraphRevisionEvents(impact)
	want := []TableLineageOutputRevisionEvent{
		{OutputName: "kept", TransitionIndex: 0, BeforeRevision: 0, AfterRevision: 1, PresentBefore: true, PresentAfter: true, ChangeKind: "structural"},
		{OutputName: "transient", TransitionIndex: 0, BeforeRevision: 0, AfterRevision: 1, PresentBefore: true, PresentAfter: false, ChangeKind: "removed"},
		{OutputName: "new", TransitionIndex: 0, BeforeRevision: 0, AfterRevision: 1, PresentBefore: false, PresentAfter: true, ChangeKind: "added"},
		{OutputName: "kept", TransitionIndex: 1, BeforeRevision: 1, AfterRevision: 2, PresentBefore: true, PresentAfter: true, ChangeKind: "changed"},
		{OutputName: "transient", TransitionIndex: 1, BeforeRevision: 1, AfterRevision: 2, PresentBefore: false, PresentAfter: true, ChangeKind: "added"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("revision events mismatch:\n got: %#v\nwant: %#v", got, want)
	}
}

func TestTableLineageGraphRevisionEventsIncludesOutputsOnlyInTransitionDiffs(t *testing.T) {
	impact := TableLineageGraphRevisionImpact{
		Transitions: []TableLineageGraphDiff{{
			AffectedOutputs: []string{"structural"},
			OutputChanges: []TableLineageOutputChange{{OutputName: "semantic", ChangeKind: "changed"}},
		}},
	}
	got := TableLineageGraphRevisionEvents(impact)
	if len(got) != 2 {
		t.Fatalf("got %d events, want 2: %#v", len(got), got)
	}
	if got[0].OutputName != "structural" || got[0].ChangeKind != "structural" {
		t.Fatalf("structural event = %#v", got[0])
	}
	if got[1].OutputName != "semantic" || got[1].ChangeKind != "changed" {
		t.Fatalf("semantic event = %#v", got[1])
	}
}
