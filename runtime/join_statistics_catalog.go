package runtime

import (
	"fmt"
	"math"
	"sort"
	"sync"
)

// JoinStatisticsSnapshot is an immutable, versioned copy of collected table
// statistics. SourceVersion is supplied by the owner of the underlying data
// source and must change whenever that source changes.
type JoinStatisticsSnapshot struct {
	Name          string
	SourceVersion uint64
	Revision      uint64
	Statistics    TableJoinStatistics
	EstimatedBytes int64
}

type joinStatisticsCatalogEntry struct {
	snapshot JoinStatisticsSnapshot
	order    uint64
}

// JoinStatisticsCatalog stores bounded, immutable statistics snapshots.
// It deliberately does not infer source mutations: callers provide a source
// version and stale snapshots are never returned for a different version.
type JoinStatisticsCatalog struct {
	mu sync.RWMutex
	entries map[string]joinStatisticsCatalogEntry
	maxEntries int
	maxBytes int64
	retainedBytes int64
	nextRevision uint64
	nextOrder uint64
}

// JoinStatisticsCatalogUsage reports the catalog's current retained estimate
// and configured capacity. Estimated bytes account for retained payload, not
// Go allocator metadata or shared Value graphs.
type JoinStatisticsCatalogUsage struct {
	Entries int
	RetainedBytes int64
	MaxEntries int
	MaxBytes int64
}

func NewJoinStatisticsCatalog(maxEntries int, maxBytes int64) (*JoinStatisticsCatalog, error) {
	if maxEntries <= 0 {
		return nil, fmt.Errorf("JoinStatisticsCatalog maxEntries must be positive")
	}
	if maxBytes <= 0 {
		return nil, fmt.Errorf("JoinStatisticsCatalog maxBytes must be positive")
	}
	return &JoinStatisticsCatalog{
		entries: make(map[string]joinStatisticsCatalogEntry),
		maxEntries: maxEntries,
		maxBytes: maxBytes,
	}, nil
}

// Publish atomically replaces name's snapshot and evicts the earliest-published snapshots
// as needed to remain within both configured budgets. An oversized snapshot
// is rejected without changing the current catalog entry.
func (catalog *JoinStatisticsCatalog) Publish(name string, sourceVersion uint64, statistics TableJoinStatistics) (uint64, error) {
	if catalog == nil {
		return 0, fmt.Errorf("nil JoinStatisticsCatalog")
	}
	if name == "" {
		return 0, fmt.Errorf("statistics snapshot name must not be empty")
	}
	if err := ValidateTableJoinStatistics(statistics); err != nil {
		return 0, fmt.Errorf("invalid join statistics: %w", err)
	}
	estimatedBytes, err := estimateTableJoinStatisticsBytes(name, statistics)
	if err != nil {
		return 0, err
	}
	if estimatedBytes > catalog.maxBytes {
		return 0, fmt.Errorf("statistics snapshot requires %d bytes, catalog limit is %d", estimatedBytes, catalog.maxBytes)
	}

	copyOfStatistics := cloneTableJoinStatistics(statistics)

	catalog.mu.Lock()
	defer catalog.mu.Unlock()
	if catalog.nextRevision == math.MaxUint64 || catalog.nextOrder == math.MaxUint64 {
		return 0, fmt.Errorf("statistics catalog revision counter exhausted")
	}

	old, replacing := catalog.entries[name]
	if replacing && sourceVersion < old.snapshot.SourceVersion {
		return 0, fmt.Errorf("statistics source version cannot move backwards from %d to %d", old.snapshot.SourceVersion, sourceVersion)
	}
	baseBytes := catalog.retainedBytes
	if replacing {
		baseBytes -= old.snapshot.EstimatedBytes
	}
	evictionPlan, baseBytes, err := planJoinStatisticsCatalogEvictions(
		catalog.entries, name, replacing, baseBytes, estimatedBytes, catalog.maxEntries, catalog.maxBytes,
	)
	if err != nil {
		return 0, err
	}
	for _, evictedName := range evictionPlan {
		delete(catalog.entries, evictedName)
	}

	catalog.nextRevision++
	catalog.nextOrder++
	snapshot := JoinStatisticsSnapshot{
		Name: name,
		SourceVersion: sourceVersion,
		Revision: catalog.nextRevision,
		Statistics: copyOfStatistics,
		EstimatedBytes: estimatedBytes,
	}
	catalog.entries[name] = joinStatisticsCatalogEntry{snapshot: snapshot, order: catalog.nextOrder}
	catalog.retainedBytes = baseBytes + estimatedBytes
	return snapshot.Revision, nil
}

