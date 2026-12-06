package semantic

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"sync"
)

// GenericInstantiationCacheStats is a consistent snapshot of cache activity.
type GenericInstantiationCacheStats struct {
	Hits uint64
	Misses uint64
	Evictions uint64
	Entries int
	Capacity int
}

// GenericInstantiationCache stores detached instantiated types. Entries use
// FIFO eviction and all methods are safe for concurrent use.
type GenericInstantiationCache struct {
	mu sync.Mutex
	entries map[string]Type
	order []string
	orderHead int
	orderTombstones int
	orderIndex map[string]int
	capacity int
	hits uint64
	misses uint64
	evictions uint64
}

// NewGenericInstantiationCache creates an empty cache. Its default capacity is
// 256; an optional positive argument overrides the default.
func NewGenericInstantiationCache(maxEntries ...int) *GenericInstantiationCache {
	capacity := 256
	if len(maxEntries) > 0 && maxEntries[0] > 0 {
		capacity = maxEntries[0]
	}
	return &GenericInstantiationCache{
		entries: make(map[string]Type),
		capacity: capacity,
	}
}

// Get returns a detached instantiated type for an exact signature/substitution
// pair. A nil cache is treated as a miss.
func (c *GenericInstantiationCache) Get(signature Type, substitution map[string]Type) (Type, bool) {
	if c == nil {
		return Type{}, false
	}
	key := genericInstantiationKey(signature, substitution)
	c.mu.Lock()
	value, ok := c.entries[key]
	if !ok {
		c.misses++
		c.mu.Unlock()
		return Type{}, false
	}
	c.hits++
	// Stored values are immutable snapshots: Store clones caller-owned graphs
	// before publishing them and replaces entries atomically under the mutex.
	// Capture the snapshot under lock, then perform the potentially expensive
	// graph clone after unlocking so readers do not serialize writers.
	c.mu.Unlock()
	return cloneTypeGraph(value), true
}

// Store records a detached instantiated type and evicts the oldest entry when
// the configured capacity is reached.
func (c *GenericInstantiationCache) Store(signature Type, substitution map[string]Type, instantiated Type) {
	if c == nil {
		return
	}
	key := genericInstantiationKey(signature, substitution)
	value := cloneTypeGraph(instantiated)
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.entries[key]; exists {
		c.entries[key] = value
		return
	}
	if c.capacity <= 0 {
		c.capacity = 256
	}
	if c.orderIndex == nil {
		c.orderIndex = make(map[string]int)
	}
	for len(c.entries) >= c.capacity {
		oldest, ok := popGenericCacheFIFO(&c.order, &c.orderHead, &c.orderTombstones, c.orderIndex)
		if !ok {
			break
		}
		if _, exists := c.entries[oldest]; exists {
			delete(c.entries, oldest)
			c.evictions++
		}
	}
	c.entries[key] = value
	c.orderIndex[key] = len(c.order)
	c.order = append(c.order, key)
}

// Delete removes the exact signature/substitution entry.
func (c *GenericInstantiationCache) Delete(signature Type, substitution map[string]Type) {
	if c == nil {
		return
	}
	key := genericInstantiationKey(signature, substitution)
	c.mu.Lock()
	delete(c.entries, key)
	deleteGenericCacheFIFO(&c.order, &c.orderHead, &c.orderTombstones, c.orderIndex, key)
	c.mu.Unlock()
}

// Clear drops all entries while preserving cumulative counters.
func (c *GenericInstantiationCache) Clear() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.entries = make(map[string]Type)
	c.order = nil
	c.orderHead = 0
	c.orderTombstones = 0
	c.orderIndex = make(map[string]int)
	c.mu.Unlock()
}

