package runtime

import (
	"fmt"
	"testing"
)

func TestJoinOrderSignatureWorkspaceReleasesOversizedScratch(t *testing.T) {
	workspace := new(joinOrderSignatureWorkspace)
	large := joinOrderDPState{
		rows: 100000,
		distinct: make(map[string]uint64, joinOrderSignatureWorkspaceMaxRetainedEntries+1),
		maxFrequency: make(map[string]uint64, joinOrderSignatureWorkspaceMaxRetainedEntries+1),
		valueFrequency: map[string]map[string]uint64{
			"distribution": make(map[string]uint64, joinOrderSignatureWorkspaceMaxRetainedEntries+1),
		},
	}
	for i := 0; i <= joinOrderSignatureWorkspaceMaxRetainedEntries; i++ {
		key := fmt.Sprintf("key-%05d", i)
		large.distinct[key] = uint64(i + 1)
		large.maxFrequency[key] = uint64(i + 2)
		large.valueFrequency["distribution"][fmt.Sprintf("value-%05d", i)] = uint64(i + 1)
	}
	largeSignature := workspace.signature(large)
	if largeSignature == "" {
		t.Fatal("large state produced an empty signature")
	}
	if want := joinOrderStateSignature(large); largeSignature != want {
		t.Fatal("workspace signature differs from fresh signature for oversized state")
	}
	if workspace.keys != nil {
		t.Fatalf("oversized key scratch retained: len=%d cap=%d", len(workspace.keys), cap(workspace.keys))
	}
	if workspace.values != nil {
		t.Fatalf("oversized value scratch retained: len=%d cap=%d", len(workspace.values), cap(workspace.values))
	}

	small := joinOrderDPState{
		rows: 10,
		distinct: map[string]uint64{"id": 5},
		valueFrequency: map[string]map[string]uint64{
			"status": {"active": 8, "inactive": 2},
		},
	}
	smallSignature := workspace.signature(small)
	if smallSignature == "" {
		t.Fatal("small state produced an empty signature after oversized-state release")
	}
	if want := joinOrderStateSignature(small); smallSignature != want {
		t.Fatal("workspace signature differs from fresh signature after oversized-state release")
	}
	if len(workspace.keys) != 0 || len(workspace.values) != 0 {
		t.Fatalf("scratch slices must be reset after reuse: keys=%d values=%d", len(workspace.keys), len(workspace.values))
	}
	if cap(workspace.keys) > joinOrderSignatureWorkspaceMaxRetainedEntries ||
		cap(workspace.values) > joinOrderSignatureWorkspaceMaxRetainedEntries {
		t.Fatalf("workspace retained oversized capacity after reuse: keys=%d values=%d",
			cap(workspace.keys), cap(workspace.values))
	}
}

func TestJoinOrderSignatureWorkspaceClearsRetainedBackingArrays(t *testing.T) {
	workspace := new(joinOrderSignatureWorkspace)
	state := joinOrderDPState{
		rows: 1000,
		distinct: map[string]uint64{
			"customer-key": 500,
			"region-key": 20,
		},
		maxFrequency: map[string]uint64{
			"customer-key": 10,
			"region-key": 4,
			"max-only-key": 3,
		},
		valueFrequency: map[string]map[string]uint64{
			"customer-key": {
				"customer-value-a": 7,
				"customer-value-b": 3,
				"customer-value-c": 1,
			},
			"region-key": {
				"region-value-a": 15,
				"region-value-b": 5,
			},
		},
	}
	if got, want := workspace.signature(state), joinOrderStateSignature(state); got != want {
		t.Fatal("reused workspace changed canonical signature")
	}
	if len(workspace.keys) != 0 || len(workspace.values) != 0 {
		t.Fatalf("workspace slices must be reset: keys=%d values=%d", len(workspace.keys), len(workspace.values))
	}
	for index, key := range workspace.keys[:cap(workspace.keys)] {
		if key != "" {
			t.Fatalf("retained key backing slot %d still references %q", index, key)
		}
	}
	for index, value := range workspace.values[:cap(workspace.values)] {
		if value != "" {
			t.Fatalf("retained value backing slot %d still references %q", index, value)
		}
	}
}