// Get returns a detached snapshot only when the requested source version
// matches. A version mismatch is a cache miss, never a stale-statistics hit.
func (catalog *JoinStatisticsCatalog) Get(name string, sourceVersion uint64) (JoinStatisticsSnapshot, bool) {
	if catalog == nil {
		return JoinStatisticsSnapshot{}, false
	}
	catalog.mu.RLock()
	entry, ok := catalog.entries[name]
	if !ok || entry.snapshot.SourceVersion != sourceVersion {
		catalog.mu.RUnlock()
		return JoinStatisticsSnapshot{}, false
	}
	snapshot := entry.snapshot
	catalog.mu.RUnlock()
	// Published snapshots are immutable inside the catalog. Clone after
	// releasing the lock so large statistics maps do not block publishers.
	return cloneJoinStatisticsSnapshot(snapshot), true
}

// Invalidate removes name only when its current source version matches.
// This conditional form prevents a delayed invalidation for an old version
// from deleting a newer snapshot that has already been published.
func (catalog *JoinStatisticsCatalog) Invalidate(name string, sourceVersion uint64) bool {
	if catalog == nil {
		return false
	}
	catalog.mu.Lock()
	defer catalog.mu.Unlock()
	entry, ok := catalog.entries[name]
	if !ok || entry.snapshot.SourceVersion != sourceVersion {
		return false
	}
	delete(catalog.entries, name)
	catalog.retainedBytes -= entry.snapshot.EstimatedBytes
	return true
}

// InvalidateRevision removes name only when its current catalog revision
// matches. This is the strongest invalidation guard when multiple refreshes
// may publish the same source version.
func (catalog *JoinStatisticsCatalog) InvalidateRevision(name string, revision uint64) bool {
	if catalog == nil {
		return false
	}
	catalog.mu.Lock()
	defer catalog.mu.Unlock()
	entry, ok := catalog.entries[name]
	if !ok || entry.snapshot.Revision != revision {
		return false
	}
	delete(catalog.entries, name)
	catalog.retainedBytes -= entry.snapshot.EstimatedBytes
	return true
}

// Remove unconditionally removes a named snapshot.
func (catalog *JoinStatisticsCatalog) Remove(name string) bool {
	if catalog == nil {
		return false
	}
	catalog.mu.Lock()
	defer catalog.mu.Unlock()
	entry, ok := catalog.entries[name]
	if !ok {
		return false
	}
	delete(catalog.entries, name)
	catalog.retainedBytes -= entry.snapshot.EstimatedBytes
	return true
}

func (catalog *JoinStatisticsCatalog) Usage() JoinStatisticsCatalogUsage {
	if catalog == nil {
		return JoinStatisticsCatalogUsage{}
	}
	catalog.mu.RLock()
	defer catalog.mu.RUnlock()
	return JoinStatisticsCatalogUsage{
		Entries: len(catalog.entries),
		RetainedBytes: catalog.retainedBytes,
		MaxEntries: catalog.maxEntries,
		MaxBytes: catalog.maxBytes,
	}
}

type joinStatisticsCatalogEvictionCandidate struct {
	name  string
	order uint64
	bytes int64
}

