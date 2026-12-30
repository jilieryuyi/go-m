package runtime

import (
	"fmt"
	"strconv"
	"testing"
)

func TestJoinOrderRelationIdentityPrefixes(t *testing.T) {
	if got := joinOrderRelationIdentityPrefixes(0); got != nil {
		t.Fatalf("zero relation prefixes = %#v, want nil", got)
	}
	got := joinOrderRelationIdentityPrefixes(12)
	if len(got) != 12 {
		t.Fatalf("prefix count = %d, want 12", len(got))
	}
	for relation, prefix := range got {
		want := strconv.Itoa(relation) + ":"
		if prefix != want {
			t.Fatalf("prefix[%d] = %q, want %q", relation, prefix, want)
		}
	}
	if got[1] == got[11] {
		t.Fatal("different relation indexes share an identity prefix")
	}
}

func BenchmarkJoinOrderRelationIdentityFormatting(b *testing.B) {
	const key = "customer_id|region_id"
	for _, relation := range []int{0, 7, 127, 4095} {
		b.Run(strconv.Itoa(relation)+"/fmt_sprintf", func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				_ = fmt.Sprintf("%d:%s", relation, key)
			}
		})
		b.Run(strconv.Itoa(relation)+"/precomputed_prefix", func(b *testing.B) {
			prefix := joinOrderRelationIdentityPrefixes(relation + 1)[relation]
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_ = prefix + key
			}
		})
	}
}
