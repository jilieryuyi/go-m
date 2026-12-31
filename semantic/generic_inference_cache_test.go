package semantic

import (
	"bytes"
	"errors"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestGenericInferenceCacheCopiesValuesOnStoreAndGet(t *testing.T) {
	constraints := NewGenericConstraintSet()
	if err := constraints.AddLowerBound("T", primitive("number")); err != nil { t.Fatal(err) }
	cache := NewGenericInferenceCache()
	source := map[string]Type{"T": primitive("number")}
	cache.Store(constraints, source)
	source["T"] = primitive("text")
	got, ok := cache.Get(constraints)
	if !ok { t.Fatal("Get() did not find stored substitution") }
	if got["T"].String() != primitive("number").String() { t.Fatalf("cached T = %s, want number", got["T"]) }
	got["T"] = primitive("logical")
	again, ok := cache.Get(constraints)
	if !ok { t.Fatal("second Get() did not find entry") }
	if again["T"].String() != primitive("number").String() { t.Fatalf("mutating returned map changed cache: %s", again["T"]) }
}

func TestGenericInferenceCacheUsesCompleteConstraintFingerprint(t *testing.T) {
	cache := NewGenericInferenceCache()
	first := NewGenericConstraintSet()
	if err := first.AddLowerBoundAt("T", primitive("number"), "arg"); err != nil { t.Fatal(err) }
	second := first.Clone()
	if err := second.AddLowerBoundAt("T", primitive("number"), "different.arg"); err != nil { t.Fatal(err) }
	cache.Store(first, map[string]Type{"T": primitive("number")})
	if _, ok := cache.Get(second); ok { t.Fatal("provenance-distinct constraints unexpectedly hit the same cache entry") }
	if got := cache.Len(); got != 1 { t.Fatalf("Len() = %d, want 1", got) }
}

// TestGenericConstraintFingerprintCanonicalizesInsertionOrder verifies that
// set-like bounds and relations produce the same cache identity regardless of
// the order in which independent evidence was collected.
func TestGenericConstraintFingerprintCanonicalizesInsertionOrder(t *testing.T) {
	first := NewGenericConstraintSet()
	second := NewGenericConstraintSet()
	for _, bound := range []Type{primitive("number"), primitive("text")} {
		if err := first.AddLowerBoundAt("T", bound, "argument"); err != nil {
			t.Fatal(err)
		}
	}
	for _, bound := range []Type{primitive("text"), primitive("number")} {
		if err := second.AddLowerBoundAt("T", bound, "argument"); err != nil {
			t.Fatal(err)
		}
	}
	for _, relation := range [][2]string{{"T", "U"}, {"U", "V"}} {
		if err := first.AddSubtypeRelation(relation[0], relation[1]); err != nil {
			t.Fatal(err)
		}
	}
	for _, relation := range [][2]string{{"U", "V"}, {"T", "U"}} {
		if err := second.AddSubtypeRelation(relation[0], relation[1]); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := first.Fingerprint(), second.Fingerprint(); got != want {
		t.Fatalf("insertion order changed fingerprint: %s != %s", got, want)
	}
}

type fingerprintByteWriter struct {
	data []byte
}

func (writer *fingerprintByteWriter) Write(value []byte) (int, error) {
	writer.data = append(writer.data, value...)
	return len(value), nil
}

func TestTypeFingerprintStringWriterMatchesByteWriter(t *testing.T) {
	typ := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "customer_name", Type: primitive("text")},
		{Name: "amount", Type: primitive("number"), Optional: true},
	}}
	var stringWriter bytes.Buffer
	writeTypeFingerprint(&stringWriter, typ)
	byteWriter := &fingerprintByteWriter{}
	writeTypeFingerprint(byteWriter, typ)
	if !bytes.Equal(stringWriter.Bytes(), byteWriter.data) {
		t.Fatalf("StringWriter encoding differs from byte-writer encoding")
	}
}

