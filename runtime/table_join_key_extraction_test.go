package runtime

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestTableRowKeyMatchesValueSliceEncoding(t *testing.T) {
	fields := []RecordField{
		{Name: "nil", Value: NullValue()},
		{Name: "enabled", Value: LogicalValue(true)},
		{Name: "count", Value: NumberFromInt64(42)},
		{Name: "label", Value: TextValue("apac:west")},
	}
	row, err := RecordValue(fields...)
	if err != nil { t.Fatal(err) }
	values := make([]Value, len(fields))
	keys := make([]string, len(fields))
	for i, field := range fields {
		values[i] = field.Value
		keys[i] = field.Name
	}
	want, wantOK, err := tableValuesKey(values)
	if err != nil || !wantOK { t.Fatalf("tableValuesKey = (%q, %t, %v)", want, wantOK, err) }
	got, gotOK, err := tableRowKey(row, keys, NewEvaluationContext())
	if err != nil || !gotOK { t.Fatalf("tableRowKey = (%q, %t, %v)", got, gotOK, err) }
	if got != want { t.Fatalf("row key %q != value-slice key %q", got, want) }
}

func TestTableRowKeyCompositeValueFallsBackWithoutPartialKey(t *testing.T) {
	row, err := RecordValue(
		RecordField{Name: "scalar", Value: NumberFromInt64(1)},
		RecordField{Name: "composite", Value: ListValue(NumberFromInt64(2))},
	)
	if err != nil { t.Fatal(err) }
	if key, ok, err := tableRowKey(row, []string{"scalar", "composite"}, NewEvaluationContext()); err != nil || ok || key != "" {
		t.Fatalf("tableRowKey composite = (%q, %t, %v), want empty non-hashable result", key, ok, err)
	}
}

func TestTableRowKeyReportsMissingColumn(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(1)})
	if err != nil { t.Fatal(err) }
	if _, ok, err := tableRowKey(row, []string{"missing"}, NewEvaluationContext()); err == nil || ok {
		t.Fatalf("tableRowKey missing column = (ok=%t, err=%v), want error", ok, err)
	}
}



func TestStreamJoinFallbackProbeKeyCacheReleasesReservation(t *testing.T) {
	iterator := &streamJoinIterator{}
	reservation := newRetainedByteReservation(NewEvaluationContext())
	if err := reservation.Reserve(48); err != nil { t.Fatal(err) }
	iterator.fallbackLeftKeyValues = []Value{NumberFromInt64(1), ListValue(NumberFromInt64(2))}
	iterator.fallbackLeftKeyValuesReservation = reservation
	iterator.clearFallbackLeftKeyValues()
	if iterator.fallbackLeftKeyValues != nil { t.Fatal("fallback probe key values were retained after clear") }
	if iterator.fallbackLeftKeyValuesReservation != nil { t.Fatal("fallback key reservation token was retained after clear") }
	if got := reservation.Bytes(); got != 0 { t.Fatalf("reservation bytes=%d, want 0", got) }
}


func TestLazyRecordIndexedFreshFieldReplayAfterOrdinaryForce(t *testing.T) {
	calls := 0
	record := lazyRecordValue([]LazyRecordField{{
		Name: "key",
		Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			calls++
			return NumberFromInt64(int64(calls)), nil
		}),
	}})
	if _, found, err := record.FieldWithContext("key", NewEvaluationContext()); err != nil || !found {
		t.Fatalf("ordinary field force = (found=%t, err=%v)", found, err)
	}
	value, found, err := record.fieldWithFreshThunkContext("key", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("indexed fresh field force = (found=%t, err=%v)", found, err)
	}
	if got, ok := value.Number(); !ok || got.RatString() != "2" {
		t.Fatalf("fresh field value = (%v, %t), want 2", got, ok)
	}
	if calls != 2 {
		t.Fatalf("field evaluator calls = %d, want 2", calls)
	}
}

