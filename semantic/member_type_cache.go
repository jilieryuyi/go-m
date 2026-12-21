package semantic

import (
	"sync"
	"sync/atomic"
	"time"

	"github.com/jilieryuyi/go-m/ast"
)

// MemberTypeCacheOptions bounds the number of retained snapshots and entries.
// A zero limit means unlimited/disabled. TTL is measured from partition creation;
// MaxIdleTime is refreshed by successful reads and writes. Expiration is partition-wide.
type MemberTypeCacheOptions struct {
	MaxSnapshots int
	MaxEntries   int
	TTL          time.Duration
	MaxIdleTime  time.Duration
}

// MemberTypeCacheStats reports cache occupancy and cumulative activity.
type MemberTypeCacheStats struct {
	HitRate           float64
	Hits              uint64
	Misses            uint64
	Stores            uint64
	Invalidated       uint64
	EvictedPartitions uint64
	EvictedEntries    uint64
	ExpiredPartitions uint64
	ExpiredEntries    uint64
	Entries           int
	Partitions        int
}

type memberTypeCachePartition struct {
	entries   map[MemberIdentity]Type
	lastUsed  atomic.Int64
	createdAt atomic.Int64
}

// MemberTypeCache stores inferred member types in snapshot-version partitions.
// Partition recency is updated atomically so cache hits retain the read lock.
type MemberTypeCache struct {
	mu          sync.RWMutex
	entries     map[uint64]*memberTypeCachePartition
	entryCount  int
	options     MemberTypeCacheOptions
	hits        atomic.Uint64
	misses      atomic.Uint64
	stores      atomic.Uint64
	invalidated atomic.Uint64
	evictedPartitions atomic.Uint64
	evictedEntries    atomic.Uint64
	expiredPartitions atomic.Uint64
	expiredEntries    atomic.Uint64
	lastTouch         atomic.Int64
}

// NewMemberTypeCache creates an unbounded, concurrency-safe member type cache.
func NewMemberTypeCache() *MemberTypeCache {
	return NewMemberTypeCacheWithOptions(MemberTypeCacheOptions{})
}

// NewMemberTypeCacheWithOptions creates a cache with optional snapshot and
// entry limits. Zero-valued limits are unlimited.
func NewMemberTypeCacheWithOptions(options MemberTypeCacheOptions) *MemberTypeCache {
	if options.MaxSnapshots < 0 {
		options.MaxSnapshots = 0
	}
	if options.MaxEntries < 0 {
		options.MaxEntries = 0
	}
	return &MemberTypeCache{
		entries: make(map[uint64]*memberTypeCachePartition),
		options: options,
	}
}

func (c *MemberTypeCache) touch(partition *memberTypeCachePartition) {
	if partition == nil {
		return
	}
	for {
		current := partition.lastUsed.Load()
		// Strictly monotonic recency ticks keep LRU ordering stable even when
		// clock resolution or concurrent stores land in the same nanosecond.
		next := time.Now().UnixNano()
		global := c.lastTouch.Load()
		if next <= current {
			next = current + 1
		}
		if next <= global {
			next = global + 1
		}
		if partition.lastUsed.CompareAndSwap(current, next) {
			for {
				seen := c.lastTouch.Load()
				if next <= seen || c.lastTouch.CompareAndSwap(seen, next) {
					return
				}
			}
		}
	}
}

func (c *MemberTypeCache) expired(partition *memberTypeCachePartition, now time.Time) bool {
	if partition == nil {
		return false
	}
	nowNS := now.UnixNano()
	if c.options.TTL > 0 {
		created := partition.createdAt.Load()
		if created > 0 && nowNS-created >= int64(c.options.TTL) {
			return true
		}
	}
	if c.options.MaxIdleTime > 0 {
		lastUsed := partition.lastUsed.Load()
		if lastUsed > 0 && nowNS-lastUsed >= int64(c.options.MaxIdleTime) {
			return true
		}
	}
	return false
}

func (c *MemberTypeCache) expirePartitionLocked(version uint64) int {
	partition := c.entries[version]
	if partition == nil {
		return 0
	}
	removed := len(partition.entries)
	delete(c.entries, version)
	c.entryCount -= removed
	c.expiredPartitions.Add(1)
	c.expiredEntries.Add(uint64(removed))
	return removed
}

