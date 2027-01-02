package runtime

import (
	"errors"
	runtimedebug "runtime/debug"
	"strings"
	"testing"
)

func TestGroupFilterProjectDistinctPropagatesExplicitCloseFailure(t *testing.T) {
	closeFailure := errors.New("pipeline explicit close failed")
	source := &p8203GroupCloseSource{
		row:      mustRecord(t, RecordField{Name: "region", Value: TextValue("North")}),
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
	predicate := FunctionValue(&NativeFunction{
		Name:           "P8205KeepGroup",
		Parameters:     []NativeParameter{{Name: "row"}},
		Implementation: func(args []Value) (Value, error) { return LogicalValue(true), nil },
	})
	filtered, err := grouped.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}
	projected, err := filtered.SelectColumnsLazy([]string{"region"})
	if err != nil {
		t.Fatal(err)
	}
	distinct, err := projected.DistinctLazy()
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := distinct.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("first Next=(ok=%t, err=%v), want pipeline row", ok, err)
	}
	region, found := row.Field("region")
	if !found || region.String() != `"North"` {
		t.Fatalf("region=%v found=%t, want North", region, found)
	}

	t.Logf("before explicit Close: source Next=%d Close=%d iterator=%#v", source.nextCalls, source.closeCalls, iterator)
	firstCloseErr := iterator.Close()
	t.Logf("after explicit Close: source Next=%d Close=%d err=%v iterator=%#v", source.nextCalls, source.closeCalls, firstCloseErr, iterator)
	if !errors.Is(firstCloseErr, closeFailure) {
		t.Fatalf("Close()=%v, want propagated source close failure (source Next=%d Close=%d iterator=%#v)", firstCloseErr, source.nextCalls, source.closeCalls, iterator)
	}
	repeatedCloseErr := iterator.Close()
	t.Logf("after repeated explicit Close: source Next=%d Close=%d err=%v iterator=%#v", source.nextCalls, source.closeCalls, repeatedCloseErr, iterator)
	if !errors.Is(repeatedCloseErr, closeFailure) {
		t.Fatalf("repeated Close()=%v, want cached source close failure (source Next=%d Close=%d iterator=%#v)", repeatedCloseErr, source.nextCalls, source.closeCalls, iterator)
	}
	// LocalGroup must read the source EOF after its final row before it can
	// publish the completed group. The explicit Close below only surfaces the
	// already-attempted source Close diagnostic; it must not replay either call.
	if source.nextCalls != 2 || source.closeCalls != 1 {
		t.Fatalf("source calls Next=%d Close=%d, want 2/1 (one row plus EOF probe)", source.nextCalls, source.closeCalls)
	}
}

// localGroupFromDeferredPipelineIterator follows only wrappers that are
// transparent to ownership inspection. Lazy table pipelines retain a deferred
// opener around the validating LocalGroup iterator after Iterate().
func localGroupFromDeferredPipelineIterator(iterator TableRowIterator) (*localGroupStreamingIterator, bool) {
	// Reuse the production ownership traversal so test instrumentation follows
	// semantic LocalGroup through fused operators as well as deferred/validator
	// wrappers. The iterator's immediate child is not necessarily LocalGroup.
	return tableIteratorLocalGroupFromDeferredPipeline(iterator)
}

type p2323RetryablePipelineCloseSource struct {
	row        Value
	nextCalls  int
	closeCalls int
}

func (it *p2323RetryablePipelineCloseSource) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.nextCalls == 1 {
		return it.row, true, nil
	}
	return Value{}, false, nil
}

func (it *p2323RetryablePipelineCloseSource) Close() error {
	it.closeCalls++
	if it.closeCalls == 1 {
		return errors.New("P10-2323 transient pipeline source cleanup failure")
	}
	return nil
}

// P10-2323 verifies an actual Group -> Filter -> Project -> Distinct pipeline
// keeps its source reachable after explicit root Close fails, and releases it
// on retry without replaying reads or cleanup after success.
func TestGroupFilterProjectDistinctRetriesTransientSourceClose(t *testing.T) {
	source := &p2323RetryablePipelineCloseSource{
		row: mustRecord(t, RecordField{Name: "region", Value: TextValue("North")}),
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
	predicate := FunctionValue(&NativeFunction{
		Name:           "P2323KeepGroup",
		Parameters:     []NativeParameter{{Name: "row"}},
		Implementation: func(args []Value) (Value, error) { return LogicalValue(true), nil },
	})
	filtered, err := grouped.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}
	projected, err := filtered.SelectColumnsLazy([]string{"region"})
	if err != nil {
		t.Fatal(err)
	}
	distinct, err := projected.DistinctLazy()
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := distinct.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("first Next=(ok=%t, err=%v), want pipeline row", ok, err)
	}
	region, found := row.Field("region")
	if !found || region.String() != `"North"` {
		t.Fatalf("region=%v found=%t, want North", region, found)
	}
	// LocalGroup reads ahead once to establish the contiguous-group boundary.
	// Cleanup must not advance beyond the count already observed after the
	// successfully published row.
	nextCallsAfterFirstRow := source.nextCalls
	root, rootOK := iterator.(*validatingTableIterator)
	if !rootOK {
		t.Fatalf("root iterator type=%T, want *validatingTableIterator", iterator)
	}
	fused, fusedOK := root.inner.(*filterThenProjectDistinctTableIterator)
	if !fusedOK {
		t.Fatalf("root child type=%T, want *filterThenProjectDistinctTableIterator", root.inner)
	}
	group, groupOK := localGroupFromDeferredPipelineIterator(fused.inner)
	if !groupOK {
		t.Fatalf("fused child chain=%T, want a LocalGroup owner behind transparent deferred/validating wrappers", fused.inner)
	}
	logCleanupOwners := func(boundary string, err error) {
		sourceValidator, sourceValidatorOK := group.inner.(*validatingTableIterator)
		t.Logf("%s: source Next=%d Close=%d err=%v root(skip=%t fusedPublished=%t pending=%v) fused(skip=%t pending=%v) group(nextClose=%t pending=%v) sourceValidator(ok=%t closed=%t nextClose=%t skip=%t pending=%v closeErr=%v)",
			boundary, source.nextCalls, source.closeCalls, err,
			root.skipChildCloseOnce, root.fusedCloseHandoffPublished, root.pendingChildErr,
			fused.skipChildCloseOnce, fused.pendingChildErr,
			group.closeAttemptedFromNext, group.pendingChildErr,
			sourceValidatorOK,
			func() bool {
				if sourceValidatorOK {
					return sourceValidator.closed
				}
				return false
			}(),
			func() bool {
				if sourceValidatorOK {
					return sourceValidator.closeAttemptedFromNext
				}
				return false
			}(),
			func() bool {
				if sourceValidatorOK {
					return sourceValidator.skipChildCloseOnce
				}
				return false
			}(),
			func() error {
				if sourceValidatorOK {
					return sourceValidator.pendingChildErr
				}
				return nil
			}(),
			func() error {
				if sourceValidatorOK {
					return sourceValidator.closeErr
				}
				return nil
			}(),
		)
	}
	logCleanupOwners("before first explicit Close", nil)
	firstCloseErr := iterator.Close()
	logCleanupOwners("after first explicit Close", firstCloseErr)
	if firstCloseErr == nil || !strings.Contains(firstCloseErr.Error(), "P10-2323 transient pipeline source cleanup failure") {
		t.Fatalf("first Close=%v, want transient source cleanup failure (source Next=%d Close=%d iterator=%#v)", firstCloseErr, source.nextCalls, source.closeCalls, iterator)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls after first attempt=%d, want 1 (source Next=%d iterator=%#v)", source.closeCalls, source.nextCalls, iterator)
	}

	logCleanupOwners("before retry Close", nil)
	retryErr := iterator.Close()
	logCleanupOwners("after retry Close", retryErr)
	if retryErr != nil {
		t.Fatalf("Close retry=%v, want successful source cleanup (source Next=%d Close=%d iterator=%#v)", retryErr, source.nextCalls, source.closeCalls, iterator)
	}
	if source.closeCalls != 2 {
		t.Fatalf("source Close calls after retry=%d, want 2 (source Next=%d iterator=%#v)", source.closeCalls, source.nextCalls, iterator)
	}
	if source.nextCalls != nextCallsAfterFirstRow {
		t.Fatalf("source Next calls=%d, want unchanged post-row baseline %d; cleanup retry must not replay reads (source Close=%d iterator=%#v)", source.nextCalls, nextCallsAfterFirstRow, source.closeCalls, iterator)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("repeated Close=%v, want idempotent success", err)
	}
	if source.closeCalls != 2 || source.nextCalls != nextCallsAfterFirstRow {
		t.Fatalf("repeated Close replayed source work: Next=%d (baseline=%d) Close=%d, want unchanged reads and 2 closes", source.nextCalls, nextCallsAfterFirstRow, source.closeCalls)
	}
}