func TestStreamJoinCompositeKeyCachePreservesShortCircuitEvaluation(t *testing.T) {
	leftLaterCalls := 0
	rightLaterCalls := 0
	left := Value{kind: KindRecord,
		lazyFields: []LazyRecordField{
			{Name: "first", Thunk: NewThunk(func(*EvaluationContext) (Value, error) { return ListValue(NumberFromInt64(1)), nil })},
			{Name: "later", Thunk: NewThunk(func(*EvaluationContext) (Value, error) { leftLaterCalls++; return NumberFromInt64(10), nil })},
		},
		lazyRecordIndex: map[string]int{"first": 0, "later": 1},
	}
	right := Value{kind: KindRecord,
		lazyFields: []LazyRecordField{
			{Name: "key1", Thunk: NewThunk(func(*EvaluationContext) (Value, error) { return ListValue(NumberFromInt64(2)), nil })},
			{Name: "key2", Thunk: NewThunk(func(*EvaluationContext) (Value, error) { rightLaterCalls++; return NumberFromInt64(10), nil })},
		},
		lazyRecordIndex: map[string]int{"key1": 0, "key2": 1},
	}
	iterator := &streamJoinIterator{
		currentLeft: left, leftKeys: []string{"first", "later"},
		rightKeys: []string{"key1", "key2"}, leftKeyPending: true,
		fallbackRows: []int{0}, buckets: map[string][]int{},
	}
	ctx := NewEvaluationContext()
	if err := iterator.prepareLeftKey(ctx); err != nil { t.Fatal(err) }
	if leftLaterCalls != 0 { t.Fatalf("later left key forced during preparation: %d", leftLaterCalls) }
	if len(iterator.fallbackLeftKeyValues) != 2 || !iterator.fallbackLeftKeyValueReady[0] || iterator.fallbackLeftKeyValueReady[1] {
		t.Fatal("preparation did not retain only the key field already forced by hash probing")
	}
	equal, err := iterator.compareFallbackCandidate(right, ctx)
	if err != nil { t.Fatal(err) }
	if equal { t.Fatal("different first composite key unexpectedly matched") }
	if leftLaterCalls != 0 || rightLaterCalls != 0 {
		t.Fatalf("later keys evaluated after first-key mismatch: left=%d right=%d", leftLaterCalls, rightLaterCalls)
	}
	iterator.clearFallbackLeftKeyValues()
}


func TestStreamJoinDeferredCompositeKeyReplaysAcrossCandidates(t *testing.T) {
	leftFieldCalls := 0
	left := lazyRecordValue([]LazyRecordField{
		{Name: "key", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			leftFieldCalls++
			return Value{kind: KindList, lazyList: []*Thunk{
				NewThunk(func(*EvaluationContext) (Value, error) {
					return NumberFromInt64(1), nil
				}),
			}}, nil
		})},
	})
	candidateOne := mustRecord(t, RecordField{
		Name: "other", Value: ListValue(NumberFromInt64(2)),
	})
	candidateTwo := mustRecord(t, RecordField{
		Name: "other", Value: ListValue(NumberFromInt64(1)),
	})
	ctx := NewEvaluationContext()
	iterator := &streamJoinIterator{
		currentLeft: left,
		leftKeys: []string{"key"},
		rightKeys: []string{"other"},
		fallbackRows: []int{0, 1},
	}
	cacheBytes, err := tableJoinProbeKeyCacheBytes(1)
	if err != nil { t.Fatal(err) }
	reservation := newRetainedByteReservation(ctx)
	if err := reservation.Reserve(cacheBytes); err != nil { t.Fatal(err) }
	iterator.fallbackLeftKeyValues = make([]Value, 1)
	iterator.fallbackLeftKeyValueReady = make([]bool, 1)
	iterator.fallbackLeftKeyValuesReservation = reservation

	equal, err := iterator.compareFallbackCandidate(candidateOne, ctx)
	if err != nil { t.Fatal(err) }
	if equal { t.Fatal("deferred key unexpectedly matched first candidate") }
	if iterator.fallbackLeftKeyValueReady[0] {
		t.Fatal("deferred key was retained after candidate comparison completed")
	}

	iterator.candidateIndex = 1
	iterator.resetPendingEquality()
	equal, err = iterator.compareFallbackCandidate(candidateTwo, ctx)
	if err != nil { t.Fatal(err) }
	if !equal { t.Fatal("deferred key did not match second candidate") }
	if leftFieldCalls != 2 {
		t.Fatalf("deferred probe field evaluated %d times, want once per candidate (2)", leftFieldCalls)
	}
	if iterator.fallbackLeftKeyValueReady[0] {
		t.Fatal("deferred key remained cached after second candidate")
	}
	if err := iterator.clearFallbackLeftKeyValues(); err != nil { t.Fatal(err) }
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after cache release = %d, want 0", got)
	}
}

