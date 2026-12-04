package runtime

import (
	"fmt"
	"sync"
	"testing"
)

func TestMemoryTableLineageResultCacheOperationsAndStats(t *testing.T) {
	cache:=NewMemoryTableLineageResultCache()
	if value,ok:=cache.Get("missing");ok || value!=nil { t.Fatalf("unexpected miss result: %v, %v",value,ok) }
	cache.Set("node-a",42)
	if value,ok:=cache.Get("node-a");!ok || value!=42 { t.Fatalf("cache get = %v, %v",value,ok) }
	if !cache.Delete("node-a") { t.Fatal("expected existing key to be deleted") }
	if cache.Delete("node-a") { t.Fatal("second delete should report absent key") }
	stats:=cache.Stats()
	if stats.Entries!=0 || stats.Hits!=1 || stats.Misses!=1 || stats.Writes!=1 || stats.Deletes!=1 {
		t.Fatalf("unexpected stats: %#v",stats)
	}
}

func TestMemoryTableLineageResultCacheSupportsNilAndClear(t *testing.T) {
	cache:=NewMemoryTableLineageResultCache()
	cache.Set("nil",nil)
	if value,ok:=cache.Get("nil");!ok || value!=nil { t.Fatalf("nil value must be distinguishable from miss: %v %v",value,ok) }
	cache.Set("other","value")
	cache.Clear()
	if cache.Stats().Entries!=0 { t.Fatalf("clear left entries: %#v",cache.Stats()) }
	if cache.Stats().Writes!=2 { t.Fatalf("clear should preserve counters: %#v",cache.Stats()) }
}

func TestTableLineageResultCacheKeyIncludesExecutionContext(t *testing.T) {
	first,err:=TableLineageResultCacheKey("fingerprint","source-v1|tenant-a")
	if err!=nil { t.Fatal(err) }
	second,err:=TableLineageResultCacheKey("fingerprint","source-v2|tenant-a")
	if err!=nil { t.Fatal(err) }
	third,err:=TableLineageResultCacheKey("fingerprint","source-v1|tenant-b")
	if err!=nil { t.Fatal(err) }
	if first==second || first==third || second==third { t.Fatal("execution contexts must produce isolated cache keys") }
	if _,err:=TableLineageResultCacheKey("","context");err==nil { t.Fatal("expected empty fingerprint error") }
	if _,err:=TableLineageResultCacheKey("fingerprint","");err==nil { t.Fatal("expected empty execution context error") }
}

func TestMemoryTableLineageResultCacheConcurrentAccess(t *testing.T) {
	cache:=NewMemoryTableLineageResultCache()
	const workers=12
	const iterations=100
	var wg sync.WaitGroup
	for worker:=0;worker<workers;worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i:=0;i<iterations;i++ {
				key:=fmt.Sprintf("%d:%d",worker,i)
				cache.Set(key,i)
				if _,ok:=cache.Get(key);!ok { t.Errorf("missing concurrent key %q",key); return }
			}
		}(worker)
	}
	wg.Wait()
	stats:=cache.Stats()
	if stats.Entries!=workers*iterations || stats.Writes!=workers*iterations || stats.Hits!=workers*iterations {
		t.Fatalf("unexpected concurrent stats: %#v",stats)
	}
}
