package runtime

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/parser"
)

func benchmarkSessionProgram(b *testing.B, members int) *ast.Program {
	b.Helper()
	var source strings.Builder
	source.WriteString("section Bench;\n")
	for i := 0; i < members; i++ {
		fmt.Fprintf(&source, "shared Value%d = %d;\n", i, i+1)
	}
	program, diagnostics := parser.Parse(source.String())
	if len(diagnostics) != 0 {
		b.Fatalf("parse benchmark program: %v", diagnostics)
	}
	return program
}

func forceBenchmarkMembers(b *testing.B, session *EvaluationSession, members int) {
	b.Helper()
	value, err := session.Evaluate()
	if err != nil {
		b.Fatal(err)
	}
	context := NewEvaluationContext()
	for i := 0; i < members; i++ {
		if _, found, err := value.FieldWithContext(fmt.Sprintf("Value%d", i), context); err != nil || !found {
			b.Fatalf("read Value%d: found=%v err=%v", i, found, err)
		}
	}
}

func BenchmarkEvaluationSessionFullVsIncremental(b *testing.B) {
	for _, members := range []int{100, 1000} {
		program := benchmarkSessionProgram(b, members)
		b.Run(fmt.Sprintf("full/%d-members", members), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				session, err := NewEvaluationSession(nil, program, NewEnvironment(nil), uint64(i+1))
				if err != nil {
					b.Fatal(err)
				}
				forceBenchmarkMembers(b, session, members)
			}
		})
		b.Run(fmt.Sprintf("incremental/%d-members", members), func(b *testing.B) {
			environment := NewEnvironment(nil)
			parent, err := NewEvaluationSession(nil, program, environment, 1)
			if err != nil {
				b.Fatal(err)
			}
			forceBenchmarkMembers(b, parent, members)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				session, _, _, err := NewIncrementalEvaluationSessionWithReport(parent, program, environment, uint64(i+2))
				if err != nil {
					b.Fatal(err)
				}
				forceBenchmarkMembers(b, session, members)
			}
		})
	}
}

func TestEvaluationSessionCacheHistoryStressBound(t *testing.T) {
	const members = 300
	program := benchmarkSessionProgramForTest(t, members)
	environment := NewEnvironment(nil)
	session, err := NewEvaluationSession(nil, program, environment, 1)
	if err != nil {
		t.Fatal(err)
	}
	forceSessionMembers(t, session, members)

	for revision := uint64(2); revision <= 12; revision++ {
		session, _, _, err = NewIncrementalEvaluationSessionWithOptions(
			session, program, environment, revision,
			EvaluationSessionOptions{MaxCacheHistoryVersions: 3},
		)
		if err != nil {
			t.Fatal(err)
		}
		forceSessionMembers(t, session, members)
		stats := session.Stats()
		if stats.CacheHistoryVersions > 3 {
			t.Fatalf("revision %d retained %d history versions; limit is 3", revision, stats.CacheHistoryVersions)
		}
		if stats.CacheReusedValues != members {
			t.Fatalf("revision %d reused %d members; want %d", revision, stats.CacheReusedValues, members)
		}
	}
}

func benchmarkSessionProgramForTest(t *testing.T, members int) *ast.Program {
	t.Helper()
	var source strings.Builder
	source.WriteString("section Stress;\n")
	for i := 0; i < members; i++ {
		fmt.Fprintf(&source, "shared Value%d = %d;\n", i, i+1)
	}
	program, diagnostics := parser.Parse(source.String())
	if len(diagnostics) != 0 {
		t.Fatalf("parse stress program: %v", diagnostics)
	}
	return program
}

func forceSessionMembers(t *testing.T, session *EvaluationSession, members int) {
	t.Helper()
	value, err := session.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	context := NewEvaluationContext()
	for i := 0; i < members; i++ {
		if _, found, err := value.FieldWithContext(fmt.Sprintf("Value%d", i), context); err != nil || !found {
			t.Fatalf("read Value%d: found=%v err=%v", i, found, err)
		}
	}
}

