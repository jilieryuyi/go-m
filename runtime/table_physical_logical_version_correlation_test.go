package runtime

import (
	"reflect"
	"testing"
)

func TestCorrelateTablePhysicalLogicalVersions(t *testing.T) {
	before:=TablePhysicalPlanSnapshot{VersionID:"v1",PhysicalNodes:[]TablePhysicalNode{
		{ID:"p-old",Iterator:"Filter",LogicalOperations:[]string{"Filter"},LogicalNodeIDsByOperation:map[string][]string{"Filter":{"n1"}},MappingStatus:"exact"},
		{ID:"p-stable",Iterator:"Project",LogicalOperations:[]string{"Project"},LogicalNodeIDsByOperation:map[string][]string{"Project":{"n2"}},MappingStatus:"exact"},
		{ID:"p-remove",Iterator:"Sort",LogicalOperations:[]string{"Sort"},LogicalNodeIDsByOperation:map[string][]string{"Sort":{"n3"}},MappingStatus:"candidate"},
	}}
	after:=TablePhysicalPlanSnapshot{VersionID:"v2",PhysicalNodes:[]TablePhysicalNode{
		{ID:"p-new",Iterator:"Filter",LogicalOperations:[]string{"Filter"},LogicalNodeIDsByOperation:map[string][]string{"Filter":{"n1"}},MappingStatus:"exact"},
		{ID:"p-stable",Iterator:"Project",LogicalOperations:[]string{"Project"},LogicalNodeIDsByOperation:map[string][]string{"Project":{"n2"}},MappingStatus:"exact"},
		{ID:"p-added",Iterator:"Group",LogicalOperations:[]string{"Group"},LogicalNodeIDsByOperation:map[string][]string{"Group":{"n4"}},MappingStatus:"candidate"},
	}}
	got,err:=CorrelateTablePhysicalLogicalVersions(before,after);if err!=nil{t.Fatal(err)}
	want:=[]TablePhysicalLogicalVersionCorrelation{
		{LogicalNodeID:"n1",Operation:"Filter",BeforePhysicalIDs:[]string{"p-old"},AfterPhysicalIDs:[]string{"p-new"},BeforeMappingStatus:"exact",AfterMappingStatus:"exact",Change:"relocated",Confidence:"exact"},
		{LogicalNodeID:"n2",Operation:"Project",BeforePhysicalIDs:[]string{"p-stable"},AfterPhysicalIDs:[]string{"p-stable"},BeforeMappingStatus:"exact",AfterMappingStatus:"exact",Change:"stable",Confidence:"exact"},
		{LogicalNodeID:"n3",Operation:"Sort",BeforePhysicalIDs:[]string{"p-remove"},BeforeMappingStatus:"candidate",Change:"removed",Confidence:"partial"},
		{LogicalNodeID:"n4",Operation:"Group",AfterPhysicalIDs:[]string{"p-added"},AfterMappingStatus:"candidate",Change:"added",Confidence:"partial"},
	}
	if !reflect.DeepEqual(got.Correlations,want){t.Fatalf("correlations mismatch\n got: %#v\nwant: %#v",got.Correlations,want)}
}

func TestCorrelateTablePhysicalLogicalVersionsAmbiguityAndFusion(t *testing.T) {
	before:=TablePhysicalPlanSnapshot{VersionID:"a",PhysicalNodes:[]TablePhysicalNode{
		{ID:"fused",Iterator:"Fused",LogicalOperations:[]string{"Filter","Project"},LogicalNodeIDsByOperation:map[string][]string{"Filter":{"n1","n2"},"Project":{"n3"}},MappingStatus:"ambiguous"},
	}}
	after:=TablePhysicalPlanSnapshot{VersionID:"b",PhysicalNodes:[]TablePhysicalNode{
		{ID:"p1",Iterator:"Filter",LogicalOperations:[]string{"Filter"},LogicalNodeIDsByOperation:map[string][]string{"Filter":{"n1"}},MappingStatus:"candidate"},
		{ID:"p2",Iterator:"Project",LogicalOperations:[]string{"Project"},LogicalNodeIDsByOperation:map[string][]string{"Project":{"n3"}},MappingStatus:"exact"},
	}}
	got,err:=CorrelateTablePhysicalLogicalVersions(before,after);if err!=nil{t.Fatal(err)}
	for _,item:=range got.Correlations {if item.LogicalNodeID=="n1"&&item.Confidence!="ambiguous"{t.Fatalf("ambiguity was upgraded: %#v",item)}}
}

func TestCorrelateTablePhysicalLogicalVersionsRejectsInvalidSnapshot(t *testing.T) {
	_,err:=CorrelateTablePhysicalLogicalVersions(TablePhysicalPlanSnapshot{},TablePhysicalPlanSnapshot{VersionID:"v2"})
	if err==nil{t.Fatal("expected invalid snapshot error")}
}