func TestStreamJoinDeferredProbeReplaySurvivesPreviouslyForcedFieldThunk(t *testing.T) {
	fieldCalls := 0
	left := lazyRecordValue([]LazyRecordField{{
		Name: "key",
		Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			fieldCalls++
			return lazyListValue([]*Thunk{NewThunk(func(*EvaluationContext) (Value, error) {
				return NumberFromInt64(1), nil
			})}), nil
		}),
	}})
	// Hash/key preparation elsewhere may already have forced the source thunk.
	// Candidate-local replay must still be able to invoke its original producer.
	if _, found, err := left.FieldWithContext("key", NewEvaluationContext()); err != nil || !found {
		t.Fatalf("prime lazy probe field = (found=%t, err=%v)", found, err)
	}
	completed, completedOK := left.completedLazyFieldValue("key")
	if !completedOK || !joinProbeKeyRequiresCandidateReplay(completed) {
		t.Fatal("previously forced deferred probe field was not classified for candidate replay")
	}
	candidateOne := mustRecord(t, RecordField{
		Name: "other", Value: ListValue(NumberFromInt64(2)),
	})
	candidateTwo := mustRecord(t, RecordField{
		Name: "other", Value: ListValue(NumberFromInt64(1)),
	})
	iterator := &streamJoinIterator{
		currentLeft: left,
		leftKeys: []string{"key"},
		rightKeys: []string{"other"},
		fallbackRows: []int{0, 1},
		fallbackLeftKeyValues: make([]Value, 1),
		fallbackLeftKeyValueReady: make([]bool, 1),
	}
	if equal, err := iterator.compareFallbackCandidate(candidateOne, NewEvaluationContext()); err != nil || equal {
		t.Fatalf("first candidate = (%t, %v), want non-match", equal, err)
	}
	if !iterator.fallbackLeftKeyReplayFields[0] {
		t.Fatal("first candidate did not preserve deferred probe replay for the next candidate")
	}
	iterator.candidateIndex = 1
	iterator.resetPendingEquality()
	if equal, err := iterator.compareFallbackCandidate(candidateTwo, NewEvaluationContext()); err != nil || !equal {
		t.Fatalf("second candidate = (%t, %v), want match", equal, err)
	}
	if fieldCalls != 3 {
		t.Fatalf("probe field evaluator calls = %d, want initial force plus two candidate replays (3)", fieldCalls)
	}
}

func TestStreamJoinCompositeKeyCacheReusesValuesAcrossCandidates(t *testing.T) {
	leftFirstCalls := 0
	left := lazyRecordValue([]LazyRecordField{
		{Name: "first", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			leftFirstCalls++
			return ListValue(NumberFromInt64(1)), nil
		})},
		{Name: "second", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(10), nil
		})},
	})
	candidateOne, err := RecordValue(
		RecordField{Name: "key1", Value: ListValue(NumberFromInt64(1))},
		RecordField{Name: "key2", Value: NumberFromInt64(11)},
	)
	if err != nil { t.Fatal(err) }
	candidateTwo, err := RecordValue(
		RecordField{Name: "key1", Value: ListValue(NumberFromInt64(1))},
		RecordField{Name: "key2", Value: NumberFromInt64(10)},
	)
	if err != nil { t.Fatal(err) }

	ctx := NewEvaluationContextWithLimits(nil, 100, 4096)
	iterator := &streamJoinIterator{
		currentLeft: left,
		leftKeys: []string{"first", "second"},
		rightKeys: []string{"key1", "key2"},
		leftKeyPending: true,
		fallbackRows: []int{0, 1},
		buckets: map[string][]int{},
	}
	if err := iterator.prepareLeftKey(ctx); err != nil { t.Fatal(err) }
	if joinProbeKeyRequiresCandidateReplay(ListValue(NumberFromInt64(1))) {
		t.Fatal("materialized scalar list was classified as candidate-local deferred")
	}
	wantCacheBytes, err := tableJoinProbeKeyCacheBytes(2)
	if err != nil { t.Fatal(err) }
	if got := ctx.BytesConsumed(); got != wantCacheBytes {
		t.Fatalf("cache reservation = %d bytes, want %d", got, wantCacheBytes)
	}

	equal, err := iterator.compareFallbackCandidate(candidateOne, ctx)
	if err != nil { t.Fatal(err) }
	if equal { t.Fatal("candidate with mismatching second key unexpectedly matched") }
	if !iterator.fallbackLeftKeyValueReady[0] {
		t.Fatal("materialized first key was not retained after the first candidate")
	}
	if iterator.fallbackLeftKeyReplayFields[0] {
		t.Fatal("materialized first key was incorrectly marked for candidate replay")
	}
	if !iterator.fallbackLeftKeyValueReady[0] || !iterator.fallbackLeftKeyValueReady[1] {
		t.Fatal("expected both reached key values to be cached after second-key mismatch")
	}

	iterator.candidateIndex = 1
	iterator.resetPendingEquality()
	equal, err = iterator.compareFallbackCandidate(candidateTwo, ctx)
	if err != nil { t.Fatal(err) }
	if !equal { t.Fatal("second candidate should match") }
	if leftFirstCalls != 1 {
		t.Fatalf("left first key evaluated %d times across candidates, want once", leftFirstCalls)
	}
	if !iterator.fallbackLeftKeyValueReady[0] || !iterator.fallbackLeftKeyValueReady[1] {
		t.Fatal("expected both key values to be cached after matching candidate")
	}

	iterator.clearFallbackLeftKeyValues()
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after cache release = %d, want 0", got)
	}
}


