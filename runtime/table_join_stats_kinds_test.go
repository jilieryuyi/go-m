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
		{"right semi", JoinKindRightSemi, 1, 1, 1},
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
			wantShortCircuit := uint64(0)
			if test.kind == JoinKindLeftSemi { wantShortCircuit = 1 }
			if got.ShortCircuitProbeRows != wantShortCircuit {
				t.Fatalf("short-circuit probe rows=%d, want %d for %s", got.ShortCircuitProbeRows, wantShortCircuit, test.name)
			}
			cost := EstimateJoinCostFromOperatorStats(got)
			wantShortCircuitObserved := test.kind == JoinKindLeftSemi
			if cost.ShortCircuitProbeRows != wantShortCircuit ||
				cost.HasObservedShortCircuit != wantShortCircuitObserved {
				t.Fatalf("cost estimate short-circuit telemetry=(%d, observed=%v), want (%d, observed=%v): %+v",
					cost.ShortCircuitProbeRows, cost.HasObservedShortCircuit,
					wantShortCircuit, wantShortCircuitObserved, cost)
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


func TestTableIterateWithStatsJoinHashDistinctKeysAcrossDistributions(t *testing.T) {
	for _, scenario := range []struct {
		name string
		rows []Value
		wantDistinct uint64
	}{
		{
			name: "high-duplication",
			rows: func() []Value {
				rows := make([]Value, 257)
				for i := range rows {
					rows[i] = mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(int64(i % 8))})
				}
				return rows
			}(),
			wantDistinct: 8,
		},
		{
			name: "single-hot-key-skew",
			rows: func() []Value {
				rows := make([]Value, 256)
				for i := range rows {
					key := int64(i)
					if i < 230 { key = 0 }
					rows[i] = mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(key)})
				}
				return rows
			}(),
			wantDistinct: 27,
		},
		{
			name: "composite-fallback-excluded",
			rows: []Value{
				mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
				mustRecord(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(1))}),
				mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)}),
				mustRecord(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(2))}),
			},
			wantDistinct: 2,
		},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			left, err := TableFromRecords([]Value{
				mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(0)}),
			})
			if err != nil { t.Fatal(err) }
			right, err := TableFromRecords(scenario.rows)
			if err != nil { t.Fatal(err) }
			joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
			if err != nil { t.Fatal(err) }
			iterator, stats, err := joined.IterateWithStats()
			if err != nil { t.Fatal(err) }
			defer iterator.Close()
			for {
				if _, ok, nextErr := iterator.Next(NewEvaluationContext()); nextErr != nil {
					t.Fatal(nextErr)
				} else if !ok { break }
			}
			got := stats.Snapshot().Operators["Join"]
			if scenario.name == "high-duplication" && (got.JoinHashDuplicateRows != 249 || got.JoinMaxHashBucketRows != 33) {
				t.Fatalf("join skew stats duplicates=%d maxBucket=%d, want 249/33", got.JoinHashDuplicateRows, got.JoinMaxHashBucketRows)
			}
			if scenario.name == "single-hot-key-skew" && (got.JoinHashDuplicateRows != 229 || got.JoinMaxHashBucketRows != 230) {
				t.Fatalf("hot-key skew stats duplicates=%d maxBucket=%d, want 229/230", got.JoinHashDuplicateRows, got.JoinMaxHashBucketRows)
			}
			if scenario.name == "composite-fallback-excluded" && (got.JoinHashDuplicateRows != 0 || got.JoinMaxHashBucketRows != 1) {
				t.Fatalf("fallback skew leaked into hash stats: duplicates=%d maxBucket=%d", got.JoinHashDuplicateRows, got.JoinMaxHashBucketRows)
			}
			if got.BuildRows != uint64(len(scenario.rows)) || got.JoinHashDistinctKeys != scenario.wantDistinct {
				t.Fatalf("join build/hash cardinality stats=%#v, want build rows=%d distinct=%d", got, len(scenario.rows), scenario.wantDistinct)
			}
		})
	}
}