type p2324RepeatedFailurePipelineSource struct {
	row                    Value
	nextCalls              int
	closeCalls             int
	closeFailuresRemaining int
}

func (it *p2324RepeatedFailurePipelineSource) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.nextCalls == 1 {
		return it.row, true, nil
	}
	return Value{}, false, nil
}

func (it *p2324RepeatedFailurePipelineSource) Close() error {
	it.closeCalls++
	if it.closeFailuresRemaining > 0 {
		it.closeFailuresRemaining--
		return errors.New("P10-2324 pipeline source cleanup remains pending")
	}
	return nil
}

// P10-2324 exercises repeated cleanup failures through the complete
// Group -> Filter -> Project -> Distinct API pipeline. The root must preserve
// the child chain through both failed attempts and detach it only on success.
func TestGroupFilterProjectDistinctRetainsSourceAcrossRepeatedCloseFailures(t *testing.T) {
	source := &p2324RepeatedFailurePipelineSource{
		row:                    mustRecord(t, RecordField{Name: "region", Value: TextValue("North")}),
		closeFailuresRemaining: 2,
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
	predicate := FunctionValue(&NativeFunction{
		Name:           "P2324KeepGroup",
		Parameters:     []NativeParameter{{Name: "row"}},
		Implementation: func(args []Value) (Value, error) { return LogicalValue(true), nil },
	})
	filtered, err := grouped.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}
	projected, err := filtered.SelectColumnsLazy([]string{"region"})
	if err != nil {
		t.Fatal(err)
	}
	distinct, err := projected.DistinctLazy()
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := distinct.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || !ok {
		t.Fatalf("first Next=(ok=%t, err=%v), want pipeline row", ok, err)
	}
	// LocalGroup may read ahead to discover the end of the first contiguous
	// group before publishing it. Capture that legitimate baseline; Close and
	// closed-Next retries must not advance the source beyond this point.
	nextCallsAfterFirstRow := source.nextCalls
	root, rootOK := iterator.(*validatingTableIterator)
	if !rootOK {
		t.Fatalf("root iterator type=%T, want *validatingTableIterator", iterator)
	}
	fused, fusedOK := root.inner.(*filterThenProjectDistinctTableIterator)
	if !fusedOK {
		t.Fatalf("root child type=%T, want *filterThenProjectDistinctTableIterator", root.inner)
	}
	group, groupOK := localGroupFromDeferredPipelineIterator(fused.inner)
	if !groupOK {
		t.Fatalf("fused child chain=%T, want a LocalGroup owner behind transparent deferred/validating wrappers", fused.inner)
	}
	logCleanupOwners := func(boundary string, attempt int, err error) {
		sourceValidator, sourceValidatorOK := group.inner.(*validatingTableIterator)
		t.Logf("%s explicit Close attempt %d: source Next=%d Close=%d err=%v root(skip=%t fusedPublished=%t pending=%v) fused(skip=%t pending=%v) group(nextClose=%t pending=%v) sourceValidator(ok=%t closed=%t nextClose=%t skip=%t pending=%v closeErr=%v)",
			boundary, attempt, source.nextCalls, source.closeCalls, err,
			root.skipChildCloseOnce, root.fusedCloseHandoffPublished, root.pendingChildErr,
			fused.skipChildCloseOnce, fused.pendingChildErr,
			group.closeAttemptedFromNext, group.pendingChildErr,
			sourceValidatorOK,
			func() bool {
				if sourceValidatorOK {
					return sourceValidator.closed
				}
				return false
			}(),
			func() bool {
				if sourceValidatorOK {
					return sourceValidator.closeAttemptedFromNext
				}
				return false
			}(),
			func() bool {
				if sourceValidatorOK {
					return sourceValidator.skipChildCloseOnce
				}
				return false
			}(),
			func() error {
				if sourceValidatorOK {
					return sourceValidator.pendingChildErr
				}
				return nil
			}(),
			func() error {
				if sourceValidatorOK {
					return sourceValidator.closeErr
				}
				return nil
			}(),
		)
	}
	for attempt := 1; attempt <= 2; attempt++ {
		logCleanupOwners("before", attempt, nil)
		err := iterator.Close()
		logCleanupOwners("after", attempt, err)
		if err == nil || !strings.Contains(err.Error(), "P10-2324 pipeline source cleanup remains pending") {
			t.Fatalf("Close attempt %d=%v, want pending source cleanup error", attempt, err)
		}
		if source.closeCalls != attempt {
			t.Fatalf("source Close calls after attempt %d=%d, want %d", attempt, source.closeCalls, attempt)
		}
		if source.nextCalls != nextCallsAfterFirstRow {
			t.Fatalf("source Next calls after attempt %d=%d, want unchanged baseline %d (source Close=%d iterator=%#v)", attempt, source.nextCalls, nextCallsAfterFirstRow, source.closeCalls, iterator)
		}
		// A read attempted after explicit Close must surface the retained
		// cleanup failure without resuming the child chain or consuming rows.
		if _, ok, nextErr := iterator.Next(NewEvaluationContext()); ok || nextErr == nil ||
			!strings.Contains(nextErr.Error(), "P10-2324 pipeline source cleanup remains pending") {
			t.Fatalf("Next after failed Close attempt %d=(ok=%t, err=%v), want retained cleanup error",
				attempt, ok, nextErr)
		}
		if source.nextCalls != nextCallsAfterFirstRow || source.closeCalls != attempt {
			t.Fatalf("Next after failed Close attempt %d replayed source work: Next=%d (baseline=%d) Close=%d",
				attempt, source.nextCalls, nextCallsAfterFirstRow, source.closeCalls)
		}
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("third Close=%v, want successful cleanup after two failures", err)
	}
	if source.closeCalls != 3 || source.nextCalls != nextCallsAfterFirstRow {
		t.Fatalf("source calls after recovery: Next=%d (baseline=%d) Close=%d, want unchanged reads and 3 closes", source.nextCalls, nextCallsAfterFirstRow, source.closeCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("terminal Close=%v, want idempotent success", err)
	}
	if source.closeCalls != 3 || source.nextCalls != nextCallsAfterFirstRow {
		t.Fatalf("terminal Close replayed source work: Next=%d (baseline=%d) Close=%d, want unchanged reads and 3 closes", source.nextCalls, nextCallsAfterFirstRow, source.closeCalls)
	}
}

type p2325EOFCleanupFailureSource struct {
	row        Value
	nextCalls  int
	closeCalls int
}

func (it *p2325EOFCleanupFailureSource) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.nextCalls == 1 {
		return it.row, true, nil
	}
	return Value{}, false, nil
}

