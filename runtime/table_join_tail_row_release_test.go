package runtime

import "testing"

func TestRightAntiReleasesBuildRowsAsTailEntriesCommit(t *testing.T) {
	first := mustRecord(t,
		RecordField{Name: "key", Value: NumberFromInt64(1)},
		RecordField{Name: "payload", Value: TextValue("first")},
	)
	second := mustRecord(t,
		RecordField{Name: "key", Value: NumberFromInt64(2)},
		RecordField{Name: "payload", Value: TextValue("second")},
	)
	snapshot := &Table{
		columns: []TableColumn{{Name: "key"}, {Name: "payload"}},
		rows: []Value{first, second},
	}
	ctx := NewEvaluationContextWithLimits(nil, 4096, 4096)
	buildReservation := newRetainedByteReservation(ctx)
	if err := buildReservation.Reserve(80); err != nil { t.Fatal(err) }
	matchReservation := newRetainedByteReservation(ctx)
	if err := matchReservation.Reserve(16); err != nil { t.Fatal(err) }
	iterator := &streamJoinIterator{
		kind: JoinKindRightAnti,
		initialized: true,
		leftDone: true,
		rightRows: snapshot,
		materializedRight: snapshot,
		materializedRightReservation: buildReservation,
		matchTrackingReservation: matchReservation,
		trackRight: true,
		rightMatched: []bool{false, false},
	}

	if got := ctx.BytesConsumed(); got != 96 {
		t.Fatalf("initial retained bytes=%d, want 96", got)
	}
	for i, want := range []string{"first", "second"} {
		row, ok, err := iterator.Next(ctx)
		if err != nil || !ok { t.Fatalf("tail row %d = (ok=%t, err=%v)", i, ok, err) }
		payload, found, err := row.FieldWithContext("payload", ctx)
		if err != nil || !found || payload.String() != want {
			t.Fatalf("tail row %d payload=(%v, found=%t, err=%v), want %q", i, payload, found, err, want)
		}
		if snapshot.rows != nil && snapshot.rows[i].Kind() != KindInvalid {
			t.Fatalf("snapshot row %d still retains kind %v after commit", i, snapshot.rows[i].Kind())
		}
		if i == 0 {
			if snapshot.rows[1].Kind() != KindRecord {
				t.Fatalf("future row released early: kind=%v, want record", snapshot.rows[1].Kind())
			}
			if got := ctx.BytesConsumed(); got <= 0 {
				t.Fatal("first emitted output lost its independent byte charge")
			}
		}
	}
	if snapshot.rows != nil {
		t.Fatalf("build snapshot row slice remains after final tail commit: len=%d", len(snapshot.rows))
	}
	if iterator.rightRows != nil {
		t.Fatal("right-side schema snapshot remains after final tail commit")
	}
	if iterator.materializedRight != nil {
		t.Fatal("materialized build snapshot remains after final tail commit")
	}
	if iterator.materializedRightReservation != nil || iterator.matchTrackingReservation != nil {
		t.Fatal("build or match reservation remains after final tail commit")
	}
	if got := ctx.BytesConsumed(); got <= 0 {
		t.Fatal("escaped output rows lost their independent charges")
	}
	if _, ok, err := iterator.Next(ctx); err != nil || ok {
		t.Fatalf("final Next = (ok=%t, err=%v), want EOF", ok, err)
	}
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	if got := ctx.BytesConsumed(); got <= 0 {
		t.Fatal("Close refunded output rows already transferred to caller")
	}
}
