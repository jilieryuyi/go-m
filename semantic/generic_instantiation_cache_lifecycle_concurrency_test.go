package semantic

import (
    "fmt"
    "sync"
    "testing"
)

func TestGenericInstantiationCacheConcurrentLifecycleAndDetachedReads(t *testing.T) {
    const workers = 24
    const iterations = 200
    cache := NewGenericInstantiationCache(16)
    signature := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "value", Type: Type{Kind: TypeVariable, Name: "T"}}}}
    substitution := map[string]Type{"T": Type{Kind: TypePrimitive, Name: "number"}}
    var wait sync.WaitGroup
    start := make(chan struct{})
    for worker := 0; worker < workers; worker++ {
        wait.Add(1)
        go func(worker int) {
            defer wait.Done()
            <-start
            for iteration := 0; iteration < iterations; iteration++ {
                switch (worker + iteration) % 5 {
                case 0:
                    cache.Store(signature, substitution, Type{Kind: TypeRecord, Fields: []TypeField{{Name: "value", Type: primitive("number")}, {Name: "worker", Type: primitive("number")}}})
                case 1:
                    value, ok := cache.Get(signature, substitution)
                    if ok && len(value.Fields) > 0 {
                        value.Fields[0].Name = fmt.Sprintf("caller-%d", worker)
                    }
                case 2:
                    cache.Delete(signature, substitution)
                case 3:
                    _ = cache.Stats()
                case 4:
                    cache.Clear()
                }
            }
        }(worker)
    }
    close(start)
    wait.Wait()
    stats := cache.Stats()
    if stats.Entries < 0 || stats.Entries > stats.Capacity {
        t.Fatalf("cache occupancy exceeded capacity after concurrent lifecycle operations: %+v", stats)
    }
    cache.Store(signature, substitution, Type{Kind: TypeRecord, Fields: []TypeField{{Name: "value", Type: primitive("number")}}})
    first, ok := cache.Get(signature, substitution)
    if !ok {
        t.Fatal("cache lost a value stored after concurrent lifecycle operations")
    }
    first.Fields[0].Name = "mutated-outside-cache"
    second, ok := cache.Get(signature, substitution)
    if !ok || second.Fields[0].Name != "value" {
        t.Fatalf("read clone mutation escaped into stored snapshot: value=%#v hit=%v", second, ok)
    }
}
