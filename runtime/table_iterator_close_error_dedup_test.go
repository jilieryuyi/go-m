package runtime

import (
	"errors"\n\t"fmt"
	"strings"
	"testing"
)

type p1980RepeatedCloseErrorIterator struct {
	closeCalls int
	closeErr error
}

func (it *p1980RepeatedCloseErrorIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *p1980RepeatedCloseErrorIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

// P10-1980 verifies that repeated cleanup retries preserve the original
// diagnostic without adding another copy of the same cause to the error tree.
func TestCloseTableIteratorOnceDeduplicatesRepeatedCause(t *testing.T) {
	cause := errors.New("P10-1980 repeated child close failure")
	child := &p1980RepeatedCloseErrorIterator{closeErr: cause}
	var owner TableRowIterator = child
	var closed bool
	var diagnostic error

	for attempt := 1; attempt <= 4; attempt++ {
		err := closeTableIteratorOnce(&owner, &closed, &diagnostic)
		if !errors.Is(err, cause) {
			t.Fatalf("attempt %d error=%v, want original cause", attempt, err)
		}
		if got := strings.Count(err.Error(), cause.Error()); got != 1 {
			t.Fatalf("attempt %d diagnostic contains cause %d times, want once: %v", attempt, got, err)
		}
	}
	if child.closeCalls != 4 {
		t.Fatalf("child Close calls=%d, want 4 retry attempts", child.closeCalls)
	}
	if owner == nil {
		t.Fatal("child without cleanup-state contract should remain owned for retry")
	}
}

func TestStreamJoinCloseDeduplicatesRepeatedProbeCloseCause(t *testing.T) {
	cause := errors.New("P10-1980 repeated Join probe close failure")
	probe := &p1980RepeatedCloseErrorIterator{closeErr: cause}
	iterator := &streamJoinIterator{left: probe}

	for attempt := 1; attempt <= 4; attempt++ {
		err := iterator.Close()
		if !errors.Is(err, cause) {
			t.Fatalf("attempt %d Join.Close error=%v, want original cause", attempt, err)
		}
		if got := strings.Count(err.Error(), cause.Error()); got != 1 {
			t.Fatalf("attempt %d Join diagnostic contains cause %d times, want once: %v", attempt, got, err)
		}
	}
	if probe.closeCalls != 4 {
		t.Fatalf("probe Close calls=%d, want 4 retry attempts", probe.closeCalls)
	}
	if iterator.left != probe || !iterator.tableIteratorCleanupPending() {
		t.Fatal("Join lost the still-owned probe iterator after repeated Close failures")
	}
}

func TestAppendTableIteratorCloseErrorDeduplicatesWrappedCause(t *testing.T) {
	cause := errors.New("P10-1981 shared cleanup cause")
	first := fmt.Errorf("first layer: %w", cause)
	second := fmt.Errorf("retry layer: %w", cause)

	got := appendTableIteratorCloseError(first, second)
	if !errors.Is(got, cause) {
		t.Fatalf("joined error=%v, want shared cause", got)
	}
	if count := strings.Count(got.Error(), cause.Error()); count != 1 {
		t.Fatalf("wrapped cause appears %d times, want once: %v", count, got)
	}
	if !strings.Contains(got.Error(), "first layer") {
		t.Fatalf("deduplication replaced original diagnostic context: %v", got)
	}
}

func TestAppendTableIteratorCloseErrorPreservesNewCauseInJoinedRetry(t *testing.T) {
	firstCause := errors.New("P10-1981 first resource release")
	secondCause := errors.New("P10-1981 second resource release")
	thirdCause := errors.New("P10-1981 newly failing resource")
	current := errors.Join(firstCause, secondCause)
	retry := errors.Join(fmt.Errorf("retry context: %w", firstCause), thirdCause)

	got := appendTableIteratorCloseError(current, retry)
	for _, cause := range []error{firstCause, secondCause, thirdCause} {
		if !errors.Is(got, cause) {
			t.Fatalf("joined error=%v, missing independent cause %v", got, cause)
		}
	}
	for _, cause := range []error{firstCause, secondCause, thirdCause} {
		if count := strings.Count(got.Error(), cause.Error()); count != 1 {
			t.Fatalf("cause %q appears %d times, want once: %v", cause, count, got)
		}
	}
}

func TestAppendTableIteratorCloseErrorPreservesDistinctCausesWithSameMessage(t *testing.T) {
	firstResourceErr := errors.New("resource release failed")
	secondResourceErr := errors.New("resource release failed")

	got := appendTableIteratorCloseError(firstResourceErr, secondResourceErr)
	if !errors.Is(got, firstResourceErr) || !errors.Is(got, secondResourceErr) {
		t.Fatalf("joined error=%v, must preserve both distinct resource causes", got)
	}
	if count := strings.Count(got.Error(), "resource release failed"); count != 2 {
		t.Fatalf("same-text independent causes appear %d times, want 2: %v", count, got)
	}
}


func TestAppendTableIteratorCloseErrorNestedJoinRetryIsStable(t *testing.T) {
	first := errors.New("P10-1983 first cleanup")
	second := errors.New("P10-1983 second cleanup")
	third := errors.New("P10-1983 third cleanup")
	wrappedFirst := fmt.Errorf("outer release: %w", first)
	initial := errors.Join(wrappedFirst, errors.Join(second, first))

	got := appendTableIteratorCloseError(nil, initial)
	got = appendTableIteratorCloseError(got, errors.Join(
		fmt.Errorf("retry release: %w", first),
		third,
		fmt.Errorf("second retry: %w", second),
	))
	for attempt := 0; attempt < 5; attempt++ {
		got = appendTableIteratorCloseError(got, initial)
		got = appendTableIteratorCloseError(got, errors.Join(first, second, third))
	}

	for _, cause := range []error{first, second, third} {
		if !errors.Is(got, cause) {
			t.Fatalf("aggregated error=%v, missing cause %v", got, cause)
		}
		if count := strings.Count(got.Error(), cause.Error()); count != 1 {
			t.Fatalf("cause %q appears %d times after nested retries, want once: %v", cause, count, got)
		}
	}
	if !strings.Contains(got.Error(), "outer release") {
		t.Fatalf("first diagnostic context was lost: %v", got)
	}
}

func TestAppendTableIteratorCloseErrorIgnoresNilNestedComponents(t *testing.T) {
	cause := errors.New("P10-1983 surviving cleanup")
	got := appendTableIteratorCloseError(nil, errors.Join(nil, cause, errors.Join(nil)))
	if !errors.Is(got, cause) {
		t.Fatalf("aggregated error=%v, want surviving cause", got)
	}
	if count := strings.Count(got.Error(), cause.Error()); count != 1 {
		t.Fatalf("surviving cause appears %d times, want once: %v", count, got)
	}
}


// P10-1987 models a child that wraps the same cause with fresh context on
// every retry. Distinct must aggregate by underlying cause, not wrapper text.
type p1987DistinctWrappedCloseIterator struct {
	calls int
	failures int
	cause error
}

func (it *p1987DistinctWrappedCloseIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *p1987DistinctWrappedCloseIterator) Close() error {
	it.calls++
	if it.calls <= it.failures {
		return fmt.Errorf("Distinct source close attempt %d: %w", it.calls, it.cause)
	}
	return nil
}

func (it *p1987DistinctWrappedCloseIterator) tableIteratorCleanupPending() bool {
	return it.calls <= it.failures
}

func TestDistinctCloseDeduplicatesFreshlyWrappedChildErrors(t *testing.T) {
	cause := errors.New("P10-1987 source reservation cleanup failure")
	child := &p1987DistinctWrappedCloseIterator{failures: 3, cause: cause}
	iterator := &distinctTableIterator{inner: child, seen: map[string]struct{}{"key": {}}}

	for attempt := 1; attempt <= 3; attempt++ {
		err := iterator.Close()
		if !errors.Is(err, cause) {
			t.Fatalf("Close attempt %d=%v, want original child cause", attempt, err)
		}
		if count := strings.Count(err.Error(), cause.Error()); count != 1 {
			t.Fatalf("Close attempt %d repeated cause %d times: %v", attempt, count, err)
		}
		if iterator.inner != child || !iterator.tableIteratorCleanupPending() {
			t.Fatalf("Close attempt %d discarded pending child ownership", attempt)
		}
		if child.calls != attempt {
			t.Fatalf("Close attempt %d child calls=%d", attempt, child.calls)
		}
	}

	if err := iterator.Close(); !errors.Is(err, cause) {
		t.Fatalf("successful cleanup retry=%v, want preserved historical diagnostic", err)
	}
	if iterator.inner != nil || iterator.tableIteratorCleanupPending() {
		t.Fatal("successful retry retained child ownership")
	}
	if child.calls != 4 {
		t.Fatalf("child Close calls=%d, want 4", child.calls)
	}
	if err := iterator.Close(); !errors.Is(err, cause) {
		t.Fatalf("idempotent Close=%v, want stable historical diagnostic", err)
	}
	if child.calls != 4 {
		t.Fatalf("idempotent Close replayed child callback: %d", child.calls)
	}
}

func TestProjectDistinctCloseDeduplicatesFreshlyWrappedChildErrors(t *testing.T) {
	cause := errors.New("P10-1987 projected source cleanup failure")
	child := &p1987DistinctWrappedCloseIterator{failures: 3, cause: cause}
	iterator := &projectDistinctTableIterator{inner: child}

	for attempt := 1; attempt <= 3; attempt++ {
		err := iterator.Close()
		if !errors.Is(err, cause) {
			t.Fatalf("Close attempt %d=%v, want original child cause", attempt, err)
		}
		if count := strings.Count(err.Error(), cause.Error()); count != 1 {
			t.Fatalf("Close attempt %d repeated cause %d times: %v", attempt, count, err)
		}
		if iterator.inner != child || !iterator.tableIteratorCleanupPending() {
			t.Fatalf("Close attempt %d discarded pending child ownership", attempt)
		}
	}
	if err := iterator.Close(); !errors.Is(err, cause) {
		t.Fatalf("successful cleanup retry=%v, want preserved historical diagnostic", err)
	}
	if iterator.inner != nil || iterator.tableIteratorCleanupPending() {
		t.Fatal("successful retry retained child ownership")
	}
	if child.calls != 4 {
		t.Fatalf("child Close calls=%d, want 4", child.calls)
	}
}
