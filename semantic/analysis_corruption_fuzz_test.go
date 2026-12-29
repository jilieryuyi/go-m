package semantic

import (
	"testing"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/parser"
)

// FuzzAnalysisResultValidationRejectsCorruption mutates only a detached
// analysis snapshot and verifies that each supported corruption is detected.
func FuzzAnalysisResultValidationRejectsCorruption(f *testing.F) {
	f.Add("section Main; A = 1; B = A;", uint8(0))
	f.Add("section Main; A = 1; B = A;", uint8(1))
	f.Add("section Main; A = 1; B = A;", uint8(2))
	f.Add("section Main; A = 1; B = A;", uint8(3))
	f.Add("section Main; A = 1; B = A;", uint8(4))
	f.Add("section Provider; shared A = 1; section Main; B = Provider!A;", uint8(2))

	f.Fuzz(func(t *testing.T, source string, mode uint8) {
		if len(source) > 32*1024 {
			t.Skip()
		}
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Skip()
		}
		original := AnalyzeProgram(program, nil)
		if original == nil || original.Validate() != nil {
			t.Skip()
		}
		corrupted := original.Snapshot()
		var identifier *ast.Identifier
		var binding *Binding
		for node, candidate := range corrupted.Resolution.NodeBindings {
			if id, ok := node.(*ast.Identifier); ok && candidate != nil {
				identifier, binding = id, candidate
				break
			}
		}
		if identifier == nil || binding == nil {
			t.Skip()
		}

		switch mode % 5 {
		case 0:
			delete(corrupted.Resolution.NodeBindings, identifier)
		case 1:
			binding.Node = nil
		case 2:
			binding.Symbol = nil
		case 3:
			binding.Scope = nil
		case 4:
			delete(corrupted.Resolution.Bindings, identifier)
		}
		if err := corrupted.Validate(); err == nil {
			t.Fatalf("Validate accepted corruption mode %d", mode%5)
		}
		if err := original.Validate(); err != nil {
			t.Fatalf("corrupting a snapshot changed the source result: %v", err)
		}
	})
}
