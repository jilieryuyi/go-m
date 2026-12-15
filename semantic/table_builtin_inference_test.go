package semantic

import (
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func inferWithStandardLibrary(t *testing.T, source string) Type {
	t.Helper()
	program, parseDiagnostics := parser.Parse(source)
	if len(parseDiagnostics) != 0 {
		t.Fatalf("parse %q: %#v", source, parseDiagnostics)
	}
	registry, err := StandardLibraryRegistry()
	if err != nil {
		t.Fatal(err)
	}
	resolution := ResolveWithRegistry(program, registry)
	inferred := InferTypes(program, resolution)
	if len(inferred.Diagnostics) != 0 {
		t.Fatalf("infer %q: %#v", source, inferred.Diagnostics)
	}
	return inferred.Types[program.Expression]
}

func TestTableBuiltinInferenceSelectsStaticColumns(t *testing.T) {
	got := inferWithStandardLibrary(t, `Table.SelectColumns(Table.FromRecords({[ID = 1, Name = "Ada", Active = true]}), {"Name", "ID"})`)
	want := "table<record{Name: text, ID: number}>"
	if got.String() != want {
		t.Fatalf("type = %s, want %s", got.String(), want)
	}
}

func TestTableBuiltinInferenceRemovesStaticColumns(t *testing.T) {
	got := inferWithStandardLibrary(t, `Table.RemoveColumns(Table.FromRecords({[ID = 1, Name = "Ada", Active = true]}), {"Active"})`)
	want := "table<record{ID: number, Name: text}>"
	if got.String() != want {
		t.Fatalf("type = %s, want %s", got.String(), want)
	}
}

func TestTableBuiltinInferenceRenamesStaticColumns(t *testing.T) {
	got := inferWithStandardLibrary(t, `Table.RenameColumns(Table.FromRecords({[ID = 1, Name = "Ada"]}), {{"Name", "Label"}})`)
	want := "table<record{ID: number, Label: text}>"
	if got.String() != want {
		t.Fatalf("type = %s, want %s", got.String(), want)
	}
}

func TestTableBuiltinInferenceAddsColumnFromGeneratorReturnType(t *testing.T) {
	got := inferWithStandardLibrary(t, `Table.AddColumn(Table.FromRecords({[ID = 1, Name = "Ada"]}), "Score", each [ID] + 10)`)
	want := "table<record{ID: number, Name: text, Score: number}>"
	if got.String() != want {
		t.Fatalf("type = %s, want %s", got.String(), want)
	}
}

func TestTableBuiltinInferenceKeepsConservativeTypeForDynamicColumns(t *testing.T) {
	got := inferWithStandardLibrary(t, `let columns = {"Name"} in Table.SelectColumns(Table.FromRecords({[ID = 1, Name = "Ada"]}), columns)`)
	want := "table<record{ID: number, Name: text}>"
	if got.String() != want {
		t.Fatalf("dynamic columns should preserve the generic source schema, got %s", got.String())
	}
}

func TestTableBuiltinInferenceRejectsUnknownStaticColumn(t *testing.T) {
	program, diagnostics := parser.Parse(`Table.SelectColumns(Table.FromRecords({[ID = 1]}), {"Missing"})`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics: %#v", diagnostics)
	}
	registry, err := StandardLibraryRegistry()
	if err != nil {
		t.Fatal(err)
	}
	inferred := InferTypes(program, ResolveWithRegistry(program, registry))
	if inferred.Types[program.Expression].Kind != TypeUnknown {
		t.Fatalf("invalid static projection type = %s, want unknown", inferred.Types[program.Expression].String())
	}
	if len(inferred.Diagnostics) != 1 || inferred.Diagnostics[0].Code != DiagnosticTypeMismatch {
		t.Fatalf("diagnostics = %#v, want one schema inference diagnostic", inferred.Diagnostics)
	}
}

func TestTableBuiltinInferenceAcceptsRuntimeOptionalArguments(t *testing.T) {
	got := inferWithStandardLibrary(t, `Table.SelectColumns(Table.FromRecords({[ID = 1, Name = "Ada"]}), {"Name"}, 0)`)
	want := "table<record{Name: text}>"
	if got.String() != want {
		t.Fatalf("type = %s, want %s", got.String(), want)
	}
}

func TestTableAddColumnHonorsDeclaredColumnType(t *testing.T) {
	got := inferWithStandardLibrary(t, `Table.AddColumn(Table.FromRecords({[ID = 1]}), "Score", each [ID] + 10, type number)`)
	want := "table<record{ID: number, Score: number}>"
	if got.String() != want {
		t.Fatalf("type = %s, want %s", got.String(), want)
	}
}

func TestTableAddColumnRejectsIncompatibleDeclaredColumnType(t *testing.T) {
	program, diagnostics := parser.Parse(`Table.AddColumn(Table.FromRecords({[ID = 1]}), "Score", each [ID] + 10, type text)`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics: %#v", diagnostics)
	}
	registry, err := StandardLibraryRegistry()
	if err != nil {
		t.Fatal(err)
	}
	inferred := InferTypes(program, ResolveWithRegistry(program, registry))
	if inferred.Types[program.Expression].Kind != TypeUnknown {
		t.Fatalf("incompatible declared type result = %s, want unknown", inferred.Types[program.Expression].String())
	}
	if len(inferred.Diagnostics) != 1 {
		t.Fatalf("diagnostics = %#v, want one type diagnostic", inferred.Diagnostics)
	}
}

func TestTableBuiltinInferenceTransformsColumnTypes(t *testing.T) {
	got := inferWithStandardLibrary(t, `Table.TransformColumnTypes(Table.FromRecords({[ID = 1, Name = "Ada"]}), {{"ID", type text}})`)
	want := "table<record{ID: text, Name: text}>"
	if got.String() != want {
		t.Fatalf("type = %s, want %s", got.String(), want)
	}
}

func TestTableBuiltinInferenceReordersColumns(t *testing.T) {
	got := inferWithStandardLibrary(t, `Table.ReorderColumns(Table.FromRecords({[ID = 1, Name = "Ada", Active = true]}), {"Name", "ID"})`)
	want := "table<record{Name: text, ID: number, Active: logical}>"
	if got.String() != want {
		t.Fatalf("type = %s, want %s", got.String(), want)
	}
}

func TestTableBuiltinInferenceAddsIndexColumn(t *testing.T) {
	got := inferWithStandardLibrary(t, `Table.AddIndexColumn(Table.FromRecords({[ID = 1]}), "Index", 1, 2)`)
	want := "table<record{ID: number, Index: number}>"
	if got.String() != want {
		t.Fatalf("type = %s, want %s", got.String(), want)
	}
}

func TestTableBuiltinInferenceHonorsMissingFieldIgnore(t *testing.T) {
	got := inferWithStandardLibrary(t, `Table.SelectColumns(Table.FromRecords({[ID = 1]}), {"ID", "Missing"}, MissingField.Ignore)`)
	want := "table<record{ID: number}>"
	if got.String() != want {
		t.Fatalf("type = %s, want %s", got.String(), want)
	}
}

func TestTableBuiltinInferenceHonorsMissingFieldUseNull(t *testing.T) {
	got := inferWithStandardLibrary(t, `Table.SelectColumns(Table.FromRecords({[ID = 1]}), {"ID", "Missing"}, MissingField.UseNull)`)
	want := "table<record{ID: number, Missing: any}>"
	if got.String() != want {
		t.Fatalf("type = %s, want %s", got.String(), want)
	}
}

func TestTableBuiltinInferenceTransformMissingFieldIgnore(t *testing.T) {
	got := inferWithStandardLibrary(t, `Table.TransformColumnTypes(Table.FromRecords({[ID = 1]}), {{"Missing", type text}}, null, MissingField.Ignore)`)
	want := "table<record{ID: number}>"
	if got.String() != want {
		t.Fatalf("type = %s, want %s", got.String(), want)
	}
}

func TestTableBuiltinInferenceExpandsRecordColumn(t *testing.T) {
	got := inferWithStandardLibrary(t, `Table.ExpandRecordColumn(Table.FromRecords({[ID = 1, Meta = [Code = "A", Rank = 2], Tags = {"x"}]}), "Meta", {"Code", "Rank"}, {"MetaCode", "MetaRank"})`)
	want := "table<record{ID: number, MetaCode: text, MetaRank: number, Tags: list<text>}>"
	if got.String() != want {
		t.Fatalf("type = %s, want %s", got.String(), want)
	}
}

func TestTableBuiltinInferenceExpandsListColumn(t *testing.T) {
	got := inferWithStandardLibrary(t, `Table.ExpandListColumn(Table.FromRecords({[ID = 1, Tags = {"x", "y"}]}), "Tags")`)
	want := "table<record{ID: number, Tags: text}>"
	if got.String() != want {
		t.Fatalf("type = %s, want %s", got.String(), want)
	}
}

func TestTableBuiltinInferenceRejectsExpansionOfWrongColumnKind(t *testing.T) {
	program, diagnostics := parser.Parse(`Table.ExpandRecordColumn(Table.FromRecords({[ID = 1]}), "ID", {"Code"})`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics: %#v", diagnostics)
	}
	registry, err := StandardLibraryRegistry()
	if err != nil {
		t.Fatal(err)
	}
	inferred := InferTypes(program, ResolveWithRegistry(program, registry))
	if inferred.Types[program.Expression].Kind != TypeUnknown {
		t.Fatalf("type = %s, want unknown", inferred.Types[program.Expression])
	}
	if len(inferred.Diagnostics) == 0 {
		t.Fatal("expected schema diagnostic")
	}
}

func TestTableBuiltinInferenceUsesMTypeConstants(t *testing.T) {
	got := inferWithStandardLibrary(t, `Table.TransformColumnTypes(Table.FromRecords({[ID = 1, Name = "Ada"]}), {{"Name", Int64.Type}})`)
	want := "table<record{ID: number, Name: number}>"
	if got.String() != want {
		t.Fatalf("type = %s, want %s", got.String(), want)
	}
}

func TestTableAddIndexColumnHonorsMTypeConstant(t *testing.T) {
	got := inferWithStandardLibrary(t, `Table.AddIndexColumn(Table.FromRecords({[ID = 1]}), "Index", 0, 1, Int64.Type)`)
	want := "table<record{ID: number, Index: number}>"
	if got.String() != want {
		t.Fatalf("type = %s, want %s", got.String(), want)
	}
}

func TestTableBuiltinInferenceNestedJoin(t *testing.T) {
	got := inferWithStandardLibrary(t, `Table.NestedJoin(Table.FromRecords({[ID = 1, Name = "Ada"]}), {"ID"}, Table.FromRecords({[ID = 1, Score = 99]}), {"ID"}, "Matches")`)
	want := "table<record{ID: number, Name: text, Matches: table<record{ID: number, Score: number}>}>"
	if got.String() != want {
		t.Fatalf("type = %s, want %s", got.String(), want)
	}
}

func TestTableBuiltinInferenceJoin(t *testing.T) {
	got := inferWithStandardLibrary(t, `Table.Join(Table.FromRecords({[ID = 1, Name = "Ada"]}), {"ID"}, Table.FromRecords({[ID = 1, Score = 99]}), {"ID"})`)
	want := "table<record{ID: number, Name: text, Score: number}>"
	if got.String() != want {
		t.Fatalf("type = %s, want %s", got.String(), want)
	}
}

func TestTableBuiltinInferenceJoinRejectsColumnCollision(t *testing.T) {
	program, diagnostics := parser.Parse(`Table.Join(Table.FromRecords({[ID = 1, Name = "Ada"]}), {"ID"}, Table.FromRecords({[ID = 1, Name = "Bob"]}), {"ID"})`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics: %#v", diagnostics)
	}
	registry, err := StandardLibraryRegistry()
	if err != nil {
		t.Fatal(err)
	}
	inferred := InferTypes(program, ResolveWithRegistry(program, registry))
	if inferred.Types[program.Expression].Kind != TypeUnknown {
		t.Fatalf("type = %s, want unknown", inferred.Types[program.Expression])
	}
	if len(inferred.Diagnostics) == 0 {
		t.Fatal("expected duplicate output column diagnostic")
	}
}

func TestTableBuiltinInferenceCombine(t *testing.T) {
	got := inferWithStandardLibrary(t, `Table.Combine({Table.FromRecords({[ID = 1, Name = "Ada"]}), Table.FromRecords({[ID = 2, Active = true]})})`)
	want := "table<record{ID: number, optional Name: text?, optional Active: logical?}>"
	if got.String() != want {
		t.Fatalf("type = %s, want %s", got.String(), want)
	}
}

func TestTableBuiltinInferenceCombineWithExplicitColumns(t *testing.T) {
	got := inferWithStandardLibrary(t, `Table.Combine({Table.FromRecords({[ID = 1, Name = "Ada"]}), Table.FromRecords({[ID = 2, Active = true]})}, {"Name", "ID", "Missing"})`)
	want := "table<record{optional Name: text?, ID: number, optional Missing: any}>"
	if got.String() != want {
		t.Fatalf("type = %s, want %s", got.String(), want)
	}
}

func TestTableBuiltinInferenceGroupWithDeclaredAggregationType(t *testing.T) {
	got := inferWithStandardLibrary(t, `Table.Group(Table.FromRecords({[Category = "A", Amount = 10]}), {"Category"}, {{"Total", each 1, Int64.Type}})`)
	want := "table<record{Category: text, Total: number}>"
	if got.String() != want {
		t.Fatalf("type = %s, want %s", got.String(), want)
	}
}

func TestTableBuiltinInferenceTransformsColumns(t *testing.T) {
	got := inferWithStandardLibrary(t, `Table.TransformColumns(Table.FromRecords({[ID = 1, Name = "Ada", Active = true]}), {{"ID", each _ & ""}, {"Active", each if _ then 1 else 0}})`)
	want := "table<record{ID: text, Name: text, Active: number}>"
	if got.String() != want {
		t.Fatalf("type = %s, want %s", got.String(), want)
	}
}

func TestTableBuiltinInferenceTransformColumnsHonorsDeclaredType(t *testing.T) {
	got := inferWithStandardLibrary(t, `Table.TransformColumns(Table.FromRecords({[ID = 1]}), {{"ID", each Text.From(_), type text}})`)
	want := "table<record{ID: text}>"
	if got.String() != want {
		t.Fatalf("type = %s, want %s", got.String(), want)
	}
}

func TestTableBuiltinInferenceTransformColumnsRejectsUnknownColumn(t *testing.T) {
	program, diagnostics := parser.Parse(`Table.TransformColumns(Table.FromRecords({[ID = 1]}), {{"Missing", each _}})`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics: %#v", diagnostics)
	}
	registry, err := StandardLibraryRegistry()
	if err != nil {
		t.Fatal(err)
	}
	inferred := InferTypes(program, ResolveWithRegistry(program, registry))
	if inferred.Types[program.Expression].Kind != TypeUnknown {
		t.Fatalf("type = %s, want unknown", inferred.Types[program.Expression])
	}
	if len(inferred.Diagnostics) == 0 {
		t.Fatal("expected schema diagnostic")
	}
}

func TestTableBuiltinInferenceTransformRows(t *testing.T) {
	got := inferWithStandardLibrary(t, `Table.TransformRows(Table.FromRecords({[ID = 1, Name = "Ada"]}), each [Label = Text.From([ID]) & ":" & [Name]])`)
	want := "list<record{Label: text}>"
	if got.String() != want {
		t.Fatalf("type = %s, want %s", got.String(), want)
	}
}

func TestTableBuiltinInferenceTransformRowsScalarResult(t *testing.T) {
	got := inferWithStandardLibrary(t, `Table.TransformRows(Table.FromRecords({[ID = 1]}), each [ID])`)
	want := "list<number>"
	if got.String() != want {
		t.Fatalf("type = %s, want %s", got.String(), want)
	}
}

func TestTableBuiltinInferenceTransformColumnsDefaultTransformation(t *testing.T) {
	got := inferWithStandardLibrary(t, `Table.TransformColumns(Table.FromRecords({[ID = 1, Name = "Ada", Active = true]}), {{"ID", each _ + 1}}, each _ & "")`)
	want := "table<record{ID: number, Name: text, Active: text}>"
	if got.String() != want {
		t.Fatalf("type = %s, want %s", got.String(), want)
	}
}

func TestTableBuiltinInferenceTransformColumnsDefaultOnly(t *testing.T) {
	got := inferWithStandardLibrary(t, `Table.TransformColumns(Table.FromRecords({[ID = 1, Name = "Ada"]}), {}, each _ & "")`)
	want := "table<record{ID: text, Name: text}>"
	if got.String() != want {
		t.Fatalf("type = %s, want %s", got.String(), want)
	}
}

func TestTableBuiltinInferenceTransformColumnsMissingFieldIgnore(t *testing.T) {
	got := inferWithStandardLibrary(t, `Table.TransformColumns(Table.FromRecords({[ID = 1]}), {{"Missing", each _ & ""}}, null, MissingField.Ignore)`)
	want := "table<record{ID: number}>"
	if got.String() != want {
		t.Fatalf("type = %s, want %s", got.String(), want)
	}
}

func TestTableBuiltinInferenceTransformColumnsMissingFieldUseNull(t *testing.T) {
	got := inferWithStandardLibrary(t, `Table.TransformColumns(Table.FromRecords({[ID = 1]}), {{"Missing", each _ & ""}}, null, MissingField.UseNull)`)
	want := "table<record{ID: number, Missing: text?}>"
	if got.String() != want {
		t.Fatalf("type = %s, want %s", got.String(), want)
	}
}

func TestTableBuiltinInferenceTransformColumnsMissingFieldError(t *testing.T) {
	program, diagnostics := parser.Parse(`Table.TransformColumns(Table.FromRecords({[ID = 1]}), {{"Missing", each _ & ""}}, null, MissingField.Error)`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse diagnostics: %#v", diagnostics)
	}
	registry, err := StandardLibraryRegistry()
	if err != nil {
		t.Fatal(err)
	}
	inferred := InferTypes(program, ResolveWithRegistry(program, registry))
	if inferred.Types[program.Expression].Kind != TypeUnknown {
		t.Fatalf("type = %s, want unknown", inferred.Types[program.Expression])
	}
	if len(inferred.Diagnostics) == 0 {
		t.Fatal("expected schema diagnostic")
	}
}

func TestTableTransformColumnsCallbackUsesSourceColumnType(t *testing.T) {
	program, parseDiagnostics := parser.Parse(`Table.TransformColumns(Table.FromRecords({[ID = 1]}), {{"ID", each if _ then 1 else 0}})`)
	if len(parseDiagnostics) != 0 {
		t.Fatalf("parse diagnostics: %#v", parseDiagnostics)
	}
	registry, err := StandardLibraryRegistry()
	if err != nil {
		t.Fatal(err)
	}
	inferred := InferTypes(program, ResolveWithRegistry(program, registry))
	if len(inferred.Diagnostics) == 0 {
		t.Fatal("expected logical-condition diagnostic for numeric column callback")
	}
	found := false
	for _, diagnostic := range inferred.Diagnostics {
		if strings.Contains(diagnostic.Message, "if condition must have type logical") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("diagnostics = %#v, want contextual callback condition diagnostic", inferred.Diagnostics)
	}
}

func TestTableTransformRowsCallbackUsesRecordRowType(t *testing.T) {
	program, parseDiagnostics := parser.Parse(`Table.TransformRows(Table.FromRecords({[ID = 1]}), each [Missing])`)
	if len(parseDiagnostics) != 0 {
		t.Fatalf("parse diagnostics: %#v", parseDiagnostics)
	}
	registry, err := StandardLibraryRegistry()
	if err != nil {
		t.Fatal(err)
	}
	inferred := InferTypes(program, ResolveWithRegistry(program, registry))
	found := false
	for _, diagnostic := range inferred.Diagnostics {
		if strings.Contains(diagnostic.Message, "record has no field named Missing") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("diagnostics = %#v, want missing record-field diagnostic", inferred.Diagnostics)
	}
}

func TestTableTransformColumnsDefaultCallbackUsesEachColumnType(t *testing.T) {
	program, parseDiagnostics := parser.Parse(`Table.TransformColumns(Table.FromRecords({[ID = 1, Active = true]}), {}, each if _ then 1 else 0)`)
	if len(parseDiagnostics) != 0 {
		t.Fatalf("parse diagnostics: %#v", parseDiagnostics)
	}
	registry, err := StandardLibraryRegistry()
	if err != nil {
		t.Fatal(err)
	}
	inferred := InferTypes(program, ResolveWithRegistry(program, registry))
	found := false
	for _, diagnostic := range inferred.Diagnostics {
		if strings.Contains(diagnostic.Message, "if condition must have type logical") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("diagnostics = %#v, want callback diagnostics for numeric ID column", inferred.Diagnostics)
	}
}

func TestTableGroupAggregationCallbackUsesGroupedTableType(t *testing.T) {
	got := inferWithStandardLibrary(t, `Table.Group(Table.FromRecords({[Category = "A", Amount = 10]}), {"Category"}, {{"Rows", each Table.SelectRows(_, each [Amount] > 0)}})`)
	want := "table<record{Category: text, Rows: table<record{Category: text, Amount: number}>}>"
	if got.String() != want {
		t.Fatalf("type = %s, want %s", got.String(), want)
	}
}

func TestTableAddColumnGeneratorUsesSourceRowContext(t *testing.T) {
	got := inferWithStandardLibrary(t, `Table.AddColumn(Table.FromRecords({[ID = 1]}), "Next", each [ID] + 1)`)
	want := "table<record{ID: number, Next: number}>"
	if got.String() != want {
		t.Fatalf("type = %s, want %s", got.String(), want)
	}
}

func TestTableSelectRowsConditionUsesSourceRowContext(t *testing.T) {
	program, parseDiagnostics := parser.Parse(`Table.SelectRows(Table.FromRecords({[ID = 1]}), each [Missing] > 0)`)
	if len(parseDiagnostics) != 0 {
		t.Fatalf("parse diagnostics: %#v", parseDiagnostics)
	}
	registry, err := StandardLibraryRegistry()
	if err != nil {
		t.Fatal(err)
	}
	inferred := InferTypes(program, ResolveWithRegistry(program, registry))
	found := false
	for _, diagnostic := range inferred.Diagnostics {
		if strings.Contains(diagnostic.Message, "record has no field named Missing") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("diagnostics = %#v, want missing row-field diagnostic", inferred.Diagnostics)
	}
}

func TestTableAddColumnGeneratorChecksContextualFieldType(t *testing.T) {
	program, parseDiagnostics := parser.Parse(`Table.AddColumn(Table.FromRecords({[ID = 1]}), "Flag", each if [ID] then true else false)`)
	if len(parseDiagnostics) != 0 {
		t.Fatalf("parse diagnostics: %#v", parseDiagnostics)
	}
	registry, err := StandardLibraryRegistry()
	if err != nil {
		t.Fatal(err)
	}
	inferred := InferTypes(program, ResolveWithRegistry(program, registry))
	found := false
	for _, diagnostic := range inferred.Diagnostics {
		if strings.Contains(diagnostic.Message, "if condition must have type logical") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("diagnostics = %#v, want contextual field-type diagnostic", inferred.Diagnostics)
	}
}

func TestListTransformCallbackUsesElementContext(t *testing.T) {
	got := inferWithStandardLibrary(t, `List.Transform({[ID = 1]}, each [ID] + 1)`)
	want := "list<number>"
	if got.String() != want {
		t.Fatalf("type = %s, want %s", got.String(), want)
	}
}

func TestListSelectCallbackUsesElementContext(t *testing.T) {
	program, parseDiagnostics := parser.Parse(`List.Select({[ID = 1]}, each [Missing] > 0)`)
	if len(parseDiagnostics) != 0 {
		t.Fatalf("parse diagnostics: %#v", parseDiagnostics)
	}
	registry, err := StandardLibraryRegistry()
	if err != nil {
		t.Fatal(err)
	}
	inferred := InferTypes(program, ResolveWithRegistry(program, registry))
	found := false
	for _, diagnostic := range inferred.Diagnostics {
		if strings.Contains(diagnostic.Message, "record has no field named Missing") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("diagnostics = %#v, want missing list-record field diagnostic", inferred.Diagnostics)
	}
}

func TestListAccumulateCallbackUsesStateAndElementContext(t *testing.T) {
	got := inferWithStandardLibrary(t, `List.Accumulate({1, 2, 3}, 0, (state, current) => state + current)`)
	want := "number"
	if got.String() != want {
		t.Fatalf("type = %s, want %s", got.String(), want)
	}
}

func TestListAccumulateRejectsIncompatibleCallbackResult(t *testing.T) {
	program, parseDiagnostics := parser.Parse(`List.Accumulate({1, 2}, 0, (state, current) => "wrong")`)
	if len(parseDiagnostics) != 0 {
		t.Fatalf("parse diagnostics: %#v", parseDiagnostics)
	}
	registry, err := StandardLibraryRegistry()
	if err != nil {
		t.Fatal(err)
	}
	inferred := InferTypes(program, ResolveWithRegistry(program, registry))
	if inferred.Types[program.Expression].Kind != TypeUnknown {
		t.Fatalf("result = %s, want unknown", inferred.Types[program.Expression].String())
	}
	found := false
	for _, diagnostic := range inferred.Diagnostics {
		if strings.Contains(diagnostic.Message, "List.Accumulate accumulator result") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("diagnostics = %#v, want accumulator result mismatch", inferred.Diagnostics)
	}
}

func TestListSelectRequiresLogicalPredicate(t *testing.T) {
	program, parseDiagnostics := parser.Parse(`List.Select({1, 2}, each _)`)
	if len(parseDiagnostics) != 0 {
		t.Fatalf("parse diagnostics: %#v", parseDiagnostics)
	}
	registry, err := StandardLibraryRegistry()
	if err != nil {
		t.Fatal(err)
	}
	inferred := InferTypes(program, ResolveWithRegistry(program, registry))
	found := false
	for _, diagnostic := range inferred.Diagnostics {
		if strings.Contains(diagnostic.Message, "not assignable to parameter type") ||
			strings.Contains(diagnostic.Message, "does not satisfy generic parameter type") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("diagnostics = %#v, want logical predicate mismatch", inferred.Diagnostics)
	}
}

func TestListTransformManyInfersBothCallbackContexts(t *testing.T) {
	got := inferWithStandardLibrary(t, `List.TransformMany({[ID = 1]}, each { [ID], [ID] + 1 }, (outer, inner) => outer[ID] + inner)`)
	want := "list<number>"
	if got.String() != want {
		t.Fatalf("type = %s, want %s", got.String(), want)
	}
}

func TestListTransformManyReportsUnknownOuterRecordField(t *testing.T) {
	program, parseDiagnostics := parser.Parse(`List.TransformMany({[ID = 1]}, each { [ID] }, (outer, inner) => outer[Missing])`)
	if len(parseDiagnostics) != 0 {
		t.Fatalf("parse diagnostics: %#v", parseDiagnostics)
	}
	registry, err := StandardLibraryRegistry()
	if err != nil {
		t.Fatal(err)
	}
	inferred := InferTypes(program, ResolveWithRegistry(program, registry))
	found := false
	for _, diagnostic := range inferred.Diagnostics {
		if strings.Contains(diagnostic.Message, "record has no field named Missing") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("diagnostics = %#v, want missing outer-record field diagnostic", inferred.Diagnostics)
	}
}

func TestListCombineFlattensStaticListTypes(t *testing.T) {
	got := inferWithStandardLibrary(t, `List.Combine({{1, 2}, {3, 4}})`)
	want := "list<number>"
	if got.String() != want {
		t.Fatalf("type = %s, want %s", got.String(), want)
	}
}

func TestListZipPreservesNestedListType(t *testing.T) {
	got := inferWithStandardLibrary(t, `List.Zip({{1, 2}, {3, 4}})`)
	want := "list<list<number>>"
	if got.String() != want {
		t.Fatalf("type = %s, want %s", got.String(), want)
	}
}

func TestListFirstNAndSkipPreserveElementType(t *testing.T) {
	for _, source := range []string{
		`List.FirstN({1, 2, 3}, 2)`,
		`List.Skip({1, 2, 3}, 1)`,
		`List.LastN({1, 2, 3}, 2)`,
		`List.RemoveItems({1, 2, 3}, {2})`,
	} {
		got := inferWithStandardLibrary(t, source)
		if got.String() != "list<number>" {
			t.Errorf("%s: type = %s, want list<number>", source, got.String())
		}
	}
}

func TestListReverseBufferAndDistinctPreserveElementType(t *testing.T) {
	for _, source := range []string{
		`List.Reverse({1, 2, 3})`,
		`List.Buffer({1, 2, 3})`,
		`List.Distinct({1, 2, 3, 2})`,
	} {
		got := inferWithStandardLibrary(t, source)
		if got.String() != "list<number>" {
			t.Errorf("%s: type = %s, want list<number>", source, got.String())
		}
	}
}

func TestListScalarBuiltinsInferResultTypes(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{`List.Count({1, 2, 3})`, "number"},
		{`List.IsEmpty({})`, "logical"},
		{`List.NonNullCount({1, null, 3})`, "number"},
	}
	for _, test := range tests {
		t.Run(test.source, func(t *testing.T) {
			got := inferWithStandardLibrary(t, test.source)
			if got.String() != test.want {
				t.Fatalf("type = %s, want %s", got.String(), test.want)
			}
		})
	}
}

