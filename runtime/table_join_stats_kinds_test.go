package runtime

import "testing"

func TestTableIterateWithStatsJoinMatchCountersAcrossKinds(t *testing.T) {
	tests := []struct {
		name string
		kind JoinKind
		wantRows int
		wantUnmatchedLeft uint64
		wantUnmatchedRight uint64
	}{
		{"inner", JoinKindInner, 1, 1, 0},
		{"left outer", JoinKindLeftOuter, 2, 1, 0},
		{"right outer", JoinKindRightOuter, 2, 1, 1},
		{"full outer", JoinKindFullOuter, 3, 1, 1},
		{"left anti", JoinKindLeftAnti, 1, 1, 0},
		{"right anti", JoinKindRightAnti, 1, 1, 1},
		{"left semi", JoinKindLeftSemi, 1, 1, 0},
		{"right semi", JoinKindRightSemi, 1, 1, 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			left, err := TableFromRecords([]Value{
				mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
				mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
			})
			if err != nil { t.Fatal(err) }
			right, err := TableFromRecords([]Value{
				mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
				mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(3)}),
			})
			if err != nil { t.Fatal(err) }
			joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, test.kind)
			if err != nil { t.Fatal(err) }
			iterator, stats, err := joined.IterateWithStats()
			if err != nil { t.Fatal(err) }
			defer iterator.Close()

			rows := 0
			for {
				_, ok, nextErr := iterator.Next(NewEvaluationContext())
				if nextErr != nil { t.Fatal(nextErr) }
				if !ok { break }
				rows++
			}
			if rows != test.wantRows {
				t.Fatalf("rows returned=%d, want %d", rows, test.wantRows)
			}
			got := stats.Snapshot().Operators["Join"]
			if got.BuildRows != 2 || got.ProbeRows != 2 {
				t.Fatalf("build/probe counters=%#v, want 2/2", got)
			}
			if got.CandidatePairs != 1 || got.Matches != 1 {
				t.Fatalf("candidate/match counters=%#v, want 1/1", got)
			}
			if got.UnmatchedLeft != test.wantUnmatchedLeft || got.UnmatchedRight != test.wantUnmatchedRight {
				t.Fatalf("unmatched counters=(%d,%d), want (%d,%d); all stats=%#v",
					got.UnmatchedLeft, got.UnmatchedRight, test.wantUnmatchedLeft, test.wantUnmatchedRight, got)
			}
			if snapshot := stats.Snapshot(); snapshot.RowsReturned != uint64(test.wantRows) || !snapshot.Closed {
				t.Fatalf("public traversal snapshot=%#v, want %d rows and closed", snapshot, test.wantRows)
			}
		})
	}
}