func (it *p2325EOFCleanupFailureSource) Close() error {
	it.closeCalls++
	if it.closeCalls == 1 {
		return errors.New("P10-2325 EOF pipeline cleanup failure")
	}
	return nil
}

// P10-2325 verifies an EOF-triggered cleanup failure remains retryable from
// the root of the composed pipeline, without replaying source reads.
func TestGroupFilterProjectDistinctRetriesSourceCloseAfterEOF(t *testing.T) {
	source := &p2325EOFCleanupFailureSource{
		row: mustRecord(t, RecordField{Name: "region", Value: TextValue("North")}),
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
	predicate := FunctionValue(&NativeFunction{
		Name:           "P2325KeepGroup",
		Parameters:     []NativeParameter{{Name: "row"}},
		Implementation: func(args []Value) (Value, error) { return LogicalValue(true), nil },
	})
	filtered, err := grouped.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}
	projected, err := filtered.SelectColumnsLazy([]string{"region"})
	if err != nil {
		t.Fatal(err)
	}
	distinct, err := projected.DistinctLazy()
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := distinct.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	for {
		_, ok, nextErr := iterator.Next(NewEvaluationContext())
		if nextErr != nil {
			if !strings.Contains(nextErr.Error(), "P10-2325 EOF pipeline cleanup failure") {
				t.Fatalf("Next error=%v, want EOF cleanup failure", nextErr)
			}
			break
		}
		if !ok {
			t.Fatal("Next reached EOF without surfacing the source cleanup failure")
		}
	}

	nextCallsAtFailure := source.nextCalls
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls at EOF failure=%d, want 1 (source Next=%d iterator=%#v)", source.closeCalls, source.nextCalls, iterator)
	}
	// The fused owner consumes LocalGroup's semantic marker while returning
	// cleanup-only EOF, but must retain its own one-shot handoff. The public
	// Close path must recognize this owner-level state rather than requiring
	// the already-consumed LocalGroup marker to remain visible.
	if outer, ok := iterator.(*validatingTableIterator); ok {
		switch fused := outer.inner.(type) {
		case *filterThenProjectDistinctTableIterator:
			var cleanupOnly joinCleanupOnlyError
			if !fused.skipChildCloseOnce || !errors.As(fused.pendingChildErr, &cleanupOnly) {
				t.Fatalf("fused EOF handoff missing: skip=%t pendingErr=%v", fused.skipChildCloseOnce, fused.pendingChildErr)
			}
		case *filterProjectDistinctTableIterator:
			var cleanupOnly joinCleanupOnlyError
			if !fused.skipChildCloseOnce || !errors.As(fused.pendingChildErr, &cleanupOnly) {
				t.Fatalf("fused EOF handoff missing: skip=%t pendingErr=%v", fused.skipChildCloseOnce, fused.pendingChildErr)
			}
		default:
			t.Fatalf("unexpected public iterator child %T", outer.inner)
		}
	}
	t.Logf("before EOF cleanup retry: source Next=%d Close=%d iterator=%#v", source.nextCalls, source.closeCalls, iterator)
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close retry=%v, want successful EOF cleanup retry (source Next=%d Close=%d iterator=%#v)", err, source.nextCalls, source.closeCalls, iterator)
	}
	if source.closeCalls != 2 {
		t.Fatalf("source Close calls after retry=%d, want 2", source.closeCalls)
	}
	if source.nextCalls != nextCallsAtFailure {
		t.Fatalf("cleanup retry replayed source reads: before=%d after=%d", nextCallsAtFailure, source.nextCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("repeated Close=%v, want idempotent success", err)
	}
	if source.closeCalls != 2 || source.nextCalls != nextCallsAtFailure {
		t.Fatalf("terminal Close replayed work: Next=%d Close=%d", source.nextCalls, source.closeCalls)
	}
}

type p2326RepeatedEOFCleanupFailureSource struct {
	row                    Value
	nextCalls              int
	closeCalls             int
	closeFailuresRemaining int
}

func (it *p2326RepeatedEOFCleanupFailureSource) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.nextCalls == 1 {
		return it.row, true, nil
	}
	return Value{}, false, nil
}

func (it *p2326RepeatedEOFCleanupFailureSource) Close() error {
	it.closeCalls++
	if it.closeFailuresRemaining > 0 {
		it.closeFailuresRemaining--
		return errors.New("P10-2326 EOF pipeline cleanup remains pending")
	}
	return nil
}