func TestTableJoinProbeKeyCacheBytesRejectsInvalidLengths(t *testing.T) {
	if _, err := tableJoinProbeKeyCacheBytes(-1); err == nil {
		t.Fatal("negative key count unexpectedly accepted")
	}
	if _, err := tableJoinProbeKeyCacheBytes(int(^uint(0) >> 1)); err == nil {
		t.Fatal("overflowing key count unexpectedly accepted")
	}
}


func TestStreamJoinCompositeKeyCacheReservationFailureCanRetry(t *testing.T) {
	laterCalls := 0
	left := lazyRecordValue([]LazyRecordField{
		{Name: "first", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return ListValue(NumberFromInt64(1)), nil
		})},
		{Name: "second", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			laterCalls++
			return NumberFromInt64(2), nil
		})},
	})
	iterator := &streamJoinIterator{
		currentLeft: left,
		leftKeys: []string{"first", "second"},
		rightKeys: []string{"key1", "key2"},
		leftKeyPending: true,
		fallbackRows: []int{0},
		buckets: map[string][]int{},
	}
	required, err := tableJoinProbeKeyCacheBytes(len(iterator.leftKeys))
	if err != nil {
		t.Fatal(err)
	}
	if required <= 0 {
		t.Fatalf("required cache reservation = %d, want positive", required)
	}

	limited := NewEvaluationContextWithLimits(nil, 100, required-1)
	if err := iterator.prepareLeftKey(limited); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("prepare with one-byte-short budget = %v, want byte-limit error", err)
	}
	if !iterator.leftKeyPending {
		t.Fatal("failed preparation consumed the pending probe key")
	}
	if iterator.fallbackLeftKeyValues != nil || iterator.fallbackLeftKeyValueReady != nil {
		t.Fatal("failed preparation published a partial composite-key cache")
	}
	if iterator.fallbackLeftKeyValuesReservation != nil {
		t.Fatal("failed preparation retained a reservation token")
	}
	if got := limited.BytesConsumed(); got != 0 {
		t.Fatalf("failed preparation retained %d bytes, want 0", got)
	}
	if laterCalls != 0 {
		t.Fatalf("budget-rejected preparation evaluated %d later lazy keys, want 0", laterCalls)
	}

	retry := NewEvaluationContextWithLimits(nil, 100, required)
	if err := iterator.prepareLeftKey(retry); err != nil {
		t.Fatalf("retry with exact budget: %v", err)
	}
	if iterator.leftKeyPending {
		t.Fatal("successful retry left probe key pending")
	}
	if len(iterator.fallbackLeftKeyValues) != len(iterator.leftKeys) ||
		len(iterator.fallbackLeftKeyValueReady) != len(iterator.leftKeys) {
		t.Fatal("successful retry did not publish complete cache slots")
	}
	if got := retry.BytesConsumed(); got != required {
		t.Fatalf("retry reservation = %d bytes, want %d", got, required)
	}
	if laterCalls != 0 {
		t.Fatalf("cache allocation forced %d later lazy keys, want 0", laterCalls)
	}

	iterator.clearFallbackLeftKeyValues()
	if got := retry.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after retry cache release = %d, want 0", got)
	}
}


