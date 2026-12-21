package runtime

import (
	"fmt"
	"testing"
)

func TestJoinOrderRelationIdentityPrefixEncodingIsInjective(t *testing.T) {
	const relationCount = 128
	prefixes := joinOrderRelationIdentityPrefixes(relationCount)
	keys := []string{
		"", "id", "0:id", "1:id", "12:id", "customer_id",
		"customer_id|region_id", "a:b:c", "\x1f", "中文列名", "🔥",
	}
	seen := make(map[string]struct{}, relationCount*len(keys))
	for relation, prefix := range prefixes {
		for _, key := range keys {
			got := prefix + key
			want := fmt.Sprintf("%d:%s", relation, key)
			if got != want {
				t.Fatalf("identity(%d, %q) = %q, want %q", relation, key, got, want)
			}
			if _, exists := seen[got]; exists {
				t.Fatalf("identity collision for relation %d and key %q: %q", relation, key, got)
			}
			seen[got] = struct{}{}
		}
	}
	if want := relationCount * len(keys); len(seen) != want {
		t.Fatalf("unique identities = %d, want %d", len(seen), want)
	}
}
