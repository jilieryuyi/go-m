package semantic

import "testing"

func TestAnalysisResultDiagnosticsSnapshotIsDetached(t *testing.T) {
	program := parseProgramForResolution(t, "section Main; A = 1; A = 2;")
	result := AnalyzeProgram(program, nil)
	if len(result.Diagnostics) == 0 {
		t.Fatal("expected duplicate declaration diagnostic")
	}
	snapshot := result.DiagnosticsSnapshot()
	if len(snapshot) != len(result.Diagnostics) {
		t.Fatalf("snapshot length = %d, want %d", len(snapshot), len(result.Diagnostics))
	}
	if len(snapshot[0].Related) == 0 {
		t.Fatal("expected related declaration information")
	}
	originalMessage := result.Diagnostics[0].Message
	originalRelated := result.Diagnostics[0].Related[0].Message
	snapshot[0].Message = "changed"
	snapshot[0].Related[0].Message = "changed related information"
	if result.Diagnostics[0].Message != originalMessage {
		t.Fatal("mutating diagnostic snapshot changed original message")
	}
	if result.Diagnostics[0].Related[0].Message != originalRelated {
		t.Fatal("mutating diagnostic snapshot changed nested related information")
	}
	if got := (*AnalysisResult)(nil).DiagnosticsSnapshot(); got != nil {
		t.Fatalf("nil receiver snapshot = %#v, want nil", got)
	}
}