// P10-2326 verifies repeated EOF-triggered cleanup failures keep the composed
// pipeline's source reachable until a later explicit Close succeeds.
func TestGroupFilterProjectDistinctRetriesRepeatedSourceCloseFailuresAfterEOF(t *testing.T) {
	source := &p2326RepeatedEOFCleanupFailureSource{
		row:                    mustRecord(t, RecordField{Name: "region", Value: TextValue("North")}),
		closeFailuresRemaining: 2,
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
	predicate := FunctionValue(&NativeFunction{
		Name:           "P2326KeepGroup",
		Parameters:     []NativeParameter{{Name: "row"}},
		Implementation: func(args []Value) (Value, error) { return LogicalValue(true), nil },
	})
	filtered, err := grouped.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}
	projected, err := filtered.SelectColumnsLazy([]string{"region"})
	if err != nil {
		t.Fatal(err)
	}
	distinct, err := projected.DistinctLazy()
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := distinct.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	for {
		_, ok, nextErr := iterator.Next(NewEvaluationContext())
		if nextErr != nil {
			if !strings.Contains(nextErr.Error(), "P10-2326 EOF pipeline cleanup remains pending") {
				t.Fatalf("Next error=%v, want EOF cleanup failure", nextErr)
			}
			break
		}
		if !ok {
			t.Fatal("Next reached EOF without surfacing the source cleanup failure")
		}
	}
	nextCallsAtFailure := source.nextCalls
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls at EOF failure=%d, want 1 (source Next=%d iterator=%#v)", source.closeCalls, source.nextCalls, iterator)
	}

	t.Logf("before second EOF Close: source Next=%d Close=%d iterator=%#v", source.nextCalls, source.closeCalls, iterator)
	err = iterator.Close()
	t.Logf("after second EOF Close: source Next=%d Close=%d err=%v iterator=%#v", source.nextCalls, source.closeCalls, err, iterator)
	if err == nil || !strings.Contains(err.Error(), "P10-2326 EOF pipeline cleanup remains pending") {
		t.Fatalf("second Close=%v, want second pending cleanup failure", err)
	}
	if source.closeCalls != 2 {
		t.Fatalf("source Close calls after second attempt=%d, want 2 (source Next=%d iterator=%#v)", source.closeCalls, source.nextCalls, iterator)
	}
	if source.nextCalls != nextCallsAtFailure {
		t.Fatalf("cleanup retry replayed reads: before=%d after=%d", nextCallsAtFailure, source.nextCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("final Close retry=%v, want successful cleanup (source Next=%d Close=%d iterator=%#v)", err, source.nextCalls, source.closeCalls, iterator)
	}
	if source.closeCalls != 3 || source.nextCalls != nextCallsAtFailure {
		t.Fatalf("source calls after recovery: Next=%d Close=%d, want unchanged reads and 3 closes", source.nextCalls, source.closeCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("terminal Close=%v, want idempotent success", err)
	}
	if source.closeCalls != 3 || source.nextCalls != nextCallsAtFailure {
		t.Fatalf("terminal Close replayed work: Next=%d Close=%d", source.nextCalls, source.closeCalls)
	}
}

type p2327NextFailureCleanupSource struct {
	nextCalls              int
	closeCalls             int
	closeFailuresRemaining int
	firstCloseErr          error
	closeStacks            []string
	closeSnapshot          func()
}

func (it *p2327NextFailureCleanupSource) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	return Value{}, false, errors.New("P10-2327 pipeline source read failure")
}

func (it *p2327NextFailureCleanupSource) Close() error {
	it.closeCalls++
	it.closeStacks = append(it.closeStacks, string(runtimedebug.Stack()))
	if it.closeSnapshot != nil {
		it.closeSnapshot()
	}
	if it.closeFailuresRemaining > 0 {
		it.closeFailuresRemaining--
		if it.firstCloseErr == nil {
			it.firstCloseErr = errors.New("P10-2327 pipeline cleanup remains pending")
		}
		return it.firstCloseErr
	}
	return nil
}

// P10-2327 verifies an iterator remains explicitly closable after a source
// read error, even when cleanup itself fails and must be retried.
func TestGroupFilterProjectDistinctRetriesCloseAfterSourceNextFailure(t *testing.T) {
	source := &p2327NextFailureCleanupSource{closeFailuresRemaining: 1}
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
	predicate := FunctionValue(&NativeFunction{
		Name:           "P2327KeepGroup",
		Parameters:     []NativeParameter{{Name: "row"}},
		Implementation: func(args []Value) (Value, error) { return LogicalValue(true), nil },
	})
	filtered, err := grouped.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}
	projected, err := filtered.SelectColumnsLazy([]string{"region"})
	if err != nil {
		t.Fatal(err)
	}
	distinct, err := projected.DistinctLazy()
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := distinct.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	outer, outerOK := iterator.(*validatingTableIterator)
	if !outerOK {
		t.Fatalf("iterator=%T, want outer validating iterator", iterator)
	}
	fused, fusedOK := outer.inner.(*filterThenProjectDistinctTableIterator)
	if !fusedOK {
		t.Fatalf("outer child=%T, want fused Filter/Project/Distinct iterator", outer.inner)
	}
	var nestedValidatorAtSource *validatingTableIterator
	source.closeSnapshot = func() {
		// The deferred opener has no child at Iterate() time. Resolve the
		// semantic LocalGroup only when the leaf source is actually closing,
		// after the first Next has opened the pipeline.
		group, groupOK := localGroupFromDeferredPipelineIterator(fused.inner)
		if !groupOK {
			t.Errorf("source Close entry %d: fused child=%T, want semantic LocalGroup", source.closeCalls, fused.inner)
			return
		}
		nested := tableIteratorNestedValidatingChild(group.inner)
		if nested != nil {
			nestedValidatorAtSource = nested
		}
		pending, stateErr := tableIteratorCleanupPendingSafely(group.inner)
		t.Logf("P10-2327 source Close entry %d owners: root closed=%t skip=%t attempted=%t inner=%T; fused closed=%t skip=%t attempted=%t closeFromNext=%t inner=%T; group closed=%t descendantPublished=%t closeFromNext=%t attempted=%t inner=%T childAttempted=%t childPending=%t childStateErr=%v; nestedValidator=%t",
			source.closeCalls,
			outer.closed, outer.skipChildCloseOnce, outer.closeAttemptedFromNext, outer.inner,
			fused.closed, fused.skipChildCloseOnce, hasTableIteratorCloseAttempted(fused), fused.closeCallFromNext, fused.inner,
			group.closed, group.descendantNextCloseHandoffPublished, group.closeCallFromNext, group.closeAttemptedFromNext, group.inner,
			hasTableIteratorCloseAttempted(group.inner), pending, stateErr, nested != nil)
		if nested != nil {
			t.Logf("P10-2327 source Close entry %d nested validator: closed=%t skip=%t attempted=%t inner=%T closeErr=%v pendingErr=%v",
				source.closeCalls, nested.closed, nested.skipChildCloseOnce, nested.closeAttemptedFromNext,
				nested.inner, nested.closeErr, nested.pendingChildErr)
		}
	}

	_, _, nextErr := iterator.Next(NewEvaluationContext())
	// Log the first publication boundary before assertions so a failure that
	// loses the operation cause still exposes the concrete owner chain.
	t.Logf("P10-2327 first Next: err=%v source Next=%d Close=%d root=%T", nextErr, source.nextCalls, source.closeCalls, iterator)
	for index, stack := range source.closeStacks {
		t.Logf("P10-2327 source Close call %d stack:\n%s", index+1, stack)
	}
	if outer, ok := iterator.(*validatingTableIterator); ok {
		t.Logf("P10-2327 root: terminal=%v close=%v pending=%v skip=%t attemptedFromNext=%t child=%T", outer.terminalErr, outer.closeErr, outer.pendingChildErr, outer.skipChildCloseOnce, outer.closeAttemptedFromNext, outer.inner)
		if fused, ok := outer.inner.(*filterThenProjectDistinctTableIterator); ok {
			group, groupOK := localGroupFromDeferredPipelineIterator(fused.inner)
			if groupOK {
				t.Logf("P10-2327 fused: terminal=%v close=%v pending=%v skip=%t child=%T stableChild=%v localGroupHandoff=%t; group: terminal=%v close=%v pending=%v completedChildClose=%v inner=%T closeAttemptedFromNext=%t done=%t closed=%t pendingDiagnostic=%v", fused.terminalErr, fused.closeErr, fused.pendingChildErr, fused.skipChildCloseOnce, fused.inner, tableIteratorStableTerminalError(fused.inner), hasLocalGroupNextCloseHandoff(fused.inner), group.terminalErr, group.closeErr, group.pendingChildErr, group.completedChildCloseErr, group.inner, group.closeAttemptedFromNext, group.done, group.closed, tableIteratorPendingCloseDiagnostic(fused.inner))
				if group.terminalErr == nil || !strings.Contains(group.terminalErr.Error(), "P10-2327 pipeline source read failure") || strings.Contains(group.terminalErr.Error(), "P10-2327 pipeline cleanup remains pending") {
					t.Fatalf("LocalGroup terminal must retain only the operation failure, got %v", group.terminalErr)
				}
			}
		}
	}
	if isOnlyTableIteratorCleanupHandoffError(nextErr) {
		t.Fatalf("mixed source-read and cleanup failure was classified as a cleanup-only handoff: %v", nextErr)
	}
	if nextErr == nil || !strings.Contains(nextErr.Error(), "P10-2327 pipeline source read failure") {
		t.Fatalf("Next error=%v, want source read failure (source Next=%d Close=%d)", nextErr, source.nextCalls, source.closeCalls)
	}
	if !strings.Contains(nextErr.Error(), "P10-2327 pipeline cleanup remains pending") {
		t.Fatalf("Next error=%v, want the independent cleanup failure preserved alongside the source read failure (source Next=%d Close=%d)", nextErr, source.nextCalls, source.closeCalls)
	}
	if got := strings.Count(nextErr.Error(), "P10-2327 pipeline source read failure"); got != 1 {
		t.Fatalf("Next error contains source read failure %d times, want exactly once: %v", got, nextErr)
	}
	if got := strings.Count(nextErr.Error(), "P10-2327 pipeline cleanup remains pending"); got != 1 {
		t.Fatalf("Next error contains cleanup failure %d times, want exactly once: %v", got, nextErr)
	}
	if outer, ok := iterator.(*validatingTableIterator); ok {
		if fused, ok := outer.inner.(*filterThenProjectDistinctTableIterator); ok {
			if group, ok := tableIteratorLocalGroupFromDeferredPipeline(fused.inner); ok {
				childValidator, childIsValidator := group.inner.(*validatingTableIterator)
				var childCloseAttempted, childCleanupPending bool
				var childCleanupStateErr error
				if childIsValidator {
					childCloseAttempted = hasTableIteratorCloseAttempted(childValidator)
					childCleanupPending, childCleanupStateErr = tableIteratorCleanupPendingSafely(childValidator)
				}
				t.Logf("P10-2327 handoff state: root skip=%t attempted=%t fused skip=%t closeFromNext=%t closed=%t inner=%T; group closeFromNext=%t attempted=%t descendantPublished=%t closed=%t done=%t inner=%T; childValidator=%t childClosed=%t childSkip=%t childAttempted=%t childPending=%t childStateErr=%v",
					outer.skipChildCloseOnce, outer.closeAttemptedFromNext,
					fused.skipChildCloseOnce, fused.closeCallFromNext, fused.closed, fused.inner,
					group.closeCallFromNext, group.closeAttemptedFromNext, group.descendantNextCloseHandoffPublished, group.closed, group.done, group.inner,
					childIsValidator, childIsValidator && childValidator.closed, childIsValidator && childValidator.skipChildCloseOnce,
					childCloseAttempted, childCleanupPending, childCleanupStateErr)
			}
		}
	}
	if source.nextCalls != 1 || source.closeCalls != 1 {
		t.Fatalf("source calls immediately after Next failure: Next=%d Close=%d, want 1/1; Next must make exactly one cleanup attempt (iterator=%T)", source.nextCalls, source.closeCalls, iterator)
	}
	if outer, ok := iterator.(*validatingTableIterator); ok {
		if outer.localGroupCloseHistoryMustReplay || outer.completedCloseOnlyReportedToClose {
			t.Fatalf("Next misclassified pending LocalGroup cleanup as completed Close history: replay=%t completedOnly=%t", outer.localGroupCloseHistoryMustReplay, outer.completedCloseOnlyReportedToClose)
		}
		// The public validator must retain the operation-only cause after
		// publishing the combined Next error. A later Close retry may detach
		// the child chain before it reconciles its own diagnostic channels.
		if !outer.terminalErrReportedToClose ||
			outer.terminalErr == nil ||
			!strings.Contains(outer.terminalErr.Error(), "P10-2327 pipeline source read failure") ||
			strings.Contains(outer.terminalErr.Error(), "P10-2327 pipeline cleanup remains pending") {
			t.Fatalf("validator did not retain the already-published operation-only terminal cause: reported=%t terminal=%v", outer.terminalErrReportedToClose, outer.terminalErr)
		}
		pendingDiagnostic := tableIteratorPendingCloseDiagnostic(outer)
		if errors.Is(pendingDiagnostic, outer.terminalErr) {
			t.Fatalf("pending Close diagnostic contains the already-published operation cause: %v", pendingDiagnostic)
		}
		if pendingDiagnostic == nil || !strings.Contains(pendingDiagnostic.Error(), "P10-2327 pipeline cleanup remains pending") {
			t.Fatalf("pending Close diagnostic lost the independent cleanup failure: %v", pendingDiagnostic)
		}
		completedDiagnostic := tableIteratorCompletedCloseDiagnostic(outer)
		if errors.Is(completedDiagnostic, outer.terminalErr) {
			t.Fatalf("completed Close history contains the operation-only terminal cause already returned by Next: %v", completedDiagnostic)
		}
	}

	// Preserve the full ownership chain before the first caller Close. The
	// post-Close state alone cannot show which one-shot handoff was missing.
	t.Logf("after Next failure, before first Close: source Next=%d Close=%d iterator=%T", source.nextCalls, source.closeCalls, iterator)
	if outer, ok := iterator.(*validatingTableIterator); ok {
		if !outer.closeAttemptedFromNext || !outer.skipChildCloseOnce {
			t.Fatalf("root validator lost deferred fused Next-owned Close handoff: closeAttemptedFromNext=%t skipChildCloseOnce=%t fusedPublished=%t", outer.closeAttemptedFromNext, outer.skipChildCloseOnce, outer.fusedCloseHandoffPublished)
		}
		switch fused := outer.inner.(type) {
		case *filterThenProjectDistinctTableIterator:
			if !fused.skipChildCloseOnce {
				t.Fatal("fused iterator did not retain descendant Next-owned Close handoff")
			}
			pending, stateErr := tableIteratorCleanupPendingSafely(fused.inner)
			t.Logf("before first Close fused: skip=%t pendingErr=%v terminalErr=%v closeErr=%v closeCallFromNext=%t outerSkip=%t outerPublished=%t inner=%T closeAttempted=%t localGroupHandoff=%t childPending=%t childStateErr=%v", fused.skipChildCloseOnce, fused.pendingChildErr, fused.terminalErr, fused.closeErr, fused.closeCallFromNext, outer.skipChildCloseOnce, outer.fusedCloseHandoffPublished, fused.inner, hasTableIteratorCloseAttempted(fused.inner), hasLocalGroupNextCloseHandoff(fused.inner), pending, stateErr)
		case *filterProjectDistinctTableIterator:
			if !fused.skipChildCloseOnce {
				t.Fatal("fused iterator did not retain descendant Next-owned Close handoff")
			}
			pending, stateErr := tableIteratorCleanupPendingSafely(fused.inner)
			t.Logf("before first Close fused: skip=%t pendingErr=%v inner=%T closeAttempted=%t localGroupHandoff=%t childPending=%t childStateErr=%v", fused.skipChildCloseOnce, fused.pendingChildErr, fused.inner, hasTableIteratorCloseAttempted(fused.inner), hasLocalGroupNextCloseHandoff(fused.inner), pending, stateErr)
		}
	}
	closeErr := iterator.Close()
	if outer, ok := iterator.(*validatingTableIterator); ok {
		if fused, ok := outer.inner.(*filterThenProjectDistinctTableIterator); ok {
			if group, ok := localGroupFromDeferredPipelineIterator(fused.inner); ok {
				for name, diagnostic := range map[string]error{
					"LocalGroup closeErr":               group.closeErr,
					"LocalGroup completedChildCloseErr": group.completedChildCloseErr,
					"LocalGroup pendingChildErr":        group.pendingChildErr,
					"LocalGroup pendingCloseHandoffErr": group.pendingCloseHandoffErr,
				} {
					if diagnostic != nil && strings.Contains(diagnostic.Error(), "P10-2327 pipeline source read failure") {
						t.Fatalf("%s contains the operation error already returned by Next: %v", name, diagnostic)
					}
				}
			}
		}
	}
	if closeErr == nil || !strings.Contains(closeErr.Error(), "P10-2327 pipeline cleanup remains pending") {
		t.Fatalf("first Close=%v, want pending cleanup failure (source Next=%d Close=%d iterator=%T)", closeErr, source.nextCalls, source.closeCalls, iterator)
	}
	if strings.Contains(closeErr.Error(), "P10-2327 pipeline source read failure") {
		t.Fatalf("first Close replayed the source read failure already returned by Next: Close=%v (source Next=%d Close=%d)", closeErr, source.nextCalls, source.closeCalls)
	}
	if got := strings.Count(closeErr.Error(), "P10-2327 pipeline cleanup remains pending"); got != 1 {
		t.Fatalf("first Close contains cleanup failure %d times, want exactly once: %v", got, closeErr)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls after first attempt=%d, want 1 (source Next=%d iterator=%T)", source.closeCalls, source.nextCalls, iterator)
	}
	if source.nextCalls != 1 {
		t.Fatalf("first Close replayed source reads: Next=%d Close=%d iterator=%T", source.nextCalls, source.closeCalls, iterator)
	}
	t.Logf("after first explicit Close: source Next=%d Close=%d err=%v iterator=%T", source.nextCalls, source.closeCalls, closeErr, iterator)
	if outer, ok := iterator.(*validatingTableIterator); ok {
		switch fused := outer.inner.(type) {
		case *filterThenProjectDistinctTableIterator:
			pending, stateErr := tableIteratorCleanupPendingSafely(fused.inner)
			t.Logf("after first Close fused: skip=%t pendingErr=%v inner=%T closeAttempted=%t localGroupHandoff=%t childPending=%t childStateErr=%v", fused.skipChildCloseOnce, fused.pendingChildErr, fused.inner, hasTableIteratorCloseAttempted(fused.inner), hasLocalGroupNextCloseHandoff(fused.inner), pending, stateErr)
		case *filterProjectDistinctTableIterator:
			pending, stateErr := tableIteratorCleanupPendingSafely(fused.inner)
			t.Logf("after first Close fused: skip=%t pendingErr=%v inner=%T closeAttempted=%t localGroupHandoff=%t childPending=%t childStateErr=%v", fused.skipChildCloseOnce, fused.pendingChildErr, fused.inner, hasTableIteratorCloseAttempted(fused.inner), hasLocalGroupNextCloseHandoff(fused.inner), pending, stateErr)
		}
	}
	t.Logf("before retry Close: source Next=%d Close=%d iterator=%T", source.nextCalls, source.closeCalls, iterator)
	var groupBeforeRetry *localGroupStreamingIterator
	var groupPendingBeforeRetry, childPendingBeforeRetry, childAttemptBeforeRetry, childCompletedBeforeRetry error
	if outer, ok := iterator.(*validatingTableIterator); ok {
		if fused, ok := outer.inner.(*filterThenProjectDistinctTableIterator); ok {
			groupBeforeRetry, _ = localGroupFromDeferredPipelineIterator(fused.inner)
			if groupBeforeRetry != nil {
				groupPendingBeforeRetry = groupBeforeRetry.pendingChildErr
				childPendingBeforeRetry = tableIteratorPendingCloseDiagnostic(groupBeforeRetry.inner)
				childAttemptBeforeRetry = tableIteratorPendingCloseAttemptDiagnostic(groupBeforeRetry.inner)
				childCompletedBeforeRetry = tableIteratorCompletedCloseDiagnostic(groupBeforeRetry.inner)
				t.Logf("P10-2327 retry snapshot types: sourceClose=%T %#v groupClose=%T %#v groupPending=%T %#v childPending=%T %#v childAttempt=%T %#v childCompleted=%T %#v",
					source.firstCloseErr, source.firstCloseErr,
					groupBeforeRetry.closeErr, groupBeforeRetry.closeErr,
					groupPendingBeforeRetry, groupPendingBeforeRetry,
					childPendingBeforeRetry, childPendingBeforeRetry,
					childAttemptBeforeRetry, childAttemptBeforeRetry,
					childCompletedBeforeRetry, childCompletedBeforeRetry)
				t.Logf("P10-2327 retry snapshot identity: sourceInGroupPending=%t sourceInChildPending=%t sourceInChildAttempt=%t sourceInChildCompleted=%t",
					errors.Is(groupPendingBeforeRetry, source.firstCloseErr),
					errors.Is(childPendingBeforeRetry, source.firstCloseErr),
					errors.Is(childAttemptBeforeRetry, source.firstCloseErr),
					errors.Is(childCompletedBeforeRetry, source.firstCloseErr))
			}
		}
	}
	if outer, ok := iterator.(*validatingTableIterator); ok {
		if fused, ok := outer.inner.(*filterThenProjectDistinctTableIterator); ok {
			if group, ok := localGroupFromDeferredPipelineIterator(fused.inner); ok {
				t.Logf("before retry ownership channels: root close=%v pending=%v priorAttempt=%v; fused close=%v pending=%v attempt=%v completed=%v; group close=%v completedChild=%v pending=%v pendingHandoff=%v attempt=%v completed=%v child=%T childAttempt=%v childCompleted=%v",
					outer.closeErr, outer.pendingChildErr, tableIteratorPendingCloseAttemptDiagnostic(outer),
					fused.closeErr, fused.pendingChildErr, tableIteratorPendingCloseAttemptDiagnostic(fused), tableIteratorCompletedCloseDiagnostic(fused),
					group.closeErr, group.completedChildCloseErr, group.pendingChildErr, group.pendingCloseHandoffErr,
					tableIteratorPendingCloseAttemptDiagnostic(group), tableIteratorCompletedCloseDiagnostic(group),
					group.inner, tableIteratorPendingCloseAttemptDiagnostic(group.inner), tableIteratorCompletedCloseDiagnostic(group.inner))
			}
		}
	}
	retryErr := iterator.Close()
	t.Logf("after retry Close: source Next=%d Close=%d err=%v iterator=%T", source.nextCalls, source.closeCalls, retryErr, iterator)
	if groupBeforeRetry != nil {
		t.Logf("P10-2327 retry result types: groupClose=%T %#v groupPending=%T %#v groupCompleted=%T %#v sourceInGroupClose=%t sourceInGroupPending=%t",
			groupBeforeRetry.closeErr, groupBeforeRetry.closeErr,
			groupBeforeRetry.pendingChildErr, groupBeforeRetry.pendingChildErr,
			groupBeforeRetry.completedChildCloseErr, groupBeforeRetry.completedChildCloseErr,
			errors.Is(groupBeforeRetry.closeErr, source.firstCloseErr),
			errors.Is(groupBeforeRetry.pendingChildErr, source.firstCloseErr))
	}
	if nested := nestedValidatorAtSource; nested != nil {
		t.Logf("P10-2327 retry detached nested validator: closed=%t terminal=%v terminalReported=%t close=%v pending=%v completed=%v completedHandoff=%v closedResult=%v fromClose=%t skip=%t attemptedFromNext=%t inner=%T pendingAttempt=%v completedDiagnostic=%v",
			nested.closed, nested.terminalErr, nested.terminalErrReportedToClose,
			nested.closeErr, nested.pendingChildErr, tableIteratorCompletedCloseDiagnostic(nested),
			nested.completedCloseHandoffErr, nested.closedResultErr,
			nested.closedResultFromClose, nested.skipChildCloseOnce,
			nested.closeAttemptedFromNext, nested.inner,
			tableIteratorPendingCloseAttemptDiagnostic(nested),
			tableIteratorCompletedCloseDiagnostic(nested))
	}
	if outer, ok := iterator.(*validatingTableIterator); ok {
		t.Logf("P10-2327 retry root: closed=%t terminal=%v close=%v pending=%v skip=%t attemptedFromNext=%t fusedPublished=%t child=%T",
			outer.closed, outer.terminalErr, outer.closeErr, outer.pendingChildErr,
			outer.skipChildCloseOnce, outer.closeAttemptedFromNext,
			outer.fusedCloseHandoffPublished, outer.inner)
		if group := outer.semanticLocalGroupAtTerminal; group != nil {
			pending, stateErr := tableIteratorCleanupPendingSafely(group)
			t.Logf("P10-2327 retained semantic LocalGroup after retry: ptr=%p closed=%t done=%t terminal=%v close=%v completedChild=%v completedEquality=%v pending=%v pendingHandoff=%v inner=%T childAttempt=%v childCompleted=%v cleanupPending=%t cleanupStateErr=%v",
				group, group.closed, group.done, group.terminalErr, group.closeErr,
				group.completedChildCloseErr, group.completedEqualityCloseErr,
				group.pendingChildErr, group.pendingCloseHandoffErr, group.inner,
				tableIteratorPendingCloseAttemptDiagnostic(group.inner),
				tableIteratorCompletedCloseDiagnostic(group.inner), pending, stateErr)
			if nested, ok := group.inner.(*validatingTableIterator); ok {
				t.Logf("P10-2327 retained semantic LocalGroup nested validator after retry: closed=%t terminal=%v close=%v pending=%v completedHandoff=%v closedResult=%v fromClose=%t inner=%T",
					nested.closed, nested.terminalErr, nested.closeErr, nested.pendingChildErr,
					nested.completedCloseHandoffErr, nested.closedResultErr,
					nested.closedResultFromClose, nested.inner)
			}
		}
		if fused, ok := outer.inner.(*filterThenProjectDistinctTableIterator); ok {
			pending, stateErr := tableIteratorCleanupPendingSafely(fused.inner)
			t.Logf("P10-2327 retry fused: closed=%t close=%v pending=%v skip=%t child=%T closeAttempted=%t localGroupHandoff=%t childPending=%t childStateErr=%v",
				fused.closed, fused.closeErr, fused.pendingChildErr, fused.skipChildCloseOnce,
				fused.inner, hasTableIteratorCloseAttempted(fused.inner),
				hasLocalGroupNextCloseHandoff(fused.inner), pending, stateErr)
			if group, ok := localGroupFromDeferredPipelineIterator(fused.inner); ok {
				t.Logf("P10-2327 retry group: closed=%t close=%v pending=%v completedChildClose=%v closeAttemptedFromNext=%t descendantHandoff=%t inner=%T",
					group.closed, group.closeErr, group.pendingChildErr,
					group.completedChildCloseErr, group.closeAttemptedFromNext,
					group.descendantNextCloseHandoffPublished, group.inner)
			}
		}
	}
	if retryErr != nil {
		t.Fatalf("Close retry=%v, want successful cleanup (source Next=%d Close=%d iterator=%T)", retryErr, source.nextCalls, source.closeCalls, iterator)
	}
	if source.closeCalls != 2 || source.nextCalls != 1 {
		t.Fatalf("source calls after recovery: Next=%d Close=%d, want 1/2 (iterator=%T)", source.nextCalls, source.closeCalls, iterator)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("terminal Close=%v, want idempotent success (iterator=%T)", err, iterator)
	}
	if source.closeCalls != 2 || source.nextCalls != 1 {
		t.Fatalf("terminal Close replayed source work: Next=%d Close=%d (iterator=%T)", source.nextCalls, source.closeCalls, iterator)
	}
}

