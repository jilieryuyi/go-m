package runtime

import (
	"fmt"
	"reflect"
	"sort"
)

// TablePhysicalPlanNodeChange describes a node-level structural change between
// two physical-plan snapshots. Before/After are detached node values.
type TablePhysicalPlanNodeChange struct {
	NodeID  string            `json:"nodeId"`
	Before  *TablePhysicalNode `json:"before,omitempty"`
	After   *TablePhysicalNode `json:"after,omitempty"`
	Changes []string           `json:"changes,omitempty"`
}

// TablePhysicalPlanIdentityChange is a conservative structural match between
// different physical IDs. It is a hint, not proof that two iterators are the
// same runtime object.
type TablePhysicalPlanIdentityChange struct {
	BeforeNodeID string `json:"beforeNodeId"`
	AfterNodeID  string `json:"afterNodeId"`
	Reason       string `json:"reason"`
}

// TablePhysicalPlanDiff is a deterministic structural comparison of two
// physical-plan snapshots. Runtime counters and capture timestamps are ignored.
type TablePhysicalPlanDiff struct {
	BeforeVersionID string `json:"beforeVersionId"`
	AfterVersionID  string `json:"afterVersionId"`
	AddedNodes      []TablePhysicalPlanNodeChange `json:"addedNodes,omitempty"`
	RemovedNodes    []TablePhysicalPlanNodeChange `json:"removedNodes,omitempty"`
	ChangedNodes    []TablePhysicalPlanNodeChange `json:"changedNodes,omitempty"`
	IdentityChanges []TablePhysicalPlanIdentityChange `json:"identityChanges,omitempty"`
}

// DiffTablePhysicalPlanSnapshots compares snapshots by physical node ID.
// Added/removed identity is never silently rewritten as an in-place mutation.
func DiffTablePhysicalPlanSnapshots(before, after TablePhysicalPlanSnapshot) (TablePhysicalPlanDiff, error) {
	if err := validateTablePhysicalPlanSnapshot(before); err != nil { return TablePhysicalPlanDiff{}, fmt.Errorf("before snapshot: %w", err) }
	if err := validateTablePhysicalPlanSnapshot(after); err != nil { return TablePhysicalPlanDiff{}, fmt.Errorf("after snapshot: %w", err) }
	diff := TablePhysicalPlanDiff{BeforeVersionID: before.VersionID, AfterVersionID: after.VersionID}
	beforeByID := make(map[string]TablePhysicalNode, len(before.PhysicalNodes))
	afterByID := make(map[string]TablePhysicalNode, len(after.PhysicalNodes))
	for _, node := range before.PhysicalNodes { beforeByID[node.ID] = node }
	for _, node := range after.PhysicalNodes { afterByID[node.ID] = node }
	for id, oldNode := range beforeByID {
		newNode, exists := afterByID[id]
		if !exists {
			copy := cloneTablePhysicalNodes([]TablePhysicalNode{oldNode})[0]
			diff.RemovedNodes = append(diff.RemovedNodes, TablePhysicalPlanNodeChange{NodeID:id, Before:&copy})
			continue
		}
		changes := physicalPlanNodeChanges(oldNode, newNode)
		if len(changes) > 0 {
			oldCopy := cloneTablePhysicalNodes([]TablePhysicalNode{oldNode})[0]
			newCopy := cloneTablePhysicalNodes([]TablePhysicalNode{newNode})[0]
			diff.ChangedNodes = append(diff.ChangedNodes, TablePhysicalPlanNodeChange{NodeID:id, Before:&oldCopy, After:&newCopy, Changes:changes})
		}
	}
	for id, newNode := range afterByID {
		if _, exists := beforeByID[id]; exists { continue }
		copy := cloneTablePhysicalNodes([]TablePhysicalNode{newNode})[0]
		diff.AddedNodes = append(diff.AddedNodes, TablePhysicalPlanNodeChange{NodeID:id, After:&copy})
	}
	sortPhysicalPlanNodeChanges(diff.AddedNodes)
	sortPhysicalPlanNodeChanges(diff.RemovedNodes)
	sortPhysicalPlanNodeChanges(diff.ChangedNodes)
	diff.IdentityChanges = detectPhysicalPlanIdentityChanges(diff.RemovedNodes, diff.AddedNodes)
	return diff, nil
}

