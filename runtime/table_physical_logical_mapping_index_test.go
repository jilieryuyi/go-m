package runtime

import (
	"reflect"
	"strings"
	"testing"
)

func TestBuildTablePhysicalLogicalMappingIndexBidirectional(t *testing.T) {
	snapshot := TableExecutionStatsSnapshot{PhysicalNodes: []TablePhysicalNode{
		{ID: "p1", LogicalOperations: []string{"Project", "Filter"}, LogicalNodeIDsByOperation: map[string][]string{
			"Project": {"n2"}, "Filter": {"n1", "n3"},
		}, MappingStatus: "ambiguous"},
		{ID: "p2", LogicalOperations: []string{"Filter", "Sort"}, LogicalNodeIDsByOperation: map[string][]string{
			"Filter": {"n1"},
		}, MappingStatus: "candidate"},
	}}
	index, err := BuildTablePhysicalLogicalMappingIndex(snapshot)
	if err != nil { t.Fatal(err) }
	got := index.PhysicalMappingsForLogicalNode("n1")
	want := []TablePhysicalLogicalMapping{
		{PhysicalNodeID: "p1", LogicalNodeID: "n1", Operation: "Filter", MappingStatus: "ambiguous"},
		{PhysicalNodeID: "p2", LogicalNodeID: "n1", Operation: "Filter", MappingStatus: "candidate"},
	}
	if !reflect.DeepEqual(got, want) { t.Fatalf("reverse lookup mismatch: %#v", got) }
	physical := index.LogicalMappingsForPhysicalNode("p1")
	if len(physical) != 3 { t.Fatalf("expected three operation mappings, got %#v", physical) }
	if physical[0].Operation != "Filter" || physical[0].MappingStatus != "ambiguous" { t.Fatalf("unexpected first mapping: %#v", physical[0]) }
	if physical[2].Operation != "Project" { t.Fatalf("unexpected project mapping: %#v", physical[2]) }
	physical[0].Operation = "mutated"
	if index.LogicalMappingsForPhysicalNode("p1")[0].Operation != "Filter" { t.Fatal("lookup result aliases index") }
	if got := index.PhysicalMappingsForLogicalNode("missing"); got == nil || len(got) != 0 { t.Fatalf("unknown lookup must return empty non-nil slice: %#v", got) }
}

func TestBuildTablePhysicalLogicalMappingIndexUnmapped(t *testing.T) {
	index, err := BuildTablePhysicalLogicalMappingIndex(TableExecutionStatsSnapshot{PhysicalNodes: []TablePhysicalNode{
		{ID: "p0", LogicalOperations: []string{"Filter"}, MappingStatus: "unmapped"},
	}})
	if err != nil { t.Fatal(err) }
	got := index.LogicalMappingsForPhysicalNode("p0")
	want := []TablePhysicalLogicalMapping{{PhysicalNodeID: "p0", Operation: "Filter", MappingStatus: "unmapped"}}
	if !reflect.DeepEqual(got, want) { t.Fatalf("unmapped entry mismatch: %#v", got) }
}

func TestBuildTablePhysicalLogicalMappingIndexRejectsInvalidIdentity(t *testing.T) {
	cases := []struct{name string; nodes []TablePhysicalNode; want string}{
		{"empty physical", []TablePhysicalNode{{LogicalOperations: []string{"Filter"}}}, "empty physical"},
		{"duplicate physical", []TablePhysicalNode{{ID:"p",LogicalOperations:[]string{"Filter"}},{ID:"p",LogicalOperations:[]string{"Project"}}}, "duplicate physical"},
		{"empty operation", []TablePhysicalNode{{ID:"p",LogicalOperations:[]string{""}}}, "empty operation"},
		{"empty logical", []TablePhysicalNode{{ID:"p",LogicalOperations:[]string{"Filter"},LogicalNodeIDsByOperation:map[string][]string{"Filter":{""}}}}, "empty logical"},
	}
	for _, tc := range cases {
		t.Run(tc.name,func(t *testing.T){
			_,err:=BuildTablePhysicalLogicalMappingIndex(TableExecutionStatsSnapshot{PhysicalNodes:tc.nodes})
			if err==nil || !strings.Contains(err.Error(),tc.want) { t.Fatalf("expected %q error, got %v",tc.want,err) }
		})
	}
}
