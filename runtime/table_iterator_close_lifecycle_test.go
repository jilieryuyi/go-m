package runtime

import (
	"context"
	"errors"
	"strings"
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

type p8130CloseErrorIterator struct {
	closeCalls int
	closeErr error
}

func (it *p8130CloseErrorIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *p8130CloseErrorIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

// closeErr is a historical diagnostic: the double never retains anything to
// retry, so wrappers may detach it while replaying the cause.
func (*p8130CloseErrorIterator) tableIteratorCleanupPending() bool { return false }

func TestTableIteratorWrappersPreserveCloseErrorsAndDoNotRetry(t *testing.T) {
	closeFailure := errors.New("upstream close failed")
	builders := []struct {
		name string
		build func(*p8130CloseErrorIterator) TableRowIterator
	}{
		{"validating", func(source *p8130CloseErrorIterator) TableRowIterator {
			return &validatingTableIterator{inner: source, columns: []TableColumn{{Name: "id"}}}
		}},
		{"filter", func(source *p8130CloseErrorIterator) TableRowIterator {
			return &filterTableIterator{inner: source, predicate: TextValue("predicate")}
		}},
		{"fused filter", func(source *p8130CloseErrorIterator) TableRowIterator {
			return &fusedFilterTableIterator{inner: source, predicates: []Value{TextValue("predicate")}}
		}},
		{"project filter", func(source *p8130CloseErrorIterator) TableRowIterator {
			return &projectFilterTableIterator{inner: source, names: []string{"id"}}
		}},
		{"filter project", func(source *p8130CloseErrorIterator) TableRowIterator {
			return &filterProjectTableIterator{inner: source, names: []string{"id"}}
		}},
		{"transform", func(source *p8130CloseErrorIterator) TableRowIterator {
			return &transformTableIterator{inner: source, transform: func(v Value, _ *EvaluationContext) (Value, error) { return v, nil }}
		}},
		{"distinct", func(source *p8130CloseErrorIterator) TableRowIterator {
			return &distinctTableIterator{inner: source}
		}},
		{"project distinct", func(source *p8130CloseErrorIterator) TableRowIterator {
			return &projectDistinctTableIterator{inner: source}
		}},
		{"transform columns", func(source *p8130CloseErrorIterator) TableRowIterator {
			return &transformColumnsTableIterator{inner: source}
		}},
		{"fused project filter distinct", func(source *p8130CloseErrorIterator) TableRowIterator {
			return &filterProjectDistinctTableIterator{inner: source}
		}},
		{"fused filter project distinct", func(source *p8130CloseErrorIterator) TableRowIterator {
			return &filterThenProjectDistinctTableIterator{inner: source}
		}},
	}

	for _, test := range builders {
		t.Run(test.name, func(t *testing.T) {
			source := &p8130CloseErrorIterator{closeErr: closeFailure}
			iterator := test.build(source)
			firstErr := iterator.Close()
			if !errors.Is(firstErr, closeFailure) {
				t.Fatalf("first Close() = %v, want upstream close cause", firstErr)
			}
			_, ok, nextErr := iterator.Next(NewEvaluationContext())
			if ok || !errors.Is(nextErr, closeFailure) {
				t.Fatalf("Next() after failed Close = (ok=%t, err=%v), want cached upstream close cause", ok, nextErr)
			}
			secondErr := iterator.Close()
			if !errors.Is(secondErr, closeFailure) {
				t.Fatalf("second Close() = %v, want cached upstream close cause", secondErr)
			}
			if source.closeCalls != 1 {
				t.Fatalf("upstream Close calls = %d, want exactly one", source.closeCalls)
			}
		})
	}
}

func TestTableConsumersSurfaceIteratorCloseErrors(t *testing.T) {
	closeFailure := errors.New("consumer source close failed")
	newTable := func() *Table {
		table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
			return &p8130CloseErrorIterator{closeErr: closeFailure}, nil
		})
		if err != nil {
			t.Fatalf("NewLazyTable() error = %v", err)
		}
		return table
	}

	t.Run("CountRows", func(t *testing.T) {
		_, err := newTable().CountRows(NewEvaluationContext())
		if !errors.Is(err, closeFailure) {
			t.Fatalf("CountRows() error = %v, want iterator close cause", err)
		}
	})

	t.Run("Materialize", func(t *testing.T) {
		_, err := newTable().Materialize(NewEvaluationContext(), 0)
		if !errors.Is(err, closeFailure) {
			t.Fatalf("Materialize() error = %v, want iterator close cause", err)
		}
	})
}


