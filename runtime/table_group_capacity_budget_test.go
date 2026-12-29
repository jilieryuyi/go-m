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

func TestGroupIncrementalCompositeFallbackAccountsSliceGrowth(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"key", Value:ListValue(NumberFromInt64(1))}),
		mustRecord(t, RecordField{Name:"key", Value:ListValue(NumberFromInt64(2))}),
		mustRecord(t, RecordField{Name:"key", Value:ListValue(NumberFromInt64(3))}),
	})
	if err != nil { t.Fatal(err) }

	_, stats, err := source.GroupIncrementalWithStats(
		NewEvaluationContext(), []string{"key"}, nil, GroupKindGlobal,
	)
	if err != nil { t.Fatal(err) }
	// Three descriptors (64-byte base + one 24-byte key slot) and three
	// groupState slots, plus one spare groupState slot after 2 -> 4 growth.
	const wantGroupBytes = int64(3*(64+24+tableGroupStateSlotBytes) + tableGroupStateSlotBytes)
	// Composite keys use the fallback row-index slice, not the encoded-key
	// directory. Three row slots plus one spare slot after 2 -> 4 growth.
	const wantIndexBytes = int64(tableHashIndexBaseBytes + 4*tableHashIndexRowSlotBytes)
	if stats.Groups != 3 { t.Fatalf("groups=%d want 3", stats.Groups) }
	if stats.GroupRetainedBytes != uint64(wantGroupBytes) {
		t.Fatalf("group retained bytes=%d want %d", stats.GroupRetainedBytes, wantGroupBytes)
	}
	if stats.GroupHashIndexBytes != uint64(wantIndexBytes) {
		t.Fatalf("fallback index bytes=%d want %d", stats.GroupHashIndexBytes, wantIndexBytes)
	}
}


func TestGroupIncrementalReusesCandidateKeyVectorBudgetForRepeatedGroup(t *testing.T) {
	rows := make([]Value, 1024)
	for i := range rows {
		rows[i] = mustRecord(t, RecordField{Name: "key", Value: TextValue("same")})
	}
	source, err := TableFromRecords(rows)
	if err != nil { t.Fatal(err) }

	// One retained group and its index fit comfortably; charging a fresh
	// candidate key vector cumulatively for every source row would not.
	ctx := NewEvaluationContextWithLimits(nil, 100, 1024)
	result, stats, err := source.GroupIncrementalWithStats(ctx, []string{"key"}, nil, GroupKindGlobal)
	if err != nil {
		t.Fatalf("GroupIncremental repeated-key budget: %v", err)
	}
	if got := result.RowCount(); got != 1 {
		t.Fatalf("group rows = %d, want 1", got)
	}
	if stats.Groups != 1 || stats.RowsIn != 1024 {
		t.Fatalf("unexpected GroupIncremental counters: %#v", stats)
	}
}