func TestCanonicalFingerprintBoundsMergeSourcesForEquivalentFunctionTypes(t *testing.T) {
	first := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "left", Type: primitive("number")}},
		Return: typePointer(primitive("text")),
	}
	second := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "right", Type: primitive("number")}},
		Return: typePointer(primitive("text")),
	}
	if first.String() == second.String() {
		t.Fatal("test requires distinct diagnostic spellings")
	}
	bounds := canonicalGenericFingerprintBounds([]Type{first, second}, map[string]string{
		first.String():  "callsite.left",
		second.String(): "callsite.right",
	})
	if len(bounds) != 1 {
		t.Fatalf("equivalent function types produced %d canonical bounds, want 1", len(bounds))
	}
	if !strings.Contains(bounds[0].source, "callsite.left") || !strings.Contains(bounds[0].source, "callsite.right") {
		t.Fatalf("canonical bound lost provenance sources: %q", bounds[0].source)
	}
}

func TestGenericConstraintFingerprintDoesNotReorderRelations(t *testing.T) {
	constraints := NewGenericConstraintSet()
	for _, relation := range [][2]string{{"Z", "A"}, {"M", "N"}, {"A", "B"}} {
		if err := constraints.AddSubtypeRelation(relation[0], relation[1]); err != nil {
			t.Fatal(err)
		}
	}
	before := append([]GenericTypeRelation(nil), constraints.relations...)
	_ = constraints.Fingerprint()
	if len(before) != len(constraints.relations) {
		t.Fatalf("Fingerprint changed relation count: %d != %d", len(before), len(constraints.relations))
	}
	for index := range before {
		if !reflect.DeepEqual(before[index], constraints.relations[index]) {
			t.Fatalf("Fingerprint reordered relation %d: got %+v, want %+v", index, constraints.relations[index], before[index])
		}
	}
}

// TestGenericConstraintFingerprintTracksEveryIdentityDimension protects the
// cache key from reusing substitutions across semantically or diagnostically
// distinct constraint states.
func TestGenericConstraintFingerprintTracksEveryIdentityDimension(t *testing.T) {
	base := NewGenericConstraintSet()
	if err := base.AddLowerBoundAt("T", primitive("number"), "argument.value"); err != nil {
		t.Fatal(err)
	}
	if err := base.AddUpperBoundAt("T", AnyType(), "return.value"); err != nil {
		t.Fatal(err)
	}
	if err := base.AddSubtypeRelation("T", "U"); err != nil {
		t.Fatal(err)
	}
	mutations := []struct {
		name string
		mutate func(*GenericConstraintSet) error
	}{
		{name: "lower bound", mutate: func(s *GenericConstraintSet) error {
			return s.AddLowerBound("T", primitive("text"))
		}},
		{name: "upper bound", mutate: func(s *GenericConstraintSet) error {
			return s.AddUpperBound("T", primitive("text"))
		}},
		{name: "variable name", mutate: func(s *GenericConstraintSet) error {
			return s.AddLowerBound("Other", primitive("number"))
		}},
		{name: "subtype relation", mutate: func(s *GenericConstraintSet) error {
			return s.AddSubtypeRelation("U", "V")
		}},
		{name: "lower provenance", mutate: func(s *GenericConstraintSet) error {
			return s.AddLowerBoundAt("T", primitive("number"), "different.argument")
		}},
		{name: "upper provenance", mutate: func(s *GenericConstraintSet) error {
			return s.AddUpperBoundAt("T", AnyType(), "different.return")
		}},
	}
	want := base.Fingerprint()
	for _, mutation := range mutations {
		t.Run(mutation.name, func(t *testing.T) {
			changed := base.Clone()
			if err := mutation.mutate(changed); err != nil {
				t.Fatal(err)
			}
			if got := changed.Fingerprint(); got == want {
				t.Fatalf("constraint mutation did not change fingerprint: %s", got)
			}
		})
	}
}

