package parser

import (
	"strings"
	"testing"
)

func TestParserRejectsDuplicateIdentifiersInLocalDeclarations(t *testing.T) {
	tests := []struct {
		name    string
		source  string
		message string
	}{
		{name: "let binding", source: "let value = 1, value = 2 in value", message: "duplicate let binding"},
		{name: "function parameter", source: "(value, other, value) => value", message: "duplicate function parameter"},
		{name: "record field", source: "[value = 1, value = 2]", message: "duplicate record field"},
		{name: "named invocation argument", source: "f(value = 1, value = 2)", message: "duplicate named argument"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			program, diagnostics := Parse(tt.source)
			if program == nil || program.Expression == nil {
				t.Fatalf("Parse(%q) returned no expression", tt.source)
			}
			for _, diagnostic := range diagnostics {
				if strings.Contains(diagnostic.Message, tt.message) {
					return
				}
			}
			t.Fatalf("Parse(%q) diagnostics = %v, want %q", tt.source, diagnostics, tt.message)
		})
	}
}

func TestParserDuplicateIdentifierDiagnosticsAreDeterministic(t *testing.T) {
	source := "let item = 1, item = 2 in [item = 3, item = 4]"
	_, first := Parse(source)
	_, second := Parse(source)
	if len(first) != len(second) {
		t.Fatalf("diagnostic counts differ: %d != %d", len(first), len(second))
	}
	for i := range first {
		if first[i] != second[i] {
			t.Fatalf("diagnostic %d differs: %#v != %#v", i, first[i], second[i])
		}
	}
	if len(first) != 2 {
		t.Fatalf("got %d diagnostics, want 2: %v", len(first), first)
	}
}
