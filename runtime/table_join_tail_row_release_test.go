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
		text, isText := payload.Text()
		if err != nil || !found || !isText || text != want {
			t.Fatalf("tail row %d payload=(%v, found=%t, text=%t, err=%v), want %q", i, payload, found, isText, err, want)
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

func TestRightTailJoinKindsReleaseRowsAndSnapshot(t *testing.T) {
	cases := []struct {
		name string
		kind JoinKind
		matched []bool
		wantPayload string
		wantRows int
		wantNullLeft bool
	}{
		{name: "right-semi", kind: JoinKindRightSemi, matched: []bool{true, false}, wantPayload: "first", wantRows: 1},
		{name: "right-outer", kind: JoinKindRightOuter, matched: []bool{true, false}, wantPayload: "second", wantRows: 1, wantNullLeft: true},
		{name: "full-outer", kind: JoinKindFullOuter, matched: []bool{true, false}, wantPayload: "second", wantRows: 1, wantNullLeft: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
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
				kind: tc.kind,
				initialized: true,
				leftDone: true,
				leftColumns: []TableColumn{{Name: "left"}},
				rightRows: snapshot,
				materializedRight: snapshot,
				materializedRightReservation: buildReservation,
				matchTrackingReservation: matchReservation,
				trackRight: true,
				rightMatched: append([]bool(nil), tc.matched...),
			}
			for i := 0; i < tc.wantRows; i++ {
				row, ok, err := iterator.Next(ctx)
				if err != nil || !ok { t.Fatalf("Next() = (ok=%t, err=%v)", ok, err) }
				payload, found, err := row.FieldWithContext("payload", ctx)
				text, isText := payload.Text()
				if err != nil || !found || !isText || text != tc.wantPayload {
					t.Fatalf("payload=(%v, found=%t, text=%t, err=%v), want %q", payload, found, isText, err, tc.wantPayload)
				}
				if tc.wantNullLeft {
					left, found, err := row.FieldWithContext("left", ctx)
					if err != nil || !found || left.Kind() != KindNull {
						t.Fatalf("left=(%v, found=%t, err=%v), want null", left, found, err)
					}
				}
			}
			if _, ok, err := iterator.Next(ctx); err != nil || ok {
				t.Fatalf("final Next() = (ok=%t, err=%v), want EOF", ok, err)
			}
			if snapshot.rows != nil || iterator.rightRows != nil || iterator.materializedRight != nil {
				t.Fatal("right-tail snapshot remains after all rows are committed")
			}
			if iterator.rightMatched != nil || iterator.materializedRightReservation != nil || iterator.matchTrackingReservation != nil {
				t.Fatal("right-tail match state or reservations remain after final commit")
			}
		})
	}
}


// A right-anchored semi/anti join can consume the entire build tail without
// emitting any rows: RightSemi skips unmatched build rows, while RightAnti
// skips matched build rows. The final skipped slot still owns the snapshot
// release boundary and must refund both retained build-side reservations.

