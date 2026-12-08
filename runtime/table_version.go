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

// ApplyTableMutationAndPublish connects one immutable Table mutation result
// to the versioned Join statistics catalog.
func ApplyTableMutationAndPublish(
	catalog *JoinStatisticsCatalog,
	snapshotName string,
	expectedRevision uint64,
	mutatedTable *Table,
	context *EvaluationContext,
) (uint64, bool, error) {
	if mutatedTable == nil {
		return 0, false, fmt.Errorf("nil mutated Table")
	}
	change := mutatedTable.ChangeSet()
	if change == nil {
		return 0, false, fmt.Errorf("Table snapshot has no row mutation ChangeSet")
	}
	return applyTableChangeSetAndPublish(catalog, snapshotName, expectedRevision, mutatedTable, change, context)
}

// ApplyTableMutationChainAndPublishValidated verifies the aggregate row
// delta against both endpoint snapshots before publishing incremental stats.
// This is the preferred entry point when the caller retains the base Table.
func ApplyTableMutationChainAndPublishValidated(
	catalog *JoinStatisticsCatalog,
	snapshotName string,
	expectedRevision uint64,
	baseTable *Table,
	finalTable *Table,
	context *EvaluationContext,
	changes ...*TableChangeSet,
) (uint64, bool, error) {
	if baseTable == nil || finalTable == nil {
		return 0, false, fmt.Errorf("base and final Tables must be non-nil")
	}
	composed, err := ComposeTableChangeSets(changes...)
	if err != nil {
		return 0, false, fmt.Errorf("compose Table mutation chain: %w", err)
	}
	if err := ValidateTableChangeSetAgainstTables(composed, baseTable, finalTable, context); err != nil {
		return 0, false, fmt.Errorf("Table mutation chain does not match endpoint snapshots: %w", err)
	}
	return applyTableChangeSetAndPublish(catalog, snapshotName, expectedRevision, finalTable, composed, context)
}

// ApplyTableMutationChainAndPublish composes a contiguous sequence of Table
// row mutations and publishes the aggregate delta against the final snapshot.
// The final Table must carry the chain's TargetVersion.
func ApplyTableMutationChainAndPublish(
	catalog *JoinStatisticsCatalog,
	snapshotName string,
	expectedRevision uint64,
	finalTable *Table,
	changes ...*TableChangeSet,
) (uint64, bool, error) {
	if finalTable == nil {
		return 0, false, fmt.Errorf("nil final Table")
	}
	composed, err := ComposeTableChangeSets(changes...)
	if err != nil {
		return 0, false, fmt.Errorf("compose Table mutation chain: %w", err)
	}
	return applyTableChangeSetAndPublish(catalog, snapshotName, expectedRevision, finalTable, composed, nil)
}

// ApplyTableMutationChainOrRecomputeAndPublish prefers validated incremental
// publication and falls back to a full statistics scan when the chain cannot
// be validated or its incremental application fails. The fallback is still
// guarded by the same expected catalog revision, so it cannot overwrite a
// concurrent publisher. A compare miss is returned as published=false and is
// never retried against a newer revision implicitly.
func ApplyTableMutationChainOrRecomputeAndPublish(
	catalog *JoinStatisticsCatalog,
	snapshotName string,
	expectedRevision uint64,
	baseTable *Table,
	finalTable *Table,
	context *EvaluationContext,
	changes ...*TableChangeSet,
) (revision uint64, published bool, recomputed bool, err error) {
	if catalog == nil {
		return 0, false, false, fmt.Errorf("nil JoinStatisticsCatalog")
	}
	if baseTable == nil || finalTable == nil {
		return 0, false, false, fmt.Errorf("base and final Tables must be non-nil")
	}
	revision, published, err = ApplyTableMutationChainAndPublishValidated(
		catalog, snapshotName, expectedRevision, baseTable, finalTable, context, changes...,
	)
	if err == nil || !published {
		return revision, published, false, err
	}

	// Re-read only the exact expected revision. If it has changed or was
	// evicted, do not spend work on a scan that cannot be safely published.
	snapshot, ok := catalog.GetByRevision(snapshotName, expectedRevision)
	if !ok {
		return 0, false, false, nil
	}
	if finalTable.Version() <= snapshot.SourceVersion {
		return 0, false, false, fmt.Errorf("full recompute target version %d must be newer than catalog source version %d (incremental path: %v)", finalTable.Version(), snapshot.SourceVersion, err)
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	statistics, scanErr := CollectTableJoinStatistics(
		finalTable,
		snapshot.Statistics.Relation.Name,
		snapshot.Statistics.CompleteKeyVectors,
		context,
	)
	if scanErr != nil {
		return 0, false, false, fmt.Errorf("incremental publication failed: %v; full recompute failed: %w", err, scanErr)
	}
	nextRevision, didPublish, publishErr := catalog.PublishIfRevision(
		snapshotName, expectedRevision, finalTable.Version(), statistics,
	)
	if publishErr != nil {
		return 0, false, true, fmt.Errorf("publish full recompute after incremental failure (%v): %w", err, publishErr)
	}
	return nextRevision, didPublish, true, nil
}

func applyTableChangeSetAndPublish(
	catalog *JoinStatisticsCatalog,
	snapshotName string,
	expectedRevision uint64,
	mutatedTable *Table,
	change *TableChangeSet,
	context *EvaluationContext,
) (uint64, bool, error) {
	if catalog == nil {
		return 0, false, fmt.Errorf("nil JoinStatisticsCatalog")
	}
	if mutatedTable == nil {
		return 0, false, fmt.Errorf("nil mutated Table")
	}
	if err := change.Validate(); err != nil {
		return 0, false, fmt.Errorf("invalid Table mutation ChangeSet: %w", err)
	}
	if change.TargetVersion != mutatedTable.Version() {
		return 0, false, fmt.Errorf("Table mutation target version does not match snapshot version")
	}
	snapshot, ok := catalog.GetByRevision(snapshotName, expectedRevision)
	if !ok {
		return 0, false, nil
	}
	if snapshot.SourceVersion != change.BaseVersion {
		return 0, false, fmt.Errorf("Table ChangeSet base version %d does not match statistics source version %d", change.BaseVersion, snapshot.SourceVersion)
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	columns := mutatedTable.Columns()
	added, err := NewTable(columns, change.AddedRows)
	if err != nil {
		return 0, false, fmt.Errorf("build added-row delta table: %w", err)
	}
	removed, err := NewTable(columns, change.RemovedRows)
	if err != nil {
		return 0, false, fmt.Errorf("build removed-row delta table: %w", err)
	}
	return catalog.CollectDeltaAndPublish(
		snapshotName, expectedRevision, change.TargetVersion,
		added, removed, context,
	)
}
