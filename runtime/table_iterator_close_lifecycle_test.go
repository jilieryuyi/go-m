package runtime

import (
	"testing"
)

func TestTableIteratorWrappersCloseUpstreamExactlyOnce(t *testing.T) {
	tests := []struct {
		name string
		build func(*countingTableIterator) TableRowIterator
		isClosed func(TableRowIterator) bool
	}{
		{
			name: "validating",
			build: func(source *countingTableIterator) TableRowIterator {
				return &validatingTableIterator{inner: source, columns: []TableColumn{{Name: "id"}}, normalizeRows: true}
			},
			isClosed: func(iterator TableRowIterator) bool {
				it := iterator.(*validatingTableIterator)
				return it.closed && it.inner == nil && len(it.columns) == 0 && !it.hasPendingRow && !it.pendingRow.IsValid()
			},
		},
		{
			name: "filter",
			build: func(source *countingTableIterator) TableRowIterator {
				return &filterTableIterator{inner: source, predicate: TextValue("callback"), pendingRow: TextValue("pending"), hasPendingRow: true}
			},
			isClosed: func(iterator TableRowIterator) bool {
				it := iterator.(*filterTableIterator)
				return it.closed && it.inner == nil && it.predicate.Kind() == KindInvalid && !it.hasPendingRow && !it.pendingRow.IsValid()
			},
		},
		{
			name: "fused filter",
			build: func(source *countingTableIterator) TableRowIterator {
				return &fusedFilterTableIterator{inner: source, stats: newTableExecutionStats(), nodeIDs: map[string]string{"filter": "node"}, predicates: []Value{TextValue("callback")}, indexes: []int{0}, pendingRow: TextValue("pending"), hasPendingRow: true}
			},
			isClosed: func(iterator TableRowIterator) bool {
				it := iterator.(*fusedFilterTableIterator)
				return it.closed && it.inner == nil && it.stats == nil && it.nodeIDs == nil && len(it.predicates) == 0 && len(it.indexes) == 0 && !it.hasPendingRow
			},
		},
		{
			name: "project filter",
			build: func(source *countingTableIterator) TableRowIterator {
				return &projectFilterTableIterator{inner: source, stats: newTableExecutionStats(), nodeIDs: map[string]string{"filter": "node"}, names: []string{"id"}, predicates: []Value{TextValue("callback")}, indexes: []int{0}, pendingRow: TextValue("pending"), hasPendingRow: true}
			},
			isClosed: func(iterator TableRowIterator) bool {
				it := iterator.(*projectFilterTableIterator)
				return it.closed && it.inner == nil && it.stats == nil && it.nodeIDs == nil && len(it.names) == 0 && len(it.predicates) == 0 && !it.hasPendingRow && !it.pendingRow.IsValid()
			},
		},
		{
			name: "filter project",
			build: func(source *countingTableIterator) TableRowIterator {
				return &filterProjectTableIterator{inner: source, stats: newTableExecutionStats(), nodeIDs: map[string]string{"filter-project": "node"}, names: []string{"id"}, outputNames: []string{"id"}, predicates: []Value{TextValue("callback")}, indexes: []int{0}, pendingRow: TextValue("pending"), hasPendingRow: true}
			},
			isClosed: func(iterator TableRowIterator) bool {
				it := iterator.(*filterProjectTableIterator)
				return it.closed && it.inner == nil && it.stats == nil && it.nodeIDs == nil && len(it.names) == 0 && len(it.outputNames) == 0 && len(it.predicates) == 0 && !it.hasPendingRow
			},
		},
		{
			name: "transform",
			build: func(source *countingTableIterator) TableRowIterator {
				return &transformTableIterator{inner: source, stats: newTableExecutionStats(), transform: func(value Value, _ *EvaluationContext) (Value, error) { return value, nil }, pendingRow: TextValue("pending"), hasPendingRow: true}
			},
			isClosed: func(iterator TableRowIterator) bool {
				it := iterator.(*transformTableIterator)
				return it.closed && it.inner == nil && it.stats == nil && it.transform == nil && !it.hasPendingRow && !it.pendingRow.IsValid()
			},
		},
		{
			name: "distinct",
			build: func(source *countingTableIterator) TableRowIterator {
				return &distinctTableIterator{inner: source, stats: newTableExecutionStats(), nodeID: "distinct-node", keyNames: []string{"id"}, comparer: TextValue("comparer"), seen: map[string]struct{}{"x": {}}, pendingRow: TextValue("pending"), hasPendingRow: true}
			},
			isClosed: func(iterator TableRowIterator) bool {
				it := iterator.(*distinctTableIterator)
				return it.closed && it.inner == nil && it.stats == nil && it.nodeID == "" && len(it.keyNames) == 0 && it.comparer.Kind() == KindInvalid && it.seen == nil && it.fallback == nil && !it.hasPendingRow
			},
		},
		{
			name: "project distinct",
			build: func(source *countingTableIterator) TableRowIterator {
				return &projectDistinctTableIterator{inner: source, stats: newTableExecutionStats(), names: []string{"id"}, pendingRow: TextValue("pending"), hasPendingRow: true, distinct: distinctTableIterator{stats: newTableExecutionStats(), nodeID: "distinct-node", keyNames: []string{"id"}, comparer: TextValue("comparer"), seen: map[string]struct{}{"x": {}}}}
			},
			isClosed: func(iterator TableRowIterator) bool {
				it := iterator.(*projectDistinctTableIterator)
				return it.closed && it.inner == nil && it.stats == nil && len(it.names) == 0 && !it.hasPendingRow && !it.pendingRow.IsValid() && it.distinct.closed && it.distinct.stats == nil && it.distinct.nodeID == "" && len(it.distinct.keyNames) == 0 && it.distinct.comparer.Kind() == KindInvalid && it.distinct.seen == nil
			},
		},
		{
			name: "transform columns",
			build: func(source *countingTableIterator) TableRowIterator {
				return &transformColumnsTableIterator{inner: source, operations: map[string]TableColumnTransform{"id": {}}, defaultTransform: TextValue("callback"), missingNames: []string{"missing"}, pendingRow: TextValue("pending"), hasPendingRow: true, fields: []RecordField{{Name: "id", Value: TextValue("retained")}}, fieldsReady: true}
			},
			isClosed: func(iterator TableRowIterator) bool {
				it := iterator.(*transformColumnsTableIterator)
				return it.closed && it.inner == nil && it.operations == nil && it.defaultTransform.Kind() == KindInvalid && it.missingNames == nil && !it.hasPendingRow && !it.pendingRow.IsValid() && it.fields == nil
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			source := &countingTableIterator{}
			iterator := test.build(source)
			if err := iterator.Close(); err != nil {
				t.Fatalf("first Close() = %v", err)
			}
			if err := iterator.Close(); err != nil {
				t.Fatalf("second Close() = %v", err)
			}
			if source.closeCalls != 1 {
				t.Fatalf("upstream Close calls = %d, want exactly one", source.closeCalls)
			}
			if !test.isClosed(iterator) {
				t.Fatal("wrapper retained owned state after Close")
			}
		})
	}
}

func TestTableIteratorClosePreservesFinalElapsedMetrics(t *testing.T) {
	t.Run("fused filter EOF", func(t *testing.T) {
		stats := newTableExecutionStats()
		iterator := &fusedFilterTableIterator{
			inner: &countingTableIterator{},
			stats: stats,
			nodeIDs: map[string]string{"Filter": "filter-node"},
		}
		if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
			t.Fatalf("Next() = (ok=%v, err=%v), want clean EOF", ok, err)
		}
		if got := stats.Snapshot().Operators["Filter"].ElapsedNanoseconds; got == 0 {
			t.Fatal("final EOF Next duration was lost when Close cleared iterator diagnostics")
		}
	})

	t.Run("transform EOF", func(t *testing.T) {
		stats := newTableExecutionStats()
		iterator := &transformTableIterator{
			inner: &countingTableIterator{},
			stats: stats,
			label: "Table.SelectColumns",
		}
		if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
			t.Fatalf("Next() = (ok=%v, err=%v), want clean EOF", ok, err)
		}
		if got := stats.Snapshot().Operators["Project"].ElapsedNanoseconds; got == 0 {
			t.Fatal("final EOF Next duration was lost when Close cleared iterator diagnostics")
		}
	})
}