// planJoinStatisticsCatalogEvictions computes a FIFO eviction plan without
// mutating entries. Sorting candidates once avoids rescanning the map for
// every eviction when a publication must free many snapshots.
func planJoinStatisticsCatalogEvictions(
	entries map[string]joinStatisticsCatalogEntry,
	replacingName string,
	replacing bool,
	baseBytes int64,
	incomingBytes int64,
	maxEntries int,
	maxBytes int64,
) ([]string, int64, error) {
	projectedEntries := len(entries) - boolInt(replacing)
	// The common publication path needs no eviction. Avoid allocating and
	// sorting a candidate slice when both budgets already have headroom.
	if projectedEntries < maxEntries && baseBytes <= maxBytes-incomingBytes {
		return nil, baseBytes, nil
	}

	candidates := make([]joinStatisticsCatalogEvictionCandidate, 0, len(entries))
	for name, entry := range entries {
		if replacing && name == replacingName {
			continue
		}
		candidates = append(candidates, joinStatisticsCatalogEvictionCandidate{
			name: name, order: entry.order, bytes: entry.snapshot.EstimatedBytes,
		})
	}
	// Build a min-heap in linear time. A full sort does unnecessary work
	// when only a small prefix of the FIFO order must be evicted.
	for i := len(candidates)/2 - 1; i >= 0; i-- {
		siftJoinStatisticsCatalogMinHeap(candidates, i)
	}

	evictions := make([]string, 0)
	for projectedEntries >= maxEntries || baseBytes > maxBytes-incomingBytes {
		if len(candidates) == 0 {
			return nil, 0, fmt.Errorf("statistics catalog cannot satisfy capacity constraints")
		}
		candidate := candidates[0]
		last := len(candidates) - 1
		candidates[0] = candidates[last]
		candidates = candidates[:last]
		if len(candidates) > 0 {
			siftJoinStatisticsCatalogMinHeap(candidates, 0)
		}
		evictions = append(evictions, candidate.name)
		projectedEntries--
		baseBytes -= candidate.bytes
	}
	return evictions, baseBytes, nil
}

func joinStatisticsCatalogCandidateLess(left, right joinStatisticsCatalogEvictionCandidate) bool {
	if left.order != right.order {
		return left.order < right.order
	}
	return left.name < right.name
}

// siftJoinStatisticsCatalogMinHeap restores the FIFO min-heap from root down.
func siftJoinStatisticsCatalogMinHeap(candidates []joinStatisticsCatalogEvictionCandidate, root int) {
	for {
		left := root*2 + 1
		if left >= len(candidates) {
			return
		}
		smallest := left
		right := left + 1
		if right < len(candidates) && joinStatisticsCatalogCandidateLess(candidates[right], candidates[left]) {
			smallest = right
		}
		if !joinStatisticsCatalogCandidateLess(candidates[smallest], candidates[root]) {
			return
		}
		candidates[root], candidates[smallest] = candidates[smallest], candidates[root]
		root = smallest
	}
}

func boolInt(value bool) int {
	if value { return 1 }
	return 0
}

func cloneTableJoinStatistics(source TableJoinStatistics) TableJoinStatistics {
	result := TableJoinStatistics{
		Relation: cloneJoinOrderRelation(source.Relation),
		CompleteKeyVectors: make([][]string, len(source.CompleteKeyVectors)),
	}
	for i := range source.CompleteKeyVectors {
		result.CompleteKeyVectors[i] = append([]string(nil), source.CompleteKeyVectors[i]...)
	}
	return result
}

