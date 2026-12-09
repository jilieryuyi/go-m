package runtime

import (
	"math"
	"reflect"
	"testing"
)

// Counter exhaustion must be detected before replacement or FIFO eviction
// mutates retained snapshots. Both publication APIs share this guarantee.
func TestJoinStatisticsCatalogCounterExhaustionIsAtomic(t *testing.T) {
	for _, counter := range []string{"revision", "order"} {
		for _, publishIfRevision := range []bool{false, true} {
			name := counter
			if publishIfRevision {
				name += "/conditional"
			}
			t.Run(name, func(t *testing.T) {
				catalog, err := NewJoinStatisticsCatalog(1, 1<<20)
				if err != nil {
					t.Fatal(err)
				}
				revision, err := catalog.Publish("orders", 10, catalogFixtureStatistics("orders", "old", 3))
				if err != nil {
					t.Fatal(err)
				}
				before, ok := catalog.Get("orders", 10)
				if !ok {
					t.Fatal("initial snapshot missing")
				}
				usageBefore := catalog.Usage()

				catalog.mu.Lock()
				if counter == "revision" {
					catalog.nextRevision = math.MaxUint64
				} else {
					catalog.nextOrder = math.MaxUint64
				}
				catalog.mu.Unlock()

				if publishIfRevision {
					if _, published, publishErr := catalog.PublishIfRevision(
						"orders", revision, 11, catalogFixtureStatistics("orders", "new", 5),
					); publishErr == nil || published {
						t.Fatalf("conditional publish = (%v, %v), want exhaustion error", published, publishErr)
					}
				} else {
					if _, publishErr := catalog.Publish(
						"orders", 11, catalogFixtureStatistics("orders", "new", 5),
					); publishErr == nil {
						t.Fatal("publish succeeded after counter exhaustion")
					}
				}

				after, ok := catalog.Get("orders", 10)
				if !ok {
					t.Fatal("counter exhaustion removed the retained snapshot")
				}
				if after.Revision != before.Revision || after.SourceVersion != before.SourceVersion ||
					after.EstimatedBytes != before.EstimatedBytes ||
					!reflect.DeepEqual(after.Statistics, before.Statistics) {
					t.Fatalf("counter exhaustion changed retained snapshot: before=%+v after=%+v", before, after)
				}
				usageAfter := catalog.Usage()
				if usageAfter.Entries != usageBefore.Entries ||
					usageAfter.RetainedBytes != usageBefore.RetainedBytes {
					t.Fatalf("counter exhaustion changed catalog usage: before=%+v after=%+v", usageBefore, usageAfter)
				}
			})
		}
	}
}