func TestStreamJoinPartialCompositeKeyCacheResumesAfterTransientFieldFailure(t *testing.T) {
	firstCalls, secondCalls := 0, 0
	left := lazyRecordValue([]LazyRecordField{
		{Name: "first", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			firstCalls++
			return ListValue(NumberFromInt64(1)), nil
		})},
		{Name: "second", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			secondCalls++
			if secondCalls == 1 {
				return Value{}, ErrEvaluationByteLimit
			}
			return NumberFromInt64(2), nil
		})},
	})
	right := mustRecord(t,
		RecordField{Name: "key1", Value: ListValue(NumberFromInt64(1))},
		RecordField{Name: "key2", Value: NumberFromInt64(2)},
	)
	iterator := &streamJoinIterator{currentLeft: left, leftKeys: []string{"first", "second"}, rightKeys: []string{"key1", "key2"}}
	bytes, err := tableJoinProbeKeyCacheBytes(len(iterator.leftKeys))
	if err != nil {
		t.Fatal(err)
	}
	owner := NewEvaluationContext()
	reservation := newRetainedByteReservation(owner)
	if err := reservation.Reserve(bytes); err != nil {
		t.Fatal(err)
	}
	iterator.fallbackLeftKeyValues = make([]Value, len(iterator.leftKeys))
	iterator.fallbackLeftKeyValueReady = make([]bool, len(iterator.leftKeys))
	iterator.fallbackLeftKeyValuesReservation = reservation

	firstRetryContext := NewEvaluationContext()
	if _, err := iterator.compareFallbackCandidate(right, firstRetryContext); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first comparison error = %v, want transient byte-limit error", err)
	}
	if !iterator.fallbackLeftKeyValueReady[0] || iterator.fallbackLeftKeyValueReady[1] {
		t.Fatalf("cache readiness after partial comparison = %v, want [true false]", iterator.fallbackLeftKeyValueReady)
	}
	if firstCalls != 1 || secondCalls != 1 {
		t.Fatalf("lazy evaluations = (%d, %d), want (1, 1)", firstCalls, secondCalls)
	}
	if got := owner.BytesConsumed(); got != 0 {
		t.Fatalf("original owner retained %d bytes after transfer, want 0", got)
	}
	if got := firstRetryContext.BytesConsumed(); got != bytes {
		t.Fatalf("transient retry context reservation = %d, want %d", got, bytes)
	}

	secondRetryContext := NewEvaluationContext()
	equal, err := iterator.compareFallbackCandidate(right, secondRetryContext)
	if err != nil || !equal {
		t.Fatalf("retry comparison = (equal=%v, err=%v), want match", equal, err)
	}
	if got := firstRetryContext.BytesConsumed(); got != 0 {
		t.Fatalf("previous retry context retained %d bytes after transfer, want 0", got)
	}
	if got := secondRetryContext.BytesConsumed(); got != bytes {
		t.Fatalf("successful retry context reservation = %d, want %d", got, bytes)
	}
	if firstCalls != 1 {
		t.Fatalf("completed first key evaluated %d times, want once", firstCalls)
	}
	if secondCalls != 2 {
		t.Fatalf("interrupted second key evaluated %d times, want twice", secondCalls)
	}
	if !iterator.fallbackLeftKeyValueReady[0] || !iterator.fallbackLeftKeyValueReady[1] {
		t.Fatalf("cache readiness after retry = %v, want [true true]", iterator.fallbackLeftKeyValueReady)
	}
	iterator.clearFallbackLeftKeyValues()
	if got := secondRetryContext.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after cache cleanup = %d, want 0", got)
	}
	if iterator.fallbackLeftKeyValues != nil || iterator.fallbackLeftKeyValueReady != nil || iterator.fallbackLeftKeyValuesReservation != nil {
		t.Fatal("cache cleanup retained slots or reservation token")
	}
}

func TestStreamJoinCompositeKeyCacheDoesNotTransferToCanceledContext(t *testing.T) {
	left := mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(7)})
	right := mustRecord(t, RecordField{Name: "other", Value: NumberFromInt64(7)})
	iterator := &streamJoinIterator{
		currentLeft: left,
		leftKeys:    []string{"key"},
		rightKeys:   []string{"other"},
	}
	cacheBytes, err := tableJoinProbeKeyCacheBytes(len(iterator.leftKeys))
	if err != nil {
		t.Fatal(err)
	}
	owner := NewEvaluationContext()
	reservation := newRetainedByteReservation(owner)
	if err := reservation.Reserve(cacheBytes); err != nil {
		t.Fatal(err)
	}
	iterator.fallbackLeftKeyValues = make([]Value, len(iterator.leftKeys))
	iterator.fallbackLeftKeyValueReady = make([]bool, len(iterator.leftKeys))
	iterator.fallbackLeftKeyValuesReservation = reservation

	host, cancel := context.WithCancel(context.Background())
	cancel()
	canceled := NewEvaluationContextWithContext(host)
	if _, err := iterator.compareFallbackCandidate(right, canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("comparison with canceled context error = %v, want context.Canceled", err)
	}
	if reservation.Context() != owner || reservation.Bytes() != cacheBytes {
		t.Fatal("canceled comparison transferred or changed the retained cache reservation")
	}
	if got := owner.BytesConsumed(); got != cacheBytes {
		t.Fatalf("original owner bytes = %d, want %d", got, cacheBytes)
	}
	if got := canceled.BytesConsumed(); got != 0 {
		t.Fatalf("canceled context consumed %d bytes, want 0", got)
	}
	if iterator.pendingEqualityActive || iterator.fallbackLeftKeyValueReady[0] {
		t.Fatal("canceled comparison advanced equality or cache state")
	}

	retry := NewEvaluationContext()
	equal, err := iterator.compareFallbackCandidate(right, retry)
	if err != nil || !equal {
		t.Fatalf("healthy retry = (equal=%t, err=%v), want match", equal, err)
	}
	if reservation.Context() != retry || owner.BytesConsumed() != 0 {
		t.Fatal("healthy retry did not transfer cache ownership from the original context")
	}
	if err := iterator.clearFallbackLeftKeyValues(); err != nil {
		t.Fatalf("clear cache: %v", err)
	}
	if got := retry.BytesConsumed(); got != 0 {
		t.Fatalf("retry context bytes after cache cleanup = %d, want 0", got)
	}
}

