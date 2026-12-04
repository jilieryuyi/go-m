package runtime

import "testing"

func TestGroupIncrementalAccountsGroupStateSliceCapacity(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("a")}),
		mustRecord(t, RecordField{Name: "key", Value: TextValue("b")}),
		mustRecord(t, RecordField{Name: "key", Value: TextValue("c")}),
	})
	if err != nil { t.Fatal(err) }
	_, stats, err := source.GroupIncrementalWithStats(
		NewEvaluationContext(), []string{"key"},
		[]IncrementalTableAggregation{{
			Name: "count",
			NewAccumulator: func() TableAccumulator { return &testCountAccumulator{} },
		}}, GroupKindLocal,
	)
	if err != nil { t.Fatal(err) }
	const want = int64(3*(152+tableGroupStateSlotBytes) + tableGroupStateSlotBytes)
	if got := stats.GroupRetainedBytes; got != uint64(want) {
		t.Fatalf("group retained bytes = %d, want %d", got, want)
	}
}

func TestGroupIncrementalGroupStateGrowthReservationIsAtomic(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("a")}),
		mustRecord(t, RecordField{Name: "key", Value: TextValue("b")}),
		mustRecord(t, RecordField{Name: "key", Value: TextValue("c")}),
	})
	if err != nil { t.Fatal(err) }
	ctx := NewEvaluationContextWithLimits(nil, 100, 743)
	_, stats, err := source.GroupIncrementalWithStats(
		ctx, []string{"key"},
		[]IncrementalTableAggregation{{
			Name: "count",
			NewAccumulator: func() TableAccumulator { return &testCountAccumulator{} },
		}}, GroupKindLocal,
	)
	if err == nil { t.Fatal("expected group-state capacity reservation to exceed byte budget") }
	if got := stats.Groups; got != 2 { t.Fatalf("groups created = %d, want 2", got) }
	if got := stats.GroupRetainedBytes; got != 448 {
		t.Fatalf("retained bytes after rejected reservation = %d, want 448", got)
	}
}

func TestGroupIncrementalHashIndexReservationIsAtomicWithGroupCreation(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"key", Value:TextValue("a")}),
		mustRecord(t, RecordField{Name:"key", Value:TextValue("b")}),
	})
	if err != nil { t.Fatal(err) }

	firstKey, _, err := tableValuesKey([]Value{TextValue("a")})
	if err != nil { t.Fatal(err) }
	secondKey, _, err := tableValuesKey([]Value{TextValue("b")})
	if err != nil { t.Fatal(err) }
	groupBytes := int64(64 + 24 + tableGroupStateSlotBytes)
	firstIndexBytes := tableHashIndexKeyEntryBytes(firstKey) + tableHashIndexRowSlotBytes
	secondIndexBytes := tableHashIndexKeyEntryBytes(secondKey) + tableHashIndexRowSlotBytes
	// Admit the base index and first complete group, but make the second
	// group's combined descriptor/index reservation one byte too large.
	limit := int64(64) + groupBytes + firstIndexBytes + groupBytes + secondIndexBytes - 1
	ctx := NewEvaluationContextWithLimits(nil, 100, limit)
	_, stats, err := source.GroupIncrementalWithStats(ctx, []string{"key"}, nil, GroupKindGlobal)
	if err == nil { t.Fatal("expected second group reservation to exceed byte budget") }
	if stats.Groups != 1 { t.Fatalf("groups created=%d, want 1", stats.Groups) }
	if stats.GroupRetainedBytes != uint64(groupBytes) {
		t.Fatalf("group retained bytes=%d, want %d", stats.GroupRetainedBytes, groupBytes)
	}
	if stats.GroupHashIndexBytes != uint64(64+firstIndexBytes) {
		t.Fatalf("group hash-index bytes=%d, want %d", stats.GroupHashIndexBytes, 64+firstIndexBytes)
	}
}