// Stats returns a point-in-time activity and occupancy snapshot.
func (c *GenericInstantiationCache) Stats() GenericInstantiationCacheStats {
	if c == nil {
		return GenericInstantiationCacheStats{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return GenericInstantiationCacheStats{
		Hits: c.hits, Misses: c.misses, Evictions: c.evictions,
		Entries: len(c.entries), Capacity: c.capacity,
	}
}

// InstantiateGenericTypeCached instantiates a signature and reuses an exact
// cached result when possible. A nil cache performs an uncached instantiation.
func InstantiateGenericTypeCached(signature Type, substitution map[string]Type, cache *GenericInstantiationCache) Type {
	if cache == nil {
		return InstantiateGenericType(signature, substitution)
	}
	if result, ok := cache.Get(signature, substitution); ok {
		return result
	}
	result := InstantiateGenericType(signature, substitution)
	cache.Store(signature, substitution, result)
	return cloneTypeGraph(result)
}

func genericInstantiationKey(signature Type, substitution map[string]Type) string {
	var builder strings.Builder
	write := func(value string) {
		fmt.Fprintf(&builder, "%d:", len(value))
		builder.WriteString(value)
	}
	write("generic-instantiation-v3")
	writeTypeKey(&builder, signature)
	names := make([]string, 0, len(substitution))
	for name := range substitution {
		names = append(names, name)
	}
	sort.Strings(names)
	fmt.Fprintf(&builder, "%d:", len(names))
	for _, name := range names {
		write(name)
		writeTypeKey(&builder, substitution[name])
	}
	sum := sha256.Sum256([]byte(builder.String()))
	return hex.EncodeToString(sum[:])
}

// cloneTypeGraph copies a type graph while preserving pointer cycles and
// shared subgraphs. Cache entries are detached from caller-owned memory, but
// cloning must remain bounded even when Store is used with an unchecked graph.
type typeCloneTask struct {
	source Type
	target *Type
}

// cloneTypeGraph detaches a complete type graph without recursive calls.
// Pointer nodes are memoized before their contents are scheduled, preserving
// both cycles and shared subgraph identity.
func cloneTypeGraph(source Type) Type {
	var result Type
	pointers := make(map[*Type]*Type)
	stack := []typeCloneTask{{source: source, target: &result}}

	clonePointer := func(source *Type, tasks *[]typeCloneTask) *Type {
		if source == nil {
			return nil
		}
		if existing, ok := pointers[source]; ok {
			return existing
		}
		clone := new(Type)
		pointers[source] = clone
		*tasks = append(*tasks, typeCloneTask{source: *source, target: clone})
		return clone
	}

	for len(stack) > 0 {
		last := len(stack) - 1
		task := stack[last]
		stack = stack[:last]

		*task.target = task.source
		task.target.Item = clonePointer(task.source.Item, &stack)
		task.target.Row = clonePointer(task.source.Row, &stack)
		task.target.Return = clonePointer(task.source.Return, &stack)

		if task.source.Fields == nil {
			task.target.Fields = nil
		} else {
			task.target.Fields = make([]TypeField, len(task.source.Fields))
			for index, field := range task.source.Fields {
				task.target.Fields[index] = TypeField{
					Name: field.Name, Optional: field.Optional,
				}
				stack = append(stack, typeCloneTask{
					source: field.Type,
					target: &task.target.Fields[index].Type,
				})
			}
		}
		if task.source.Parameters == nil {
			task.target.Parameters = nil
		} else {
			task.target.Parameters = make([]FunctionTypeParameter, len(task.source.Parameters))
			for index, parameter := range task.source.Parameters {
				task.target.Parameters[index] = FunctionTypeParameter{
					Name: parameter.Name, Optional: parameter.Optional,
				}
				stack = append(stack, typeCloneTask{
					source: parameter.Type,
					target: &task.target.Parameters[index].Type,
				})
			}
		}
	}
	return result
}

func writeTypeKey(builder *strings.Builder, typ Type) {
	// The structural fingerprint canonicalizes record field order and ignores
	// formal function parameter names. Instantiation results, however, retain
	// those names because M supports named-argument invocation. Include a
	// canonical display encoding as well, so signatures with different nested
	// function parameter names cannot reuse each other's materialized result.
	encoded := encodeTypeFingerprint(typ)
	fmt.Fprintf(builder, "%d:", len(encoded))
	builder.Write(encoded)

	canonical := canonicalInstantiationTypeString(typ)
	fmt.Fprintf(builder, "%d:", len(canonical))
	builder.WriteString(canonical)
}

// canonicalInstantiationTypeString sorts record fields on a detached graph
// before formatting it. This preserves cache reuse across equivalent record
// field orders while retaining function parameter names at every nesting
// depth. The iterative walk is safe for deeply nested and recursive types.
func canonicalInstantiationTypeString(source Type) string {
	root := cloneTypeGraph(source)
	stack := []*Type{&root}
	seen := make(map[*Type]struct{})
	for len(stack) > 0 {
		last := len(stack) - 1
		node := stack[last]
		stack = stack[:last]
		if node == nil {
			continue
		}
		if _, exists := seen[node]; exists {
			continue
		}
		seen[node] = struct{}{}

		sort.SliceStable(node.Fields, func(i, j int) bool {
			return node.Fields[i].Name < node.Fields[j].Name
		})
		stack = append(stack, node.Item, node.Row, node.Return)
		for index := range node.Fields {
			stack = append(stack, &node.Fields[index].Type)
		}
		for index := range node.Parameters {
			stack = append(stack, &node.Parameters[index].Type)
		}
	}
	return root.String()
}

func writeOptionalTypeKeyWithActive(builder *strings.Builder, typ *Type, active map[*Type]bool) {
	if typ == nil {
		builder.WriteByte('0')
		return
	}
	if active[typ] {
		builder.WriteString("CYCLE;")
		return
	}
	active[typ] = true
	defer delete(active, typ)
	builder.WriteByte('1')
	writeTypeKeyWithActive(builder, *typ, active)
}

// InstantiateGenericTypeCachedChecked validates the signature and substitution
// before using the cache. It is the safe entry point when types may be built
// by external callers or plugins.
func InstantiateGenericTypeCachedChecked(signature Type, substitution map[string]Type, cache *GenericInstantiationCache) (Type, error) {
	if err := validateGenericInstantiationInputs(signature, substitution); err != nil {
		return Type{}, err
	}
	return InstantiateGenericTypeCached(signature, substitution, cache), nil
}