// cloneJoinOrderRelation detaches all mutable relation statistics maps.
func cloneJoinOrderRelation(source JoinOrderRelation) JoinOrderRelation {
	result := JoinOrderRelation{Name: source.Name, Rows: source.Rows}
	if source.DistinctKeys != nil {
		result.DistinctKeys = make(map[string]uint64, len(source.DistinctKeys))
		for key, value := range source.DistinctKeys {
			result.DistinctKeys[key] = value
		}
	}
	if source.MaxKeyFrequency != nil {
		result.MaxKeyFrequency = make(map[string]uint64, len(source.MaxKeyFrequency))
		for key, value := range source.MaxKeyFrequency {
			result.MaxKeyFrequency[key] = value
		}
	}
	if source.KeyFrequencyHistogram != nil {
		result.KeyFrequencyHistogram = make(map[string][]uint64, len(source.KeyFrequencyHistogram))
		for key, values := range source.KeyFrequencyHistogram {
			if values == nil {
				result.KeyFrequencyHistogram[key] = nil
					continue
			}
			copied := make([]uint64, len(values))
			copy(copied, values)
			result.KeyFrequencyHistogram[key] = copied
		}
	}
	if source.KeyFrequencyByValue != nil {
		result.KeyFrequencyByValue = make(map[string]map[string]uint64, len(source.KeyFrequencyByValue))
		for key, buckets := range source.KeyFrequencyByValue {
			copied := make(map[string]uint64, len(buckets))
			for value, frequency := range buckets {
				copied[value] = frequency
			}
			result.KeyFrequencyByValue[key] = copied
		}
	}
	return result
}

func cloneJoinStatisticsSnapshot(source JoinStatisticsSnapshot) JoinStatisticsSnapshot {
	result := source
	result.Statistics = cloneTableJoinStatistics(source.Statistics)
	return result
}

// estimateTableJoinStatisticsBytes computes a deterministic payload estimate.
// It accounts for retained string bytes, slice backing arrays, and approximate
// map-entry/header costs. It is a capacity-planning estimate, not an exact
// measurement of Go heap usage (allocator size classes and runtime metadata
// are intentionally excluded).
func estimateTableJoinStatisticsBytes(name string, statistics TableJoinStatistics) (int64, error) {
	const (
		baseSnapshotBytes int64 = 256
		mapHeaderBytes int64 = 64
		mapEntryBytes int64 = 48
		stringHeaderBytes int64 = 16
		sliceHeaderBytes int64 = 24
		uint64Bytes int64 = 8
	)
	total := baseSnapshotBytes
	add := func(amount int64) error {
		if amount < 0 || total > math.MaxInt64-amount {
			return fmt.Errorf("statistics snapshot size estimate overflow")
		}
		total += amount
		return nil
	}
	addProduct := func(count int, width int64) error {
		if count < 0 || width < 0 || (count != 0 && int64(count) > math.MaxInt64/width) {
			return fmt.Errorf("statistics snapshot size estimate overflow")
		}
		return add(int64(count) * width)
	}
	addString := func(value string) error {
		if err := add(int64(len(value))); err != nil { return err }
		return add(stringHeaderBytes)
	}
	addMapHeader := func(length int) error {
		if length == 0 { return nil }
		return add(mapHeaderBytes)
	}

	if err := addString(name); err != nil { return 0, err }
	if err := addString(statistics.Relation.Name); err != nil { return 0, err }

	if err := addProduct(len(statistics.CompleteKeyVectors), sliceHeaderBytes); err != nil { return 0, err }
	for _, vector := range statistics.CompleteKeyVectors {
		if err := addProduct(len(vector), stringHeaderBytes); err != nil { return 0, err }
		for _, column := range vector {
			if err := add(int64(len(column))); err != nil { return 0, err }
		}
	}

	if err := addMapHeader(len(statistics.Relation.DistinctKeys)); err != nil { return 0, err }
	for key := range statistics.Relation.DistinctKeys {
		if err := add(mapEntryBytes); err != nil { return 0, err }
		if err := addString(key); err != nil { return 0, err }
	}
	if err := addMapHeader(len(statistics.Relation.MaxKeyFrequency)); err != nil { return 0, err }
	for key := range statistics.Relation.MaxKeyFrequency {
		if err := add(mapEntryBytes); err != nil { return 0, err }
		if err := addString(key); err != nil { return 0, err }
	}
	if err := addMapHeader(len(statistics.Relation.KeyFrequencyHistogram)); err != nil { return 0, err }
	for key, histogram := range statistics.Relation.KeyFrequencyHistogram {
		if err := add(mapEntryBytes); err != nil { return 0, err }
		if err := addString(key); err != nil { return 0, err }
		if err := add(sliceHeaderBytes); err != nil { return 0, err }
		if err := addProduct(len(histogram), uint64Bytes); err != nil { return 0, err }
	}
	if err := addMapHeader(len(statistics.Relation.KeyFrequencyByValue)); err != nil { return 0, err }
	for key, buckets := range statistics.Relation.KeyFrequencyByValue {
		if err := add(mapEntryBytes); err != nil { return 0, err }
		if err := addString(key); err != nil { return 0, err }
		if err := addMapHeader(len(buckets)); err != nil { return 0, err }
		for value := range buckets {
			if err := add(mapEntryBytes); err != nil { return 0, err }
			if err := addString(value); err != nil { return 0, err }
		}
	}
	return total, nil
}