func TestGenericInferenceCacheDeleteClearAndNilSafety(t *testing.T) {
	constraints := NewGenericConstraintSet()
	cache := NewGenericInferenceCache()
	cache.Store(constraints, map[string]Type{})
	if got := cache.Len(); got != 1 { t.Fatalf("Len() = %d, want 1", got) }
	cache.Delete(constraints)
	if got := cache.Len(); got != 0 { t.Fatalf("Len() after Delete = %d, want 0", got) }
	cache.Store(constraints, map[string]Type{})
	cache.Clear()
	if got := cache.Len(); got != 0 { t.Fatalf("Len() after Clear = %d, want 0", got) }
	var nilCache *GenericInferenceCache
	if _, ok := nilCache.Get(constraints); ok { t.Fatal("nil cache Get() hit") }
	nilCache.Store(constraints, nil)
	nilCache.Delete(constraints)
	nilCache.Clear()
	if got := nilCache.Len(); got != 0 { t.Fatalf("nil cache Len() = %d, want 0", got) }
}

func TestGenericInferenceCacheConcurrentAccess(t *testing.T) {
	cache := NewGenericInferenceCache()
	constraints := NewGenericConstraintSet()
	if err := constraints.AddLowerBound("T", primitive("number")); err != nil { t.Fatal(err) }
	var wait sync.WaitGroup
	for worker := 0; worker < 16; worker++ {
		wait.Add(1)
		go func(worker int) {
			defer wait.Done()
			for iteration := 0; iteration < 100; iteration++ {
				cache.Store(constraints, map[string]Type{"T": primitive("number")})
				_, _ = cache.Get(constraints)
				if worker%4 == 0 { cache.Delete(constraints) }
				if worker%8 == 0 { cache.Len() }
			}
		}(worker)
	}
	wait.Wait()
}

func TestGenericInferenceCacheFIFOEvictionAndStatistics(t *testing.T) {
	cache := NewGenericInferenceCache(2)
	first, second, third := NewGenericConstraintSet(), NewGenericConstraintSet(), NewGenericConstraintSet()
	if err := first.AddLowerBound("T", primitive("number")); err != nil { t.Fatal(err) }
	if err := second.AddLowerBound("T", primitive("text")); err != nil { t.Fatal(err) }
	if err := third.AddLowerBound("T", primitive("logical")); err != nil { t.Fatal(err) }

	cache.Store(first, map[string]Type{"T": primitive("number")})
	cache.Store(second, map[string]Type{"T": primitive("text")})
	cache.Store(first, map[string]Type{"T": primitive("number")}) // replacement must not refresh FIFO position
	cache.Store(third, map[string]Type{"T": primitive("logical")})
	if _, ok := cache.Get(first); ok { t.Fatal("oldest entry was not evicted") }
	if _, ok := cache.Get(second); !ok { t.Fatal("second entry should remain") }
	if _, ok := cache.Get(third); !ok { t.Fatal("new entry should remain") }
	stats := cache.Stats()
	if stats.Hits != 2 || stats.Misses != 1 || stats.Evictions != 1 {
		t.Fatalf("unexpected counters: %+v", stats)
	}
	if stats.Entries != 2 || stats.Capacity != 2 { t.Fatalf("unexpected occupancy: %+v", stats) }
}

func TestGenericInferenceCacheDeleteAndClearKeepFIFOConsistent(t *testing.T) {
	cache := NewGenericInferenceCache(2)
	first, second, third := NewGenericConstraintSet(), NewGenericConstraintSet(), NewGenericConstraintSet()
	_ = first.AddLowerBound("T", primitive("number"))
	_ = second.AddLowerBound("T", primitive("text"))
	_ = third.AddLowerBound("T", primitive("logical"))
	cache.Store(first, nil)
	cache.Store(second, nil)
	cache.Delete(first)
	cache.Store(third, nil)
	if _, ok := cache.Get(second); !ok { t.Fatal("deleting first entry removed second entry") }
	if _, ok := cache.Get(third); !ok { t.Fatal("third entry missing after delete") }
	cache.Clear()
	if stats := cache.Stats(); stats.Entries != 0 || stats.Hits != 2 || stats.Misses != 0 {
		t.Fatalf("Clear should preserve counters and reset occupancy: %+v", stats)
	}
}

