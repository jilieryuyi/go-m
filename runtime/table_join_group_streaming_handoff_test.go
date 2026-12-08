package runtime

import "testing"

// P10-992: exercise the public Join -> GroupLocalStreaming pipeline. Join
// output records are detached to the downstream consumer, while Group owns a
// separate reservation for rows retained in its active/lookahead checkpoint.
// Moving Group's checkpoint to another EvaluationContext must not refund or
// double-charge the already-emitted Join records.
func TestJoinToLocalGroupTransfersOnlyGroupCheckpointAcrossContexts(t *testing.T) {
	left, err := NewTable(
		[]TableColumn{{Name: "id"}, {Name: "bucket"}},
		[]Value{
			mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "bucket", Value: TextValue("A")}),
			mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "bucket", Value: TextValue("B")}),
		},
	)
	if err != nil { t.Fatal(err) }
	right, err := NewTable(
		[]TableColumn{{Name: "key"}, {Name: "payload"}},
		[]Value{
			mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}, RecordField{Name: "payload", Value: TextValue("one")}),
			mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)}, RecordField{Name: "payload", Value: TextValue("two")}),
		},
	)
	if err != nil { t.Fatal(err) }

	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil { t.Fatal(err) }
	grouped, err := joined.GroupLocalStreaming([]string{"bucket"}, nil)
	if err != nil { t.Fatal(err) }
	iterator, err := grouped.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()

	firstContext := NewEvaluationContext()
	first, ok, err := iterator.Next(firstContext)
	if err != nil || !ok { t.Fatalf("first group Next=(ok=%t, err=%v), want group A", ok, err) }
	if bucket, found := first.Field("bucket"); !found {
		t.Fatal("first group has no bucket")
	} else if got, _ := bucket.Text(); got != "A" { t.Fatalf("first bucket=%q, want A", got) }
	// The first context owns both Join records already emitted into the
	// downstream pipeline. Group's completed A row is released, but its B
	// lookahead remains retained until the next call transfers that checkpoint.
	if got := firstContext.BytesConsumed(); got <= 0 {
		t.Fatal("first context should retain the emitted Join record allocations")
	}

	secondContext := NewEvaluationContext()
	second, ok, err := iterator.Next(secondContext)
	if err != nil || !ok { t.Fatalf("second group Next=(ok=%t, err=%v), want group B", ok, err) }
	if bucket, found := second.Field("bucket"); !found {
		t.Fatal("second group has no bucket")
	} else if got, _ := bucket.Text(); got != "B" { t.Fatalf("second bucket=%q, want B", got) }
	if got := secondContext.BytesConsumed(); got != 0 {
		t.Fatalf("second context retained %d bytes after final group; want 0", got)
	}
	if got := firstContext.BytesConsumed(); got <= 0 {
		t.Fatal("transferring Group's checkpoint must not refund Join output allocations owned by first context")
	}

	if _, ok, err := iterator.Next(secondContext); err != nil || ok {
		t.Fatalf("EOF Next=(ok=%t, err=%v), want clean EOF", ok, err)
	}
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	if got := firstContext.BytesConsumed(); got <= 0 {
		t.Fatal("closing downstream Group must not refund detached Join output allocations")
	}
	if got := secondContext.BytesConsumed(); got != 0 {
		t.Fatalf("second context bytes after Close=%d, want 0", got)
	}
}
