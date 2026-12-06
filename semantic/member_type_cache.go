package semantic

import (
	"sync"
	"sync/atomic"

	"github.com/jilieryuyi/go-m/ast"
)

// MemberTypeCacheStats reports the current cache occupancy and cumulative
// lookup/invalidation activity.
type MemberTypeCacheStats struct {
	Hits        uint64
	Misses      uint64
	Stores      uint64
	Invalidated uint64
	Entries     int
}

// MemberTypeCache stores inferred member types against immutable dependency
// graph snapshots. Entries are partitioned by graph version so invalidating a
// snapshot can drop its whole partition without scanning unrelated members.
type MemberTypeCache struct {
	mu          sync.RWMutex
	entries     map[uint64]map[MemberIdentity]Type
	entryCount  int
	hits        atomic.Uint64
	misses      atomic.Uint64
	stores      atomic.Uint64
	invalidated atomic.Uint64
}

// NewMemberTypeCache creates an empty, concurrency-safe member type cache.
func NewMemberTypeCache() *MemberTypeCache {
	return &MemberTypeCache{entries: make(map[uint64]map[MemberIdentity]Type)}
}

// Get retrieves a detached type for a member in graph's exact snapshot.
// Ambiguous identities are deliberately rejected rather than sharing entries.
func (c *MemberTypeCache) Get(graph *DependencyGraph, member *ast.SectionMember) (Type, bool) {
	if c == nil || graph == nil || member == nil {
		return Type{}, false
	}
	identity, ok := graph.IdentityOf(member)
	if !ok || graph.IdentityCount(identity) != 1 {
		c.recordMiss()
		return Type{}, false
	}
	version := graph.SnapshotVersion()
	c.mu.RLock()
	value, exists := c.entries[version][identity]
	c.mu.RUnlock()
	if exists {
		c.hits.Add(1)
	} else {
		c.misses.Add(1)
	}
	if !exists {
		return Type{}, false
	}
	return CloneType(value), true
}

// Store records a detached inferred type for a uniquely identified member.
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
	if c.entries == nil {
		c.entries = make(map[uint64]map[MemberIdentity]Type)
	}
	if c.entries[version] == nil {
		c.entries[version] = make(map[MemberIdentity]Type)
	}
	if _, exists := c.entries[version][identity]; !exists {
		c.entryCount++
	}
	c.entries[version][identity] = value
	c.stores.Add(1)
	c.mu.Unlock()
	return true
}

func (c *MemberTypeCache) recordMiss() {
	if c == nil {
		return
	}
	c.misses.Add(1)
}

// ApplyPlan advances entries from the plan's previous graph snapshot to its
// current snapshot. Entries in the type-dependency invalidation closure are
// discarded; unaffected entries are cloned forward. Entries from unrelated
// snapshots are left untouched. The operation is atomic to concurrent readers.
func (c *MemberTypeCache) ApplyPlan(plan KindAwareIncrementalAnalysisPlan) int {
	if c == nil || plan.Kinds&MemberDependencyType == 0 ||
		plan.PreviousSnapshotVersion == plan.CurrentSnapshotVersion {
		return 0
	}
	affected := make(map[MemberIdentity]struct{}, len(plan.InvalidatedIdentities))
	// Preserve the full invalidation closure, including identities whose
	// declarations disappeared or became ambiguous in the current snapshot.
	for _, identity := range plan.InvalidatedIdentities {
		affected[identity] = struct{}{}
	}
	// Components additionally carry complete affected SCCs, including peers
	// that must be recomputed together even when they are not direct dependents.
	for _, component := range plan.Components {
		for _, identity := range component {
			affected[identity] = struct{}{}
		}
	}
	// Removed declarations have no component in the current graph, but their
	// old cached types must still be discarded rather than migrated.
	for _, change := range plan.Diff.Removed {
		affected[change.Identity] = struct{}{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		return 0
	}
	previous := c.entries[plan.PreviousSnapshotVersion]
	if len(previous) == 0 {
		return 0
	}
	next := make(map[MemberIdentity]Type, len(previous))
	removed := 0
	for identity, value := range previous {
		if _, invalidate := affected[identity]; invalidate {
			removed++
			continue
		}
		next[identity] = CloneType(value)
	}
	delete(c.entries, plan.PreviousSnapshotVersion)
	c.entryCount -= len(previous)
	if len(next) != 0 {
		if c.entries[plan.CurrentSnapshotVersion] == nil {
			c.entries[plan.CurrentSnapshotVersion] = make(map[MemberIdentity]Type, len(next))
		}
		for identity, value := range next {
			if _, exists := c.entries[plan.CurrentSnapshotVersion][identity]; !exists {
				c.entryCount++
			}
			c.entries[plan.CurrentSnapshotVersion][identity] = value
		}
	}
	c.invalidated.Add(uint64(removed))
	return removed
}

// InvalidateSnapshot removes every cached member type belonging to version.
func (c *MemberTypeCache) InvalidateSnapshot(version uint64) int {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	removed := len(c.entries[version])
	if removed != 0 {
		delete(c.entries, version)
		c.entryCount -= removed
	}
	c.invalidated.Add(uint64(removed))
	return removed
}

// RetainSnapshots atomically removes entries whose graph snapshot version is not
// present in keepVersions. Passing no versions clears the cache. Snapshot clones
// share a version and are therefore retained or removed together. The returned
// count is the number of removed entries, not the number of snapshot versions.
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
	for version, entries := range c.entries {
		if _, ok := keep[version]; ok {
			continue
		}
		removed += len(entries)
		delete(c.entries, version)
	}
	c.entryCount -= removed
	c.invalidated.Add(uint64(removed))
	return removed
}

// Clear removes all entries but preserves cumulative counters.
func (c *MemberTypeCache) Clear() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.entries = make(map[uint64]map[MemberIdentity]Type)
	c.entryCount = 0
	c.mu.Unlock()
}

// Stats returns race-safe statistics. Entries is sampled under the map read lock;
// cumulative counters are loaded independently and may advance concurrently.
func (c *MemberTypeCache) Stats() MemberTypeCacheStats {
	if c == nil {
		return MemberTypeCacheStats{}
	}
	c.mu.RLock()
	stats := MemberTypeCacheStats{
		Hits: c.hits.Load(), Misses: c.misses.Load(), Stores: c.stores.Load(),
		Invalidated: c.invalidated.Load(), Entries: c.entryCount,
	}
	c.mu.RUnlock()
	return stats
}
