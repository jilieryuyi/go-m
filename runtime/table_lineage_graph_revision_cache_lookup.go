package runtime

import "fmt"

// TableLineageCachedNodeLookup describes one cross-revision reuse candidate
// and whether its previously computed value is present in the supplied cache.
type TableLineageCachedNodeLookup struct {
	Fingerprint string `json:"fingerprint"`
	BeforeNodeID string `json:"beforeNodeId"`
	AfterNodeID string `json:"afterNodeId"`
	CacheKey string `json:"cacheKey"`
	Hit bool `json:"hit"`
	Value any `json:"-"`
}

// TableLineageGraphRevisionCacheLookups resolves semantic reuse candidates
// against a result cache. executionContext must identify all non-lineage inputs
// that affect evaluation, especially source snapshot versions and tenant or
// environment boundaries. A nil cache is rejected rather than silently
// reporting every candidate as a miss.
func TableLineageGraphRevisionCacheLookups(before,after TableLineageGraph,executionContext string,cache TableLineageResultCache) ([]TableLineageCachedNodeLookup,error) {
	if isNilTableLineageResultCache(cache) { return nil,fmt.Errorf("lineage result cache must not be nil") }
	if executionContext=="" { return nil,fmt.Errorf("execution context must not be empty") }
	candidates,err:=TableLineageGraphRevisionReuseCandidates(before,after)
	if err!=nil { return nil,fmt.Errorf("find revision reuse candidates: %w",err) }
	result:=make([]TableLineageCachedNodeLookup,0,len(candidates))
	for _,candidate:=range candidates {
		key,err:=TableLineageResultCacheKey(candidate.Fingerprint,executionContext)
		if err!=nil { return nil,fmt.Errorf("build cache key for node %q: %w",candidate.AfterNodeID,err) }
		value,hit:=cache.Get(key)
		result=append(result,TableLineageCachedNodeLookup{
			Fingerprint:candidate.Fingerprint,BeforeNodeID:candidate.BeforeNodeID,
			AfterNodeID:candidate.AfterNodeID,CacheKey:key,Hit:hit,Value:value,
		})
	}
	return result,nil
}

// TableLineageGraphNodeResultCacheKey derives the cache key for one concrete
// node in a graph snapshot. Callers use this before storing a newly computed
// result, and use the same executionContext when looking up a later revision.
func TableLineageGraphNodeResultCacheKey(graph TableLineageGraph,nodeID,executionContext string) (string,error) {
	if nodeID=="" { return "",fmt.Errorf("node ID must not be empty") }
	if executionContext=="" { return "",fmt.Errorf("execution context must not be empty") }
	index,err:=BuildTableLineageGraphReuseIndex(graph)
	if err!=nil { return "",err }
	fingerprint,ok:=index.NodeFingerprints[nodeID]
	if !ok { return "",fmt.Errorf("unknown lineage node %q",nodeID) }
	return TableLineageResultCacheKey(fingerprint,executionContext)
}