func TestWriteTableValueKeyPreservesByteLengthEncoding(t *testing.T) {
	rational, err := NumberFromString("1/3")
	if err != nil { t.Fatal(err) }
	negativeRational, err := NumberFromString("-7/5")
	if err != nil { t.Fatal(err) }
	values := []Value{
		NullValue(),
		LogicalValue(false),
		LogicalValue(true),
		NumberFromInt64(-12345),
		rational,
		negativeRational,
		TextValue(""),
		TextValue("a:b"),
		TextValue("新加坡🙂"),
	}
	var builder strings.Builder
	for _, value := range values {
		ok, err := writeTableValueKey(&builder, value)
		if err != nil { t.Fatal(err) }
		if !ok { t.Fatalf("value kind %v unexpectedly rejected", value.Kind()) }
	}
	want := "n0:b1:0b1:1d6:-12345d3:1/3d4:-7/5t0:t3:a:bt13:新加坡🙂"
	if got := builder.String(); got != want {
		t.Fatalf("encoded key = %q, want %q", got, want)
	}
}

func BenchmarkWriteTableValueKeyComposite(b *testing.B) {
	values := []Value{
		NullValue(),
		LogicalValue(true),
		NumberFromInt64(123456789),
		func() Value { value, err := NumberFromString("123456789/1000000007"); if err != nil { b.Fatal(err) }; return value }(),
		TextValue("composite-key-value"),
	}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		var builder strings.Builder
		for _, value := range values {
			if _, err := writeTableValueKey(&builder, value); err != nil { b.Fatal(err) }
		}
		_ = builder.String()
	}
}


type joinReplayCloseRetryIterator struct {
	row                   Value
	delivered             bool
	closeCalls            int
	failFirstClose        *bool
	cleanupPending        bool
}

func (it *joinReplayCloseRetryIterator) Next(*EvaluationContext) (Value, bool, error) {
	if it.delivered {
		return Value{}, false, nil
	}
	it.delivered = true
	return it.row, true, nil
}

func (it *joinReplayCloseRetryIterator) Close() error {
	it.closeCalls++
	if it.failFirstClose != nil && *it.failFirstClose {
		*it.failFirstClose = false
		it.cleanupPending = true
		return errors.New("nested equality cursor close pending")
	}
	it.cleanupPending = false
	return nil
}

func (it *joinReplayCloseRetryIterator) tableIteratorCleanupPending() bool {
	return it.cleanupPending
}

