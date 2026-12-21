package runtime

import (
	"fmt"
	"sort"
	"sync"
	"time"
)

// TablePhysicalPlanSnapshot is an immutable-by-contract structural snapshot of
// the physical iterator topology observed during one execution. Runtime counters
// are intentionally excluded so structural version comparisons stay meaningful.
type TablePhysicalPlanSnapshot struct {
	VersionID       string              `json:"versionId"`
	ParentVersionID string              `json:"parentVersionId,omitempty"`
	CapturedAt       time.Time           `json:"capturedAt"`
	PhysicalNodes   []TablePhysicalNode `json:"physicalNodes"`
}

// TablePhysicalPlanVersionStore retains an append-only set of physical-plan
// snapshots. The store owns all inserted and returned data; callers cannot
// mutate retained versions through input or output slices and maps.
type TablePhysicalPlanVersionStore struct {
	mu       sync.RWMutex
	versions map[string]TablePhysicalPlanSnapshot
	order    []string
}

// NewTablePhysicalPlanVersionStore creates an empty version store.
func NewTablePhysicalPlanVersionStore() *TablePhysicalPlanVersionStore {
	return &TablePhysicalPlanVersionStore{versions: make(map[string]TablePhysicalPlanSnapshot)}
}

// CaptureTablePhysicalPlanSnapshot builds a structural snapshot from execution
// statistics. capturedAt is optional; when omitted, the current time is used.
func CaptureTablePhysicalPlanSnapshot(versionID, parentVersionID string, stats TableExecutionStatsSnapshot, capturedAt ...time.Time) (TablePhysicalPlanSnapshot, error) {
	if versionID == "" {
		return TablePhysicalPlanSnapshot{}, fmt.Errorf("physical plan snapshot: empty version ID")
	}
	if parentVersionID == versionID {
		return TablePhysicalPlanSnapshot{}, fmt.Errorf("physical plan snapshot: version cannot be its own parent")
	}
	when := time.Now()
	if len(capturedAt) > 0 {
		when = capturedAt[0]
	}
	snapshot := TablePhysicalPlanSnapshot{
		VersionID: versionID, ParentVersionID: parentVersionID,
		CapturedAt: when, PhysicalNodes: cloneTablePhysicalNodes(stats.PhysicalNodes),
	}
	if err := validateTablePhysicalPlanSnapshot(snapshot); err != nil {
		return TablePhysicalPlanSnapshot{}, err
	}
	return snapshot, nil
}

func validateTablePhysicalPlanSnapshot(snapshot TablePhysicalPlanSnapshot) error {
	if snapshot.VersionID == "" {
		return fmt.Errorf("physical plan snapshot: empty version ID")
	}
	if snapshot.ParentVersionID == snapshot.VersionID {
		return fmt.Errorf("physical plan snapshot: version cannot be its own parent")
	}
	seen := make(map[string]struct{}, len(snapshot.PhysicalNodes))
	for _, node := range snapshot.PhysicalNodes {
		if node.ID == "" {
			return fmt.Errorf("physical plan snapshot %q: empty physical node ID", snapshot.VersionID)
		}
		if _, ok := seen[node.ID]; ok {
			return fmt.Errorf("physical plan snapshot %q: duplicate physical node ID %q", snapshot.VersionID, node.ID)
		}
		seen[node.ID] = struct{}{}
	}
	return nil
}

func cloneTablePhysicalNodes(nodes []TablePhysicalNode) []TablePhysicalNode {
	cloned := make([]TablePhysicalNode, len(nodes))
	for i, node := range nodes {
		cloned[i] = node
		cloned[i].LogicalOperations = append([]string(nil), node.LogicalOperations...)
		cloned[i].LogicalNodeIDs = append([]string(nil), node.LogicalNodeIDs...)
		if node.LogicalNodeIDsByOperation != nil {
			cloned[i].LogicalNodeIDsByOperation = make(map[string][]string, len(node.LogicalNodeIDsByOperation))
			for operation, ids := range node.LogicalNodeIDsByOperation {
				cloned[i].LogicalNodeIDsByOperation[operation] = append([]string(nil), ids...)
			}
		}
	}
	return cloned
}

func cloneTablePhysicalPlanSnapshot(snapshot TablePhysicalPlanSnapshot) TablePhysicalPlanSnapshot {
	snapshot.PhysicalNodes = cloneTablePhysicalNodes(snapshot.PhysicalNodes)
	return snapshot
}

// Add stores a new snapshot. Parent versions must already exist, which prevents
// dangling lineage references and guarantees append-only acyclic version chains.
func (store *TablePhysicalPlanVersionStore) Add(snapshot TablePhysicalPlanSnapshot) error {
	if store == nil {
		return fmt.Errorf("physical plan version store: nil receiver")
	}
	if err := validateTablePhysicalPlanSnapshot(snapshot); err != nil {
		return err
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	if _, exists := store.versions[snapshot.VersionID]; exists {
		return fmt.Errorf("physical plan version store: duplicate version ID %q", snapshot.VersionID)
	}
	if snapshot.ParentVersionID != "" {
		if _, exists := store.versions[snapshot.ParentVersionID]; !exists {
			return fmt.Errorf("physical plan version store: parent version %q not found", snapshot.ParentVersionID)
		}
	}
	store.versions[snapshot.VersionID] = cloneTablePhysicalPlanSnapshot(snapshot)
	store.order = append(store.order, snapshot.VersionID)
	return nil
}

// Get returns a detached snapshot for versionID.
func (store *TablePhysicalPlanVersionStore) Get(versionID string) (TablePhysicalPlanSnapshot, bool) {
	if store == nil {
		return TablePhysicalPlanSnapshot{}, false
	}
	store.mu.RLock()
	defer store.mu.RUnlock()
	snapshot, ok := store.versions[versionID]
	if !ok {
		return TablePhysicalPlanSnapshot{}, false
	}
	return cloneTablePhysicalPlanSnapshot(snapshot), true
}

// Versions returns snapshots in insertion order, each deeply detached.
func (store *TablePhysicalPlanVersionStore) Versions() []TablePhysicalPlanSnapshot {
	if store == nil {
		return []TablePhysicalPlanSnapshot{}
	}
	store.mu.RLock()
	defer store.mu.RUnlock()
	result := make([]TablePhysicalPlanSnapshot, 0, len(store.order))
	for _, id := range store.order {
		result = append(result, cloneTablePhysicalPlanSnapshot(store.versions[id]))
	}
	return result
}

// Children returns direct child version IDs in lexical order.
func (store *TablePhysicalPlanVersionStore) Children(versionID string) []string {
	if store == nil {
		return []string{}
	}
	store.mu.RLock()
	defer store.mu.RUnlock()
	if _, ok := store.versions[versionID]; !ok {
		return []string{}
	}
	children := make([]string, 0)
	for _, id := range store.order {
		if store.versions[id].ParentVersionID == versionID {
			children = append(children, id)
		}
	}
	sort.Strings(children)
	return children
}
