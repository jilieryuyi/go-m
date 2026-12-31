package semantic

import (
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestStandardLibraryRegistryProvidesGenericListSignatures(t *testing.T) {
	registry, err := StandardLibraryRegistry()
	if err != nil { t.Fatal(err) }
	if registry.Version() != "go-m-standard-library-generic-v16" {
		t.Fatalf("registry version = %q", registry.Version())
	}

	cases := []struct {
		source string
		want string
	}{
		{`List.Transform({1, 2}, each _ + 1)`, "list<number>"},
		{`List.Transform({1, 2}, each "item")`, "list<text>"},
		{`List.Select({1, 2}, each _ > 1)`, "list<number>"},
		{`List.Accumulate({1, 2}, 0, (state, current) => state + current)`, "number"},
		{`List.Accumulate({"a", "b"}, "", (state, current) => state & current)`, "text"},
	}
	for _, test := range cases {
		program, diagnostics := parser.Parse(test.source)
		if len(diagnostics) != 0 { t.Fatalf("%s parse diagnostics = %v", test.source, diagnostics) }
		inferred := InferTypes(program, ResolveWithRegistry(program, registry))
		if got := inferred.Types[program.Expression].String(); got != test.want {
			t.Errorf("%s: type = %s, want %s; diagnostics=%#v", test.source, got, test.want, inferred.Diagnostics)
		}
		if len(inferred.Diagnostics) != 0 {
			t.Errorf("%s: diagnostics = %#v", test.source, inferred.Diagnostics)
		}
	}
}

func TestStandardLibraryRegistryPublishesRowPreservingTableSignatures(t *testing.T) {
	registry, err := StandardLibraryRegistry()
	if err != nil { t.Fatal(err) }
	for _, name := range []string{"Table.SelectRows", "Table.StopFolding", "Table.View", "Table.TransformRows", "Table.ToRecords", "Table.FromRecords"} {
		descriptor, ok := registry.Lookup(name)
		if !ok || descriptor.Signature == nil {
			t.Fatalf("missing typed builtin %s", name)
		}
		if descriptor.Signature.Kind != TypeFunction {
			t.Fatalf("%s signature kind = %v", name, descriptor.Signature.Kind)
		}
	}
	selectRows, _ := registry.Lookup("Table.SelectRows")
	signature := selectRows.Signature
	if signature.Return == nil || signature.Return.Kind != TypeTable || signature.Return.Row == nil || signature.Return.Row.Kind != TypeVariable || signature.Return.Row.Name != "T" {
		t.Fatalf("Table.SelectRows must preserve its generic row variable: %#v", signature)
	}
	transformRows, _ := registry.Lookup("Table.TransformRows")
	if transformRows.Signature.Return == nil || transformRows.Signature.Return.Kind != TypeList {
		t.Fatalf("Table.TransformRows result = %#v, want list<U>", transformRows.Signature.Return)
	}
}

func TestStandardLibraryRegistryLookupReturnsDetachedSignatures(t *testing.T) {
	registry, err := StandardLibraryRegistry()
	if err != nil { t.Fatal(err) }
	first, ok := registry.Lookup("List.Transform")
	if !ok { t.Fatal("List.Transform not registered") }
	first.Signature.Parameters[0].Type.Item.Name = "corrupted"
	second, ok := registry.Lookup("List.Transform")
	if !ok { t.Fatal("List.Transform not registered on second lookup") }
	if second.Signature.Parameters[0].Type.Item.Name != "T" {
		t.Fatalf("registry signature was mutated through lookup: %#v", second.Signature.Parameters[0].Type)
	}
}

func TestStandardLibraryRegistryIncludesExpandedTableBuiltins(t *testing.T) {
	registry, err := StandardLibraryRegistry()
	if err != nil { t.Fatal(err) }
	for _, name := range []string{"Table.StopFolding", "Table.View", "Table.TransformColumns", "Table.TransformColumnTypes", "Table.ReorderColumns", "Table.AddIndexColumn", "Table.ExpandRecordColumn", "Table.ExpandListColumn", "Table.NestedJoin", "Table.Join", "Table.Combine", "Table.Group"} {
		descriptor, ok := registry.Lookup(name)
		if !ok { t.Errorf("missing builtin %s", name); continue }
		if descriptor.Signature == nil || descriptor.Signature.Kind != TypeFunction {
			t.Errorf("builtin %s has no function signature", name)
		}
	}
}

func TestStandardLibraryRegistryInfersTableStopFoldingAsRowPreserving(t *testing.T) {
	registry, err := StandardLibraryRegistry()
	if err != nil { t.Fatal(err) }
	program, diagnostics := parser.Parse(`Table.StopFolding(Table.FromRecords({[id = 1, name = "a"]}))`)
	if len(diagnostics) != 0 { t.Fatalf("parse diagnostics = %v", diagnostics) }
	resolution := ResolveWithRegistry(program, registry)
	inferred := InferTypes(program, resolution)
	if len(inferred.Diagnostics) != 0 {
		t.Fatalf("inference diagnostics = %#v", inferred.Diagnostics)
	}
	got := inferred.Types[program.Expression]
	if got.Kind != TypeTable || got.Row == nil || got.Row.Kind != TypeRecord {
		t.Fatalf("inferred type = %s, want table<record>", got.String())
	}
}

func TestStandardLibraryRegistryInfersTableViewAsRowPreserving(t *testing.T) {
	registry, err := StandardLibraryRegistry()
	if err != nil { t.Fatal(err) }
	program, diagnostics := parser.Parse(`Table.View(Table.FromRecords({[id = 1, name = "a"]}), [])`)
	if len(diagnostics) != 0 { t.Fatalf("parse diagnostics = %v", diagnostics) }
	resolution := ResolveWithRegistry(program, registry)
	inferred := InferTypes(program, resolution)
	if len(inferred.Diagnostics) != 0 {
		t.Fatalf("inference diagnostics = %#v", inferred.Diagnostics)
	}
	got := inferred.Types[program.Expression]
	if got.Kind != TypeTable || got.Row == nil || got.Row.Kind != TypeRecord {
		t.Fatalf("inferred type = %s, want table<record>", got.String())
	}
}
