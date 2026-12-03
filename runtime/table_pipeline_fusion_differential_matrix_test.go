package runtime

import (
	"reflect"
	"testing"
)

// P7-188 expands the fused/composed differential fixture beyond a single
// duplicate pair. It protects first-occurrence order, rejected-row handling,
// and the fact that Distinct keys are evaluated against the projected shape.
func TestFusedFilterProjectDistinctDifferentialMatrix(t *testing.T) {
	input := []Value{
		retryTestRowWithKeep(3, true),
		retryTestRowWithKeep(1, false),
		retryTestRowWithKeep(3, true),
		retryTestRowWithKeep(2, true),
		retryTestRowWithKeep(1, true),
		retryTestRowWithKeep(2, true),
		retryTestRowWithKeep(4, false),
		retryTestRowWithKeep(5, true),
		retryTestRowWithKeep(3, true),
	}
	newPredicate := func(name string) Value {
		return retryTestFunction(name, func(args []Value) (Value, error) {
			keep, found := args[0].Field("keep")
			if !found {
				return Value{}, ErrTypeMismatch
			}
			return keep, nil
		})
	}

	t.Run("project-filter-distinct", func(t *testing.T) {
		predicate := newPredicate("matrix-projected-keep")
		fused := &filterProjectDistinctTableIterator{
			inner: &sliceTableIterator{rows: append([]Value(nil), input...)},
			names: []string{"id", "keep"},
			predicates: []Value{predicate},
			indexes: []int{0},
			distinct: distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{})},
		}
		fusedRows := collectTableIteratorRows(t, fused)

		projected := &transformTableIterator{
			inner: &sliceTableIterator{rows: append([]Value(nil), input...)},
			label: "Table.SelectColumns",
			transform: func(row Value, _ *EvaluationContext) (Value, error) {
				id, ok := row.Field("id")
				if !ok { return Value{}, ErrTypeMismatch }
				keep, ok := row.Field("keep")
				if !ok { return Value{}, ErrTypeMismatch }
				return RecordValue(RecordField{Name: "id", Value: id}, RecordField{Name: "keep", Value: keep})
			},
		}
		composed := &distinctTableIterator{
			inner: &filterTableIterator{inner: projected, predicate: predicate},
			keyNames: []string{"id"},
			seen: make(map[string]struct{}),
		}
		composedRows := collectTableIteratorRows(t, composed)
		if !reflect.DeepEqual(fusedRows, composedRows) {
			t.Fatalf("fused rows differ from composed rows: fused=%#v composed=%#v", fusedRows, composedRows)
		}
		if got, want := tableRowIDs(t, fusedRows), []string{"3", "2", "1", "5"}; !reflect.DeepEqual(got, want) {
			t.Fatalf("first-occurrence ids=%v, want %v", got, want)
		}
	})

	t.Run("filter-project-distinct", func(t *testing.T) {
		predicate := newPredicate("matrix-source-keep")
		fused := &filterThenProjectDistinctTableIterator{
			inner: &sliceTableIterator{rows: append([]Value(nil), input...)},
			predicates: []Value{predicate},
			indexes: []int{0},
			names: []string{"id"},
			distinct: distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{})},
		}
		fusedRows := collectTableIteratorRows(t, fused)

		filtered := &filterTableIterator{
			inner: &sliceTableIterator{rows: append([]Value(nil), input...)},
			predicate: predicate,
		}
		projected := &transformTableIterator{
			inner: filtered,
			label: "Table.SelectColumns",
			transform: func(row Value, _ *EvaluationContext) (Value, error) {
				id, ok := row.Field("id")
				if !ok { return Value{}, ErrTypeMismatch }
				return RecordValue(RecordField{Name: "id", Value: id})
			},
		}
		composed := &distinctTableIterator{inner: projected, keyNames: []string{"id"}, seen: make(map[string]struct{})}
		composedRows := collectTableIteratorRows(t, composed)
		if !reflect.DeepEqual(fusedRows, composedRows) {
			t.Fatalf("fused rows differ from composed rows: fused=%#v composed=%#v", fusedRows, composedRows)
		}
		if got, want := tableRowIDs(t, fusedRows), []string{"3", "2", "1", "5"}; !reflect.DeepEqual(got, want) {
			t.Fatalf("first-occurrence ids=%v, want %v", got, want)
		}
	})
}


