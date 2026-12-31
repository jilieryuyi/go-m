package runtime

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/parser"
)

func benchmarkEditBatchProgram(b *testing.B, groups, chainLength, changedGroups int) *ast.Program {
	b.Helper()
	var source strings.Builder
	source.WriteString("section EditBatch;\n")
	for group := 0; group < groups; group++ {
		for node := 0; node < chainLength; node++ {
			name := fmt.Sprintf("G%03dN%03d", group, node)
			if node == 0 {
				value := 1
				if group < changedGroups {
					value = 2
				}
				fmt.Fprintf(&source, "shared %s = %d;\n", name, value)
			} else {
				previous := fmt.Sprintf("G%03dN%03d", group, node-1)
				fmt.Fprintf(&source, "shared %s = %s + 1;\n", name, previous)
			}
		}
	}
	program, diagnostics := parser.Parse(source.String())
	if len(diagnostics) != 0 {
		b.Fatalf("parse edit-batch fixture: %v", diagnostics)
	}
	return program
}

func forceEditBatchMembers(b *testing.B, session *EvaluationSession, groups, chainLength int) {
	b.Helper()
	value, err := session.Evaluate()
	if err != nil {
		b.Fatal(err)
	}
	context := NewEvaluationContext()
	for group := 0; group < groups; group++ {
		for node := 0; node < chainLength; node++ {
			name := fmt.Sprintf("G%03dN%03d", group, node)
			if _, found, err := value.FieldWithContext(name, context); err != nil || !found {
				b.Fatalf("read %s: found=%v err=%v", name, found, err)
			}
		}
	}
}

// BenchmarkIncrementalSessionEditBatch measures incremental session creation
// and complete demand evaluation as the number of independently edited chains
// grows. The parent contains 100 independent chains of 10 members each.
func BenchmarkIncrementalSessionEditBatch(b *testing.B) {
	const groups, chainLength = 100, 10
	environment := NewEnvironment(nil)
	parentProgram := benchmarkEditBatchProgram(b, groups, chainLength, 0)
	parent, err := NewEvaluationSession(nil, parentProgram, environment, 1)
	if err != nil {
		b.Fatal(err)
	}
	forceEditBatchMembers(b, parent, groups, chainLength)

	for _, changedGroups := range []int{1, 10, 50} {
		b.Run(fmt.Sprintf("changed-groups-%d", changedGroups), func(b *testing.B) {
			changedProgram := benchmarkEditBatchProgram(b, groups, chainLength, changedGroups)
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
				forceEditBatchMembers(b, child, groups, chainLength)
			}
			b.StopTimer()
			b.ReportMetric(float64(reusedTotal)/float64(b.N), "reused-members/op")
			b.ReportMetric(float64(invalidatedTotal)/float64(b.N), "invalidated-members/op")
		})
	}
}