func TestTableBuiltinInferenceResolvesPrimitiveTypeConstant(t *testing.T) {
	got := inferWithStandardLibrary(t, `Table.TransformColumnTypes(Table.FromRecords({[ID = 1]}), {{"ID", Number.Type}})`)
	want := "table<record{ID: number}>"
	if got.String() != want {
		t.Fatalf("type = %s, want %s", got.String(), want)
	}
}

func TestTableBuiltinInferenceFollowsTypeConstantAliases(t *testing.T) {
	got := inferWithStandardLibrary(t, `let baseType = Number.Type, columnType = baseType in Table.TransformColumnTypes(Table.FromRecords({[ID = 1]}), {{"ID", columnType}})`)
	want := "table<record{ID: number}>"
	if got.String() != want {
		t.Fatalf("type = %s, want %s", got.String(), want)
	}
}

func TestTableBuiltinInferenceReportsCyclicTypeValueAlias(t *testing.T) {
	source := `let columnType = aliasType, aliasType = columnType in Table.TransformColumnTypes(Table.FromRecords({[ID = 1]}), {{"ID", columnType}})`
	program, parseDiagnostics := parser.Parse(source)
	if len(parseDiagnostics) != 0 {
		t.Fatalf("parse: %#v", parseDiagnostics)
	}
	registry, err := StandardLibraryRegistry()
	if err != nil {
		t.Fatal(err)
	}
	resolution := ResolveWithRegistry(program, registry)
	inferred := InferTypes(program, resolution)
	found := false
	for _, diagnostic := range inferred.Diagnostics {
		if diagnostic.Code == DiagnosticStaticTypeValueCycle {
			found = true
			if len(diagnostic.Related) == 0 {
				t.Fatal("cycle diagnostic has no related alias locations")
			}
		}
	}
	if !found {
		t.Fatalf("cyclic schema type alias did not produce a diagnostic: %#v", inferred.Diagnostics)
	}
}
