package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/ast"
)

func assertSessionGraphUsesProgramSnapshot(t *testing.T, session *EvaluationSession, sourceProgram *ast.Program) {
	t.Helper()
	if session == nil || session.program == nil || session.dependencyGraph == nil {
		t.Fatal("session is missing program snapshot or dependency graph")
	}
	if len(session.program.Sections) != 1 || len(session.program.Sections[0].Members) != 2 {
		t.Fatalf("session program shape = %#v", session.program)
	}
	section := session.program.Sections[0]
	a, b := section.Members[0], section.Members[1]
	if a == sourceProgram.Sections[0].Members[0] || b == sourceProgram.Sections[0].Members[1] {
		t.Fatal("session program aliases caller-owned AST declarations")
	}
	node := session.dependencyGraph.Nodes[b]
	if node == nil || node.Member != b {
		t.Fatal("dependency graph node does not point at session-generation declaration")
	}
	if len(node.Dependencies) != 1 || node.Dependencies[0] != a {
		t.Fatal("dependency graph edge does not resolve to session-generation declaration")
	}
	if _, exists := session.dependencyGraph.Nodes[sourceProgram.Sections[0].Members[0]]; exists {
		t.Fatal("dependency graph contains a caller-owned source declaration")
	}
}

func TestEvaluationSessionProgramAndDependencyGraphShareOneSnapshotGeneration(t *testing.T) {
	source := parseSessionProgram(t, `section Main; shared A = 1; shared B = A + 1;`)
	session, err := NewEvaluationSession(nil, source, NewEnvironment(nil), 1)
	if err != nil {
		t.Fatal(err)
	}
	assertSessionGraphUsesProgramSnapshot(t, session, source)

	changedSource := parseSessionProgram(t, `section Main; shared A = 5; shared B = A + 2;`)
	child, _, _, err := NewIncrementalEvaluationSessionWithOptions(
		session, changedSource, NewEnvironment(nil), 2,
		EvaluationSessionOptions{MaxCacheHistoryVersions: 0},
	)
	if err != nil {
		t.Fatal(err)
	}
	assertSessionGraphUsesProgramSnapshot(t, child, changedSource)
	if child.program.Sections[0].Members[0] == session.program.Sections[0].Members[0] {
		t.Fatal("incremental child reused the parent's AST declaration pointer")
	}
}
