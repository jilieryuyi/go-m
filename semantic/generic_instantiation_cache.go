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
	result := cloneTypeGraph(value)
	c.mu.Unlock()
	return result, true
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
	write("generic-instantiation-v1")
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
func cloneTypeGraph(source Type) Type {
	pointers := make(map[*Type]*Type)
	return cloneTypeGraphValue(source, pointers)
}

func cloneTypeGraphPointer(source *Type, pointers map[*Type]*Type) *Type {
	if source == nil {
		return nil
	}
	if existing, ok := pointers[source]; ok {
		return existing
	}
	clone := new(Type)
	pointers[source] = clone
	*clone = cloneTypeGraphValue(*source, pointers)
	return clone
}

func cloneTypeGraphValue(source Type, pointers map[*Type]*Type) Type {
	result := source
	result.Item = cloneTypeGraphPointer(source.Item, pointers)
	result.Row = cloneTypeGraphPointer(source.Row, pointers)
	result.Return = cloneTypeGraphPointer(source.Return, pointers)
	if source.Fields != nil {
		result.Fields = make([]TypeField, len(source.Fields))
		for index, field := range source.Fields {
			result.Fields[index] = TypeField{
				Name: field.Name, Type: cloneTypeGraphValue(field.Type, pointers),
				Optional: field.Optional,
			}
		}
	}
	if source.Parameters != nil {
		result.Parameters = make([]FunctionTypeParameter, len(source.Parameters))
		for index, parameter := range source.Parameters {
			result.Parameters[index] = FunctionTypeParameter{
				Name: parameter.Name, Type: cloneTypeGraphValue(parameter.Type, pointers),
				Optional: parameter.Optional,
			}
		}
	}
	return result
}

func writeTypeKey(builder *strings.Builder, typ Type) {
	writeTypeKeyWithActive(builder, typ, make(map[*Type]bool))
}

// writeTypeKeyWithActive encodes recursive type graphs without following a
// pointer cycle forever. Only active ancestors are marked: shared acyclic
// subtrees retain the same structural encoding as independently copied ones.
func writeTypeKeyWithActive(builder *strings.Builder, typ Type, active map[*Type]bool) {
	fmt.Fprintf(builder, "K%d;", typ.Kind)
	write := func(value string) {
		fmt.Fprintf(builder, "%d:", len(value))
		builder.WriteString(value)
	}
	write(typ.Name)
	if typ.Open { builder.WriteByte('1') } else { builder.WriteByte('0') }
	writeOptionalTypeKeyWithActive(builder, typ.Item, active)
	writeOptionalTypeKeyWithActive(builder, typ.Row, active)
	writeOptionalTypeKeyWithActive(builder, typ.Return, active)
	fmt.Fprintf(builder, "F%d;", len(typ.Fields))
	for _, field := range typ.Fields {
		write(field.Name)
		if field.Optional { builder.WriteByte('1') } else { builder.WriteByte('0') }
		writeTypeKeyWithActive(builder, field.Type, active)
	}
	fmt.Fprintf(builder, "P%d;", len(typ.Parameters))
	for _, parameter := range typ.Parameters {
		write(parameter.Name)
		if parameter.Optional { builder.WriteByte('1') } else { builder.WriteByte('0') }
		writeTypeKeyWithActive(builder, parameter.Type, active)
	}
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