func TestGenericInferenceCacheDefaultCapacity(t *testing.T) {
	if got := NewGenericInferenceCache().Stats().Capacity; got != 256 { t.Fatalf("default capacity = %d, want 256", got) }
	if got := NewGenericInferenceCache(0).Stats().Capacity; got != 256 { t.Fatalf("zero capacity fallback = %d, want 256", got) }
}

// TestGenericConstraintSetSolveCachedStoresAndReusesSuccessfulResults verifies
// the cache is integrated into the normal constraint-solving entry point.
func TestGenericConstraintSetSolveCachedStoresAndReusesSuccessfulResults(t *testing.T) {
	constraints := NewGenericConstraintSet()
	if err := constraints.AddLowerBound("T", primitive("number")); err != nil { t.Fatal(err) }
	cache := NewGenericInferenceCache(4)
	first, err := constraints.SolveCached(cache)
	if err != nil { t.Fatal(err) }
	if first["T"].String() != primitive("number").String() { t.Fatalf("first solve T = %s", first["T"]) }
	if stats := cache.Stats(); stats.Misses != 1 || stats.Hits != 0 || stats.Entries != 1 {
		t.Fatalf("unexpected stats after initial solve: %+v", stats)
	}
	first["T"] = primitive("text")
	second, err := constraints.SolveCached(cache)
	if err != nil { t.Fatal(err) }
	if second["T"].String() != primitive("number").String() {
		t.Fatalf("cached solve was affected by caller mutation: %s", second["T"])
	}
	if stats := cache.Stats(); stats.Misses != 1 || stats.Hits != 1 {
		t.Fatalf("unexpected stats after cache hit: %+v", stats)
	}
}

// TestGenericConstraintSetSolveCachedDoesNotCacheFailures verifies that
// invalid constraints do not create reusable cache entries.
func TestGenericConstraintSetSolveCachedDoesNotCacheFailures(t *testing.T) {
	constraints := NewGenericConstraintSet()
	if err := constraints.AddLowerBound("T", primitive("number")); err != nil { t.Fatal(err) }
	if err := constraints.AddUpperBound("T", primitive("text")); err != nil { t.Fatal(err) }
	cache := NewGenericInferenceCache()
	if _, err := constraints.SolveCached(cache); err == nil { t.Fatal("expected incompatible bounds to fail") }
	if got := cache.Len(); got != 0 { t.Fatalf("failed solve populated cache: %d entries", got) }
	if _, err := constraints.SolveCached(cache); err == nil { t.Fatal("second solve should still fail") }
	if stats := cache.Stats(); stats.Misses != 2 || stats.Entries != 0 {
		t.Fatalf("failed solves should remain uncached: %+v", stats)
	}
}

func TestGenericConstraintSetSolveCachedWithNilCache(t *testing.T) {
	constraints := NewGenericConstraintSet()
	if err := constraints.AddLowerBound("T", primitive("number")); err != nil { t.Fatal(err) }
	got, err := constraints.SolveCached(nil)
	if err != nil { t.Fatal(err) }
	if got["T"].String() != primitive("number").String() { t.Fatalf("T = %s", got["T"]) }
}


func TestGenericInferenceCacheClonesRecursiveSubstitutionGraphs(t *testing.T) {
	constraints := NewGenericConstraintSet()
	cache := NewGenericInferenceCache()
	cyclic := Type{Kind: TypeList, Name: "stored"}
	cyclic.Item = &cyclic
	cache.Store(constraints, map[string]Type{"T": cyclic})

	first, ok := cache.Get(constraints)
	if !ok {
		t.Fatal("expected cached substitution")
	}
	if first["T"].Item == nil || first["T"].Item.Item != first["T"].Item {
		t.Fatal("cached substitution cycle was not preserved")
	}
	first["T"].Item.Name = "mutated"
	second, ok := cache.Get(constraints)
	if !ok {
		t.Fatal("expected second cached substitution")
	}
	if second["T"].Item == nil || second["T"].Item.Item != second["T"].Item {
		t.Fatal("second substitution lost its cycle")
	}
	if second["T"].Item.Name != "stored" {
		t.Fatalf("caller mutation escaped into cache: %q", second["T"].Item.Name)
	}
}

