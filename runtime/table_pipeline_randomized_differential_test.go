package runtime

import (
	"errors"
	"fmt"
	"math/rand"
	"reflect"
	"testing"
)

// P7-913 uses fixed seeds so randomized pipeline coverage is reproducible.
func TestRandomizedFusedFilterProjectDistinctMatchesComposedReference(t *testing.T) {
	for seed := int64(0); seed < 48; seed++ {
		t.Run(fmt.Sprintf("seed-%02d", seed), func(t *testing.T) {
			random := rand.New(rand.NewSource(seed))
			count := random.Intn(49)
			input := make([]Value, count)
			for i := range input {
				input[i] = retryTestRowWithKeep(int64(random.Intn(9)), random.Intn(2) == 1)
			}

			fusedCalls, composedCalls := 0, 0
			newPredicate := func(calls *int) Value {
				return retryTestFunction("randomized-keep", func(args []Value) (Value, error) {
					*calls++
					keep, found := args[0].Field("keep")
					if !found { return Value{}, ErrTypeMismatch }
					return keep, nil
				})
			}
			fused := &filterThenProjectDistinctTableIterator{
				inner: &sliceTableIterator{rows: append([]Value(nil), input...)},
				predicates: []Value{newPredicate(&fusedCalls)},
				indexes: []int{0},
				names: []string{"id"},
				distinct: distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{})},
			}
			filtered := &filterTableIterator{
				inner: &sliceTableIterator{rows: append([]Value(nil), input...)},
				predicate: newPredicate(&composedCalls),
			}
			projected := &transformTableIterator{
				inner: filtered,
				label: "Table.SelectColumns",
				transform: func(row Value, _ *EvaluationContext) (Value, error) {
					id, found := row.Field("id")
					if !found { return Value{}, ErrTypeMismatch }
					return RecordValue(RecordField{Name: "id", Value: id})
				},
			}
			composed := &distinctTableIterator{
				inner: projected,
				keyNames: []string{"id"},
				seen: make(map[string]struct{}),
			}

			fusedRows := collectTableIteratorRows(t, fused)
			composedRows := collectTableIteratorRows(t, composed)
			if !reflect.DeepEqual(fusedRows, composedRows) {
				t.Fatalf("fused differs from composed: fused=%#v composed=%#v", fusedRows, composedRows)
			}

			want := make([]string, 0)
			seen := make(map[int64]bool)
			for _, row := range input {
				keepValue, _ := row.Field("keep")
				keep, _ := keepValue.Logical()
				if !keep { continue }
				idValue, _ := row.Field("id")
				number, _ := idValue.Number()
				id := number.Num().Int64()
				if !seen[id] {
					seen[id] = true
					want = append(want, idValue.String())
				}
			}
			if got := tableRowIDs(t, fusedRows); !reflect.DeepEqual(got, want) {
				t.Fatalf("output ids=%v, want %v", got, want)
			}

		})
	}
}

// P7-914 compares a lazy materialized pipeline with an independent eager
// reference implementation over the same deterministic generated inputs.
func TestRandomizedLazyWindowFilterProjectDistinctMatchesEagerReference(t *testing.T) {
	for seed := int64(100); seed < 140; seed++ {
		t.Run(fmt.Sprintf("seed-%02d", seed), func(t *testing.T) {
			random := rand.New(rand.NewSource(seed))
			count := 1 + random.Intn(64)
			input := make([]Value, count)
			for i := range input {
				input[i] = retryTestRowWithKeep(int64(random.Intn(13)), random.Intn(2) == 1)
			}
			offset := random.Intn(count + 1)
			limit := random.Intn(count + 1)

			source, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "keep"}}, func() (TableRowIterator, error) {
				return &sliceTableIterator{rows: append([]Value(nil), input...)}, nil
			})
			if err != nil { t.Fatal(err) }
			window, err := source.SliceRowsLazy(offset, limit)
			if err != nil { t.Fatal(err) }
			filtered, err := window.SelectRowsLazy(retryTestFunction("eager-reference-keep", func(args []Value) (Value, error) {
				keep, found := args[0].Field("keep")
				if !found { return Value{}, ErrTypeMismatch }
				return keep, nil
			}))
			if err != nil { t.Fatal(err) }
			projected, err := filtered.SelectColumnsLazy([]string{"id"})
			if err != nil { t.Fatal(err) }
			distinct, err := projected.DistinctLazy()
			if err != nil { t.Fatal(err) }
			got, err := distinct.Materialize(NewEvaluationContext(), 0)
			if err != nil { t.Fatalf("lazy materialize: %v", err) }

			end := offset + limit
			if end > len(input) { end = len(input) }
			wantRows := make([]Value, 0)
			seen := make(map[string]bool)
			for _, row := range input[offset:end] {
				keepValue, _ := row.Field("keep")
				keep, _ := keepValue.Logical()
				if !keep { continue }
				id, _ := row.Field("id")
				key := id.String()
				if seen[key] { continue }
				seen[key] = true
				want, err := RecordValue(RecordField{Name: "id", Value: id})
				if err != nil { t.Fatal(err) }
				wantRows = append(wantRows, want)
			}
			if !reflect.DeepEqual(got.rows, wantRows) {
				t.Fatalf("lazy rows=%#v, eager reference=%#v (offset=%d limit=%d)", got.rows, wantRows, offset, limit)
			}
		})
	}
}

// A deferred source is commonly used by Filter/Project/Distinct fusion.
// Its first Close can retain a child after a concrete cleanup failure; a
// later explicit retry must return the new result, not replay the first one.
func TestDeferredTableIteratorRefreshesCloseResultAfterCleanupRetry(t *testing.T) {
	child := &windowCleanupOnlyEOFIterator{pending: true, failFirstClose: true}
	iterator := &deferredTableIterator{inner: child}

	firstErr := iterator.Close()
	if firstErr == nil || !errors.Is(firstErr, ErrTableRetainedResourceCleanup) {
		t.Fatalf("first deferred Close = %v, want retained cleanup diagnostic", firstErr)
	}
	if child.closeCalls != 1 || !child.pending || iterator.inner == nil {
		t.Fatalf("after first Close: calls=%d pending=%t childAttached=%t; want 1/true/true", child.closeCalls, child.pending, iterator.inner != nil)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("second deferred Close retry = %v, want success", err)
	}
	if child.closeCalls != 2 || child.pending || iterator.inner != nil {
		t.Fatalf("after successful retry: calls=%d pending=%t childAttached=%t; want 2/false/false", child.closeCalls, child.pending, iterator.inner != nil)
	}
}
