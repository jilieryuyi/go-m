package runtime

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/parser"
)

// randomizedDependencyProgram builds a deterministic acyclic dependency graph.
// Every member depends only on earlier declarations, so evaluation is finite
// while edits can change both literal values and graph edges.
func randomizedDependencyProgram(t *testing.T, seed int64, members int) *ast.Program {
	t.Helper()
	rng := rand.New(rand.NewSource(seed))
	var source strings.Builder
	source.WriteString("section Randomized;\n")
	for index := 0; index < members; index++ {
		if index == 0 {
			fmt.Fprintf(&source, "shared N0 = %d;\n", rng.Intn(17)+1)
			continue
		}
		left := rng.Intn(index)
		right := rng.Intn(index)
		literal := rng.Intn(13) + 1
		fmt.Fprintf(&source, "shared N%d = N%d + N%d + %d;\n", index, left, right, literal)
	}
	return parseSessionProgram(t, source.String())
}

func assertRandomizedSessionEquivalent(t *testing.T, revision int, incremental, full *EvaluationSession, members int) {
	t.Helper()
	incrementalValue, err := incremental.Evaluate()
	if err != nil { t.Fatalf("revision %d incremental evaluation: %v", revision, err) }
	fullValue, err := full.Evaluate()
	if err != nil { t.Fatalf("revision %d full evaluation: %v", revision, err) }
	context := NewEvaluationContext()
	for index := 0; index < members; index++ {
		name := fmt.Sprintf("N%d", index)
		got, found, err := incrementalValue.FieldWithContext(name, context)
		if err != nil || !found { t.Fatalf("revision %d incremental %s: found=%v err=%v", revision, name, found, err) }
		want, found, err := fullValue.FieldWithContext(name, NewEvaluationContext())
		if err != nil || !found { t.Fatalf("revision %d full %s: found=%v err=%v", revision, name, found, err) }
		if got.String() != want.String() {
			t.Fatalf("revision %d %s mismatch: incremental=%s full=%s", revision, name, got.String(), want.String())
		}
	}
}

func TestIncrementalEvaluationRandomizedDAGMatchesFullEvaluation(t *testing.T) {
	const members = 48
	const revisions = 24
	environment := NewEnvironment(nil)
	var withHistory, withoutHistory *EvaluationSession
	for revision := 0; revision < revisions; revision++ {
		program := randomizedDependencyProgram(t, int64(20261205+revision*7919), members)
		if revision == 0 {
			var err error
			withHistory, err = NewEvaluationSession(nil, program, environment, uint64(revision+1))
			if err != nil { t.Fatalf("initial history session: %v", err) }
			withoutHistory, err = NewEvaluationSession(nil, program, environment, uint64(revision+1))
			if err != nil { t.Fatalf("initial no-history session: %v", err) }
		} else {
			var err error
			withHistory, _, _, err = NewIncrementalEvaluationSessionWithOptions(withHistory, program, environment, uint64(revision+1), EvaluationSessionOptions{MaxCacheHistoryVersions: 5})
			if err != nil { t.Fatalf("revision %d history session: %v", revision, err) }
			withoutHistory, _, _, err = NewIncrementalEvaluationSessionWithOptions(withoutHistory, program, environment, uint64(revision+1), EvaluationSessionOptions{MaxCacheHistoryVersions: 0})
			if err != nil { t.Fatalf("revision %d no-history session: %v", revision, err) }
		}
		full, err := NewEvaluationSession(nil, program, environment, uint64(revision+1))
		if err != nil { t.Fatalf("revision %d full session: %v", revision, err) }
		assertRandomizedSessionEquivalent(t, revision, withHistory, full, members)
		assertRandomizedSessionEquivalent(t, revision, withoutHistory, full, members)
		if got := len(withHistory.cacheHistory); got > 5 { t.Fatalf("revision %d history length=%d; limit=5", revision, got) }
		if got := len(withoutHistory.cacheHistory); got != 0 { t.Fatalf("revision %d no-history length=%d; want 0", revision, got) }
	}
}

func BenchmarkIncrementalEvaluationRandomizedDAG(b *testing.B) {
	const members = 256
	program := func(seed int64) *ast.Program {
		rng := rand.New(rand.NewSource(seed))
		var source strings.Builder
		source.WriteString("section RandomizedBench;\n")
		for index := 0; index < members; index++ {
			if index == 0 { fmt.Fprintf(&source, "shared N0 = %d;\n", rng.Intn(17)+1); continue }
			left, right := rng.Intn(index), rng.Intn(index)
			fmt.Fprintf(&source, "shared N%d = N%d + N%d + %d;\n", index, left, right, rng.Intn(13)+1)
		}
		parsed, diagnostics := parser.Parse(source.String())
		if len(diagnostics) != 0 { b.Fatalf("parse randomized benchmark graph: %v", diagnostics) }
		return parsed
	}
	base := program(1)
	changed := program(2)
	environment := NewEnvironment(nil)
	parent, err := NewEvaluationSession(nil, base, environment, 1)
	if err != nil { b.Fatal(err) }
	forceBenchmarkMembers(b, parent, members)
	b.ReportAllocs()
	b.ResetTimer()
	for index := 0; index < b.N; index++ {
		child, _, _, err := NewIncrementalEvaluationSessionWithOptions(parent, changed, environment, uint64(index+2), EvaluationSessionOptions{MaxCacheHistoryVersions: 0})
		if err != nil { b.Fatal(err) }
		forceBenchmarkMembers(b, child, members)
	}
}
