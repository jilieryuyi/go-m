package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestMemberValueCacheLen(t *testing.T) {
	var nilCache *MemberValueCache
	if got := nilCache.Len(); got != 0 {
		t.Fatalf("nil cache Len() = %d; want 0", got)
	}
	cache := NewMemberValueCache()
	if got := cache.Len(); got != 0 {
		t.Fatalf("empty cache Len() = %d; want 0", got)
	}
	for _, member := range []string{"A", "B", "C"} {
		identity := semantic.MemberIdentity{Section: "Main", Member: member}
		if err := cache.Store(identity, NumberFromInt64(1)); err != nil {
			t.Fatal(err)
		}
	}
	if got := cache.Len(); got != 3 {
		t.Fatalf("populated cache Len() = %d; want 3", got)
	}
}