func BenchmarkIncrementalSessionCacheHistoryPolicies(b *testing.B) {
	for _, members := range []int{100, 1000} {
		baseSource := func(changed int) string {
			var source strings.Builder
			source.WriteString("section BenchPolicy;\n")
			for i := 0; i < members; i++ {
				value := i + 1
				if i == 0 {
					value += changed
				}
				fmt.Fprintf(&source, "shared Value%d = %d;\n", i, value)
			}
			return source.String()
		}
		baseProgram, diagnostics := parser.Parse(baseSource(0))
		if len(diagnostics) != 0 {
			b.Fatalf("parse base benchmark program: %v", diagnostics)
		}
		lineagePrograms := make([]*ast.Program, 8)
		for i := range lineagePrograms {
			program, diagnostics := parser.Parse(baseSource(i + 1))
			if len(diagnostics) != 0 {
				b.Fatalf("parse lineage revision %d: %v", i+1, diagnostics)
			}
			lineagePrograms[i] = program
		}

		for _, limit := range []int{0, 1, 4, 8} {
			b.Run(fmt.Sprintf("members=%d/history=%d", members, limit), func(b *testing.B) {
				environment := NewEnvironment(nil)
				parent, err := NewEvaluationSession(nil, baseProgram, environment, 1)
				if err != nil {
					b.Fatal(err)
				}
				forceBenchmarkMembers(b, parent, members)
				// Build a fixed eight-revision lineage outside the timed region.
				// Only Value0 changes, so rolling back to the base can recover
				// that scalar only when the selected history reaches revision 1.
				for i, program := range lineagePrograms {
					parent, _, _, err = NewIncrementalEvaluationSessionWithOptions(
						parent, program, environment, uint64(i+2),
						EvaluationSessionOptions{MaxCacheHistoryVersions: 8},
					)
					if err != nil {
						b.Fatalf("build lineage revision %d: %v", i+2, err)
					}
					forceBenchmarkMembers(b, parent, members)
				}

				var reusedTotal, invalidatedTotal int
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					child, _, _, err := NewIncrementalEvaluationSessionWithOptions(
						parent, baseProgram, environment, uint64(i+10),
						EvaluationSessionOptions{MaxCacheHistoryVersions: limit},
					)
					if err != nil {
						b.Fatal(err)
					}
					stats := child.Stats()
					reusedTotal += stats.CacheReusedValues
					invalidatedTotal += stats.CacheInvalidatedValues
					forceBenchmarkMembers(b, child, members)
				}
				b.StopTimer()
				b.ReportMetric(float64(reusedTotal)/float64(b.N), "reused-members/op")
				b.ReportMetric(float64(invalidatedTotal)/float64(b.N), "invalidated-members/op")
			})
		}
	}
}

func benchmarkDependencyShapeProgram(b *testing.B, members int, shape string, rootValue int) *ast.Program {
	b.Helper()
	var source strings.Builder
	source.WriteString("section DependencyShape;\\n")
	for i := 0; i < members; i++ {
		switch {
		case i == 0:
			fmt.Fprintf(&source, "shared N0 = %d;\\n", rootValue)
		case shape == "independent":
			fmt.Fprintf(&source, "shared N%d = %d;\\n", i, i+1)
		case shape == "chain":
			fmt.Fprintf(&source, "shared N%d = N%d + 1;\\n", i, i-1)
		case shape == "fanout":
			fmt.Fprintf(&source, "shared N%d = N0 + %d;\\n", i, i)
		case shape == "shared-dag":
			fmt.Fprintf(&source, "shared N%d = N%d + N%d;\\n", i, i-1, i/2)
		default:
			b.Fatalf("unknown dependency shape %q", shape)
		}
	}
	program, diagnostics := parser.Parse(source.String())
	if len(diagnostics) != 0 {
		b.Fatalf("parse %s dependency graph: %v", shape, diagnostics)
	}
	return program
}

// BenchmarkIncrementalSessionDependencyShapes compares invalidation and
// reuse behavior for independent, chain, fan-out, and shared-DAG graphs.
func BenchmarkIncrementalSessionDependencyShapes(b *testing.B) {
	for _, members := range []int{100, 1000} {
		for _, shape := range []string{"independent", "chain", "fanout", "shared-dag"} {
			b.Run(fmt.Sprintf("%s/%d-members", shape, members), func(b *testing.B) {
				environment := NewEnvironment(nil)
				parentProgram := benchmarkDependencyShapeProgram(b, members, shape, 1)
				changedProgram := benchmarkDependencyShapeProgram(b, members, shape, 2)
				parent, err := NewEvaluationSession(nil, parentProgram, environment, 1)
				if err != nil {
					b.Fatal(err)
				}
				forceBenchmarkMembers(b, parent, members)

				var reusedTotal, invalidatedTotal int
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					child, _, _, err := NewIncrementalEvaluationSessionWithOptions(
						parent, changedProgram, environment, uint64(i+2),
						EvaluationSessionOptions{MaxCacheHistoryVersions: 0},
					)
					if err != nil {
						b.Fatal(err)
					}
					stats := child.Stats()
					reusedTotal += stats.CacheReusedValues
					invalidatedTotal += stats.CacheInvalidatedValues
					forceBenchmarkMembers(b, child, members)
				}
				b.StopTimer()
				b.ReportMetric(float64(reusedTotal)/float64(b.N), "reused-members/op")
				b.ReportMetric(float64(invalidatedTotal)/float64(b.N), "invalidated-members/op")
			})
		}
	}
}
