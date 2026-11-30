package semantic

import (
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestBuildSemanticModelIndexesForwardDeclarations(t *testing.T) {
	program := parseProgramForResolution(t, "section Consumer; Result = Provider!Answer; section Provider; shared Answer = 42;")
	model := BuildSemanticModel(program)
	if model.Sections["Provider"] == nil { t.Fatal("forward section declaration missing from index") }
	provider := model.Sections["Provider"]
	if model.Members[provider]["Answer"] == nil { t.Fatal("member declaration missing from section index") }
	if got := model.Shared["Answer"]; len(got) != 1 || got[0].Declaration != model.Members[provider]["Answer"] {
		t.Fatalf("shared index = %#v; want exact declaration", got)
	}
	if len(model.Diagnostics) != 0 { t.Fatalf("model diagnostics = %#v", model.Diagnostics) }
}

func TestAnalyzeAndResolveShareSemanticModel(t *testing.T) {
	program, diagnostics := parser.Parse("section Main; A = 1; B = A;")
	if len(diagnostics) != 0 { t.Fatalf("parse diagnostics = %v", diagnostics) }
	resolution := Resolve(program)
	if resolution.Model == nil { t.Fatal("resolution did not expose semantic model") }
	if resolution.Model.Program != program { t.Fatal("resolution model references a different program") }
	if got := Analyze(program); len(got) != len(resolution.Model.Diagnostics) {
		t.Fatalf("Analyze diagnostics = %#v; model diagnostics = %#v", got, resolution.Model.Diagnostics)
	}
}

func TestBuildSemanticModelNilProgram(t *testing.T) {
	model := BuildSemanticModel(nil)
	if model == nil || model.Program != nil || len(model.Sections) != 0 || len(model.Diagnostics) != 0 {
		t.Fatalf("nil model = %#v", model)
	}
}