// A nested equality cursor may fail Close after comparison has completed.
// Candidate-local probe-key replay semantics must survive that cleanup retry.
func TestStreamJoinDeferredProbeReplaySurvivesEqualityCloseRetry(t *testing.T) {
	leftRow := mustRecord(t, RecordField{Name: "value", Value: NumberFromInt64(1)})
	rightRow := mustRecord(t, RecordField{Name: "value", Value: NumberFromInt64(1)})
	var leftCursors []*joinReplayCloseRetryIterator
	failFirstNestedClose := true
	leftTable, err := NewLazyTable([]TableColumn{{Name: "value"}}, func() (TableRowIterator, error) {
		cursor := &joinReplayCloseRetryIterator{row: leftRow, failFirstClose: &failFirstNestedClose}
		leftCursors = append(leftCursors, cursor)
		return cursor, nil
	})
	if err != nil { t.Fatal(err) }
	rightTable, err := NewLazyTable([]TableColumn{{Name: "value"}}, func() (TableRowIterator, error) {
		return &equalityMismatchIterator{rows: []Value{rightRow}}, nil
	})
	if err != nil { t.Fatal(err) }

	fieldCalls := 0
	left := lazyRecordValue([]LazyRecordField{{
		Name: "key",
		Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			fieldCalls++
			return lazyListValue([]*Thunk{NewThunk(func(*EvaluationContext) (Value, error) {
				return TableValue(leftTable), nil
			})}), nil
		}),
	}})
	candidate := mustRecord(t, RecordField{
		Name: "other", Value: ListValue(TableValue(rightTable)),
	})
	iterator := &streamJoinIterator{
		currentLeft: left,
		leftKeys: []string{"key"},
		rightKeys: []string{"other"},
		fallbackRows: []int{0, 1},
		fallbackLeftKeyValues: make([]Value, 1),
		fallbackLeftKeyValueReady: make([]bool, 1),
	}
	defer func() {
		if err := iterator.Close(); err != nil {
			t.Errorf("close Join iterator: %v", err)
		}
	}()

	if equal, err := iterator.compareFallbackCandidate(candidate, NewEvaluationContext()); equal || err == nil {
		t.Fatalf("first candidate comparison = (%t, %v), want pending nested Close failure", equal, err)
	}
	if fieldCalls != 1 || len(leftCursors) != 1 || leftCursors[0].closeCalls != 1 {
		t.Fatalf("after first attempt: field calls=%d cursors=%d first nested Close calls=%d, want 1/1/1",
			fieldCalls, len(leftCursors), func() int {
				if len(leftCursors) == 0 { return 0 }
				return leftCursors[0].closeCalls
			}())
	}
	if !iterator.pendingEqualityReplayKeySet || !iterator.pendingEqualityReplayProbeKey {
		t.Fatal("candidate replay decision was not retained across pending equality cleanup")
	}

	if equal, err := iterator.compareFallbackCandidate(candidate, NewEvaluationContext()); err != nil || !equal {
		t.Fatalf("same-candidate cleanup retry = (%t, %v), want equal", equal, err)
	}
	if iterator.fallbackLeftKeyReplayFields[0] != true {
		t.Fatal("deferred probe key was not marked for candidate-local replay")
	}
	if fieldCalls != 1 || len(leftCursors) != 1 || leftCursors[0].closeCalls != 2 {
		t.Fatalf("after cleanup retry: field calls=%d cursors=%d first nested Close calls=%d, want 1/1/2",
			fieldCalls, len(leftCursors), func() int {
				if len(leftCursors) == 0 { return 0 }
				return leftCursors[0].closeCalls
			}())
	}
	if iterator.fallbackLeftKeyValueReady[0] {
		t.Fatal("completed deferred probe key remained cached after cleanup retry")
	}

	iterator.candidateIndex = 1
	iterator.resetPendingEquality()
	nextEqual, nextErr := iterator.compareFallbackCandidate(candidate, NewEvaluationContext())
	if nextErr != nil || !nextEqual {
		cursorStates := make([]string, len(leftCursors))
		for index, cursor := range leftCursors {
			cursorStates[index] = fmt.Sprintf("cursor%d(closeCalls=%d, cleanupPending=%t)", index, cursor.closeCalls, cursor.cleanupPending)
		}
		t.Fatalf("next candidate comparison = (%t, %v), want equal; fieldCalls=%d cursors=%d [%s] pendingEquality=%t pendingCursorComplete=%t closeErr=%v",
			nextEqual, nextErr, fieldCalls, len(leftCursors), strings.Join(cursorStates, ", "),
			iterator.pendingEquality != nil, iterator.pendingEqualityCursorComplete, iterator.closeErr)
	}
	if fieldCalls != 2 {
		t.Fatalf("deferred probe field evaluated %d times, want once for each candidate", fieldCalls)
	}
	if err := iterator.clearFallbackLeftKeyValues(); err != nil {
		t.Fatalf("clear probe cache: %v", err)
	}
}


func TestStreamJoinCompositeKeyReplayDecisionIsScopedPerField(t *testing.T) {
	firstFieldCalls, deferredFieldCalls := 0, 0
	left := lazyRecordValue([]LazyRecordField{
		{Name: "first", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			firstFieldCalls++
			return NumberFromInt64(10), nil
		})},
		{Name: "second", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			deferredFieldCalls++
			return lazyListValue([]*Thunk{NewThunk(func(*EvaluationContext) (Value, error) {
				return NumberFromInt64(1), nil
			})}), nil
		})},
	})
	candidateOne := mustRecord(t,
		RecordField{Name: "first", Value: NumberFromInt64(10)},
		RecordField{Name: "second", Value: ListValue(NumberFromInt64(2))},
	)
	candidateTwo := mustRecord(t,
		RecordField{Name: "first", Value: NumberFromInt64(10)},
		RecordField{Name: "second", Value: ListValue(NumberFromInt64(1))},
	)
	iterator := &streamJoinIterator{
		currentLeft: left,
		leftKeys: []string{"first", "second"},
		rightKeys: []string{"first", "second"},
		fallbackRows: []int{0, 1},
		fallbackLeftKeyValues: make([]Value, 2),
		fallbackLeftKeyValueReady: make([]bool, 2),
	}

	if equal, err := iterator.compareFallbackCandidate(candidateOne, NewEvaluationContext()); err != nil || equal {
		t.Fatalf("first candidate = (%t, %v), want non-match", equal, err)
	}
	iterator.candidateIndex = 1
	iterator.resetPendingEquality()
	if equal, err := iterator.compareFallbackCandidate(candidateTwo, NewEvaluationContext()); err != nil || !equal {
		t.Fatalf("second candidate = (%t, %v), want match", equal, err)
	}
	if firstFieldCalls != 1 {
		t.Fatalf("immutable first field evaluated %d times, want cached once", firstFieldCalls)
	}
	if deferredFieldCalls != 2 {
		t.Fatalf("deferred second field evaluated %d times, want once per candidate", deferredFieldCalls)
	}
}


