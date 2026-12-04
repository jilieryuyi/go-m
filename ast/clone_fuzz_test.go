package ast_test

import (
	"testing"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/parser"
)

// FuzzCloneParsedProgram ensures every AST shape the parser can produce is
// accepted by the deep-clone boundary. Semantic validity is not required:
// malformed source may still produce a partial Program with diagnostics.
func FuzzCloneParsedProgram(f *testing.F) {
	for _, source := range []string{
		"1 + 2",
		"let x = {1, 2} in x",
		"each [Value = _]",
		"section Demo; shared Result = 42;",
		"type number",
		"try error \"failure\" otherwise 0",
		"([A = 1])[A]",
	} {
		f.Add(source)
	}

	f.Fuzz(func(t *testing.T, source string) {
		program, _ := parser.Parse(source)
		if program == nil {
			return
		}
		clone := ast.CloneProgram(program)
		if clone == nil {
			t.Fatal("CloneProgram returned nil for non-nil parser result")
		}
		if clone == program {
			t.Fatal("CloneProgram returned original Program pointer")
		}
	})
}
