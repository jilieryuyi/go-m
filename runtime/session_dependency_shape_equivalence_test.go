package runtime

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/parser"
)

func dependencyShapeProgramForTest(t *testing.T, members int, shape string, rootValue int) *ast.Program {
	t.Helper()
	var source strings.Builder
	source.WriteString("section DependencyShape;\n")
	for i := 0; i < members; i++ {
		switch {
		case i == 0:
			fmt.Fprintf(&source, "shared N0 = %d;\n", rootValue)
		case shape == "independent":
			fmt.Fprintf(&source, "shared N%d = %d;\n", i, i+1)
		case shape == "chain":
			fmt.Fprintf(&source, "shared N%d = N%d + 1;\n", i, i-1)
		case shape == "fanout":
			fmt.Fprintf(&source, "shared N%d = N0 + %d;\n", i, i)
		case shape == "shared-dag":
			fmt.Fprintf(&source, "shared N%d = N%d + N%d;\n", i, i-1, i/2)
		default:
			t.Fatalf("unknown dependency shape %q", shape)
		}
	}
	program, diagnostics := parser.Parse(source.String())
	if len(diagnostics) != 0 {
		t.Fatalf("parse %s dependency graph: %v", shape, diagnostics)
	}
	return program
}

func assertDependencyShapeEquivalent(t *testing.T, incremental, full *EvaluationSession, members int) {
	t.Helper()
	incrementalValue, err := incremental.Evaluate()
	if err != nil {
		t.Fatalf("incremental evaluation: %v", err)
	}
	fullValue, err := full.Evaluate()
	if err != nil {
		t.Fatalf("full evaluation: %v", err)
	}
	for i := 0; i < members; i++ {
		name := fmt.Sprintf("N%d", i)
		got, found, err := incrementalValue.FieldWithContext(name, NewEvaluationContext())
		if err != nil || !found {
			t.Fatalf("incremental %s: found=%v err=%v", name, found, err)
		}
		want, found, err := fullValue.FieldWithContext(name, NewEvaluationContext())
		if err != nil || !found {
			t.Fatalf("full %s: found=%v err=%v", name, found, err)
		}
		if got.String() != want.String() {
			t.Fatalf("%s mismatch: incremental=%s full=%s", name, got.String(), want.String())
		}
	}
}

func TestIncrementalEvaluationDependencyShapesMatchFullEvaluation(t *testing.T) {
	const members = 40
	environment := NewEnvironment(nil)
	for _, shape := range []string{"independent", "chain", "fanout", "shared-dag"} {
		t.Run(shape, func(t *testing.T) {
			base := dependencyShapeProgramForTest(t, members, shape, 1)
			changed := dependencyShapeProgramForTest(t, members, shape, 7)
			parent, err := NewEvaluationSession(nil, base, environment, 1)
			if err != nil {
				t.Fatal(err)
			}
			parentValue, err := parent.Evaluate()
			if err != nil {
				t.Fatal(err)
			}
			for i := 0; i < members; i++ {
				if _, found, err := parentValue.FieldWithContext(fmt.Sprintf("N%d", i), NewEvaluationContext()); err != nil || !found {
					t.Fatalf("prime parent N%d: found=%v err=%v", i, found, err)
				}
			}

			incremental, _, report, err := NewIncrementalEvaluationSessionWithOptions(
				parent, changed, environment, 2,
				EvaluationSessionOptions{MaxCacheHistoryVersions: 4},
			)
			if err != nil {
				t.Fatal(err)
			}
			full, err := NewEvaluationSession(nil, changed, environment, 2)
			if err != nil {
				t.Fatal(err)
			}
			assertDependencyShapeEquivalent(t, incremental, full, members)

			stats := incremental.Stats()
			if stats.CacheReusedValues != report.Retained {
				t.Fatalf("stats reused=%d report retained=%d", stats.CacheReusedValues, report.Retained)
			}
			if stats.CacheReusedValues+stats.CacheInvalidatedValues > members {
				t.Fatalf("reuse and invalidation exceed member count: %+v", stats)
			}
		})
	}
}
