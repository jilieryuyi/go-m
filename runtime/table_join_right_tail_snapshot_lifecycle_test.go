package runtime

import "testing"

// P10-991: a real lazy right-tail join keeps the build snapshot owned by the
// context that materialized it, while each emitted tail row detaches its own
// output charge from the iterator. Consuming the final tail slot must release
// the snapshot even before the caller asks for EOF.
func TestStreamJoinRightTailReleasesSnapshotAfterFinalRowAcrossContexts(t *testing.T) {
	left, err := NewTable([]TableColumn{{Name: "id"}}, nil)
	if err != nil { t.Fatal(err) }
	right, err := NewTable([]TableColumn{{Name: "key"}, {Name: "tag"}}, []Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}, RecordField{Name: "tag", Value: TextValue("first")}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)}, RecordField{Name: "tag", Value: TextValue("second")}),
	})
	if err != nil { t.Fatal(err) }
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindRightOuter)
	if err != nil { t.Fatal(err) }
	iterator, err := joined.Iterate()
	if err != nil { t.Fatal(err) }

	firstContext := NewEvaluationContext()
	first, ok, err := iterator.Next(firstContext)
	if err != nil || !ok { t.Fatalf("first tail Next=(ok=%t, err=%v), want first row", ok, err) }
	if tag, found := first.Field("tag"); !found {
		t.Fatal("first tail row missing tag")
	} else if got, _ := tag.Text(); got != "first" { t.Fatalf("first tail tag=%q", got) }
	firstCharge := firstContext.BytesConsumed()
	if firstCharge <= 0 { t.Fatal("first context should own snapshot and detached first output") }

	inner := iterator.(*validatingTableIterator).inner.(*streamJoinIterator)
	if inner.materializedRightReservation == nil || inner.materializedRightReservation.Bytes() == 0 {
		t.Fatal("build snapshot reservation was released before final tail row")
	}
	snapshotBytes := inner.materializedRightReservation.Bytes()

	secondContext := NewEvaluationContext()
	second, ok, err := iterator.Next(secondContext)
	if err != nil || !ok { t.Fatalf("second tail Next=(ok=%t, err=%v), want second row", ok, err) }
	if tag, found := second.Field("tag"); !found {
		t.Fatal("second tail row missing tag")
	} else if got, _ := tag.Text(); got != "second" { t.Fatalf("second tail tag=%q", got) }

	if inner.materializedRightReservation != nil || inner.rightRows != nil || inner.materializedRight != nil {
		t.Fatal("final tail commit retained build snapshot state")
	}
	if got := firstContext.BytesConsumed(); got >= firstCharge {
		t.Fatalf("first context bytes after final tail=%d, before=%d; snapshot charge %d was not released", got, firstCharge, snapshotBytes)
	}
	if got := secondContext.BytesConsumed(); got <= 0 {
		t.Fatal("second context should retain its detached output charge")
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF Next=(ok=%t, err=%v), want clean EOF", ok, err)
	}
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	if firstContext.BytesConsumed() <= 0 || secondContext.BytesConsumed() <= 0 {
		t.Fatal("Close must not refund detached output rows owned by callers")
	}
}