// SortedNames returns a stable list of currently retained snapshot names.
func (catalog *JoinStatisticsCatalog) SortedNames() []string {
	if catalog == nil { return nil }
	catalog.mu.RLock()
	defer catalog.mu.RUnlock()
	names := make([]string, 0, len(catalog.entries))
	for name := range catalog.entries { names = append(names, name) }
	sort.Strings(names)
	return names
}

// CollectAndPublishTableJoinStatistics scans table and publishes the resulting
// statistics as one versioned catalog snapshot. A failed scan never replaces
// an existing snapshot.
func CollectAndPublishTableJoinStatistics(
	catalog *JoinStatisticsCatalog,
	snapshotName string,
	sourceVersion uint64,
	table *Table,
	relationName string,
	keyVectors [][]string,
	context *EvaluationContext,
) (uint64, error) {
	if catalog == nil {
		return 0, fmt.Errorf("nil JoinStatisticsCatalog")
	}
	statistics, err := CollectTableJoinStatistics(table, relationName, keyVectors, context)
	if err != nil {
		return 0, err
	}
	return catalog.Publish(snapshotName, sourceVersion, statistics)
}

// GetRelation returns a detached optimizer relation for the requested source
// version. It can be passed directly to OptimizeInnerJoinOrder.
func (catalog *JoinStatisticsCatalog) GetRelation(snapshotName string, sourceVersion uint64) (JoinOrderRelation, bool) {
	if catalog == nil {
		return JoinOrderRelation{}, false
	}
	catalog.mu.RLock()
	entry, ok := catalog.entries[snapshotName]
	if !ok || entry.snapshot.SourceVersion != sourceVersion {
		catalog.mu.RUnlock()
		return JoinOrderRelation{}, false
	}
	relation := entry.snapshot.Statistics.Relation
	catalog.mu.RUnlock()
	return cloneJoinOrderRelation(relation), true
}


// PublishIfRevision atomically publishes statistics only if the current
// snapshot revision equals expectedRevision. expectedRevision=0 means the
// name must not currently exist. A failed compare never changes the catalog.
func (catalog *JoinStatisticsCatalog) PublishIfRevision(name string, expectedRevision, sourceVersion uint64, statistics TableJoinStatistics) (uint64, bool, error) {
	return catalog.publishIfRevision(name, expectedRevision, sourceVersion, statistics, false)
}

