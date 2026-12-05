package runtime

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func editBatchSourceForTest(t *testing.T, groups, chainLength, changedGroups int) string {
	t.Helper()
	var source strings.Builder
	source.WriteString("section EditBatch;\n")
	for group := 0; group < groups; group++ {
		for node := 0; node < chainLength; node++ {
			name := fmt.Sprintf("G%02dN%02d", group, node)
			if node == 0 {
				value := 1
				if group < changedGroups {
					value = 7
				}
				fmt.Fprintf(&source, "shared %s = %d;\n", name, value)
			} else {
				fmt.Fprintf(&source, "shared %s = G%02dN%02d + 1;\n", name, group, node-1)
			}
		}
	}
	if _, diagnostics := parser.Parse(source.String()); len(diagnostics) != 0 {
		t.Fatalf("edit-batch source diagnostics: %v", diagnostics)
	}
	return source.String()
}

func TestIncrementalSessionMatchesFullEvaluationForEditBatches(t *testing.T) {
	const groups, chainLength = 4, 5
	environment := NewEnvironment(nil)
	parentProgram := parseSessionProgram(t, editBatchSourceForTest(t, groups, chainLength, 0))
	parent, err := NewEvaluationSession(nil, parentProgram, environment, 1)
	if err != nil {
		t.Fatal(err)
	}
	parentValue, err := parent.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	for group := 0; group < groups; group++ {
		for node := 0; node < chainLength; node++ {
			name := fmt.Sprintf("G%02dN%02d", group, node)
			if _, found, err := parentValue.FieldWithContext(name, NewEvaluationContext()); err != nil || !found {
				t.Fatalf("prime parent %s: found=%v err=%v", name, found, err)
			}
		}
	}

	for _, changedGroups := range []int{1, 2, 4} {
		t.Run(fmt.Sprintf("changed-groups-%d", changedGroups), func(t *testing.T) {
			program := parseSessionProgram(t, editBatchSourceForTest(t, groups, chainLength, changedGroups))
			incremental, _, _, err := NewIncrementalEvaluationSessionWithOptions(
				parent, program, environment, uint64(changedGroups+1),
				EvaluationSessionOptions{MaxCacheHistoryVersions: 0},
			)
			if err != nil {
				t.Fatalf("create incremental session: %v", err)
			}
			full, err := NewEvaluationSession(nil, program, environment, uint64(changedGroups+1))
			if err != nil {
				t.Fatalf("create full session: %v", err)
			}
			incrementalValue, err := incremental.Evaluate()
			if err != nil {
				t.Fatalf("incremental evaluate: %v", err)
			}
			fullValue, err := full.Evaluate()
			if err != nil {
				t.Fatalf("full evaluate: %v", err)
			}
			for group := 0; group < groups; group++ {
				for node := 0; node < chainLength; node++ {
					name := fmt.Sprintf("G%02dN%02d", group, node)
					got, found, err := incrementalValue.FieldWithContext(name, NewEvaluationContext())
					if err != nil || !found {
						t.Fatalf("incremental %s: found=%v err=%v", name, found, err)
					}
					want, found, err := fullValue.FieldWithContext(name, NewEvaluationContext())
					if err != nil || !found {
						t.Fatalf("full %s: found=%v err=%v", name, found, err)
					}
					if got.String() != want.String() {
						t.Fatalf("%s incremental=%s full=%s", name, got.String(), want.String())
					}
				}
			}
		})
	}
}