func TestValidatingIteratorPendingCloseAttemptRetainsRetryableCloseError(t *testing.T) {
	retryFailure := errors.New("validator child Close remains retryable")
	completedFailure := errors.New("validator child completed Close history")
	child := &localGroupStreamingIterator{closeErr: completedFailure}
	iterator := &validatingTableIterator{
		inner:    child,
		closeErr: errors.Join(retryFailure, completedFailure),
	}

	pending := tableIteratorPendingCloseAttemptDiagnostic(iterator)
	if !errors.Is(pending, retryFailure) {
		t.Fatalf("pending Close attempt=%v, want retryable Close failure", pending)
	}
	if errors.Is(pending, completedFailure) {
		t.Fatalf("pending Close attempt=%v, unexpectedly includes completed child history", pending)
	}
	completed := tableIteratorCompletedCloseDiagnostic(iterator)
	if !errors.Is(completed, completedFailure) {
		t.Fatalf("completed Close diagnostic=%v, want independent completed child history", completed)
	}
	if errors.Is(completed, retryFailure) {
		t.Fatalf("completed Close diagnostic=%v, unexpectedly includes retryable Close attempt", completed)
	}
}

type p103800NilClosePendingSource struct {
	closeCalls int
	pending    bool
}

func (it *p103800NilClosePendingSource) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *p103800NilClosePendingSource) Close() error {
	it.closeCalls++
	if it.closeCalls >= 2 {
		it.pending = false
	}
	return nil
}