// publishIfRevision accepts ownership of statistics only when owned is true.
// The owned path is private and used exclusively with fresh results produced
// by ApplyTableJoinStatisticsDelta; public callers always receive a clone.
func (catalog *JoinStatisticsCatalog) publishIfRevision(name string, expectedRevision, sourceVersion uint64, statistics TableJoinStatistics, owned bool) (uint64, bool, error) {
	if catalog == nil { return 0, false, fmt.Errorf("nil JoinStatisticsCatalog") }
	if name == "" { return 0, false, fmt.Errorf("statistics snapshot name must not be empty") }
	// owned is reserved for fresh results produced from an immutable,
	// previously validated catalog snapshot by the private delta pipeline.
	// Public publication always validates arbitrary caller-owned statistics.
	if !owned {
		if err := ValidateTableJoinStatistics(statistics); err != nil {
			return 0, false, fmt.Errorf("invalid join statistics: %w", err)
		}
	}
	estimatedBytes, err := estimateTableJoinStatisticsBytes(name, statistics)
	if err != nil { return 0, false, err }
	if estimatedBytes > catalog.maxBytes {
		return 0, false, fmt.Errorf("statistics snapshot requires %d bytes, catalog limit is %d", estimatedBytes, catalog.maxBytes)
	}
	copyOfStatistics := statistics
	if !owned {
		copyOfStatistics = cloneTableJoinStatistics(statistics)
	}

	catalog.mu.Lock()
	defer catalog.mu.Unlock()
	current, exists := catalog.entries[name]
	if (!exists && expectedRevision != 0) || (exists && current.snapshot.Revision != expectedRevision) {
		return 0, false, nil
	}
	if exists && sourceVersion < current.snapshot.SourceVersion {
		return 0, false, fmt.Errorf("statistics source version cannot move backwards from %d to %d", current.snapshot.SourceVersion, sourceVersion)
	}
	if catalog.nextRevision == math.MaxUint64 || catalog.nextOrder == math.MaxUint64 {
		return 0, false, fmt.Errorf("statistics catalog revision counter exhausted")
	}
	baseBytes := catalog.retainedBytes
	if exists { baseBytes -= current.snapshot.EstimatedBytes }
	evictionPlan, baseBytes, err := planJoinStatisticsCatalogEvictions(
		catalog.entries, name, exists, baseBytes, estimatedBytes, catalog.maxEntries, catalog.maxBytes,
	)
	if err != nil {
		return 0, false, err
	}
	for _, evictedName := range evictionPlan {
		delete(catalog.entries, evictedName)
	}
	catalog.nextRevision++
	catalog.nextOrder++
	snapshot := JoinStatisticsSnapshot{
		Name: name, SourceVersion: sourceVersion, Revision: catalog.nextRevision,
		Statistics: copyOfStatistics, EstimatedBytes: estimatedBytes,
	}
	catalog.entries[name] = joinStatisticsCatalogEntry{snapshot: snapshot, order: catalog.nextOrder}
	catalog.retainedBytes = baseBytes + estimatedBytes
	return snapshot.Revision, true, nil
}

// ApplyDeltaAndPublish applies a delta to the current snapshot and publishes
// it only if that exact revision is still current. Concurrent refreshes cause
// a clean compare failure rather than lost updates.
func (catalog *JoinStatisticsCatalog) ApplyDeltaAndPublish(name string, expectedRevision, newSourceVersion uint64, delta TableJoinStatisticsDelta) (uint64, bool, error) {
	snapshot, ok := catalog.snapshotByRevision(name, expectedRevision)
	if !ok { return 0, false, nil }
	if newSourceVersion <= snapshot.SourceVersion {
		return 0, false, fmt.Errorf("delta publication requires a newer source version than %d", snapshot.SourceVersion)
	}
	updated, err := applyTableJoinStatisticsDelta(snapshot.Statistics, delta, true)
	if err != nil { return 0, false, err }
	return catalog.publishIfRevision(name, expectedRevision, newSourceVersion, updated, true)
}