func TestJoinCloseReleasesRetainedSourceAndDiagnosticReferences(t *testing.T) {
	right, err := NewTable([]TableColumn{{Name: "right"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	stats := newTableExecutionStats()
	iterator := &streamJoinIterator{
		right: right,
		leftKeys: []string{"left"},
		rightKeys: []string{"right"},
		leftColumns: []TableColumn{{Name: "left"}},
		stats: stats,
		nodeID: "join-node",
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if iterator.right != nil || iterator.leftKeys != nil || iterator.rightKeys != nil ||
		iterator.leftColumns != nil || iterator.stats != nil || iterator.nodeID != "" {
		t.Fatal("Join iterator retained source/schema/diagnostic references after Close")
	}
}

func TestGroupIteratorCloseReleasesDiagnosticReferences(t *testing.T) {
	t.Run("blocking group", func(t *testing.T) {
		iterator := &groupLazyIterator{
			source: &Table{},
			keys: []string{"key"},
			aggregations: []TableAggregation{{Name: "count"}},
			comparer: TextValue("comparer"),
			stats: newTableExecutionStats(),
			nodeID: "group-node",
		}
		if err := iterator.Close(); err != nil {
			t.Fatal(err)
		}
		if iterator.source != nil || iterator.keys != nil || iterator.aggregations != nil ||
			iterator.comparer.IsValid() || iterator.stats != nil || iterator.nodeID != "" {
			t.Fatal("blocking Group iterator retained source or diagnostic references after Close")
		}
	})

	t.Run("local streaming group EOF preserves final metrics", func(t *testing.T) {
		stats := newTableExecutionStats()
		iterator := &localGroupStreamingIterator{
			inner: &sliceTableIterator{},
			inputColumns: []TableColumn{{Name: "key"}},
			keys: []string{"key"},
			stats: stats,
			nodeID: "group-node",
		}
		if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
			t.Fatalf("Next() = (ok=%v, err=%v), want clean EOF", ok, err)
		}
		if got := stats.Snapshot().Operators["Group"].ElapsedNanoseconds; got == 0 {
			t.Fatal("final EOF duration was lost when Group Close cleared diagnostics")
		}
		if iterator.stats != nil || iterator.nodeID != "" || iterator.inputColumns != nil || iterator.keys != nil {
			t.Fatal("local Group iterator retained metadata after EOF Close")
		}
	})
}


type p8131TerminalSourceIterator struct {
	nextErr error
	closeErr error
	closeCalls int
}

func (it *p8131TerminalSourceIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, it.nextErr
}

func (it *p8131TerminalSourceIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *p8131TerminalSourceIterator) tableIteratorCleanupPending() bool { return false }

func TestJoinTerminalCleanupPreservesFinalElapsedMetrics(t *testing.T) {
	sourceFailure := errors.New("join probe source failed")
	closeFailure := errors.New("join probe cleanup failed")
	right, err := NewTable([]TableColumn{{Name: "right"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	stats := newTableExecutionStats()
	source := &p8131TerminalSourceIterator{nextErr: sourceFailure, closeErr: closeFailure}
	iterator := &streamJoinIterator{
		left: source,
		right: right,
		leftKeys: []string{"left"},
		rightKeys: []string{"right"},
		leftColumns: []TableColumn{{Name: "left"}},
		kind: JoinKindInner,
		stats: stats,
		nodeID: "join-node",
	}

	_, ok, err := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(err, sourceFailure) || !errors.Is(err, closeFailure) {
		t.Fatalf("Next() = (ok=%v, err=%v), want source and cleanup causes", ok, err)
	}
	if got := stats.Snapshot().Operators["Join"].ElapsedNanoseconds; got == 0 {
		t.Fatal("final Join elapsed metric was lost when terminal cleanup cleared diagnostics")
	}
	if source.closeCalls != 1 {
		t.Fatalf("probe source Close calls=%d, want exactly once", source.closeCalls)
	}
	if iterator.right != nil || iterator.left != nil || iterator.stats != nil ||
		iterator.leftKeys != nil || iterator.rightKeys != nil || iterator.leftColumns != nil {
		t.Fatal("terminal Join retained source/schema/diagnostic references")
	}
}

func TestGroupLazyPermanentInitializationFailureClosesAndReleasesState(t *testing.T) {
	stats := newTableExecutionStats()
	iterator := &groupLazyIterator{
		source: &Table{},
		keys: []string{"missing"},
		aggregations: []TableAggregation{{Name: "count"}},
		comparer: TextValue("comparer"),
		stats: stats,
		nodeID: "group-init-node",
	}

	_, ok, err := iterator.Next(NewEvaluationContext())
	if ok || err == nil {
		t.Fatalf("Next() = (ok=%v, err=%v), want permanent initialization failure", ok, err)
	}
	if !iterator.closed || iterator.terminalErr == nil {
		t.Fatal("permanent initialization failure did not terminate the iterator")
	}
	if iterator.source != nil || iterator.keys != nil || iterator.aggregations != nil ||
		iterator.comparer.IsValid() || iterator.stats != nil || iterator.nodeID != "" {
		t.Fatal("failed Group iterator retained plan or diagnostic references")
	}
	if got := stats.Snapshot().Operators["Group"].ElapsedNanoseconds; got == 0 {
		t.Fatal("initialization-failure cleanup lost the final Group elapsed metric")
	}

	_, ok, repeatedErr := iterator.Next(NewEvaluationContext())
	if ok || repeatedErr != iterator.terminalErr {
		t.Fatalf("repeated Next() = (ok=%v, err=%v), want cached terminal error %v", ok, repeatedErr, iterator.terminalErr)
	}
}

func TestJoinPermanentBuildInitializationFailureClosesAndReleasesState(t *testing.T) {
	buildFailure := errors.New("join build source failed")
	buildCloseFailure := errors.New("join build source close failed")
	probeCloseFailure := errors.New("join probe source close failed")
	buildSource := &p8131TerminalSourceIterator{nextErr: buildFailure, closeErr: buildCloseFailure}
	probeSource := &p8131TerminalSourceIterator{closeErr: probeCloseFailure}
	right, err := NewLazyTable([]TableColumn{{Name: "right"}}, func() (TableRowIterator, error) {
		return buildSource, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	stats := newTableExecutionStats()
	iterator := &streamJoinIterator{
		left: probeSource,
		right: right,
		leftKeys: []string{"left"},
		rightKeys: []string{"right"},
		leftColumns: []TableColumn{{Name: "left"}},
		kind: JoinKindInner,
		stats: stats,
		nodeID: "join-build-failure-node",
	}

	_, ok, firstErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(firstErr, buildFailure) ||
		!errors.Is(firstErr, buildCloseFailure) ||
		!errors.Is(firstErr, probeCloseFailure) {
		t.Fatalf("Next() = (ok=%v, err=%v), want build and both cleanup causes", ok, firstErr)
	}
	if !iterator.closed || iterator.terminalErr == nil {
		t.Fatal("permanent build failure did not leave Join in a terminal state")
	}
	if iterator.left != nil || iterator.right != nil || iterator.rightRows != nil ||
		iterator.materializedRight != nil || iterator.leftKeys != nil ||
		iterator.rightKeys != nil || iterator.leftColumns != nil ||
		iterator.stats != nil || iterator.nodeID != "" {
		t.Fatal("failed Join retained source, build, schema, or diagnostic references")
	}
	if buildSource.closeCalls != 1 || probeSource.closeCalls != 1 {
		t.Fatalf("source Close calls = (build=%d, probe=%d), want exactly once each",
			buildSource.closeCalls, probeSource.closeCalls)
	}
	if got := stats.Snapshot().Operators["Join"].ElapsedNanoseconds; got == 0 {
		t.Fatal("final Join elapsed metric was lost during permanent build-failure cleanup")
	}

	_, ok, repeatedErr := iterator.Next(NewEvaluationContext())
	if ok || repeatedErr != iterator.terminalErr {
		t.Fatalf("repeated Next() = (ok=%v, err=%v), want cached terminal error %v", ok, repeatedErr, iterator.terminalErr)
	}
	if buildSource.closeCalls != 1 || probeSource.closeCalls != 1 {
		t.Fatal("repeated Next retried source cleanup")
	}
}

func TestJoinPermanentHashIndexKeyFailureClosesAndReleasesState(t *testing.T) {
	probeCloseFailure := errors.New("join probe close after hash key failure")
	probeSource := &p8131TerminalSourceIterator{closeErr: probeCloseFailure}
	// Deliberately construct an invalid internal snapshot: public Table
	// constructors reject non-record rows, while this exercises the defensive
	// boundary between materialization and hash-index construction.
	right := &Table{
		columns: []TableColumn{{Name: "right"}},
		rows: []Value{TextValue("not a record")},
	}
	stats := newTableExecutionStats()
	iterator := &streamJoinIterator{
		left: probeSource,
		right: right,
		leftKeys: []string{"left"},
		rightKeys: []string{"right"},
		leftColumns: []TableColumn{{Name: "left"}},
		kind: JoinKindInner,
		stats: stats,
		nodeID: "join-hash-key-failure-node",
	}

	_, ok, firstErr := iterator.Next(NewEvaluationContext())
	if ok || firstErr == nil || !errors.Is(firstErr, probeCloseFailure) {
		t.Fatalf("Next() = (ok=%v, err=%v), want hash-key and probe-close failures", ok, firstErr)
	}
	if !iterator.closed || iterator.terminalErr == nil {
		t.Fatal("permanent hash-key failure did not terminate Join")
	}
	if iterator.left != nil || iterator.right != nil || iterator.rightRows != nil ||
		iterator.materializedRight != nil || iterator.buckets != nil ||
		iterator.leftKeys != nil || iterator.rightKeys != nil ||
		iterator.leftColumns != nil || iterator.stats != nil || iterator.nodeID != "" {
		t.Fatal("hash-index failure retained Join source, index, schema, or diagnostic references")
	}
	if probeSource.closeCalls != 1 {
		t.Fatalf("probe Close calls = %d, want exactly once", probeSource.closeCalls)
	}
	if got := stats.Snapshot().Operators["Join"].ElapsedNanoseconds; got == 0 {
		t.Fatal("final Join elapsed metric was lost during hash-index failure cleanup")
	}
	_, ok, repeatedErr := iterator.Next(NewEvaluationContext())
	if ok || repeatedErr != iterator.terminalErr {
		t.Fatalf("repeated Next() = (ok=%v, err=%v), want cached terminal error %v", ok, repeatedErr, iterator.terminalErr)
	}
	if probeSource.closeCalls != 1 {
		t.Fatal("repeated Next retried probe cleanup")
	}
}


func TestTableIterateClosesPartiallyInitializedFactoryIteratorAndJoinsErrors(t *testing.T) {
	factoryFailure := errors.New("iterator factory initialization failed")
	closeFailure := errors.New("partial iterator cleanup failed")
	partial := &p8130CloseErrorIterator{closeErr: closeFailure}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return partial, factoryFailure
	})
	if err != nil {
		t.Fatalf("NewLazyTable: %v", err)
	}

	iterator, iterateErr := table.Iterate()
	if iterator != nil {
		t.Fatal("Iterate returned an iterator after factory initialization failed")
	}
	if !errors.Is(iterateErr, factoryFailure) || !errors.Is(iterateErr, closeFailure) {
		t.Fatalf("Iterate error = %v, want both factory and partial cleanup causes", iterateErr)
	}
	if partial.closeCalls != 1 {
		t.Fatalf("partial iterator Close calls = %d, want exactly one", partial.closeCalls)
	}
}


func TestJoinNextPreservesExplicitCloseFailure(t *testing.T) {
	closeFailure := errors.New("join probe close failed")
	source := &p8130CloseErrorIterator{closeErr: closeFailure}
	iterator := &streamJoinIterator{left: source}
	if err := iterator.Close(); !errors.Is(err, closeFailure) {
		t.Fatalf("Close() = %v, want probe close failure", err)
	}
	if err := iterator.Close(); !errors.Is(err, closeFailure) {
		t.Fatalf("repeated Close() = %v, want cached probe close failure", err)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, closeFailure) {
		t.Fatalf("Next() after failed Close = (ok=%v, err=%v), want cached close failure", ok, err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("probe Close calls = %d, want exactly one", source.closeCalls)
	}
	if iterator.left != nil || iterator.right != nil || iterator.materializedRight != nil ||
		iterator.buckets != nil || iterator.indexReservation != nil || iterator.materializedRightReservation != nil {
		t.Fatal("Join iterator retained owned resources after Close")
	}
}


type p10805FactoryPartialIterator struct {
	closeCalls int
	closeErr error
	panicClose bool
}

func (it *p10805FactoryPartialIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *p10805FactoryPartialIterator) Close() error {
	it.closeCalls++
	if it.panicClose {
		panic("partial iterator close panic")
	}
	return it.closeErr
}

func (it *p10805FactoryPartialIterator) tableIteratorCleanupPending() bool { return false }

func TestTableIterateClosesPartialFactoryResultAndPreservesBothFailures(t *testing.T) {
	factoryFailure := errors.New("factory initialization failed")
	closeFailure := errors.New("partial iterator cleanup failed")

	t.Run("factory and close errors", func(t *testing.T) {
		partial := &p10805FactoryPartialIterator{closeErr: closeFailure}
		table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
			return partial, factoryFailure
		})
		if err != nil {
			t.Fatal(err)
		}
		iterator, err := table.Iterate()
		if iterator != nil {
			t.Fatal("Iterate returned an iterator after factory failure")
		}
		if !errors.Is(err, factoryFailure) || !errors.Is(err, closeFailure) {
			t.Fatalf("Iterate error = %v, want both factory and cleanup causes", err)
		}
		if partial.closeCalls != 1 {
			t.Fatalf("partial iterator Close calls = %d, want exactly one", partial.closeCalls)
		}
	})

	t.Run("close panic is contained", func(t *testing.T) {
		partial := &p10805FactoryPartialIterator{panicClose: true}
		table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
			return partial, factoryFailure
		})
		if err != nil {
			t.Fatal(err)
		}
		iterator, err := table.Iterate()
		if iterator != nil {
			t.Fatal("Iterate returned an iterator after factory failure")
		}
		if !errors.Is(err, factoryFailure) || err.Error() == "" {
			t.Fatalf("Iterate error = %v, want original factory failure", err)
		}
		if partial.closeCalls != 1 {
			t.Fatalf("partial iterator Close calls = %d, want exactly one", partial.closeCalls)
		}
	})

	t.Run("nil iterator with error", func(t *testing.T) {
		table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
			return nil, factoryFailure
		})
		if err != nil {
			t.Fatal(err)
		}
		iterator, err := table.Iterate()
		if iterator != nil || !errors.Is(err, factoryFailure) {
			t.Fatalf("Iterate = (%v, %v), want nil iterator and factory failure", iterator, err)
		}
	})

	t.Run("nil iterator without error", func(t *testing.T) {
		table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
			return nil, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		iterator, err := table.Iterate()
		if iterator != nil || err == nil {
			t.Fatalf("Iterate = (%v, %v), want nil iterator and explicit error", iterator, err)
		}
	})
}


type p10806PanicCloseIterator struct {
	closeCalls int
}

func (it *p10806PanicCloseIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *p10806PanicCloseIterator) Close() error {
	it.closeCalls++
	panic("upstream cleanup panic")
}

func (it *p10806PanicCloseIterator) tableIteratorCleanupPending() bool { return false }

func TestCoreTableIteratorsContainUpstreamClosePanics(t *testing.T) {
	builders := []struct {
		name string
		build func(*p10806PanicCloseIterator) TableRowIterator
	}{
		{"fused project filter distinct", func(source *p10806PanicCloseIterator) TableRowIterator {
			return &filterProjectDistinctTableIterator{inner: source}
		}},
		{"fused filter project distinct", func(source *p10806PanicCloseIterator) TableRowIterator {
			return &filterThenProjectDistinctTableIterator{inner: source}
		}},
		{"group lazy", func(source *p10806PanicCloseIterator) TableRowIterator {
			return &groupLazyIterator{inner: source}
		}},
		{"local group streaming", func(source *p10806PanicCloseIterator) TableRowIterator {
			return &localGroupStreamingIterator{inner: source}
		}},
		{"join", func(source *p10806PanicCloseIterator) TableRowIterator {
			return &streamJoinIterator{left: source}
		}},
		{"combine", func(source *p10806PanicCloseIterator) TableRowIterator {
			return &tableCombineIterator{current: source}
		}},
	}

	for _, test := range builders {
		t.Run(test.name, func(t *testing.T) {
			source := &p10806PanicCloseIterator{}
			iterator := test.build(source)
			firstErr := iterator.Close()
			if firstErr == nil || !strings.Contains(firstErr.Error(), "upstream cleanup panic") {
				t.Fatalf("Close() error = %v, want contained cleanup panic", firstErr)
			}
			secondErr := iterator.Close()
			if secondErr == nil || !strings.Contains(secondErr.Error(), "upstream cleanup panic") {
				t.Fatalf("repeated Close() error = %v, want replayed cleanup panic", secondErr)
			}
			if source.closeCalls != 1 {
				t.Fatalf("upstream Close calls = %d, want exactly once", source.closeCalls)
			}
		})
	}
}


func TestNestedTableIteratorOwnersContainClosePanics(t *testing.T) {
	t.Run("expand table closes nested and outer", func(t *testing.T) {
		nested := &p10806PanicCloseIterator{}
		outer := &p10806PanicCloseIterator{}
		iterator := &expandTableColumnIterator{nested: nested, outer: outer}
		first := iterator.Close()
		if first == nil || !strings.Contains(first.Error(), "upstream cleanup panic") {
			t.Fatalf("Close() = %v, want contained nested/outer cleanup panic", first)
		}
		second := iterator.Close()
		if second == nil || !strings.Contains(second.Error(), "upstream cleanup panic") {
			t.Fatalf("repeated Close() = %v, want replayed cleanup panic", second)
		}
		if nested.closeCalls != 1 || outer.closeCalls != 1 {
			t.Fatalf("nested/outer close calls = %d/%d, want 1/1", nested.closeCalls, outer.closeCalls)
		}
	})

	t.Run("expand list", func(t *testing.T) {
		inner := &p10806PanicCloseIterator{}
		iterator := &expandListColumnIterator{inner: inner}
		first := iterator.Close()
		second := iterator.Close()
		if first == nil || !strings.Contains(first.Error(), "upstream cleanup panic") ||
			second == nil || !strings.Contains(second.Error(), "upstream cleanup panic") {
			t.Fatalf("first/repeated Close() = %v / %v, want replayed contained panic", first, second)
		}
		if inner.closeCalls != 1 {
			t.Fatalf("inner close calls = %d, want exactly once", inner.closeCalls)
		}
	})

	t.Run("table column list adapter", func(t *testing.T) {
		inner := &p10806PanicCloseIterator{}
		state := &tableColumnListState{iterator: inner}
		err := state.closeIterator()
		if err == nil || !strings.Contains(err.Error(), "upstream cleanup panic") {
			t.Fatalf("closeIterator() = %v, want contained cleanup panic", err)
		}
		if state.iterator != nil || inner.closeCalls != 1 {
			t.Fatalf("adapter retained iterator=%t, close calls=%d; want released and exactly once", state.iterator != nil, inner.closeCalls)
		}
		if err := state.closeIterator(); err != nil {
			t.Fatalf("second closeIterator() = %v, want no-op after ownership release", err)
		}
		if inner.closeCalls != 1 {
			t.Fatalf("inner close calls after repeat = %d, want 1", inner.closeCalls)
		}
	})
}


func TestTableViewAndCombineContainUpstreamClosePanics(t *testing.T) {
	t.Run("table view", func(t *testing.T) {
		inner := &p10806PanicCloseIterator{}
		iterator := &tableViewIterator{inner: inner, initialized: true}
		first := iterator.Close()
		second := iterator.Close()
		if first == nil || !strings.Contains(first.Error(), "upstream cleanup panic") {
			t.Fatalf("Close() = %v, want contained upstream panic", first)
		}
		if second == nil || !strings.Contains(second.Error(), "upstream cleanup panic") {
			t.Fatalf("repeated Close() = %v, want cached cleanup panic", second)
		}
		if inner.closeCalls != 1 {
			t.Fatalf("upstream close calls = %d, want exactly once", inner.closeCalls)
		}
	})

	t.Run("combine at input EOF", func(t *testing.T) {
		inner := &p10806PanicCloseIterator{}
		source, err := NewLazyTable([]TableColumn{{Name: "x"}}, func() (TableRowIterator, error) {
			return inner, nil
		})
		if err != nil { t.Fatal(err) }
		iterator := &tableCombineIterator{tables: []*Table{source}, columns: []TableColumn{{Name: "x"}}}
		_, ok, first := iterator.Next(NewEvaluationContext())
		if ok || first == nil || !strings.Contains(first.Error(), "upstream cleanup panic") {
			t.Fatalf("Next() = (ok=%v, err=%v), want contained EOF cleanup panic", ok, first)
		}
		_, ok, second := iterator.Next(NewEvaluationContext())
		if ok || second == nil || !strings.Contains(second.Error(), "upstream cleanup panic") {
			t.Fatalf("repeated Next() = (ok=%v, err=%v), want cached terminal cleanup panic", ok, second)
		}
		if inner.closeCalls != 1 {
			t.Fatalf("upstream close calls = %d, want exactly once", inner.closeCalls)
		}
	})
}


func TestExpandTableColumnAggregatesNestedEOFAndOuterCloseFailuresWithReplay(t *testing.T) {
	nestedFailure := errors.New("nested EOF close failed")
	outerFailure := errors.New("outer cleanup close failed")
	nested := &p8130CloseErrorIterator{closeErr: nestedFailure}
	outer := &p8130CloseErrorIterator{closeErr: outerFailure}
	iterator := &expandTableColumnIterator{
		outer: outer,
		nested: nested,
		column: "details",
		fields: []string{"value"},
		outputNames: []string{"value"},
		optionalFields: map[string]bool{},
		outerColumnCount: 1,
	}

	var firstErr error
	for attempt := 0; attempt < 2; attempt++ {
		_, ok, err := iterator.Next(NewEvaluationContext())
		if ok || !errors.Is(err, nestedFailure) || !errors.Is(err, outerFailure) {
			t.Fatalf("Next #%d = (ok=%v, err=%v), want both nested EOF and outer cleanup failures", attempt+1, ok, err)
		}
		if attempt == 0 {
			firstErr = err
		} else if err.Error() != firstErr.Error() {
			t.Fatalf("terminal error changed after replay: first=%q second=%q", firstErr, err)
		}
	}
	if nested.closeCalls != 1 || outer.closeCalls != 1 {
		t.Fatalf("nested/outer Close calls=%d/%d, want exactly 1/1", nested.closeCalls, outer.closeCalls)
	}
	if err := iterator.Close(); !errors.Is(err, nestedFailure) || !errors.Is(err, outerFailure) {
		t.Fatalf("Close after terminal failure=%v, want both cached cleanup failures", err)
	}
}


func TestMaterializeCloseErrorIteratorRollsBackSnapshotReservation(t *testing.T) {
	closeFailure := errors.New("materialize source close failed")
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return &p8130CloseErrorIterator{closeErr: closeFailure}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := NewEvaluationContextWithLimits(nil, 100, 4096)
	snapshot, err := table.Materialize(ctx, 0)
	if !errors.Is(err, closeFailure) {
		t.Fatalf("Materialize error = %v, want source close failure", err)
	}
	if snapshot != nil {
		t.Fatalf("Materialize returned snapshot %v after iterator close failure", snapshot)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("retained bytes after close failure = %d, want complete reservation rollback", got)
	}
}


func TestSliceTableIteratorReleasesRowsAfterFinalYield(t *testing.T) {
	first := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	last := mustRecord(t,
		RecordField{Name: "id", Value: NumberFromInt64(2)},
		RecordField{Name: "payload", Value: ListValue(TextValue("nested"))},
	)
	source := []Value{first, last}
	iterator := &sliceTableIterator{rows: source}

	got, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok || got.String() != first.String() {
		t.Fatalf("first Next() = (%s, %t, %v)", got.String(), ok, err)
	}
	if iterator.rows == nil {
		t.Fatal("iterator released source before yielding the final row")
	}

	got, ok, err = iterator.Next(NewEvaluationContext())
	if err != nil || !ok || got.String() != last.String() {
		t.Fatalf("final Next() = (%s, %t, %v)", got.String(), ok, err)
	}
	if iterator.rows != nil || iterator.index != 0 {
		t.Fatal("iterator retained source rows after yielding the final row")
	}
	if got.String() != last.String() {
		t.Fatalf("returned final row changed after source release: %s", got.String())
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("Next() after final yield = (ok=%t, err=%v), want clean EOF", ok, err)
	}
}


func TestClosedTableIteratorsReplayCloseErrorsBeforeCancellation(t *testing.T) {
	closeFailure := errors.New("explicit iterator close failure")
	wrappers := []struct {
		name string
		new func(TableRowIterator) TableRowIterator
	}{
		{"validating", func(inner TableRowIterator) TableRowIterator { return &validatingTableIterator{inner: inner} }},
		{"filter", func(inner TableRowIterator) TableRowIterator { return &filterTableIterator{inner: inner} }},
		{"fused filter", func(inner TableRowIterator) TableRowIterator { return &fusedFilterTableIterator{inner: inner} }},
		{"project filter", func(inner TableRowIterator) TableRowIterator { return &projectFilterTableIterator{inner: inner} }},
		{"filter project", func(inner TableRowIterator) TableRowIterator { return &filterProjectTableIterator{inner: inner} }},
		{"transform", func(inner TableRowIterator) TableRowIterator { return &transformTableIterator{inner: inner} }},
		{"distinct", func(inner TableRowIterator) TableRowIterator { return &distinctTableIterator{inner: inner} }},
		{"project distinct", func(inner TableRowIterator) TableRowIterator {
			return &projectDistinctTableIterator{inner: inner, distinct: distinctTableIterator{}}
		}},
	}

	for _, wrapper := range wrappers {
		t.Run(wrapper.name, func(t *testing.T) {
			source := &p8203GroupCloseSource{closeErr: closeFailure}
			iterator := wrapper.new(source)
			if err := iterator.Close(); !errors.Is(err, closeFailure) {
				t.Fatalf("Close()=%v, want explicit close failure", err)
			}

			hostContext, cancel := context.WithCancel(context.Background())
			cancel()
			evaluationContext := NewEvaluationContextWithLimits(hostContext, 10, 1024)
			_, ok, err := iterator.Next(evaluationContext)
			if ok || !errors.Is(err, closeFailure) {
				t.Fatalf("Next()=(ok=%t, err=%v), want cached close failure ahead of cancellation", ok, err)
			}
			if errors.Is(err, context.Canceled) {
				t.Fatalf("Next() returned cancellation instead of stable terminal close failure: %v", err)
			}
			if source.closeCalls != 1 {
				t.Fatalf("upstream Close calls=%d, want exactly once", source.closeCalls)
			}
		})
	}
}