func TestRightSemiAndAntiAllSkippedTailRetriesFailedSnapshotRefund(t *testing.T) {
	tests := []struct {
		name    string
		kind    JoinKind
		matched []bool
	}{
		{name: "right semi", kind: JoinKindRightSemi, matched: []bool{false, false}},
		{name: "right anti", kind: JoinKindRightAnti, matched: []bool{true, true}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx := NewEvaluationContextWithLimits(nil, 4096, 4096)
			buildReservation := newRetainedByteReservation(ctx)
			matchReservation := newRetainedByteReservation(ctx)
			if err := buildReservation.Reserve(80); err != nil {
				t.Fatal(err)
			}
			if err := matchReservation.Reserve(16); err != nil {
				t.Fatal(err)
			}
			if !ctx.releaseBytes(80) {
				t.Fatal("failed to inject build snapshot refund inconsistency")
			}

			snapshot := &Table{
				columns: []TableColumn{{Name: "key"}},
				rows: []Value{
					mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
					mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)}),
				},
			}
			iterator := &streamJoinIterator{
				kind:                         test.kind,
				initialized:                  true,
				leftDone:                     true,
				trackRight:                   true,
				rightRows:                    snapshot,
				materializedRight:            snapshot,
				materializedRightReservation: buildReservation,
				matchTrackingReservation:     matchReservation,
				rightMatched:                 append([]bool(nil), test.matched...),
			}

			_, ok, firstErr := iterator.Next(ctx)
			if ok || firstErr == nil {
				t.Fatalf("all-skipped tail Next=(ok=%t, err=%v), want cleanup error and no row", ok, firstErr)
			}
			if iterator.materializedRightReservation != buildReservation || buildReservation.Bytes() != 80 {
				t.Fatal("failed final snapshot refund lost its reservation owner")
			}

			// Closed Next only replays the cached cleanup-only diagnostic.
			// It must not retry the refund implicitly or change the error result;
			// explicit Close below owns the retry after the ledger is repaired.
			if _, ok, replayErr := iterator.Next(NewEvaluationContext()); ok || replayErr != firstErr {
				t.Fatalf("closed Next replay=(ok=%t, err=%v), want the original cleanup diagnostic %v", ok, replayErr, firstErr)
			}
			if buildReservation.Bytes() != 80 || iterator.materializedRightReservation != buildReservation {
				t.Fatal("closed Next unexpectedly retried or discarded the failed snapshot reservation")
			}
			if iterator.matchTrackingReservation != nil || matchReservation.Bytes() != 0 {
				t.Fatal("successful match-tracking refund retained its owner")
			}
			if iterator.rightRows != nil || iterator.materializedRight != nil || iterator.rightMatched != nil {
				t.Fatal("all-skipped tail retained build data after cleanup failure")
			}

			if err := ctx.consumeBytes(80); err != nil {
				t.Fatalf("repair build snapshot ledger: %v", err)
			}
			if err := iterator.Close(); err != nil {
				t.Fatalf("Close retry after refund recovery: %v", err)
			}
			if iterator.materializedRightReservation != nil || buildReservation.Bytes() != 0 {
				t.Fatal("Close retry retained recovered build reservation")
			}
			if got := ctx.BytesConsumed(); got != 0 {
				t.Fatalf("bytes after cleanup retry=%d, want 0", got)
			}
			if iterator.tableIteratorCleanupPending() {
				t.Fatal("successful cleanup retry left pending resources")
			}
		})
	}
}

func TestRightSemiAndAntiReleaseSnapshotWhenEveryTailRowIsSkipped(t *testing.T) {
	tests := []struct {
		name    string
		kind    JoinKind
		matched []bool
	}{
		{name: "right semi skips all unmatched rows", kind: JoinKindRightSemi, matched: []bool{false, false}},
		{name: "right anti skips all matched rows", kind: JoinKindRightAnti, matched: []bool{true, true}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			snapshot := &Table{
				columns: []TableColumn{{Name: "key"}, {Name: "tag"}},
				rows: []Value{
					mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}, RecordField{Name: "tag", Value: TextValue("one")}),
					mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)}, RecordField{Name: "tag", Value: TextValue("two")}),
				},
			}
			ctx := NewEvaluationContextWithLimits(nil, 4096, 4096)
			buildReservation := newRetainedByteReservation(ctx)
			if err := buildReservation.Reserve(80); err != nil {
				t.Fatal(err)
			}
			matchReservation := newRetainedByteReservation(ctx)
			if err := matchReservation.Reserve(16); err != nil {
				t.Fatal(err)
			}
			iterator := &streamJoinIterator{
				kind:                         test.kind,
				initialized:                  true,
				leftDone:                     true,
				trackRight:                   true,
				rightRows:                    snapshot,
				materializedRight:            snapshot,
				materializedRightReservation: buildReservation,
				matchTrackingReservation:     matchReservation,
				rightMatched:                 append([]bool(nil), test.matched...),
			}

			if got := ctx.BytesConsumed(); got != 96 {
				t.Fatalf("initial retained bytes=%d, want 96", got)
			}
			if row, ok, err := iterator.Next(ctx); err != nil || ok || row.Kind() != KindInvalid {
				t.Fatalf("all-skipped tail Next=(%v, ok=%t, err=%v), want clean EOF", row, ok, err)
			}
			// Exhausting an all-skipped tail immediately closes the iterator.
			// Close releases the retained snapshot and resets its cursor, so
			// the durable postcondition is complete resource release rather
			// than preserving the terminal cursor value after Close.
			if iterator.rightRows != nil || iterator.materializedRight != nil || snapshot.rows != nil {
				t.Fatal("all-skipped tail retained build snapshot references")
			}
			if iterator.rightMatched != nil || iterator.materializedRightReservation != nil || iterator.matchTrackingReservation != nil {
				t.Fatal("all-skipped tail retained match state or reservation owners")
			}
			if got := ctx.BytesConsumed(); got != 0 {
				t.Fatalf("retained bytes after all-skipped tail=%d, want 0", got)
			}
			if err := iterator.Close(); err != nil {
				t.Fatalf("Close after all-skipped EOF: %v", err)
			}
			if got := ctx.BytesConsumed(); got != 0 {
				t.Fatalf("bytes after Close=%d, want 0", got)
			}
		})
	}
}
