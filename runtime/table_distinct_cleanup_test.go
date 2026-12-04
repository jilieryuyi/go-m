package runtime

import (
	"errors"
	"testing"
)

func TestDistinctCloseReleasesPendingRowAndAllIndexes(t *testing.T) {
	closeErr := errors.New("distinct source close failed")
	pending := mustRecord(t, RecordField{Name: "payload", Value: ListValue(TextValue("large-retained-value"))})
	inner := &lifecycleTestIterator{closeErr: closeErr}
	iterator := &distinctTableIterator{
		inner: inner,
		seen: map[string]struct{}{"scalar-key": {}},
		fallback: []Value{pending},
		pendingRow: pending,
		hasPendingRow: true,
	}
	for attempt := 1; attempt <= 2; attempt++ {
		if err := iterator.Close(); !errors.Is(err, closeErr) {
			t.Fatalf("Close attempt %d = %v, want original close error", attempt, err)
		}
	}
	if iterator.pendingRow.IsValid() || iterator.hasPendingRow {
		t.Fatalf("pending source row retained after Close: valid=%t hasPending=%t", iterator.pendingRow.IsValid(), iterator.hasPendingRow)
	}
	if iterator.seen != nil || iterator.fallback != nil {
		t.Fatalf("distinct indexes retained after Close: seen=%v fallback=%v", iterator.seen, iterator.fallback)
	}
	if inner.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want exactly once", inner.closeCalls)
	}
}


func TestDistinctCloseReleasesPendingEqualityAndConfiguration(t *testing.T) {
	closeErr := errors.New("distinct close")
	makeDistinct := func() distinctTableIterator {
		return distinctTableIterator{
			keyNames: []string{"complex"},
			seen: map[string]struct{}{"scalar": {}},
			fallback: []Value{ListValue(TextValue("retained fallback"))},
			pendingEquality: newValueEqualityState(
				ListValue(TextValue("pending incoming")),
				ListValue(TextValue("pending existing")),
			),
		}
	}
	builders := []struct {
		name string
		close func(TableRowIterator) (func() error, func() *distinctTableIterator, func() bool)
	}{
		{
			name: "distinct",
			close: func(inner TableRowIterator) (func() error, func() *distinctTableIterator, func() bool) {
				it := makeDistinct()
				it.inner = inner
				return it.Close, func() *distinctTableIterator { return &it }, func() bool { return true }
			},
		},
		{
			name: "project-distinct",
			close: func(inner TableRowIterator) (func() error, func() *distinctTableIterator, func() bool) {
				it := &projectDistinctTableIterator{inner: inner, names: []string{"complex"}, distinct: makeDistinct()}
				return it.Close, func() *distinctTableIterator { return &it.distinct }, func() bool { return it.names == nil }
			},
		},
		{
			name: "project-filter-distinct",
			close: func(inner TableRowIterator) (func() error, func() *distinctTableIterator, func() bool) {
				it := &filterProjectDistinctTableIterator{
					inner: inner, names: []string{"complex"}, predicates: []Value{TextValue("callback")}, indexes: []int{0},
					distinct: makeDistinct(inner),
				}
				return it.Close, func() *distinctTableIterator { return &it.distinct }, func() bool { return it.names == nil && it.predicates == nil && it.indexes == nil }
			},
		},
		{
			name: "filter-project-distinct",
			close: func(inner TableRowIterator) (func() error, func() *distinctTableIterator, func() bool) {
				it := &filterThenProjectDistinctTableIterator{
					inner: inner, names: []string{"complex"}, predicates: []Value{TextValue("callback")}, indexes: []int{0},
					distinct: makeDistinct(inner),
				}
				return it.Close, func() *distinctTableIterator { return &it.distinct }, func() bool { return it.names == nil && it.predicates == nil && it.indexes == nil }
			},
		},
	}
	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			inner := &lifecycleTestIterator{closeErr: closeErr}
			closeIterator, distinct, configReleased := builder.close(inner)
			if err := closeIterator(); !errors.Is(err, closeErr) {
				t.Fatalf("Close = %v, want source close error", err)
			}
			state := distinct()
			if state.pendingEquality != nil || state.seen != nil || state.fallback != nil || state.keyNames != nil || state.inner != nil {
				t.Fatalf("distinct retained state after Close: equality=%t seen=%v fallback=%v keys=%v inner=%t", state.pendingEquality != nil, state.seen, state.fallback, state.keyNames, state.inner != nil)
			}
			if !configReleased() {
				t.Fatal("fused distinct wrapper retained callback/configuration slices after Close")
			}
			if inner.closeCalls != 1 {
				t.Fatalf("source Close calls=%d, want 1", inner.closeCalls)
			}
		})
	}
}