func (it *p103800NilClosePendingSource) tableIteratorCleanupPending() bool {
	return it.pending
}

func TestLocalGroupCloseRetainsChildWhenNilCloseStillPending(t *testing.T) {
	source := &p103800NilClosePendingSource{pending: true}
	iterator := &localGroupStreamingIterator{inner: source}

	if err := iterator.Close(); err == nil || !errors.Is(err, ErrTableRetainedResourceCleanup) {
		t.Fatalf("first Close=%v, want retained-cleanup diagnostic", err)
	}
	if source.closeCalls != 1 || iterator.inner == nil {
		t.Fatalf("first Close detached pending child: calls=%d inner=%T", source.closeCalls, iterator.inner)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("retry Close=%v, want successful cleanup", err)
	}
	if source.closeCalls != 2 || iterator.inner != nil {
		t.Fatalf("retry did not settle child: calls=%d inner=%T", source.closeCalls, iterator.inner)
	}
}


func TestClearTableIteratorCloseAttemptedFromNextRetiresLocalGroupDescendantHandoff(t *testing.T) {
	child := &validatingTableIterator{
		closeAttemptedFromNext: true,
		skipChildCloseOnce:     true,
	}
	group := &localGroupStreamingIterator{
		inner:                              child,
		closeAttemptedFromNext:             true,
		descendantNextCloseHandoffPublished: true,
	}

	clearTableIteratorCloseAttemptedFromNext(group)

	if group.closeAttemptedFromNext || group.descendantNextCloseHandoffPublished {
		t.Fatalf("LocalGroup handoff survived new explicit retry boundary: closeAttempted=%t descendantPublished=%t",
			group.closeAttemptedFromNext, group.descendantNextCloseHandoffPublished)
	}
	if child.closeAttemptedFromNext || child.skipChildCloseOnce {
		t.Fatalf("nested validator handoff survived new explicit retry boundary: closeAttempted=%t skip=%t",
			child.closeAttemptedFromNext, child.skipChildCloseOnce)
	}
}


func TestConsumeLocalGroupNextCloseHandoffRetiresPublicationButPreservesDescendant(t *testing.T) {
	child := &validatingTableIterator{
		closeAttemptedFromNext: true,
		skipChildCloseOnce:     true,
	}
	group := &localGroupStreamingIterator{
		inner:                              child,
		descendantNextCloseHandoffPublished: true,
	}

	if !consumeLocalGroupNextCloseHandoff(group) {
		t.Fatal("consumeLocalGroupNextCloseHandoff returned false for a published descendant handoff")
	}
	if group.closeAttemptedFromNext || group.descendantNextCloseHandoffPublished {
		t.Fatalf("LocalGroup publication survived consumption: closeAttempted=%t descendantPublished=%t",
			group.closeAttemptedFromNext, group.descendantNextCloseHandoffPublished)
	}
	if !child.closeAttemptedFromNext || !child.skipChildCloseOnce {
		t.Fatalf("consumption erased descendant retry provenance: closeAttempted=%t skip=%t",
			child.closeAttemptedFromNext, child.skipChildCloseOnce)
	}
	if consumeLocalGroupNextCloseHandoff(group) {
		t.Fatal("consuming an already-retired LocalGroup handoff reported success")
	}
}