func physicalPlanNodeChanges(before, after TablePhysicalNode) []string {
	changes := make([]string, 0, 4)
	if before.Iterator != after.Iterator { changes = append(changes, "iterator") }
	if !equalSortedStrings(before.LogicalOperations, after.LogicalOperations) { changes = append(changes, "logicalOperations") }
	if !equalLogicalNodeIDsByOperation(before.LogicalNodeIDsByOperation, after.LogicalNodeIDsByOperation) { changes = append(changes, "logicalNodeMappings") }
	if before.MappingStatus != after.MappingStatus { changes = append(changes, "mappingStatus") }
	if !equalSortedStrings(before.LogicalNodeIDs, after.LogicalNodeIDs) { changes = append(changes, "logicalNodeIDs") }
	return changes
}

func equalSortedStrings(a, b []string) bool {
	aa, bb := append([]string(nil), a...), append([]string(nil), b...)
	sort.Strings(aa); sort.Strings(bb)
	return reflect.DeepEqual(aa, bb)
}

func equalLogicalNodeIDsByOperation(a, b map[string][]string) bool {
	if len(a) != len(b) { return false }
	for operation, ids := range a {
		other, ok := b[operation]
		if !ok || !equalSortedStrings(ids, other) { return false }
	}
	return true
}

func sortPhysicalPlanNodeChanges(items []TablePhysicalPlanNodeChange) {
	sort.Slice(items, func(i,j int) bool { return items[i].NodeID < items[j].NodeID })
}

func physicalPlanNodeSignature(node TablePhysicalNode) string {
	// Use a comparable, canonical representation; all fields are structural.
	operations := append([]string(nil), node.LogicalOperations...)
	sort.Strings(operations)
	ids := append([]string(nil), node.LogicalNodeIDs...)
	sort.Strings(ids)
	mapping := make(map[string][]string, len(node.LogicalNodeIDsByOperation))
	for operation, values := range node.LogicalNodeIDsByOperation {
		copy := append([]string(nil), values...); sort.Strings(copy); mapping[operation] = copy
	}
	return fmt.Sprintf("%q|%q|%q|%q|%q", node.Iterator, operations, ids, mapping, node.MappingStatus)
}

func detectPhysicalPlanIdentityChanges(removed, added []TablePhysicalPlanNodeChange) []TablePhysicalPlanIdentityChange {
	removedBySignature := make(map[string][]string)
	addedBySignature := make(map[string][]string)
	for _, item := range removed { if item.Before != nil { key:=physicalPlanNodeSignature(*item.Before); removedBySignature[key]=append(removedBySignature[key],item.NodeID) } }
	for _, item := range added { if item.After != nil { key:=physicalPlanNodeSignature(*item.After); addedBySignature[key]=append(addedBySignature[key],item.NodeID) } }
	keys:=make([]string,0)
	for key, oldIDs:=range removedBySignature { if len(oldIDs)==1 && len(addedBySignature[key])==1 { keys=append(keys,key) } }
	sort.Strings(keys)
	result:=make([]TablePhysicalPlanIdentityChange,0,len(keys))
	for _,key:=range keys { result=append(result,TablePhysicalPlanIdentityChange{BeforeNodeID:removedBySignature[key][0],AfterNodeID:addedBySignature[key][0],Reason:"identical structural signature; physical identity changed"}) }
	sort.Slice(result,func(i,j int)bool { if result[i].BeforeNodeID!=result[j].BeforeNodeID{return result[i].BeforeNodeID<result[j].BeforeNodeID};return result[i].AfterNodeID<result[j].AfterNodeID })
	return result
}
