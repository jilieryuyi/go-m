package runtime

import (
	"container/list"
	"crypto/sha256"
	"encoding/hex"
	"encoding/binary"
	"fmt"
	"reflect"
	"sort"
	"sync"
)

// isNilTableLineageResultCache detects both a nil interface and an interface
// containing a nil pointer/map/etc. A typed-nil cache must never pass lifecycle
// validation and silently turn invalidation into a successful no-op.
func isNilTableLineageResultCache(cache TableLineageResultCache) bool {
	if cache == nil {
		return true
	}
	value := reflect.ValueOf(cache)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	default:
		return false
	}
}

// TableLineageResultCache stores computed values by a caller-supplied,
// versioned cache key. Values are opaque to the cache implementation.
type TableLineageResultCache interface {
	Get(key string) (value any, ok bool)
	Set(key string, value any)
	Delete(key string) bool
}

// TableLineageCacheEntry is one value in an optional batch cache publication.
type TableLineageCacheEntry struct {
	Key string
	Value any
}

// TableLineageResultCacheBatchWriter is an optional extension implemented by
// caches that can publish a batch under one visibility boundary. SetMany must
// be all-or-nothing: on error, no entry from the batch may become visible and
// no pre-existing value may be changed. Implementations that cannot provide
// this guarantee must not implement this interface.
type TableLineageResultCacheBatchWriter interface {
	SetMany(entries []TableLineageCacheEntry) error
}

// TableLineageResultCacheRevisionWriter adds per-execution-context generation
// fencing to atomic publication and cleanup. A generation is allocated before
// evaluation; only the newest allocated generation may publish or invalidate.
// This prevents older, slower revisions from overwriting or deleting state
// belonging to a newer run.
type TableLineageResultCacheRevisionWriter interface {
	BeginRevision(executionContext string) (uint64, error)
	SetManyForRevision(executionContext string, generation uint64, entries []TableLineageCacheEntry) error
	DeleteManyForRevision(executionContext string, generation uint64, keys []string, reason string) (TableLineageCacheInvalidation, error)
}


// TableLineageResultCacheRevisionGenerationReader exposes the current
// generation so a coordinator can validate a checkpoint before resuming it.
// Durable cache adapters should implement this using their persisted fence.
type TableLineageResultCacheRevisionGenerationReader interface {
	CurrentRevisionGeneration(executionContext string) (uint64, bool)
}

// TableLineageResultCacheRevisionCommitter atomically publishes a revision's
// result batch and removes obsolete keys under the same generation fence.
// Implementations must leave the cache unchanged when validation fails.
type TableLineageResultCacheRevisionCommitter interface {
	CommitRevision(executionContext string, generation uint64, entries []TableLineageCacheEntry, obsoleteKeys []string, reason string) (TableLineageCacheInvalidation, error)
}

// ErrTableLineageRevisionSuperseded indicates that a newer revision has already
// started for the same execution context, so this revision may not publish or
// perform obsolete-entry cleanup.
var ErrTableLineageRevisionSuperseded = fmt.Errorf("lineage revision was superseded by a newer generation")

// TableLineageResultCacheStats is a point-in-time snapshot of cache operations.
type TableLineageResultCacheStats struct {
	Entries uint64 `json:"entries"`
	Capacity uint64 `json:"capacity"`
	Hits uint64 `json:"hits"`
	Misses uint64 `json:"misses"`
	Writes uint64 `json:"writes"`
	Deletes uint64 `json:"deletes"`
	Evictions uint64 `json:"evictions"`
	Invalidations uint64 `json:"invalidations"`
}

// TableLineageCacheInvalidation describes a batch of explicitly invalidated keys.
type TableLineageCacheInvalidation struct {
	Reason string `json:"reason"`
	Requested int `json:"requested"`
	Removed int `json:"removed"`
}

// cacheEntry stores an opaque value and its LRU list element.
type cacheEntry struct {
	key string
	value any
}

