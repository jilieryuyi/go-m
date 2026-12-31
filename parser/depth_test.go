package parser

import (
	"strings"
	"testing"
)

func TestParserBoundsExpressionNesting(t *testing.T) {
	source := strings.Repeat("(", MaxParseDepth+32) + "1" + strings.Repeat(")", MaxParseDepth+32)
	_, diagnostics := Parse(source)
	if len(diagnostics) == 0 {
		t.Fatal("expected a nesting-depth diagnostic")
	}
	found := false
	for _, diagnostic := range diagnostics {
		if strings.Contains(diagnostic.Message, "maximum parser nesting depth") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("missing nesting-depth diagnostic: %v", diagnostics)
	}
}

func TestParserBoundsTypeNesting(t *testing.T) {
	source := "type " + strings.Repeat("nullable ", MaxParseDepth+32) + "number"
	_, diagnostics := Parse(source)
	if len(diagnostics) == 0 {
		t.Fatal("expected a type nesting-depth diagnostic")
	}
	found := false
	for _, diagnostic := range diagnostics {
		if strings.Contains(diagnostic.Message, "maximum parser nesting depth") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("missing type nesting-depth diagnostic: %v", diagnostics)
	}
}

func TestParserAcceptsNestingAtOrdinaryDepth(t *testing.T) {
	source := strings.Repeat("(", 64) + "1 + 2" + strings.Repeat(")", 64)
	if _, diagnostics := Parse(source); len(diagnostics) != 0 {
		t.Fatalf("ordinary nested expression rejected: %v", diagnostics)
	}
}
