package semantic

import (
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestStaticTypeValueCycleDiagnosticDeduplicatesAcrossSchemaConsumers(t *testing.T) {
	source := `let
		columnType = aliasType,
		aliasType = columnType
	in {
		Table.TransformColumnTypes(Table.FromRecords({[ID = 1]}), {{"ID", columnType}}),
		Table.TransformColumnTypes(Table.FromRecords({[ID = 2]}), {{"ID", aliasType}})
	}`

	program, parseDiagnostics := parser.Parse(source)
	if len(parseDiagnostics) != 0 {
		t.Fatalf("parse diagnostics: %#v", parseDiagnostics)
	}
	registry, err := StandardLibraryRegistry()
	if err != nil {
		t.Fatal(err)
	}

	inferred := InferTypes(program, ResolveWithRegistry(program, registry))
	var cycleDiagnostics []Diagnostic
	for _, diagnostic := range inferred.Diagnostics {
		if diagnostic.Code == DiagnosticStaticTypeValueCycle {
			cycleDiagnostics = append(cycleDiagnostics, diagnostic)
		}
	}
	if len(cycleDiagnostics) != 1 {
		t.Fatalf("cycle diagnostics = %#v, want exactly one diagnostic for the alias declaration", cycleDiagnostics)
	}
	if len(cycleDiagnostics[0].Related) == 0 {
		t.Fatal("cycle diagnostic must retain related alias locations")
	}
	wantAnchor := strings.Index(source, "aliasType")
	if got := cycleDiagnostics[0].Span.Start.Offset; got != wantAnchor {
		t.Fatalf("cycle diagnostic anchor = %d, want earliest alias declaration expression at %d", got, wantAnchor)
	}
}

func TestStaticTypeValueCycleDiagnosticRetainsIntermediateAliasLocations(t *testing.T) {
	source := `let
		firstType = secondType,
		secondType = thirdType,
		thirdType = firstType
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
	for _, diagnostic := range inferred.Diagnostics {
		if diagnostic.Code != DiagnosticStaticTypeValueCycle {
			continue
		}
		if len(diagnostic.Related) < 2 {
			t.Fatalf("cycle diagnostic has %d related locations, want both intermediate aliases: %#v", len(diagnostic.Related), diagnostic)
		}
		return
	}
	t.Fatalf("missing static type-value cycle diagnostic: %#v", inferred.Diagnostics)
}