// MemoryTableLineageResultCache is a concurrency-safe, process-local LRU cache.
// It deliberately does not clone values: callers own value immutability.
type MemoryTableLineageResultCache struct {
	mu sync.Mutex
	values map[string]*list.Element
	lru *list.List
	maxEntries int
	revisionGenerations map[string]uint64
	hits,misses,writes,deletes,evictions,invalidations uint64
}

// NewMemoryTableLineageResultCache creates an unbounded in-memory cache.
func NewMemoryTableLineageResultCache() *MemoryTableLineageResultCache {
	return NewBoundedMemoryTableLineageResultCache(0)
}

// NewBoundedMemoryTableLineageResultCache creates an LRU cache. A capacity
// less than or equal to zero means unlimited entries.
func NewBoundedMemoryTableLineageResultCache(maxEntries int) *MemoryTableLineageResultCache {
	return &MemoryTableLineageResultCache{values:make(map[string]*list.Element),lru:list.New(),maxEntries:maxEntries}
}

// Get retrieves a value, records a hit or miss, and promotes hits to most-recently-used.
func (c *MemoryTableLineageResultCache) Get(key string) (any,bool) {
	if c==nil || key=="" { return nil,false }
	c.mu.Lock(); defer c.mu.Unlock()
	el,ok:=c.values[key]
	if !ok { c.misses++; return nil,false }
	c.hits++; c.lru.MoveToFront(el)
	return el.Value.(*cacheEntry).value,true
}

// Set stores or replaces a value and evicts least-recently-used entries over capacity.
func (c *MemoryTableLineageResultCache) Set(key string,value any) {
	if c==nil || key=="" { return }
	c.mu.Lock(); defer c.mu.Unlock()
	c.setLocked(key, value)
}

