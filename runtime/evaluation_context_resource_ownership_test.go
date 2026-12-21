package runtime

import "testing"

func TestRetainedReservationReleaseIsScopedToItsEvaluationContext(t *testing.T) {
	first := NewEvaluationContextWithLimits(nil, 100, 512)
	second := NewEvaluationContextWithLimits(nil, 100, 512)
	if err := first.consumeBytes(16); err != nil { t.Fatal(err) }
	if err := second.consumeBytes(24); err != nil { t.Fatal(err) }

	firstOwner := newRetainedByteReservation(first)
	secondOwner := newRetainedByteReservation(second)
	if err := firstOwner.Reserve(64); err != nil { t.Fatal(err) }
	if err := secondOwner.Reserve(48); err != nil { t.Fatal(err) }

	firstOwner.Release()
	if got := first.BytesConsumed(); got != 16 {
		t.Fatalf("first context after releasing its owner=%d, want unrelated 16", got)
	}
	if got := second.BytesConsumed(); got != 72 {
		t.Fatalf("second context after first owner's release=%d, want 72", got)
	}

	secondOwner.Release()
	if got := second.BytesConsumed(); got != 24 {
		t.Fatalf("second context after releasing its owner=%d, want unrelated 24", got)
	}
}