func TestGenericConstraintSetRejectsRecursiveBounds(t *testing.T) {
	cyclic := Type{Kind: TypeList}
	cyclic.Item = &cyclic
	constraints := NewGenericConstraintSet()
	if err := constraints.AddLowerBound("T", cyclic); err == nil {
		t.Fatal("expected recursive lower bound to be rejected")
	}
	if err := constraints.AddUpperBound("T", cyclic); err == nil {
		t.Fatal("expected recursive upper bound to be rejected")
	}
	if got := constraints.Fingerprint(); got == "" {
		t.Fatal("empty fingerprint")
	}
}


func TestGenericInferenceCacheCoalescesConcurrentSolves(t *testing.T) {
	cache := NewGenericInferenceCache(8)
	const workers = 24
	// Buffered so the leader's non-blocking signal is never dropped when the
	// test goroutine has not reached the receive yet.
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	var solveMu sync.Mutex
	solveCalls := 0
	var wait sync.WaitGroup
	wait.Add(workers)
	results := make(chan map[string]Type, workers)
	errors := make(chan error, workers)

	for index := 0; index < workers; index++ {
		go func() {
			defer wait.Done()
			result, err := cache.solveCoalesced("same-fingerprint", func() (map[string]Type, error) {
				solveMu.Lock()
				solveCalls++
				solveMu.Unlock()
				select {
				case started <- struct{}{}:
				default:
				}
				<-release
				return map[string]Type{"T": primitive("number")}, nil
			})
			results <- result
			errors <- err
		}()
	}
	<-started
	// Wait until every other caller has joined the same flight before
	// releasing the leader.
	deadline := time.Now().Add(5 * time.Second)
	for {
		cache.mu.Lock()
		flight := cache.flights["same-fingerprint"]
		waiters := 0
		if flight != nil { waiters = flight.waiters }
		cache.mu.Unlock()
		if waiters == workers-1 { break }
		if time.Now().After(deadline) {
			close(release)
			t.Fatalf("only %d callers joined the in-flight solve", waiters+1)
		}
		runtime.Gosched()
	}
	close(release)
	wait.Wait()
	close(results)
	close(errors)
	for err := range errors {
		if err != nil { t.Fatalf("coalesced solve error: %v", err) }
	}
	for result := range results {
		if result["T"].String() != primitive("number").String() {
			t.Fatalf("unexpected coalesced result: %#v", result)
		}
	}
	solveMu.Lock()
	gotCalls := solveCalls
	solveMu.Unlock()
	if gotCalls != 1 {
		t.Fatalf("solve callback ran %d times, want 1", gotCalls)
	}
	if got := cache.Len(); got != 1 {
		t.Fatalf("cache Len() = %d, want 1", got)
	}
	stats := cache.Stats()
	if stats.Coalesced != workers-1 || stats.SolveCalls != 1 || stats.SolveErrors != 0 || stats.Misses != workers {
		t.Fatalf("unexpected coalescing statistics: %+v", stats)
	}
}

func TestGenericInferenceCacheDoesNotRetainFailedInFlightSolve(t *testing.T) {
	cache := NewGenericInferenceCache()
	calls := 0
	for attempt := 0; attempt < 2; attempt++ {
		_, err := cache.solveCoalesced("failing-fingerprint", func() (map[string]Type, error) {
			calls++
			return nil, errors.New("synthetic solve failure")
		})
		if err == nil { t.Fatal("expected solve failure") }
	}
	if calls != 2 {
		t.Fatalf("failed solve callback ran %d times, want retry on second call", calls)
	}
	if cache.Len() != 0 {
		t.Fatalf("failed solves populated cache: %d entries", cache.Len())
	}
	stats := cache.Stats()
	if stats.SolveCalls != 2 || stats.SolveErrors != 2 {
		t.Fatalf("unexpected failed-solve statistics: %+v", stats)
	}
}


