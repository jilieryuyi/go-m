package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sync"
)

// TableLineageResultCache stores computed values by a caller-supplied,
// versioned cache key. Values are opaque to the cache implementation.
type TableLineageResultCache interface {
	Get(key string) (value any, ok bool)
	Set(key string, value any)
	Delete(key string) bool
}

// TableLineageResultCacheStats is a point-in-time snapshot of cache operations.
type TableLineageResultCacheStats struct {
	Entries uint64 `json:"entries"`
	Hits uint64 `json:"hits"`
	Misses uint64 `json:"misses"`
	Writes uint64 `json:"writes"`
	Deletes uint64 `json:"deletes"`
}

// MemoryTableLineageResultCache is a concurrency-safe, process-local cache.
// It deliberately does not clone values: callers own value immutability and
// must not mutate an object after inserting it if other readers may use it.
type MemoryTableLineageResultCache struct {
	mu sync.RWMutex
	values map[string]any
	hits uint64
	misses uint64
	writes uint64
	deletes uint64
}

// NewMemoryTableLineageResultCache creates an initialized in-memory cache.
func NewMemoryTableLineageResultCache() *MemoryTableLineageResultCache {
	return &MemoryTableLineageResultCache{values:make(map[string]any)}
}

// Get retrieves a cached value and records a hit or miss.
func (c *MemoryTableLineageResultCache) Get(key string) (any,bool) {
	if c==nil || key=="" { return nil,false }
	c.mu.Lock()
	defer c.mu.Unlock()
	value,ok:=c.values[key]
	if ok { c.hits++ } else { c.misses++ }
	return value,ok
}

// Set stores or replaces a cached value. Empty keys are ignored.
func (c *MemoryTableLineageResultCache) Set(key string,value any) {
	if c==nil || key=="" { return }
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.values==nil { c.values=make(map[string]any) }
	c.values[key]=value
	c.writes++
}

// Delete removes a cached entry and reports whether it existed.
func (c *MemoryTableLineageResultCache) Delete(key string) bool {
	if c==nil || key=="" { return false }
	c.mu.Lock()
	defer c.mu.Unlock()
	if _,ok:=c.values[key];!ok { return false }
	delete(c.values,key)
	c.deletes++
	return true
}

// Clear removes all entries without resetting cumulative operation counters.
func (c *MemoryTableLineageResultCache) Clear() {
	if c==nil { return }
	c.mu.Lock()
	defer c.mu.Unlock()
	c.values=make(map[string]any)
}

// Stats returns a consistent snapshot of cache size and operation counters.
func (c *MemoryTableLineageResultCache) Stats() TableLineageResultCacheStats {
	if c==nil { return TableLineageResultCacheStats{} }
	c.mu.RLock()
	defer c.mu.RUnlock()
	return TableLineageResultCacheStats{
		Entries:uint64(len(c.values)),Hits:c.hits,Misses:c.misses,
		Writes:c.writes,Deletes:c.deletes,
	}
}

// TableLineageResultCacheKey creates a namespace- and execution-context-aware
// key from a semantic node fingerprint. The execution context should include
// source snapshot/version IDs and any other inputs not represented by lineage.
// Including it prevents reusing a structurally identical node against changed
// external data or a different execution environment.
func TableLineageResultCacheKey(fingerprint,executionContext string) (string,error) {
	if fingerprint=="" { return "",fmt.Errorf("lineage fingerprint must not be empty") }
	if executionContext=="" { return "",fmt.Errorf("execution context must not be empty") }
	payload:=[]byte("go-m-lineage-cache-v1\x00"+fingerprint+"\x00"+executionContext)
	sum:=sha256.Sum256(payload)
	return hex.EncodeToString(sum[:]),nil
}
