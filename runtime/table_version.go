package runtime

import (
	"fmt"
	"sync"
)

type tableVersionState struct {
	value uint64
}

var tableVersionMu sync.Mutex
var nextTableVersion uint64

func (t *Table) ensureVersionState() *tableVersionState {
	if t == nil { return nil }
	tableVersionMu.Lock()
	defer tableVersionMu.Unlock()
	if t.versionState == nil {
		if nextTableVersion == ^uint64(0) {
			panic("runtime Table version space exhausted")
		}
		nextTableVersion++
		t.versionState = &tableVersionState{value: nextTableVersion}
	}
	return t.versionState
}

// Version returns the immutable identity/version of this Table snapshot.
// Clones retain the same version; materialized or mutated snapshots receive
// their own version when first observed.
func (t *Table) Version() uint64 {
	state := t.ensureVersionState()
	if state == nil { return 0 }
	return state.value
}

// TableChangeSet records the exact row-level mutation that produced a Table.
// Values are immutable runtime values; the row slices are detached snapshots.
type TableChangeSet struct {
	BaseVersion uint64
	TargetVersion uint64
	Operation string
	AddedRows []Value
	RemovedRows []Value
}

func cloneTableChangeSet(source *TableChangeSet) *TableChangeSet {
	if source == nil { return nil }
	result := *source
	result.AddedRows = append([]Value(nil), source.AddedRows...)
	result.RemovedRows = append([]Value(nil), source.RemovedRows...)
	return &result
}

func (t *Table) setChangeSet(baseVersion uint64, operation string, added, removed []Value) {
	if t == nil { return }
	t.changeSet = &TableChangeSet{
		BaseVersion: baseVersion,
		TargetVersion: t.Version(),
		Operation: operation,
		AddedRows: append([]Value(nil), added...),
		RemovedRows: append([]Value(nil), removed...),
	}
}

// ChangeSet returns the exact row-level change that produced this snapshot.
// Non-mutation transformations and independently-created tables return nil.
func (t *Table) ChangeSet() *TableChangeSet {
	if t == nil { return nil }
	return cloneTableChangeSet(t.changeSet)
}

// ApplyTableMutationAndPublish connects the immutable Table mutation result
// to the versioned Join statistics catalog. It rejects missing, stale, or
// mismatched change metadata before scanning and publishing an exact delta.
func ApplyTableMutationAndPublish(
	catalog *JoinStatisticsCatalog,
	snapshotName string,
	expectedRevision uint64,
	mutatedTable *Table,
	context *EvaluationContext,
) (uint64, bool, error) {
	if catalog == nil { return 0, false, fmt.Errorf("nil JoinStatisticsCatalog") }
	if mutatedTable == nil { return 0, false, fmt.Errorf("nil mutated Table") }
	change := mutatedTable.ChangeSet()
	if change == nil { return 0, false, fmt.Errorf("Table snapshot has no row mutation ChangeSet") }
	if change.TargetVersion != mutatedTable.Version() {
		return 0, false, fmt.Errorf("Table mutation target version does not match snapshot version")
	}
	if change.TargetVersion <= change.BaseVersion {
		return 0, false, fmt.Errorf("Table mutation target version must be newer than base version")
	}
	snapshot, ok := catalog.GetByRevision(snapshotName, expectedRevision)
	if !ok { return 0, false, nil }
	if snapshot.SourceVersion != change.BaseVersion {
		return 0, false, fmt.Errorf("Table ChangeSet base version %d does not match statistics source version %d", change.BaseVersion, snapshot.SourceVersion)
	}
	if context == nil { context = NewEvaluationContext() }
	columns := mutatedTable.Columns()
	added, err := NewTable(columns, change.AddedRows)
	if err != nil { return 0, false, fmt.Errorf("build added-row delta table: %w", err) }
	removed, err := NewTable(columns, change.RemovedRows)
	if err != nil { return 0, false, fmt.Errorf("build removed-row delta table: %w", err) }
	return catalog.CollectDeltaAndPublish(
		snapshotName, expectedRevision, change.TargetVersion,
		added, removed, context,
	)
}
