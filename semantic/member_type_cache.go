package semantic

import (
	"sync"
	"sync/atomic"

	"github.com/jilieryuyi/go-m/ast"
)

// MemberTypeCacheStats reports the current cache occupancy and cumulative
// lookup/invalidation activity.
type MemberTypeCacheStats struct {
	Hits       uint64
	Misses     uint64
	Stores     uint64
	Invalidated uint64
	Entries    int
}

type memberTypeCacheKey struct {
	version  uint64
	identity MemberIdentity
}

// MemberTypeCache stores inferred member types against immutable dependency
// graph snapshots. A cache entry is reusable only for the exact graph version
// and stable member identity that produced it.
type MemberTypeCache struct {
	mu          sync.RWMutex
	entries     map[memberTypeCacheKey]Type
	hits        atomic.Uint64
	misses      atomic.Uint64
	stores      atomic.Uint64
	invalidated atomic.Uint64
}

// NewMemberTypeCache creates an empty, concurrency-safe member type cache.
func NewMemberTypeCache() *MemberTypeCache {
	return &MemberTypeCache{entries: make(map[memberTypeCacheKey]Type)}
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
	key := memberTypeCacheKey{version: graph.SnapshotVersion(), identity: identity}
	c.mu.RLock()
	value, exists := c.entries[key]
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
	key := memberTypeCacheKey{version: graph.SnapshotVersion(), identity: identity}
	c.mu.Lock()
	if c.entries == nil {
		c.entries = make(map[memberTypeCacheKey]Type)
	}
	c.entries[key] = value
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
	moved := make(map[memberTypeCacheKey]Type)
	removed := 0
	for key, value := range c.entries {
		if key.version != plan.PreviousSnapshotVersion {
			continue
		}
		delete(c.entries, key)
		if _, invalidate := affected[key.identity]; invalidate {
			removed++
			continue
		}
		next := memberTypeCacheKey{version: plan.CurrentSnapshotVersion, identity: key.identity}
		moved[next] = CloneType(value)
	}
	for key, value := range moved {
		c.entries[key] = value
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
	removed := 0
	for key := range c.entries {
		if key.version == version {
			delete(c.entries, key)
			removed++
		}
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
	for key := range c.entries {
		if _, ok := keep[key.version]; ok {
			continue
		}
		delete(c.entries, key)
		removed++
	}
	c.invalidated.Add(uint64(removed))
	return removed
}

// Clear removes all entries but preserves cumulative counters.
func (c *MemberTypeCache) Clear() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.entries = make(map[memberTypeCacheKey]Type)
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
		Invalidated: c.invalidated.Load(), Entries: len(c.entries),
	}
	c.mu.RUnlock()
	return stats
}
