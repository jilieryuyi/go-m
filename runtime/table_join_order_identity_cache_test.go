package runtime

import (
	"fmt"
	"strconv"
	"testing"
)

func TestJoinOrderKeyIdentityCacheReusesAndSeparatesIdentities(t *testing.T) {
	relations := make([]JoinOrderRelation, 12)
	for i := range relations {
		relations[i] = JoinOrderRelation{
			DistinctKeys: map[string]uint64{"customer_id": 100, "region_id": 20},
		}
	}
	cache := newJoinOrderKeyIdentityCache(relations, nil)
	first := cache.id(3, "customer_id")
	if want := "3:customer_id"; first != want {
		t.Fatalf("identity = %q, want %q", first, want)
	}
	if again := cache.id(3, "customer_id"); again != first {
		t.Fatalf("repeated identity = %q, want cached %q", again, first)
	}
	if got := cache.id(4, "customer_id"); got == first {
		t.Fatalf("different relation reused identity %q", got)
	}
	if got := cache.id(3, "region_id"); got == first {
		t.Fatalf("different key reused identity %q", got)
	}
	if got, want := len(cache.ids), 3; got != want {
		t.Fatalf("cache entries = %d, want %d", got, want)
	}
	if got, want := len(cache.prefixes), len(relations); got != want {
		t.Fatalf("prefix count = %d, want %d", got, want)
	}
}

func TestJoinOrderKeyIdentityCacheMatchesLegacyFormatting(t *testing.T) {
	relations := make([]JoinOrderRelation, 130)
	predicates := []JoinOrderPredicate{{LeftKey: "id", RightKey: "id"}}
	cache := newJoinOrderKeyIdentityCache(relations, predicates)
	keys := []string{"", "id", "0:id", "a:b:c", "customer_id|region_id", "\x1f", "中文", "🔥"}
	for relation := range relations {
		for _, key := range keys {
			if got, want := cache.id(relation, key), fmt.Sprintf("%d:%s", relation, key); got != want {
				t.Fatalf("identity(%d, %q) = %q, want %q", relation, key, got, want)
			}
		}
	}
}

var joinOrderKeyIdentityBenchmarkSink string

func BenchmarkJoinOrderKeyIdentityCache(b *testing.B) {
	const key = "customer_id|region_id"
	for _, relation := range []int{0, 7, 127, 4095} {
		b.Run(strconv.Itoa(relation)+"/cached", func(b *testing.B) {
			cache := newJoinOrderKeyIdentityCache(make([]JoinOrderRelation, relation+1), nil)
			_ = cache.id(relation, key)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				joinOrderKeyIdentityBenchmarkSink = cache.id(relation, key)
			}
		})
		b.Run(strconv.Itoa(relation)+"/legacy_fmt", func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				joinOrderKeyIdentityBenchmarkSink = fmt.Sprintf("%d:%s", relation, key)
			}
		})
	})
}