// P7-197 compares fused and composed iterator output and resource lifecycle
// for both operator orders, not merely the materialized row values.
func TestFusedDistinctLifecycleDifferentialMatrix(t *testing.T) {
	input := []Value{
		retryTestRowWithKeep(3, true),
		retryTestRowWithKeep(1, false),
		retryTestRowWithKeep(3, true),
		retryTestRowWithKeep(2, true),
		retryTestRowWithKeep(1, true),
		retryTestRowWithKeep(2, true),
		retryTestRowWithKeep(4, false),
		retryTestRowWithKeep(5, true),
		retryTestRowWithKeep(3, true),
	}
	for _, order := range []string{"project-filter-distinct", "filter-project-distinct"} {
		t.Run(order, func(t *testing.T) {
			newPredicate := func(calls *int) Value {
				return retryTestFunction("lifecycle-differential-keep", func(args []Value) (Value, error) {
					*calls++
					keep, found := args[0].Field("keep")
					if !found {
						return Value{}, ErrTypeMismatch
					}
					return keep, nil
				})
			}
			newSource := func() *scriptedFusionSource {
				return &scriptedFusionSource{rows: append([]Value(nil), input...)}
			}
			newProject := func(inner TableRowIterator, names []string) TableRowIterator {
				return &transformTableIterator{
					inner: inner,
					label: "Table.SelectColumns",
					transform: func(row Value, _ *EvaluationContext) (Value, error) {
						fields := make([]RecordField, 0, len(names))
						for _, name := range names {
							value, found := row.Field(name)
							if !found {
								return Value{}, ErrTypeMismatch
							}
							fields = append(fields, RecordField{Name: name, Value: value})
						}
						return RecordValue(fields...)
					},
				}
			}

			fusedSource := newSource()
			composedSource := newSource()
			var fusedPredicateCalls, composedPredicateCalls int
			fusedPredicate := newPredicate(&fusedPredicateCalls)
			composedPredicate := newPredicate(&composedPredicateCalls)

			var fused, composed TableRowIterator
			if order == "project-filter-distinct" {
				fused = &filterProjectDistinctTableIterator{
					inner: fusedSource,
					names: []string{"id", "keep"},
					predicates: []Value{fusedPredicate},
					indexes: []int{0},
					distinct: distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{})},
				}
				projected := newProject(composedSource, []string{"id", "keep"})
				filtered := &filterTableIterator{inner: projected, predicate: composedPredicate}
				composed = &distinctTableIterator{inner: filtered, keyNames: []string{"id"}, seen: make(map[string]struct{})}
			} else {
				fused = &filterThenProjectDistinctTableIterator{
					inner: fusedSource,
					predicates: []Value{fusedPredicate},
					indexes: []int{0},
					names: []string{"id"},
					distinct: distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{})},
				}
				filtered := &filterTableIterator{inner: composedSource, predicate: composedPredicate}
				projected := newProject(filtered, []string{"id"})
				composed = &distinctTableIterator{inner: projected, keyNames: []string{"id"}, seen: make(map[string]struct{})}
			}

			drain := func(iterator TableRowIterator) []Value {
				t.Helper()
				rows := make([]Value, 0)
				for {
					row, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 100, 1<<20))
					if err != nil {
						t.Fatalf("drain: %v", err)
					}
					if !ok {
						return rows
					}
					rows = append(rows, row)
				}
			}
			fusedRows := drain(fused)
			composedRows := drain(composed)
			if !reflect.DeepEqual(fusedRows, composedRows) {
				t.Fatalf("fused rows differ: fused=%#v composed=%#v", fusedRows, composedRows)
			}
			if got, want := tableRowIDs(t, fusedRows), []string{"3", "2", "1", "5"}; !reflect.DeepEqual(got, want) {
				t.Fatalf("first-occurrence ids=%v, want %v", got, want)
			}
			if fusedPredicateCalls != composedPredicateCalls || fusedPredicateCalls != len(input) {
				t.Fatalf("predicate calls fused=%d composed=%d, want both %d", fusedPredicateCalls, composedPredicateCalls, len(input))
			}
			if fusedSource.nextCalls != len(input)+1 || composedSource.nextCalls != len(input)+1 {
				t.Fatalf("source Next calls fused=%d composed=%d, want both %d", fusedSource.nextCalls, composedSource.nextCalls, len(input)+1)
			}
			if fusedSource.closeCalls != 1 || composedSource.closeCalls != 0 {
				t.Fatalf("source Close before explicit cleanup fused=%d composed=%d, want fused EOF close=1 composed=0", fusedSource.closeCalls, composedSource.closeCalls)
			}
			if err := fused.Close(); err != nil {
				t.Fatalf("fused Close: %v", err)
			}
			if err := composed.Close(); err != nil {
				t.Fatalf("composed Close: %v", err)
			}
			if fusedSource.closeCalls != 1 || composedSource.closeCalls != 1 {
				t.Fatalf("source Close after cleanup fused=%d composed=%d, want exactly once each", fusedSource.closeCalls, composedSource.closeCalls)
			}
		})
	}
}