// Get retrieves a detached type for a member in graph's exact snapshot.
// Ambiguous identities are deliberately rejected rather than sharing entries.
func (c *MemberTypeCache) Get(graph *DependencyGraph, member *ast.SectionMember) (Type, bool) {
	if c == nil || graph == nil || member == nil {
		return Type{}, false
	}
	identity, ok := graph.IdentityOf(member)
	if !ok || graph.IdentityCount(identity) != 1 {
		c.misses.Add(1)
		return Type{}, false
	}
	version := graph.SnapshotVersion()
	c.mu.RLock()
	partition := c.entries[version]
	if c.expired(partition, time.Now()) {
		c.mu.RUnlock()
		c.mu.Lock()
		if c.entries[version] == partition && c.expired(partition, time.Now()) {
			c.expirePartitionLocked(version)
		}
		c.mu.Unlock()
		c.misses.Add(1)
		return Type{}, false
	}
	var value Type
	var exists bool
	if partition != nil {
		value, exists = partition.entries[identity]
	}
	c.mu.RUnlock()
	if exists {
		c.touch(partition)
		c.hits.Add(1)
		return CloneType(value), true
	}
	c.misses.Add(1)
	return Type{}, false
}

func (c *MemberTypeCache) removePartitionLocked(version uint64, evicted bool) int {
	partition := c.entries[version]
	if partition == nil {
		return 0
	}
	removed := len(partition.entries)
	delete(c.entries, version)
	c.entryCount -= removed
	if evicted {
		c.evictedPartitions.Add(1)
		c.evictedEntries.Add(uint64(removed))
	}
	return removed
}

// evictOldestPartitionLocked removes the least-recently-used partition except
// the protected target version. The caller must hold c.mu for writing.
func (c *MemberTypeCache) evictOldestPartitionLocked(protected uint64) bool {
	var oldestVersion uint64
	var oldest *memberTypeCachePartition
	var oldestTick int64
	for version, partition := range c.entries {
		if version == protected {
			continue
		}
		tick := partition.lastUsed.Load()
		if oldest == nil || tick < oldestTick {
			oldestVersion, oldest, oldestTick = version, partition, tick
		}
	}
	if oldest == nil {
		return false
	}
	c.removePartitionLocked(oldestVersion, true)
	return true
}

// Store records a detached inferred type for a uniquely identified member.
// It returns false if the configured entry limit is full and no other snapshot
// partition can be evicted without evicting the target snapshot itself.
func (c *MemberTypeCache) Store(graph *DependencyGraph, member *ast.SectionMember, typ Type) bool {
	if c == nil || graph == nil || member == nil {
		return false
	}
	identity, ok := graph.IdentityOf(member)
	if !ok || graph.IdentityCount(identity) != 1 {
		return false
	}
	value := CloneType(typ)
	version := graph.SnapshotVersion()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[uint64]*memberTypeCachePartition)
	}

	partition := c.entries[version]
	if c.expired(partition, time.Now()) {
		c.expirePartitionLocked(version)
		partition = nil
	}
	alreadyPresent := false
	if partition != nil {
		_, alreadyPresent = partition.entries[identity]
	}
	if !alreadyPresent && c.options.MaxEntries > 0 {
		for c.entryCount >= c.options.MaxEntries {
			if !c.evictOldestPartitionLocked(version) {
				return false
			}
		}
	}
	if partition == nil {
		if c.options.MaxSnapshots > 0 {
			for len(c.entries) >= c.options.MaxSnapshots {
				if !c.evictOldestPartitionLocked(version) {
					return false
				}
			}
		}
		partition = &memberTypeCachePartition{entries: make(map[MemberIdentity]Type)}
		partition.createdAt.Store(time.Now().UnixNano())
		c.entries[version] = partition
	}
	if !alreadyPresent {
		c.entryCount++
	}
	partition.entries[identity] = value
	c.touch(partition)
	c.stores.Add(1)
	return true
}

