package runtime

import (
	"reflect"
	"testing"
)

func TestSummarizeTablePhysicalMappingsByOperation(t *testing.T) {
	snapshot := TableExecutionStatsSnapshot{PhysicalNodes: []TablePhysicalNode{
		{ID: "p0", Iterator: "Filter", LogicalOperations: []string{"Filter"}, LogicalNodeIDsByOperation: map[string][]string{"Filter": {"f1"}}, MappingStatus: "exact"},
		{ID: "p1", Iterator: "Fused", LogicalOperations: []string{"Filter", "Project"}, LogicalNodeIDsByOperation: map[string][]string{"Filter": {"f1", "f2"}, "Project": {"p1"}}, MappingStatus: "ambiguous"},
		{ID: "p2", Iterator: "Transform", LogicalOperations: []string{"Project", "Sort"}, LogicalNodeIDsByOperation: map[string][]string{"Project": {"p2"}}, MappingStatus: "candidate"},
	}}
	got := SummarizeTablePhysicalMappingsByOperation(snapshot)
	want := []TablePhysicalOperationMapping{
		{Operation: "Filter", PhysicalNodes: 2, Exact: 1, Ambiguous: 1, CandidateNodeIDs: []string{"f1", "f2"}},
		{Operation: "Project", PhysicalNodes: 2, Candidate: 2, CandidateNodeIDs: []string{"p1", "p2"}},
		{Operation: "Sort", PhysicalNodes: 1, Unmapped: 1},
	}
	if !reflect.DeepEqual(got, want) { t.Fatalf("summary mismatch\n got: %#v\nwant: %#v", got, want) }
	got[0].CandidateNodeIDs[0] = "mutated"
	again := SummarizeTablePhysicalMappingsByOperation(snapshot)
	if again[0].CandidateNodeIDs[0] != "f1" { t.Fatal("summary aliases prior result") }
}

func TestSummarizeTablePhysicalMappingsByOperationEmpty(t *testing.T) {
	if got := SummarizeTablePhysicalMappingsByOperation(TableExecutionStatsSnapshot{}); len(got) != 0 {
		t.Fatalf("expected empty summary, got %#v", got)
	}
}
