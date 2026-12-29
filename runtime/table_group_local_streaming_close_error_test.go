package runtime

import (
	"errors"
	"fmt"
	"testing"
)

type p8203GroupCloseSource struct {
	row Value
	nextCalls int
	closeCalls int
	closeErr error
}

func (it *p8203GroupCloseSource) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.nextCalls == 1 {
		return it.row, true, nil
	}
	return Value{}, false, nil
}

func (it *p8203GroupCloseSource) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *p8203GroupCloseSource) tableIteratorCleanupPending() bool { return false }

func TestLocalStreamingGroupCachesEOFCloseFailure(t *testing.T) {
	closeFailure := errors.New("local group source close failed")
	source := &p8203GroupCloseSource{
		row: mustRecord(t, RecordField{Name: "region", Value: TextValue("North")}),
		closeErr: closeFailure,
	}
	table, err := NewLazyTable([]TableColumn{{Name: "region", TypeName: "text"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	grouped, err := table.GroupLocalStreaming([]string{"region"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := grouped.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("first Next=(ok=%t, err=%v), want first group", ok, err)
	}
	region, found := row.Field("region")
	if !found || region.String() != `"North"` {
		t.Fatalf("region=%v found=%t, want North", region, found)
	}

	_, ok, firstErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(firstErr, closeFailure) {
		t.Fatalf("EOF Next=(ok=%t, err=%v), want upstream close failure", ok, firstErr)
	}
	_, ok, secondErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(secondErr, closeFailure) {
		t.Fatalf("terminal Next=(ok=%t, err=%v), want cached close failure", ok, secondErr)
	}
	if closeErr := iterator.Close(); !errors.Is(closeErr, closeFailure) {
		t.Fatalf("Close()=%v, want cached close failure", closeErr)
	}
	if source.nextCalls != 2 || source.closeCalls != 1 {
		t.Fatalf("source calls Next=%d Close=%d, want 2/1", source.nextCalls, source.closeCalls)
	}
}


func TestLocalStreamingGroupReplaysExplicitCloseFailureFromNext(t *testing.T) {
	closeFailure := errors.New("explicit local group close failed")
	source := &p8203GroupCloseSource{closeErr: closeFailure}
	iterator := &localGroupStreamingIterator{inner: source}

	if err := iterator.Close(); !errors.Is(err, closeFailure) {
		t.Fatalf("Close()=%v, want source close failure", err)
	}
	for attempt := 1; attempt <= 2; attempt++ {
		_, ok, err := iterator.Next(NewEvaluationContext())
		if ok || !errors.Is(err, closeFailure) {
			t.Fatalf("Next #%d=(ok=%t, err=%v), want replayed source close failure", attempt, ok, err)
		}
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want exactly one", source.closeCalls)
	}
}


func TestLocalStreamingGroupPropagatesFilteredSourceCloseFailure(t *testing.T) {
	for _, closeAtEOF := range []bool{false, true} {
		name := "explicit Close"
		if closeAtEOF {
			name = "EOF Next"
		}
		t.Run(name, func(t *testing.T) {
			closeFailure := errors.New("filtered local group source close failed")
			source := &p8203GroupCloseSource{
				row: mustRecord(t, RecordField{Name: "region", Value: TextValue("North")}),
				closeErr: closeFailure,
			}
			table, err := NewLazyTable([]TableColumn{{Name: "region", TypeName: "text"}}, func() (TableRowIterator, error) {
				return source, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			predicate := FunctionValue(&NativeFunction{
				Name:       "KeepRegion",
				Parameters: []NativeParameter{{Name: "row"}},
				Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
					if len(args) != 1 {
						return Value{}, fmt.Errorf("predicate args=%d, want 1", len(args))
					}
					return LogicalValue(true), nil
				},
			})
			filtered, err := table.SelectRowsLazy(predicate)
			if err != nil {
				t.Fatal(err)
			}
			grouped, err := filtered.GroupLocalStreaming([]string{"region"}, nil)
			if err != nil {
				t.Fatal(err)
			}
			iterator, err := grouped.Iterate()
			if err != nil {
				t.Fatal(err)
			}
			if _, ok, nextErr := iterator.Next(NewEvaluationContext()); nextErr != nil || !ok {
				t.Fatalf("first Next=(ok=%t, err=%v), want first group row", ok, nextErr)
			}

			if closeAtEOF {
				if _, ok, nextErr := iterator.Next(NewEvaluationContext()); ok || !errors.Is(nextErr, closeFailure) {
					t.Fatalf("EOF Next=(ok=%t, err=%v), want filtered source Close failure", ok, nextErr)
				}
			}
			if closeErr := iterator.Close(); !errors.Is(closeErr, closeFailure) {
				t.Fatalf("Close()=%v, want filtered source Close failure", closeErr)
			}
			if source.closeCalls != 1 {
				t.Fatalf("filtered source Close calls=%d, want exactly one", source.closeCalls)
			}
		})
	}
}

func TestLocalGroupRecoveredRefundFilteringPreservesIndependentCleanupCause(t *testing.T) {
	historyErr := errors.New("original retained reservation refund failure")
	group := &localGroupStreamingIterator{reservationReleaseHistoryErr: historyErr}
	recoveredErr := group.recoveredReservationReleaseDiagnostic()
	if recoveredErr == nil || !errors.Is(recoveredErr, ErrTableRetainedResourceCleanup) {
		t.Fatalf("recovered diagnostic=%v, want retained-resource cleanup classification", recoveredErr)
	}
	if again := group.recoveredReservationReleaseDiagnostic(); again != recoveredErr {
		t.Fatalf("recovered diagnostic identity changed: first=%p second=%p", recoveredErr, again)
	}

	independentErr := fmt.Errorf("%w: independent completed child cleanup", ErrTableRetainedResourceCleanup)
	parentErr := errors.Join(recoveredErr, independentErr)
	excludedErr := errors.Join(historyErr, recoveredErr)
	filtered := removeTableIteratorCloseCause(parentErr, excludedErr)
	if filtered == nil {
		t.Fatal("filter removed independent cleanup cause together with recovered refund marker")
	}
	if got, want := filtered.Error(), independentErr.Error(); got != want {
		t.Fatalf("filtered diagnostic=%q, want independent cause %q", got, want)
	}
	if !errors.Is(filtered, ErrTableRetainedResourceCleanup) {
		t.Fatalf("filtered diagnostic=%v lost independent retained-resource cleanup classification", filtered)
	}
}



func TestLocalGroupCompletedCloseDiagnosticIncludesValidatorPublishedEOFClose(t *testing.T) {
	closeFailure := errors.New("validator published EOF close failure")
	validator := &validatingTableIterator{
		terminalErr: closeFailure,
		terminalErrReportedToClose: true,
	}
	if got := tableIteratorCompletedCloseDiagnostic(validator); !errors.Is(got, closeFailure) {
		t.Fatalf("completed Close diagnostic=%v, want validator-published EOF close failure", got)
	}
}

func TestValidatingIteratorOwnedEOFDefersCompletedFilterCloseToOwner(t *testing.T) {
	closeFailure := errors.New("owned filter EOF close failed")
	source := &p8203GroupCloseSource{
		row: mustRecord(t, RecordField{Name: "region", Value: TextValue("North")}),
		closeErr: closeFailure,
	}
	table, err := NewLazyTable([]TableColumn{{Name: "region", TypeName: "text"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	predicate := FunctionValue(&NativeFunction{
		Name:       "KeepRegion",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			return LogicalValue(true), nil
		},
	})
	filtered, err := table.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := filtered.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, nextErr := invokeTableIteratorNextOwned(iterator, NewEvaluationContext()); nextErr != nil || !ok {
		t.Fatalf("owned first Next=(ok=%t, err=%v), want first row", ok, nextErr)
	}
	if err := releaseOwnedTableIteratorRow(iterator); err != nil {
		t.Fatalf("release owned first row: %v", err)
	}
	if _, ok, nextErr := invokeTableIteratorNextOwned(iterator, NewEvaluationContext()); nextErr != nil || ok {
		t.Fatalf("owned EOF Next=(ok=%t, err=%v), want clean EOF handoff", ok, nextErr)
	}
	if closeErr := iterator.Close(); !errors.Is(closeErr, closeFailure) {
		t.Fatalf("owner Close()=%v, want deferred Filter Close failure", closeErr)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want exactly one", source.closeCalls)
	}
}