// ApplyPlan advances entries from the previous graph snapshot to its current
// snapshot. Unaffected entries are cloned forward; unrelated partitions remain.
func (c *MemberTypeCache) ApplyPlan(plan KindAwareIncrementalAnalysisPlan) int {
	if c == nil || plan.Kinds&MemberDependencyType == 0 ||
		plan.PreviousSnapshotVersion == plan.CurrentSnapshotVersion {
		return 0
	}
	affected := make(map[MemberIdentity]struct{}, len(plan.InvalidatedIdentities))
	for _, identity := range plan.InvalidatedIdentities {
		affected[identity] = struct{}{}
	}
	for _, component := range plan.Components {
		for _, identity := range component {
			affected[identity] = struct{}{}
		}
	}
	for _, change := range plan.Diff.Removed {
		affected[change.Identity] = struct{}{}
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	previous := c.entries[plan.PreviousSnapshotVersion]
	if c.expired(previous, time.Now()) {
		c.expirePartitionLocked(plan.PreviousSnapshotVersion)
		return 0
	}
	if previous == nil {
		return 0
	}
	next := make(map[MemberIdentity]Type, len(previous.entries))
	removed := 0
	for identity, value := range previous.entries {
		if _, invalidate := affected[identity]; invalidate {
			removed++
			continue
		}
		next[identity] = CloneType(value)
	}
	delete(c.entries, plan.PreviousSnapshotVersion)
	c.entryCount -= len(previous.entries)
	if len(next) > 0 {
		current := c.entries[plan.CurrentSnapshotVersion]
		if c.expired(current, time.Now()) {
			c.expirePartitionLocked(plan.CurrentSnapshotVersion)
			current = nil
		}
		if current == nil {
			current = &memberTypeCachePartition{entries: make(map[MemberIdentity]Type)}
			current.createdAt.Store(time.Now().UnixNano())
			c.entries[plan.CurrentSnapshotVersion] = current
		}
		for identity, value := range next {
			if _, exists := current.entries[identity]; !exists {
				c.entryCount++
			}
			current.entries[identity] = value
		}
		c.touch(current)
	}
	c.invalidated.Add(uint64(removed))
	c.enforceLimitsLocked(plan.CurrentSnapshotVersion)
	return removed
}

// enforceLimitsLocked evicts least-recently-used partitions until snapshot and
// entry limits are satisfied. If one protected partition alone exceeds the
// entry limit after migration, it is trimmed to the configured bound.

// CacheMaintenanceResult reports the work performed by a runtime option update.
type CacheMaintenanceResult struct {
	ExpiredEntries    int
	ExpiredPartitions int
	EvictedEntries    int
	EvictedPartitions int
}

// SetOptions changes cache limits and expiration policies atomically, then
// immediately removes expired or over-capacity data. Zero limits disable a
// policy; negative limits and durations are normalized to zero.
func (c *MemberTypeCache) SetOptions(options MemberTypeCacheOptions) CacheMaintenanceResult {
	if c == nil {
		return CacheMaintenanceResult{}
	}
	if options.MaxSnapshots < 0 {
		options.MaxSnapshots = 0
	}
	if options.MaxEntries < 0 {
		options.MaxEntries = 0
	}
	if options.TTL < 0 {
		options.TTL = 0
	}
	if options.MaxIdleTime < 0 {
		options.MaxIdleTime = 0
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.options = options
	beforeExpired := c.expiredEntries.Load()
	beforeExpiredPartitions := c.expiredPartitions.Load()
	beforeEvicted := c.evictedEntries.Load()
	beforeEvictedPartitions := c.evictedPartitions.Load()

	now := time.Now()
	for version, partition := range c.entries {
		if c.expired(partition, now) {
			c.expirePartitionLocked(version)
		}
	}
	c.enforceConfiguredLimitsLocked()

	return CacheMaintenanceResult{
		ExpiredEntries: int(c.expiredEntries.Load() - beforeExpired),
		ExpiredPartitions: int(c.expiredPartitions.Load() - beforeExpiredPartitions),
		EvictedEntries: int(c.evictedEntries.Load() - beforeEvicted),
		EvictedPartitions: int(c.evictedPartitions.Load() - beforeEvictedPartitions),
	}
}

// evictOldestAnyPartitionLocked removes the least-recently-used partition.
// The caller must hold c.mu for writing.
func (c *MemberTypeCache) evictOldestAnyPartitionLocked() bool {
	var oldestVersion uint64
	var oldest *memberTypeCachePartition
	var oldestTick int64
	for version, partition := range c.entries {
		tick := partition.lastUsed.Load()
		if oldest == nil || tick < oldestTick {
			oldestVersion, oldest, oldestTick = version, partition, tick
		}
	}
	if oldest == nil {
		return false
	}
	c.removePartitionLocked(oldestVersion, true)
	return true
}

// enforceConfiguredLimitsLocked applies limits without protecting a particular
// snapshot; used when the caller changes options at runtime.
func (c *MemberTypeCache) enforceConfiguredLimitsLocked() {
	for c.options.MaxSnapshots > 0 && len(c.entries) > c.options.MaxSnapshots {
		if !c.evictOldestAnyPartitionLocked() {
			break
		}
	}
	for c.options.MaxEntries > 0 && c.entryCount > c.options.MaxEntries {
		c.evictEntriesLocked(c.entryCount - c.options.MaxEntries)
	}
}

// evictEntriesLocked removes the requested number of entries from the
// least-recently-used partitions, retaining a partially needed partition.
func (c *MemberTypeCache) evictEntriesLocked(count int) {
	for count > 0 {
		var oldestVersion uint64
		var oldest *memberTypeCachePartition
		var oldestTick int64
		for version, partition := range c.entries {
			tick := partition.lastUsed.Load()
			if oldest == nil || tick < oldestTick {
				oldestVersion, oldest, oldestTick = version, partition, tick
			}
		}
		if oldest == nil {
			return
		}
		if len(oldest.entries) <= count {
			removed := len(oldest.entries)
			c.removePartitionLocked(oldestVersion, true)
			count -= removed
			continue
		}
		for identity := range oldest.entries {
			delete(oldest.entries, identity)
			c.entryCount--
			count--
			c.evictedEntries.Add(1)
			if count == 0 {
				break
			}
		}
	}
}

func (c *MemberTypeCache) enforceLimitsLocked(protected uint64) {
	for c.options.MaxSnapshots > 0 && len(c.entries) > c.options.MaxSnapshots {
		if !c.evictOldestPartitionLocked(protected) {
			break
		}
	}
	for c.options.MaxEntries > 0 && c.entryCount > c.options.MaxEntries {
		if c.evictOldestPartitionLocked(protected) {
			continue
		}
		partition := c.entries[protected]
		if partition == nil {
			break
		}
		for identity := range partition.entries {
			delete(partition.entries, identity)
			c.entryCount--
			c.evictedEntries.Add(1)
			if c.entryCount <= c.options.MaxEntries {
				break
			}
		}
		if len(partition.entries) == 0 {
			delete(c.entries, protected)
			c.evictedPartitions.Add(1)
		}
	}
}

// InvalidateSnapshot removes every cached member type belonging to version.
func (c *MemberTypeCache) InvalidateSnapshot(version uint64) int {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	partition := c.entries[version]
	if partition == nil {
		return 0
	}
	removed := c.removePartitionLocked(version, false)
	c.invalidated.Add(uint64(removed))
	return removed
}

// RetainSnapshots atomically removes entries whose graph snapshot version is not
// present in keepVersions. Passing no versions clears the cache.
func (c *MemberTypeCache) RetainSnapshots(keepVersions ...uint64) int {
	if c == nil {
		return 0
	}
	keep := make(map[uint64]struct{}, len(keepVersions))
	for _, version := range keepVersions {
		keep[version] = struct{}{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	removed := 0
	for version := range c.entries {
		if _, ok := keep[version]; ok {
			continue
		}
		removed += c.removePartitionLocked(version, false)
	}
	c.invalidated.Add(uint64(removed))
	return removed
}


 // PruneExpired removes partitions whose absolute TTL or idle timeout elapsed.
func (c *MemberTypeCache) PruneExpired(now time.Time) int {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	removed := 0
	for version, partition := range c.entries {
		if c.expired(partition, now) {
			removed += c.expirePartitionLocked(version)
		}
	}
	return removed
}

// StartJanitor optionally starts periodic expiration cleanup. The cache does
// not start background goroutines by itself; callers own the returned stop
// function and should call it when the cache's lifecycle ends.
func (c *MemberTypeCache) StartJanitor(interval time.Duration) func() {
	if c == nil || interval <= 0 {
		return func() {}
	}
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case now := <-ticker.C:
				c.PruneExpired(now)
			case <-stop:
				return
			}
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			close(stop)
			<-done
		})
	}
}

// Clear removes all entries but preserves cumulative counters.
func (c *MemberTypeCache) Clear() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.entries = make(map[uint64]*memberTypeCachePartition)
	c.entryCount = 0
	c.mu.Unlock()
}

// Stats returns race-safe statistics; cumulative counters are independently sampled.
func (c *MemberTypeCache) Stats() MemberTypeCacheStats {
	if c == nil {
		return MemberTypeCacheStats{}
	}
	c.mu.RLock()
	hits, misses := c.hits.Load(), c.misses.Load()
	totalLookups := hits + misses
	hitRate := 0.0
	if totalLookups > 0 {
		hitRate = float64(hits) / float64(totalLookups)
	}
	stats := MemberTypeCacheStats{
		Hits: hits, Misses: misses, HitRate: hitRate, Stores: c.stores.Load(),
		Invalidated: c.invalidated.Load(), EvictedPartitions: c.evictedPartitions.Load(),
		EvictedEntries: c.evictedEntries.Load(), ExpiredPartitions: c.expiredPartitions.Load(),
		ExpiredEntries: c.expiredEntries.Load(), Entries: c.entryCount,
		Partitions: len(c.entries),
	}
	c.mu.RUnlock()
	return stats
}