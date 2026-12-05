package runtime

import "testing"

func TestMemberValueCacheLen(t *testing.T) {
	var nilCache *MemberValueCache
	if got := nilCache.Len(); got != 0 { t.Fatalf("nil cache Len() = %d; want 0", got) }
	cache := NewMemberValueCache()
	if got := cache.Len(); got != 0 { t.Fatalf("empty cache Len() = %d; want 0", got) }
	for _, member := range []string{"A", "B", "C"} {
		if err := cache.Store(memberIdentity("Main", member), NumberFromInt64(1)); err != nil { t.Fatal(err) }
	}
	if got := cache.Len(); got != 3 { t.Fatalf("populated cache Len() = %d; want 3", got) }
}
