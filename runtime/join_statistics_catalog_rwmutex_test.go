package runtime

import (
	"fmt"
	"sync"
	"testing"
)

func TestJoinStatisticsCatalogConcurrentReadersAndWriters(t *testing.T) {
	catalog, err := NewJoinStatisticsCatalog(32, 1<<20)
	if err != nil {
		t.Fatal(err)
	}

	const writerCount = 4
	const readerCount = 12
	const versions = 80

	var workers sync.WaitGroup
	start := make(chan struct{})
	for writer := 0; writer < writerCount; writer++ {
		workers.Add(1)
		go func(writer int) {
			defer workers.Done()
			<-start
			name := fmt.Sprintf("writer-%02d", writer)
			for version := uint64(1); version <= versions; version++ {
				if _, err := catalog.Publish(name, version, catalogFixtureStatistics(name, name, version)); err != nil {
					t.Errorf("writer %d Publish(%d): %v", writer, version, err)
					return
				}
				if version%7 == 0 {
					catalog.Usage()
					catalog.SortedNames()
				}
			}
		}(writer)
	}

	for reader := 0; reader < readerCount; reader++ {
		workers.Add(1)
		go func(reader int) {
			defer workers.Done()
			<-start
			for iteration := 0; iteration < versions*4; iteration++ {
				writer := (reader + iteration) % writerCount
				name := fmt.Sprintf("writer-%02d", writer)
				// A version mismatch is a normal cache miss. Successful reads
				// must always return a detached, internally consistent snapshot.
				snapshot, ok := catalog.Get(name, uint64(iteration%versions+1))
				if ok {
					key := joinOrderKeyName([]string{"key"})
					if snapshot.Name != name || snapshot.Statistics.Relation.KeyFrequencyByValue[key] == nil {
						t.Errorf("reader %d observed malformed snapshot: %+v", reader, snapshot)
						return
					}
					snapshot.Statistics.Relation.KeyFrequencyByValue[key]["mutated"] = 1
					if _, revisionOK := catalog.GetByRevision(name, snapshot.Revision); !revisionOK {
						t.Errorf("reader %d could not retrieve revision %d", reader, snapshot.Revision)
						return
					}
				}
				catalog.Usage()
				if iteration%11 == 0 {
					catalog.SortedNames()
				}
			}
		}(reader)
	}

	close(start)
	workers.Wait()
	usage := catalog.Usage()
	if usage.Entries > usage.MaxEntries || usage.RetainedBytes > usage.MaxBytes {
		t.Fatalf("catalog exceeded configured bounds: %+v", usage)
	}
}

func BenchmarkJoinStatisticsCatalogConcurrentRead(b *testing.B) {
	catalog, err := NewJoinStatisticsCatalog(8, 1<<20)
	if err != nil {
		b.Fatal(err)
	}
	if _, err := catalog.Publish("orders", 1, catalogFixtureStatistics("orders", "A", 3)); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if _, ok := catalog.Get("orders", 1); !ok {
				b.Fatal("published snapshot missing")
			}
		}
	})
}