func TestGenericInferenceCacheCleansUpPanickedFlight(t *testing.T) {
	cache := NewGenericInferenceCache()
	func() {
		defer func() {
			if recovered := recover(); recovered == nil {
				t.Fatal("expected solver panic to propagate to leader")
			}
		}()
		_, _ = cache.solveCoalesced("panic-fingerprint", func() (map[string]Type, error) {
			panic("synthetic panic")
		})
	}()
	cache.mu.Lock()
	_, remains := cache.flights["panic-fingerprint"]
	cache.mu.Unlock()
	if remains {
		t.Fatal("panicked flight remained registered")
	}
	result, err := cache.solveCoalesced("panic-fingerprint", func() (map[string]Type, error) {
		return map[string]Type{"T": primitive("number")}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if result["T"].String() != primitive("number").String() {
		t.Fatalf("retry result = %s", result["T"])
	}
}


func TestGenericInferenceCacheCoalescedSolveRechecksCacheBeforeStarting(t *testing.T) {
	cache := NewGenericInferenceCache()
	cache.storeFingerprint("already-cached", map[string]Type{"T": primitive("number")})
	called := false
	result, err := cache.solveCoalesced("already-cached", func() (map[string]Type, error) {
		called = true
		return nil, errors.New("solver should not run for cached key")
	})
	if err != nil {
		t.Fatal(err)
	}
	if called {
		t.Fatal("solver ran despite a cached result")
	}
	if result["T"].String() != primitive("number").String() {
		t.Fatalf("cached result = %s", result["T"])
	}
}


func TestGenericInferenceCacheClearInvalidatesInFlightSolve(t *testing.T) {
	cache := NewGenericInferenceCache()
	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		_, err := cache.solveCoalesced("clear-during-flight", func() (map[string]Type, error) {
			close(started)
			<-release
			return map[string]Type{"T": primitive("number")}, nil
		})
		done <- err
	}()
	<-started
	cache.Clear()
	close(release)
	if err := <-done; err != nil { t.Fatal(err) }
	if cache.Len() != 0 {
		t.Fatalf("Clear was undone by an older in-flight solve: %d entries", cache.Len())
	}
	result, err := cache.solveCoalesced("clear-during-flight", func() (map[string]Type, error) {
		return map[string]Type{"T": primitive("text")}, nil
	})
	if err != nil { t.Fatal(err) }
	if result["T"].String() != primitive("text").String() {
		t.Fatalf("new solve result = %s", result["T"])
	}
	if cache.Len() != 1 { t.Fatalf("new solve did not populate cache: %d", cache.Len()) }
}

func TestGenericInferenceCacheDeleteInvalidatesInFlightSolve(t *testing.T) {
	cache := NewGenericInferenceCache()
	constraints := NewGenericConstraintSet()
	if err := constraints.AddLowerBound("T", primitive("number")); err != nil { t.Fatal(err) }
	key := constraints.Fingerprint()
	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		_, err := cache.solveCoalesced(key, func() (map[string]Type, error) {
			close(started)
			<-release
			return map[string]Type{"T": primitive("number")}, nil
		})
		done <- err
	}()
	<-started
	cache.Delete(constraints)
	close(release)
	if err := <-done; err != nil { t.Fatal(err) }
	if cache.Len() != 0 {
		t.Fatalf("Delete was undone by an older in-flight solve: %d entries", cache.Len())
	}
}

