package runtime

import (
	"reflect"
	"testing"
	"time"
)

func TestDiffTablePhysicalPlanSnapshots(t *testing.T) {
	before:=TablePhysicalPlanSnapshot{VersionID:"v1",PhysicalNodes:[]TablePhysicalNode{
		{ID:"keep",Iterator:"Filter",LogicalOperations:[]string{"Filter"},LogicalNodeIDs:[]string{"n1"},LogicalNodeIDsByOperation:map[string][]string{"Filter":{"n1"}},MappingStatus:"exact"},
		{ID:"change",Iterator:"Project",LogicalOperations:[]string{"Project"},LogicalNodeIDsByOperation:map[string][]string{"Project":{"p1"}},MappingStatus:"candidate"},
		{ID:"old",Iterator:"Sort",LogicalOperations:[]string{"Sort"},LogicalNodeIDs:[]string{"s1"},MappingStatus:"exact"},
	}}
	after:=TablePhysicalPlanSnapshot{VersionID:"v2",PhysicalNodes:[]TablePhysicalNode{
		{ID:"keep",Iterator:"Filter",LogicalOperations:[]string{"Filter"},LogicalNodeIDs:[]string{"n1"},LogicalNodeIDsByOperation:map[string][]string{"Filter":{"n1"}},MappingStatus:"exact"},
		{ID:"change",Iterator:"HashProject",LogicalOperations:[]string{"Project","Buffer"},LogicalNodeIDsByOperation:map[string][]string{"Project":{"p2"}},MappingStatus:"ambiguous"},
		{ID:"new",Iterator:"Sort",LogicalOperations:[]string{"Sort"},LogicalNodeIDs:[]string{"s1"},MappingStatus:"exact"},
		{ID:"added",Iterator:"Take"},
	}}
	got,err:=DiffTablePhysicalPlanSnapshots(before,after);if err!=nil{t.Fatal(err)}
	if len(got.AddedNodes)!=2||len(got.RemovedNodes)!=1||len(got.ChangedNodes)!=1 {t.Fatalf("unexpected diff: %#v",got)}
	if got.ChangedNodes[0].NodeID!="change" {t.Fatalf("changed node: %#v",got.ChangedNodes)}
	want:=[]string{"iterator","logicalOperations","logicalNodeMappings","mappingStatus"}
	if !reflect.DeepEqual(got.ChangedNodes[0].Changes,want){t.Fatalf("change categories: %#v",got.ChangedNodes[0].Changes)}
	if len(got.IdentityChanges)!=1||got.IdentityChanges[0].BeforeNodeID!="old"||got.IdentityChanges[0].AfterNodeID!="new" {t.Fatalf("identity changes: %#v",got.IdentityChanges)}
}

func TestDiffTablePhysicalPlanSnapshotsIgnoresRuntimeAndOrdering(t *testing.T) {
	a:=TablePhysicalPlanSnapshot{VersionID:"a",CapturedAt:timeValue(1),PhysicalNodes:[]TablePhysicalNode{{ID:"p",Iterator:"Fused",LogicalOperations:[]string{"Sort","Filter"},LogicalNodeIDs:[]string{"b","a"},MappingStatus:"candidate"}}}
	b:=TablePhysicalPlanSnapshot{VersionID:"b",CapturedAt:timeValue(99),PhysicalNodes:[]TablePhysicalNode{{ID:"p",Iterator:"Fused",LogicalOperations:[]string{"Filter","Sort"},LogicalNodeIDs:[]string{"a","b"},MappingStatus:"candidate"}}}
	got,err:=DiffTablePhysicalPlanSnapshots(a,b);if err!=nil{t.Fatal(err)}
	if len(got.AddedNodes)+len(got.RemovedNodes)+len(got.ChangedNodes)!=0 {t.Fatalf("expected structural no-op, got %#v",got)}
}

func TestDiffTablePhysicalPlanSnapshotsDetachesAndValidates(t *testing.T) {
	a:=TablePhysicalPlanSnapshot{VersionID:"a",PhysicalNodes:[]TablePhysicalNode{{ID:"p",Iterator:"Filter",LogicalOperations:[]string{"Filter"},LogicalNodeIDsByOperation:map[string][]string{"Filter":{"x"}}}}}
	b:=TablePhysicalPlanSnapshot{VersionID:"b",PhysicalNodes:[]TablePhysicalNode{{ID:"p",Iterator:"Project"}}}
	got,err:=DiffTablePhysicalPlanSnapshots(a,b);if err!=nil{t.Fatal(err)}
	got.ChangedNodes[0].Before.LogicalOperations[0]="mutated"
	if a.PhysicalNodes[0].LogicalOperations[0]!="Filter"{t.Fatal("diff aliases input snapshot")}
	if _,err:=DiffTablePhysicalPlanSnapshots(TablePhysicalPlanSnapshot{},b);err==nil{t.Fatal("expected invalid before snapshot")}
}

func timeValue(seconds int64) time.Time { return time.Unix(seconds,0) }
