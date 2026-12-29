package semantic

import (
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestStaticTypeValueCycleAcrossSections(t *testing.T) {
	source := `section Types;
shared First = Second;
shared Second = First;
section Query;
shared Result = Table.TransformColumnTypes(
	Table.FromRecords({[ID = 1]}),
	{{"ID", Types!First}}
);`

	program, parseDiagnostics := parser.Parse(source)
	if len(parseDiagnostics) != 0 {
		t.Fatalf("parse diagnostics: %#v", parseDiagnostics)
	}
	registry, err := StandardLibraryRegistry()
	if err != nil {
		t.Fatal(err)
	}

	resolution := ResolveWithRegistry(program, registry)
	inferred := InferTypes(program, resolution)
	var cycles []Diagnostic
	for _, diagnostic := range inferred.Diagnostics {
		if diagnostic.Code == DiagnosticStaticTypeValueCycle {
			cycles = append(cycles, diagnostic)
		}
	}
	if len(cycles) != 1 {
		t.Fatalf("cycle diagnostics = %#v, want one cross-section alias cycle", inferred.Diagnostics)
	}
	if len(cycles[0].Related) == 0 {
		t.Fatal("cross-section cycle diagnostic lost related alias locations")
	}
}

func TestStaticTypeValueCacheDoesNotRetainCycleResults(t *testing.T) {
	source := `let
		firstType = secondType,
		secondType = firstType
	in Table.TransformColumnTypes(
		Table.FromRecords({[ID = 1]}),
		{{"ID", firstType}}
	)`

	program, parseDiagnostics := parser.Parse(source)
	if len(parseDiagnostics) != 0 {
		t.Fatalf("parse diagnostics: %#v", parseDiagnostics)
	}
	registry, err := StandardLibraryRegistry()
	if err != nil {
		t.Fatal(err)
	}
	inferred := InferTypes(program, ResolveWithRegistry(program, registry))
	cycles := 0
	for _, diagnostic := range inferred.Diagnostics {
		if diagnostic.Code == DiagnosticStaticTypeValueCycle {
			cycles++
		}
	}
	if cycles != 1 {
		t.Fatalf("cycle diagnostic count = %d, want 1; diagnostics=%#v", cycles, inferred.Diagnostics)
	}
}
