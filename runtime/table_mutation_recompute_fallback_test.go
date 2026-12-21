package runtime

import (
	"reflect"
	"testing"
)

func TestApplyTableMutationChainOrRecomputeFallsBackOnInvalidDelta(t *testing.T) {
	columns := []TableColumn{{Name: "key"}}
	row := func(value string) Value {
		return mustRecord(t, RecordField{Name: "key", Value: TextValue(value)})
	}
	base, err := NewTable(columns, []Value{row("A"), row("B")})
	if err != nil { t.Fatal(err) }
	final, err := base.ReplaceRows(NewEvaluationContext(), 0, 1, []Value{row("C")})
	if err != nil { t.Fatal(err) }

	catalog, err := NewJoinStatisticsCatalog(4, 1<<20)
	if err != nil { t.Fatal(err) }
	initial, err := CollectTableJoinStatistics(base, "orders", [][]string{{"key"}}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	revision, err := catalog.Publish("orders", base.Version(), initial)
	if err != nil { t.Fatal(err) }

	badChange := final.ChangeSet()
	badChange.AddedRows[0] = row("NOT-C")
	nextRevision, published, recomputed, err := ApplyTableMutationChainOrRecomputeAndPublish(
		catalog, "orders", revision, base, final, NewEvaluationContext(), badChange,
	)
	if err != nil { t.Fatal(err) }
	if !published || !recomputed || nextRevision <= revision {
		t.Fatalf("fallback result = revision %d published %t recomputed %t", nextRevision, published, recomputed)
	}
	got, ok := catalog.Get("orders", final.Version())
	if !ok { t.Fatal("recomputed snapshot missing") }
	want, err := CollectTableJoinStatistics(final, "orders", [][]string{{"key"}}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(got.Statistics, want) {
		t.Fatalf("fallback statistics differ from full scan:\ngot=%+v\nwant=%+v", got.Statistics, want)
	}
}

func TestApplyTableMutationChainOrRecomputeDoesNotFallbackOnRevisionMiss(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "key", Value: TextValue("A")})
	base, err := NewTable([]TableColumn{{Name: "key"}}, []Value{row})
	if err != nil { t.Fatal(err) }
	final, err := base.InsertRows(NewEvaluationContext(), 1, []Value{row})
	if err != nil { t.Fatal(err) }
	catalog, err := NewJoinStatisticsCatalog(2, 1<<20)
	if err != nil { t.Fatal(err) }
	_, err = CollectAndPublishTableJoinStatistics(catalog, "orders", base.Version(), base, "orders", [][]string{{"key"}}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }

	_, published, recomputed, err := ApplyTableMutationChainOrRecomputeAndPublish(
		catalog, "orders", 999999, base, final, NewEvaluationContext(), final.ChangeSet(),
	)
	if err != nil { t.Fatal(err) }
	if published || recomputed {
		t.Fatalf("revision miss must not trigger scan: published=%t recomputed=%t", published, recomputed)
	}
}
