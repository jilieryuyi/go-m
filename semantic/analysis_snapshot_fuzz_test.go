package semantic

import (
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

// FuzzAnalysisSnapshotValidate checks that parser-produced semantic snapshots
// remain internally consistent across a varied set of valid M programs.
func FuzzAnalysisSnapshotValidate(f *testing.F) {
	seeds := []string{
		"section Main; A = 1; B = A;",
		"section Provider; shared Base = 40; section Consumer; Result = Provider!Base + 2;",
		"section Main; Result = let x = 1, f = (n) => x + n in f(2);",
		"section Main; Result = if true then [1, 2, 3] else [4];",
		"section Main; Result = [A = 1, B = 2];",
		"section Main; Result = try error \"failure\" otherwise 0;",
		"section Main; A = B; B = A;",
		"section Main; Result = (x as number) => x + 1;",
	}
	for _, seed := range seeds {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, source string) {
		if len(source) > 32*1024 {
			t.Skip()
		}
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Skip()
		}
		result := AnalyzeProgramWithDependencies(program, nil)
		if result == nil {
			t.Fatal("analysis returned nil for a parsed program")
		}
		if err := result.Validate(); err != nil {
			t.Fatalf("fresh analysis failed validation: %v", err)
		}
		snapshot := result.Snapshot()
		if err := snapshot.Validate(); err != nil {
			t.Fatalf("analysis snapshot failed validation: %v", err)
		}
		if snapshot.Model != snapshot.Resolution.Model {
			t.Fatal("snapshot model/resolution identity diverged")
		}
		if snapshot.Dependencies == result.Dependencies {
			t.Fatal("snapshot shares mutable dependency graph container")
		}
		if snapshot.Dependencies != nil && result.Dependencies != nil &&
			snapshot.Dependencies.SnapshotVersion() != result.Dependencies.SnapshotVersion() {
			t.Fatal("snapshot changed logical dependency graph version")
		}
	})
}