// ApplyDeltasAndPublish applies an ordered batch of exact row deltas to one
// immutable snapshot and publishes only the final result. Intermediate states
// remain private; any invalid delta aborts the batch without changing Catalog.
// The batch is fenced by expectedRevision and advances the source version once.
func (catalog *JoinStatisticsCatalog) ApplyDeltasAndPublish(
	name string,
	expectedRevision uint64,
	newSourceVersion uint64,
	deltas []TableJoinStatisticsDelta,
) (uint64, bool, error) {
	if len(deltas) == 0 {
		return 0, false, fmt.Errorf("statistics delta batch must not be empty")
	}
	snapshot, ok := catalog.snapshotByRevision(name, expectedRevision)
	if !ok {
		return 0, false, nil
	}
	if newSourceVersion <= snapshot.SourceVersion {
		return 0, false, fmt.Errorf("delta publication requires a newer source version than %d", snapshot.SourceVersion)
	}

	updated := snapshot.Statistics
	workspace := &tableJoinStatisticsDeltaWorkspace{deferHistograms: true}
	for index, delta := range deltas {
		next, err := applyTableJoinStatisticsDeltaWithWorkspace(updated, delta, true, workspace)
		if err != nil {
			return 0, false, fmt.Errorf("apply statistics delta %d/%d: %w", index+1, len(deltas), err)
		}
		updated = next
	}
	// Frequency maps have already been updated and checked for every ordered
	// delta. Rebuild each affected histogram once, immediately before publish.
	if err := finalizeTableJoinStatisticsDeltaWorkspaceHistograms(&updated, workspace); err != nil {
		return 0, false, fmt.Errorf("finalize statistics delta batch: %w", err)
	}
	return catalog.publishIfRevision(name, expectedRevision, newSourceVersion, updated, true)
}

// GetByRevision returns a detached snapshot only when its catalog revision
// matches the requested revision.
func (catalog *JoinStatisticsCatalog) GetByRevision(name string, revision uint64) (JoinStatisticsSnapshot, bool) {
	snapshot, ok := catalog.snapshotByRevision(name, revision)
	if !ok {
		return JoinStatisticsSnapshot{}, false
	}
	return cloneJoinStatisticsSnapshot(snapshot), true
}

// snapshotByRevision returns a shallow view of an immutable catalog snapshot.
// It must remain private: callers may inspect it but must never mutate it.
func (catalog *JoinStatisticsCatalog) snapshotByRevision(name string, revision uint64) (JoinStatisticsSnapshot, bool) {
	if catalog == nil || revision == 0 { return JoinStatisticsSnapshot{}, false }
	catalog.mu.RLock()
	entry, ok := catalog.entries[name]
	if !ok || entry.snapshot.Revision != revision {
		catalog.mu.RUnlock()
		return JoinStatisticsSnapshot{}, false
	}
	snapshot := entry.snapshot
	catalog.mu.RUnlock()
	return snapshot, true
}


// CollectDeltaAndPublish scans actual inserted/deleted rows for the complete
// key vectors in the current snapshot, applies the exact delta, and publishes
// against the expected revision. It returns published=false when another
// writer has already replaced the snapshot.
func (catalog *JoinStatisticsCatalog) CollectDeltaAndPublish(
	name string,
	expectedRevision uint64,
	newSourceVersion uint64,
	addedRows *Table,
	removedRows *Table,
	context *EvaluationContext,
) (uint64, bool, error) {
	snapshot, ok := catalog.snapshotByRevision(name, expectedRevision)
	if !ok { return 0, false, nil }
	if newSourceVersion <= snapshot.SourceVersion {
		return 0, false, fmt.Errorf("delta publication requires a newer source version than %d", snapshot.SourceVersion)
	}
	delta, err := CollectTableJoinStatisticsDelta(addedRows, removedRows, snapshot.Statistics.CompleteKeyVectors, context)
	if err != nil { return 0, false, err }
	updated, err := applyTableJoinStatisticsDelta(snapshot.Statistics, delta, true)
	if err != nil { return 0, false, err }
	return catalog.publishIfRevision(name, expectedRevision, newSourceVersion, updated, true)
}
