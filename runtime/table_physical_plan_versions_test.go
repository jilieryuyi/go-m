package runtime

import (
	"reflect"
	"testing"
	"time"
)

func TestTablePhysicalPlanVersionStoreAppendAndDetach(t *testing.T) {
	store := NewTablePhysicalPlanVersionStore()
	captured := time.Date(2026, 12, 5, 8, 0, 0, 0, time.UTC)
	stats := TableExecutionStatsSnapshot{PhysicalNodes: []TablePhysicalNode{{
		ID: "p1", Iterator: "Filter", LogicalOperations: []string{"Filter"},
		LogicalNodeIDs: []string{"n1"},
		LogicalNodeIDsByOperation: map[string][]string{"Filter": {"n1"}},
	}}}
	first, err := CaptureTablePhysicalPlanSnapshot("v1", "", stats, captured)
	if err != nil { t.Fatal(err) }
	if err := store.Add(first); err != nil { t.Fatal(err) }
	stats.PhysicalNodes[0].Iterator = "mutated"
	stats.PhysicalNodes[0].LogicalNodeIDsByOperation["Filter"][0] = "mutated"
	first.PhysicalNodes[0].LogicalOperations[0] = "mutated"
	got, ok := store.Get("v1")
	if !ok { t.Fatal("v1 not found") }
	if got.PhysicalNodes[0].Iterator != "Filter" || got.PhysicalNodes[0].LogicalNodeIDsByOperation["Filter"][0] != "n1" || got.PhysicalNodes[0].LogicalOperations[0] != "Filter" {
		t.Fatalf("store retained caller mutation: %#v", got)
	}
	got.PhysicalNodes[0].LogicalNodeIDs[0] = "output mutation"
	again, _ := store.Get("v1")
	if again.PhysicalNodes[0].LogicalNodeIDs[0] != "n1" { t.Fatal("Get result aliases stored version") }

	second, err := CaptureTablePhysicalPlanSnapshot("v2", "v1", TableExecutionStatsSnapshot{PhysicalNodes: []TablePhysicalNode{{ID:"p2",Iterator:"Project"}}}, captured.Add(time.Minute))
	if err != nil { t.Fatal(err) }
	if err := store.Add(second); err != nil { t.Fatal(err) }
	third, _ := CaptureTablePhysicalPlanSnapshot("v3", "v1", TableExecutionStatsSnapshot{}, captured.Add(2*time.Minute))
	if err := store.Add(third); err != nil { t.Fatal(err) }
	if got := store.Children("v1"); !reflect.DeepEqual(got, []string{"v2","v3"}) { t.Fatalf("children order: %#v", got) }
	versions := store.Versions()
	if len(versions) != 3 || versions[0].VersionID != "v1" || versions[1].VersionID != "v2" || versions[2].VersionID != "v3" { t.Fatalf("version order: %#v", versions) }
}

func TestTablePhysicalPlanVersionStoreRejectsInvalidVersionGraph(t *testing.T) {
	store := NewTablePhysicalPlanVersionStore()
	cases := []struct{name string; snapshot TablePhysicalPlanSnapshot}{
		{"empty version", TablePhysicalPlanSnapshot{}},
		{"self parent", TablePhysicalPlanSnapshot{VersionID:"x",ParentVersionID:"x"}},
		{"empty physical id", TablePhysicalPlanSnapshot{VersionID:"x",PhysicalNodes:[]TablePhysicalNode{{}}}},
		{"duplicate physical id", TablePhysicalPlanSnapshot{VersionID:"x",PhysicalNodes:[]TablePhysicalNode{{ID:"p"},{ID:"p"}}}},
	}
	for _, tc := range cases {
		t.Run(tc.name,func(t *testing.T){ if err:=store.Add(tc.snapshot); err==nil { t.Fatal("expected validation error") } })
	}
	if err:=store.Add(TablePhysicalPlanSnapshot{VersionID:"child",ParentVersionID:"missing"}); err==nil { t.Fatal("expected missing parent error") }
	if err:=store.Add(TablePhysicalPlanSnapshot{VersionID:"root"}); err!=nil { t.Fatal(err) }
	if err:=store.Add(TablePhysicalPlanSnapshot{VersionID:"root"}); err==nil { t.Fatal("expected duplicate version error") }
}

func TestCaptureTablePhysicalPlanSnapshotDeterministicTimestamp(t *testing.T) {
	when:=time.Date(2026,12,5,9,30,0,0,time.FixedZone("offset",8*60*60))
	got,err:=CaptureTablePhysicalPlanSnapshot("v1","",TableExecutionStatsSnapshot{},when)
	if err!=nil { t.Fatal(err) }
	if !got.CapturedAt.Equal(when) { t.Fatalf("timestamp mismatch: %v",got.CapturedAt) }
}
