package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestListValueSetScalarLookupHonorsCancellation(t *testing.T) {
	set := &listValueSet{}
	set.add(NumberFromInt64(42))

	host, cancel := context.WithCancel(context.Background())
	cancel()
	evalContext := NewEvaluationContextWithContext(host)
	cursor := 0
	found, err := set.contains(NumberFromInt64(42), evalContext, &cursor)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("scalar lookup error = %v, want context.Canceled", err)
	}
	if found {
		t.Fatal("canceled scalar lookup reported a match")
	}
	if cursor != 0 {
		t.Fatalf("scalar lookup cursor = %d, want 0", cursor)
	}
}