// BeginRevision allocates a monotonically increasing generation for one
// execution context. Starting a newer run immediately fences off publication
// from every older run, even if the older evaluator finishes later.
func (c *MemoryTableLineageResultCache) BeginRevision(executionContext string) (uint64, error) {
	if c == nil {
		return 0, fmt.Errorf("lineage result cache must not be nil")
	}
	if executionContext == "" {
		return 0, fmt.Errorf("execution context must not be empty")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.revisionGenerations == nil {
		c.revisionGenerations = make(map[string]uint64)
	}
	if c.revisionGenerations[executionContext] == ^uint64(0) {
		return 0, fmt.Errorf("lineage revision generation exhausted for context %q", executionContext)
	}
	c.revisionGenerations[executionContext]++
	return c.revisionGenerations[executionContext], nil
}


// CurrentRevisionGeneration returns the current generation for an execution
// context without changing cache state.
func (c *MemoryTableLineageResultCache) CurrentRevisionGeneration(executionContext string) (uint64, bool) {
	if c == nil || executionContext == "" {
		return 0, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	generation, ok := c.revisionGenerations[executionContext]
	return generation, ok && generation != 0
}

// SetManyForRevision atomically publishes entries only if generation is still
// current. The generation check and complete batch mutation share one lock,
// making the check-and-publish operation linearizable against BeginRevision.
func (c *MemoryTableLineageResultCache) SetManyForRevision(executionContext string, generation uint64, entries []TableLineageCacheEntry) error {
	if c == nil {
		return fmt.Errorf("lineage result cache must not be nil")
	}
	if executionContext == "" || generation == 0 {
		return fmt.Errorf("execution context and non-zero revision generation are required")
	}
	for i, entry := range entries {
		if entry.Key == "" {
			return fmt.Errorf("cache batch entry %d has an empty key", i)
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.revisionGenerations[executionContext] != generation {
		return ErrTableLineageRevisionSuperseded
	}
	for _, entry := range entries {
		c.setLocked(entry.Key, entry.Value)
	}
	return nil
}

// DeleteManyForRevision removes obsolete keys only while generation remains
// current. The generation check and complete deletion share one lock, so a
// newer revision cannot begin between validation and cleanup mutation.
func (c *MemoryTableLineageResultCache) DeleteManyForRevision(executionContext string, generation uint64, keys []string, reason string) (TableLineageCacheInvalidation, error) {
	result := TableLineageCacheInvalidation{Reason: reason, Requested: len(keys)}
	if c == nil {
		return result, fmt.Errorf("lineage result cache must not be nil")
	}
	if executionContext == "" || generation == 0 {
		return result, fmt.Errorf("execution context and non-zero revision generation are required")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.revisionGenerations[executionContext] != generation {
		return result, ErrTableLineageRevisionSuperseded
	}
	seen := make(map[string]struct{}, len(keys))
	for _, key := range keys {
		if key == "" {
			continue
		}
		if _, duplicate := seen[key]; duplicate {
			continue
		}
		seen[key] = struct{}{}
		if element, ok := c.values[key]; ok {
			delete(c.values, key)
			c.lru.Remove(element)
			c.deletes++
			result.Removed++
		}
	}
	if result.Removed > 0 {
		c.invalidations++
	}
	return result, nil
}


// CommitRevision validates and applies result publication plus obsolete-key
// removal as one cache transaction. No reader can observe the intermediate
// state, and a stale generation cannot publish or invalidate anything.
func (c *MemoryTableLineageResultCache) CommitRevision(executionContext string, generation uint64, entries []TableLineageCacheEntry, obsoleteKeys []string, reason string) (TableLineageCacheInvalidation, error) {
	result := TableLineageCacheInvalidation{Reason: reason, Requested: len(obsoleteKeys)}
	if c == nil {
		return result, fmt.Errorf("lineage result cache must not be nil")
	}
	if executionContext == "" || generation == 0 {
		return result, fmt.Errorf("execution context and non-zero revision generation are required")
	}
	entryKeys := make(map[string]struct{}, len(entries))
	for i, entry := range entries {
		if entry.Key == "" {
			return result, fmt.Errorf("cache batch entry %d has an empty key", i)
		}
		entryKeys[entry.Key] = struct{}{}
	}
	for _, key := range obsoleteKeys {
		if _, conflict := entryKeys[key]; key != "" && conflict {
			return result, fmt.Errorf("cache key %q cannot be both published and invalidated in one revision commit", key)
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.revisionGenerations[executionContext] != generation {
		return result, ErrTableLineageRevisionSuperseded
	}
	for _, entry := range entries {
		c.setLocked(entry.Key, entry.Value)
	}
	seen := make(map[string]struct{}, len(obsoleteKeys))
	for _, key := range obsoleteKeys {
		if key == "" {
			continue
		}
		if _, duplicate := seen[key]; duplicate {
			continue
		}
		seen[key] = struct{}{}
		if element, ok := c.values[key]; ok {
			delete(c.values, key)
			c.lru.Remove(element)
			c.deletes++
			result.Removed++
		}
	}
	if result.Removed > 0 {
		c.invalidations++
	}
	return result, nil
}

// SetMany validates the complete batch before mutation, then publishes it
// while holding one cache lock. Readers cannot observe an intermediate batch
// state. Once validation succeeds, this implementation performs no fallible
// operations during publication. Duplicate keys use the last supplied value
// and are promoted according to their final occurrence.
func (c *MemoryTableLineageResultCache) SetMany(entries []TableLineageCacheEntry) error {
	if c == nil {
		return fmt.Errorf("lineage result cache must not be nil")
	}
	for i, entry := range entries {
		if entry.Key == "" {
			return fmt.Errorf("cache batch entry %d has an empty key", i)
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, entry := range entries {
		c.setLocked(entry.Key, entry.Value)
	}
	return nil
}

func (c *MemoryTableLineageResultCache) setLocked(key string, value any) {
	if c.values == nil {
		c.values = make(map[string]*list.Element)
	}
	if c.lru == nil {
		c.lru = list.New()
	}
	if el, ok := c.values[key]; ok {
		el.Value.(*cacheEntry).value = value
		c.lru.MoveToFront(el)
		c.writes++
		return
	}
	el := c.lru.PushFront(&cacheEntry{key: key, value: value})
	c.values[key] = el
	c.writes++
	c.evictOverflow()
}

func (c *MemoryTableLineageResultCache) evictOverflow() {
	if c.maxEntries<=0 { return }
	for len(c.values)>c.maxEntries {
		el:=c.lru.Back(); if el==nil { return }
		entry:=el.Value.(*cacheEntry)
		delete(c.values,entry.key); c.lru.Remove(el); c.evictions++
	}
}

// Delete removes a cache entry and reports whether it existed.
func (c *MemoryTableLineageResultCache) Delete(key string) bool {
	if c==nil || key=="" { return false }
	c.mu.Lock(); defer c.mu.Unlock()
	el,ok:=c.values[key]; if !ok { return false }
	delete(c.values,key); c.lru.Remove(el); c.deletes++
	return true
}

// DeleteMany removes keys in one critical section and records an invalidation batch.
func (c *MemoryTableLineageResultCache) DeleteMany(keys []string,reason string) TableLineageCacheInvalidation {
	result:=TableLineageCacheInvalidation{Reason:reason,Requested:len(keys)}
	if c==nil { return result }
	c.mu.Lock(); defer c.mu.Unlock()
	seen:=make(map[string]struct{},len(keys))
	for _,key:=range keys {
		if key=="" { continue }; if _,ok:=seen[key];ok { continue }; seen[key]=struct{}{}
		if el,ok:=c.values[key];ok { delete(c.values,key); c.lru.Remove(el); c.deletes++; result.Removed++ }
	}
	if result.Removed>0 { c.invalidations++ }
	return result
}

// Clear removes all entries without resetting cumulative operation counters.
func (c *MemoryTableLineageResultCache) Clear() {
	if c==nil { return }
	c.mu.Lock(); defer c.mu.Unlock()
	c.values=make(map[string]*list.Element); c.lru=list.New()
}

// Stats returns a consistent snapshot of cache size, capacity, and counters.
func (c *MemoryTableLineageResultCache) Stats() TableLineageResultCacheStats {
	if c==nil { return TableLineageResultCacheStats{} }
	c.mu.Lock(); defer c.mu.Unlock()
	capacity:=uint64(0); if c.maxEntries>0 { capacity=uint64(c.maxEntries) }
	return TableLineageResultCacheStats{Entries:uint64(len(c.values)),Capacity:capacity,Hits:c.hits,Misses:c.misses,Writes:c.writes,Deletes:c.deletes,Evictions:c.evictions,Invalidations:c.invalidations}
}

// TableLineageResultCacheKey creates a versioned key from semantic identity
// and a mandatory context containing all non-lineage evaluation inputs.
func TableLineageResultCacheKey(fingerprint,executionContext string) (string,error) {
	if fingerprint=="" { return "",fmt.Errorf("lineage fingerprint must not be empty") }
	if executionContext=="" { return "",fmt.Errorf("execution context must not be empty") }
	// v2 uses explicit byte lengths rather than sentinel separators. Both the
	// semantic fingerprint and execution context are caller-controlled strings
	// and may themselves contain any separator byte sequence.
	payload := make([]byte, 0, len("go-m-lineage-cache-v2")+16+len(fingerprint)+len(executionContext))
	payload = append(payload, "go-m-lineage-cache-v2"...)
	var size [8]byte
	binary.BigEndian.PutUint64(size[:], uint64(len(fingerprint)))
	payload = append(payload, size[:]...)
	payload = append(payload, fingerprint...)
	binary.BigEndian.PutUint64(size[:], uint64(len(executionContext)))
	payload = append(payload, size[:]...)
	payload = append(payload, executionContext...)
	sum:=sha256.Sum256(payload)
	return hex.EncodeToString(sum[:]),nil
}

// TableLineageGraphNodeResultCacheKeys derives cache keys for selected nodes.
// Unknown IDs fail the whole operation; duplicates in nodeIDs are removed.
func TableLineageGraphNodeResultCacheKeys(graph TableLineageGraph,nodeIDs []string,executionContext string) ([]string,error) {
	if executionContext=="" { return nil,fmt.Errorf("execution context must not be empty") }
	index,err:=BuildTableLineageGraphReuseIndex(graph); if err!=nil { return nil,err }
	ids:=append([]string(nil),nodeIDs...); sort.Strings(ids)
	result:=make([]string,0,len(ids)); previous:=""
	for _,id:=range ids {
		if id=="" { return nil,fmt.Errorf("node ID must not be empty") }
		if id==previous { continue }; previous=id
		fingerprint,ok:=index.NodeFingerprints[id]; if !ok { return nil,fmt.Errorf("unknown lineage node %q",id) }
		key,err:=TableLineageResultCacheKey(fingerprint,executionContext); if err!=nil { return nil,err }
		result=append(result,key)
	}
	return result,nil
}


// TableLineageGraphAffectedCacheNodes returns changed nodes and all upstream
// dependents that consume them. Graph edges point from an output node to its
// dependency, so invalidation walks the reverse edge direction.
func TableLineageGraphAffectedCacheNodes(graph TableLineageGraph,changedNodeIDs []string) ([]string,error) {
	if err:=graph.Validate();err!=nil { return nil,fmt.Errorf("validate lineage graph: %w",err) }
	known:=make(map[string]struct{},len(graph.Nodes))
	dependents:=make(map[string][]string,len(graph.Nodes))
	for _,node:=range graph.Nodes { known[node.ID]=struct{}{} }
	for _,edge:=range graph.Edges { dependents[edge.To]=append(dependents[edge.To],edge.From) }
	queue:=make([]string,0,len(changedNodeIDs)); seen:=make(map[string]struct{})
	for _,id:=range changedNodeIDs {
		if _,ok:=known[id];!ok { return nil,fmt.Errorf("unknown changed lineage node %q",id) }
		if _,ok:=seen[id];!ok { seen[id]=struct{}{}; queue=append(queue,id) }
	}
	for cursor:=0;cursor<len(queue);cursor++ {
		for _,parent:=range dependents[queue[cursor]] {
			if _,ok:=seen[parent];ok { continue }
			seen[parent]=struct{}{}; queue=append(queue,parent)
		}
	}
	sort.Strings(queue)
	return queue,nil
}

// InvalidateTableLineageGraphNodes invalidates cached values for changed nodes
// and every output/dependent node whose result includes them. The cache must
// support batch invalidation; generic read/write-only caches are not mutated.
func InvalidateTableLineageGraphNodes(cache TableLineageResultCache,graph TableLineageGraph,changedNodeIDs []string,executionContext,reason string) (TableLineageCacheInvalidation,error) {
	if isNilTableLineageResultCache(cache) { return TableLineageCacheInvalidation{},fmt.Errorf("lineage result cache must not be nil") }
	if executionContext=="" { return TableLineageCacheInvalidation{},fmt.Errorf("execution context must not be empty") }
	batch,ok:=cache.(interface { DeleteMany([]string,string) TableLineageCacheInvalidation })
	if !ok { return TableLineageCacheInvalidation{},fmt.Errorf("lineage result cache does not support batch invalidation") }
	affected,err:=TableLineageGraphAffectedCacheNodes(graph,changedNodeIDs)
	if err!=nil { return TableLineageCacheInvalidation{},err }
	keys,err:=TableLineageGraphNodeResultCacheKeys(graph,affected,executionContext)
	if err!=nil { return TableLineageCacheInvalidation{},err }
	return batch.DeleteMany(keys,reason),nil
}