func TestGenericInferenceCachePanicIncrementsSolveErrorStatistics(t *testing.T) {
	cache := NewGenericInferenceCache()
	func() {
		defer func() { _ = recover() }()
		_, _ = cache.solveCoalesced("panic-stats", func() (map[string]Type, error) {
			panic("synthetic panic")
		})
	}()
	stats := cache.Stats()
	if stats.SolveCalls != 1 || stats.SolveErrors != 1 {
		t.Fatalf("unexpected panic statistics: %+v", stats)
	}
}


func TestGenericInferenceCacheExplicitStoreSupersedesInFlightSolve(t *testing.T) {
	cache := NewGenericInferenceCache()
	constraints := NewGenericConstraintSet()
	if err := constraints.AddLowerBound("T", primitive("number")); err != nil { t.Fatal(err) }
	key := constraints.Fingerprint()
	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		_, err := cache.solveCoalesced(key, func() (map[string]Type, error) {
			close(started)
			<-release
			return map[string]Type{"T": primitive("number")}, nil
		})
		done <- err
	}()
	<-started
	cache.Store(constraints, map[string]Type{"T": primitive("text")})
	close(release)
	if err := <-done; err != nil { t.Fatal(err) }
	got, ok := cache.Get(constraints)
	if !ok { t.Fatal("explicitly stored result was lost") }
	if got["T"].String() != primitive("text").String() {
		t.Fatalf("in-flight solve overwrote explicit Store: %s", got["T"])
	}
}


func TestGenericConstraintSolveCachedMatchesUncachedAcrossConstraintShapes(t *testing.T) {
	builders := []struct {
		name string
		build func() *GenericConstraintSet
	}{
		{
			name: "relational propagation",
			build: func() *GenericConstraintSet {
				set := NewGenericConstraintSet()
				_ = set.AddLowerBoundAt("T", primitive("number"), "argument")
				_ = set.AddSubtypeRelation("T", "U")
				_ = set.AddUpperBoundAt("U", AnyType(), "return")
				return set
			},
		},
		{
			name: "upper only unresolved",
			build: func() *GenericConstraintSet {
				set := NewGenericConstraintSet()
				_ = set.AddUpperBoundAt("T", AnyType(), "return")
				return set
			},
		},
		{
			name: "incompatible evidence",
			build: func() *GenericConstraintSet {
				set := NewGenericConstraintSet()
				_ = set.AddLowerBoundAt("T", primitive("number"), "first")
				_ = set.AddLowerBoundAt("T", primitive("text"), "second")
				return set
			},
		},
	}
	for _, test := range builders {
		t.Run(test.name, func(t *testing.T) {
			constraints := test.build()
			want, wantErr := constraints.Solve()
			cache := NewGenericInferenceCache()
			got, gotErr := constraints.SolveCached(cache)
			if (wantErr == nil) != (gotErr == nil) {
				t.Fatalf("cached/uncached error mismatch: uncached=%v cached=%v", wantErr, gotErr)
			}
			if wantErr != nil {
				if wantErr.Error() != gotErr.Error() {
					t.Fatalf("cached diagnostic differs:\nuncached: %v\ncached: %v", wantErr, gotErr)
				}
				if cache.Len() != 0 { t.Fatalf("failed solve was cached: %d entries", cache.Len()) }
				return
			}
			if len(want) != len(got) { t.Fatalf("substitution sizes differ: %d != %d", len(want), len(got)) }
			for name, typ := range want {
				other, ok := got[name]
				if !ok || !IsAssignable(typ, other) || !IsAssignable(other, typ) {
					t.Fatalf("cached substitution %s = %s, want %s", name, other, typ)
				}
			}
			cachedAgain, err := constraints.SolveCached(cache)
			if err != nil { t.Fatal(err) }
			if len(cachedAgain) != len(want) { t.Fatalf("second cached substitution size = %d, want %d", len(cachedAgain), len(want)) }
			if stats := cache.Stats(); stats.Hits != 1 || stats.Misses != 1 {
				t.Fatalf("unexpected cache counters after differential solve: %+v", stats)
			}
		})
	}
}
