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
	// The final Group checkpoint must be released, and the owned Join
	// input row must have been returned to its source. The public iterator
	// publishes the B result to this caller, however, so its normalized output
	// allocation remains charged to secondContext after Next returns.
	outerValidator, ok := iterator.(*validatingTableIterator)
	if !ok {
		t.Fatalf("group iterator type=%T, want validatingTableIterator", iterator)
	}
	groupIterator, ok := outerValidator.inner.(*localGroupStreamingIterator)
	if !ok {
		t.Fatalf("group child type=%T, want localGroupStreamingIterator", outerValidator.inner)
	}
	if groupIterator.retainedReservation != nil {
		t.Fatalf("final Group checkpoint reservation still owned: %d bytes", groupIterator.retainedReservation.Bytes())
	}
	// The second group is the final group. Group detects source EOF before
	// publishing it and closes/detaches its Join child immediately, so a nil
	// child is the expected fully-cleaned state (rather than a live validator
	// whose published-row token can still be inspected).
	if groupIterator.inner != nil {
		joinInputValidator, ok := groupIterator.inner.(*validatingTableIterator)
		if !ok {
			t.Fatalf("Join input type=%T, want validatingTableIterator or nil after EOF", groupIterator.inner)
		}
		if joinInputValidator.publishedRowReservation != nil {
			t.Fatalf("Group did not release its owned Join input row: %d bytes", joinInputValidator.publishedRowReservation.Bytes())
		}
	}
	secondOutputBytes := secondContext.BytesConsumed()
	if secondOutputBytes <= 0 {
		t.Fatal("second context should retain the published final Group output allocation")
	}
	// The outer validating iterator also owns a 64-byte-per-column schema
	// lookup index. EOF releases that iterator-only cache; it is not part of
	// the caller-owned published Group row and must not be included in the
	// output charge that is expected to survive EOF/Close.
	var outerSchemaIndexBytes int64
	if outerValidator.indexReservation != nil {
		outerSchemaIndexBytes = outerValidator.indexReservation.Bytes()
	}
	if outerSchemaIndexBytes > secondOutputBytes {
		t.Fatalf("outer schema index charge %d exceeds second-context balance %d", outerSchemaIndexBytes, secondOutputBytes)
	}
	publishedOutputBytes := secondOutputBytes - outerSchemaIndexBytes
	if publishedOutputBytes <= 0 {
		t.Fatalf("second context has no published output charge after excluding schema index: total=%d schema=%d", secondOutputBytes, outerSchemaIndexBytes)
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
	if got := secondContext.BytesConsumed(); got != publishedOutputBytes {
		t.Fatalf("second context bytes after EOF/Close=%d, want unchanged published output charge %d (initial=%d, released schema index=%d)", got, publishedOutputBytes, secondOutputBytes, outerSchemaIndexBytes)
	}
}