// P7-198 pins down per-operator row accounting for the two fused orders.
// The logical work differs by stage placement: Project sees every row in
// Project -> Filter -> Distinct, but only accepted rows in Filter -> Project.
func TestFusedDistinctOperatorStatsMatchStageSemantics(t *testing.T) {
	input := []Value{
		retryTestRowWithKeep(3, true),
		retryTestRowWithKeep(1, false),
		retryTestRowWithKeep(3, true),
		retryTestRowWithKeep(2, true),
		retryTestRowWithKeep(1, true),
		retryTestRowWithKeep(2, true),
		retryTestRowWithKeep(4, false),
		retryTestRowWithKeep(5, true),
		retryTestRowWithKeep(3, true),
	}
	for _, order := range []string{"project-filter-distinct", "filter-project-distinct"} {
		t.Run(order, func(t *testing.T) {
			stats := newTableExecutionStats()
			predicate := retryTestFunction("stats-keep", func(args []Value) (Value, error) {
				keep, found := args[0].Field("keep")
				if !found {
					return Value{}, ErrTypeMismatch
				}
				return keep, nil
			})
			source := &scriptedFusionSource{rows: append([]Value(nil), input...)}
			distinct := distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{}), stats: stats}
			var iterator TableRowIterator
			if order == "project-filter-distinct" {
				iterator = &filterProjectDistinctTableIterator{
					inner: source, names: []string{"id", "keep"},
					predicates: []Value{predicate}, indexes: []int{0},
					distinct: distinct, stats: stats,
				}
			} else {
				iterator = &filterThenProjectDistinctTableIterator{
					inner: source, names: []string{"id"},
					predicates: []Value{predicate}, indexes: []int{0},
					distinct: distinct, stats: stats,
				}
			}
			rows := collectTableIteratorRows(t, iterator)
			if got, want := tableRowIDs(t, rows), []string{"3", "2", "1", "5"}; !reflect.DeepEqual(got, want) {
				t.Fatalf("output ids=%v, want %v", got, want)
			}
			snapshot := stats.Snapshot()
			project := snapshot.Operators["Project"]
			filter := snapshot.Operators["Filter"]
			dedup := snapshot.Operators["Distinct"]
			if filter.RowsIn != 9 || filter.PredicateEvaluations != 9 || filter.RowsOut != 7 || filter.RowsRejected != 2 {
				t.Fatalf("Filter stats=%+v, want RowsIn=9 PredicateEvaluations=9 RowsOut=7 RowsRejected=2", filter)
			}
			if dedup.RowsIn != 7 || dedup.RowsOut != 4 || dedup.RowsRejected != 3 {
				t.Fatalf("Distinct stats=%+v, want RowsIn=7 RowsOut=4 RowsRejected=3", dedup)
			}
			wantProjectIn, wantProjectOut := uint64(9), uint64(9)
			if order == "filter-project-distinct" {
				wantProjectIn, wantProjectOut = 7, 7
			}
			if project.RowsIn != wantProjectIn || project.RowsOut != wantProjectOut {
				t.Fatalf("Project stats=%+v, want RowsIn=%d RowsOut=%d", project, wantProjectIn, wantProjectOut)
			}
			if source.closeCalls != 1 {
				t.Fatalf("source Close calls=%d, want exactly 1 at EOF", source.closeCalls)
			}
		})
	}
}
