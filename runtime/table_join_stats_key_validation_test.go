package runtime

import "testing"

func TestCollectTableJoinStatisticsRejectsReservedCompositeSeparator(t *testing.T) {
	const ambiguous = "tenant\x1faccount"
	table, err := NewTable([]TableColumn{{Name: ambiguous}}, []Value{
		mustRecord(t, RecordField{Name: ambiguous, Value: TextValue("acme")}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := CollectTableJoinStatistics(table, "ambiguous", [][]string{{ambiguous}}, NewEvaluationContext()); err == nil {
		t.Fatal("collector accepted a scalar column containing the composite-key separator")
	}
}

func TestClassifyJoinOrderKeyStatisticsRejectsReservedCompositeSeparator(t *testing.T) {
	const ambiguous = "tenant\x1faccount"
	relation := JoinOrderRelation{
		Name: "ambiguous",
		Rows: 1,
		DistinctKeys: map[string]uint64{ambiguous: 1},
		KeyFrequencyByValue: map[string]map[string]uint64{ambiguous: {"acme": 1}},
	}
	coverage := ClassifyJoinOrderKeyStatistics(relation, []string{ambiguous})
	if coverage.Confidence != JoinStatisticsUnavailable {
		t.Fatalf("ambiguous key confidence = %v, want unavailable (%s)", coverage.Confidence, coverage.Reason)
	}
	if coverage.Reason == "" {
		t.Fatal("ambiguous key rejection should explain the reserved separator")
	}
}