// The right nested table cursor follows the same EOF cleanup retry contract as
// the left cursor. Keep this regression beside the left-side counterpart so
// both branches remain covered by the Join key replay tests.
func TestStreamJoinDeferredProbeReplaySurvivesRightEqualityCloseRetry(t *testing.T) {
	leftRow := mustRecord(t, RecordField{Name: "value", Value: NumberFromInt64(1)})
	rightRow := mustRecord(t, RecordField{Name: "value", Value: NumberFromInt64(1)})
	var rightCursors []*joinReplayCloseRetryIterator
	failFirstNestedClose := true
	leftTable, err := NewLazyTable([]TableColumn{{Name: "value"}}, func() (TableRowIterator, error) {
		return &joinReplayCloseRetryIterator{row: leftRow}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	rightTable, err := NewLazyTable([]TableColumn{{Name: "value"}}, func() (TableRowIterator, error) {
		cursor := &joinReplayCloseRetryIterator{row: rightRow, failFirstClose: &failFirstNestedClose}
		rightCursors = append(rightCursors, cursor)
		return cursor, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	fieldCalls := 0
	left := lazyRecordValue([]LazyRecordField{{
		Name: "key",
		Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			fieldCalls++
			return lazyListValue([]*Thunk{NewThunk(func(*EvaluationContext) (Value, error) {
				return TableValue(leftTable), nil
			})}), nil
		}),
	}})
	candidate := mustRecord(t, RecordField{
		Name: "other", Value: ListValue(TableValue(rightTable)),
	})
	iterator := &streamJoinIterator{
		currentLeft: left,
		leftKeys: []string{"key"},
		rightKeys: []string{"other"},
		fallbackRows: []int{0, 1},
		fallbackLeftKeyValues: make([]Value, 1),
		fallbackLeftKeyValueReady: make([]bool, 1),
	}
	defer func() {
		if err := iterator.Close(); err != nil {
			t.Errorf("close Join iterator: %v", err)
		}
	}()

	if equal, err := iterator.compareFallbackCandidate(candidate, NewEvaluationContext()); equal || err == nil {
		t.Fatalf("first candidate comparison = (%t, %v), want pending right nested Close failure", equal, err)
	}
	if fieldCalls != 1 || len(rightCursors) != 1 || rightCursors[0].closeCalls != 1 {
		t.Fatalf("after first attempt: field calls=%d cursors=%d first nested Close calls=%d, want 1/1/1",
			fieldCalls, len(rightCursors), func() int {
				if len(rightCursors) == 0 {
					return 0
				}
				return rightCursors[0].closeCalls
			}())
	}
	if !iterator.pendingEqualityReplayKeySet || !iterator.pendingEqualityReplayProbeKey {
		t.Fatal("candidate replay decision was not retained across pending right equality cleanup")
	}

	if equal, err := iterator.compareFallbackCandidate(candidate, NewEvaluationContext()); err != nil || !equal {
		t.Fatalf("same-candidate cleanup retry = (%t, %v), want equal", equal, err)
	}
	if !iterator.fallbackLeftKeyReplayFields[0] {
		t.Fatal("deferred probe key was not marked for candidate-local replay")
	}
	if fieldCalls != 1 || len(rightCursors) != 1 || rightCursors[0].closeCalls != 2 {
		t.Fatalf("after cleanup retry: field calls=%d cursors=%d first nested Close calls=%d, want 1/1/2",
			fieldCalls, len(rightCursors), rightCursors[0].closeCalls)
	}
	if iterator.fallbackLeftKeyValueReady[0] {
		t.Fatal("completed deferred probe key remained cached after cleanup retry")
	}

	iterator.candidateIndex = 1
	iterator.resetPendingEquality()
	if equal, err := iterator.compareFallbackCandidate(candidate, NewEvaluationContext()); err != nil || !equal {
		t.Fatalf("next candidate comparison = (%t, %v), want equal", equal, err)
	}
	if fieldCalls != 2 || len(rightCursors) != 2 || rightCursors[1].closeCalls != 1 {
		t.Fatalf("next candidate: field calls=%d cursors=%d second nested Close calls=%d, want 2/2/1",
			fieldCalls, len(rightCursors), rightCursors[len(rightCursors)-1].closeCalls)
	}
	if err := iterator.clearFallbackLeftKeyValues(); err != nil {
		t.Fatalf("clear probe cache: %v", err)
	}
}
