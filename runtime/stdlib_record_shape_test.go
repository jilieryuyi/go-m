package runtime

import (
	stdcontext "context"
	"errors"
	mathrand "math/rand"
	"strconv"
	"sync/atomic"
	"testing"
	"unsafe"

	"github.com/jilieryuyi/go-m/parser"
)

func TestRecordShapeOperationsPreserveRequestedOrderAndLazyValues(t *testing.T) {
	if got := evalToString(t, `Record.SelectFields([a = 1, b = 2, c = 3], {"c", "a"})`); got != `[a = 1, c = 3]` {
		t.Fatalf("SelectFields = %s, want [a = 1, c = 3]", got)
	}
	if got := evalToString(t, `Record.RemoveFields([a = 1, b = 2, c = 3], "b")`); got != `[a = 1, c = 3]` {
		t.Fatalf("RemoveFields = %s, want [a = 1, c = 3]", got)
	}

	calls := 0
	source := lazyRecordValue([]LazyRecordField{
		{Name: "keep", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			calls++
			return NumberFromInt64(1), nil
		})},
		{Name: "drop", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			calls++
			return NumberFromInt64(2), nil
		})},
	})
	selected, err := recordSelectFields([]Value{source, ListValue(TextValue("keep"))}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Fatalf("SelectFields forced %d source values, want 0", calls)
	}
	value, found, err := selected.FieldWithContext("keep", NewEvaluationContext())
	if err != nil || !found || value.String() != "1" {
		t.Fatalf("selected field = %v, found=%v, err=%v", value, found, err)
	}
	if calls != 1 {
		t.Fatalf("selected field force count = %d, want 1", calls)
	}
}

func TestRecordShapeOperationsValidateDuplicatesAndRenameCollisions(t *testing.T) {
	source := recordValueMustForP10682(RecordField{Name: "a", Value: NumberFromInt64(1)}, RecordField{Name: "b", Value: NumberFromInt64(2)})
	if _, err := recordSelectFields([]Value{source, ListValue(TextValue("a"), TextValue("a"))}, NewEvaluationContext()); err == nil {
		t.Fatal("SelectFields accepted duplicate requested names")
	}
	if _, err := recordRenameFields([]Value{source, ListValue(ListValue(TextValue("a"), TextValue("b")))}, NewEvaluationContext()); err == nil {
		t.Fatal("RenameFields accepted a final output-name collision")
	}
	if _, err := recordRenameFields([]Value{source, ListValue(ListValue(TextValue("a"), TextValue("x")), ListValue(TextValue("a"), TextValue("y")))}, NewEvaluationContext()); err == nil {
		t.Fatal("RenameFields accepted a duplicate source name")
	}
	cycle, err := recordRenameFields([]Value{source, ListValue(ListValue(TextValue("a"), TextValue("b")), ListValue(TextValue("b"), TextValue("a")))}, NewEvaluationContext())
	if err != nil {
		t.Fatalf("RenameFields rejected a valid cycle: %v", err)
	}
	if got := materializedDiagnostic(t, cycle); got != `[b = 1, a = 2]` {
		t.Fatalf("cyclic rename = %s, want [b = 1, a = 2]", got)
	}
}

func TestRecordShapeNameSnapshotReservesBeforeMaterialization(t *testing.T) {
	names := ListValue(TextValue("a"), TextValue("b"))
	limited := NewEvaluationContextWithLimits(nil, 10, 31)
	if _, err := recordShapeNames(names, limited, "Record.SelectFields"); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("one-byte-short name snapshot error = %v, want byte limit", err)
	}
	if got := limited.BytesConsumed(); got != 0 {
		t.Fatalf("rejected name snapshot consumed %d bytes, want 0", got)
	}
	allowed := NewEvaluationContextWithLimits(nil, 10, 32)
	got, err := recordShapeNames(names, allowed, "Record.SelectFields")
	if err != nil {
		t.Fatalf("exact-budget name snapshot: %v", err)
	}
	if len(got) != 2 || got[0] != "a" || got[1] != "b" || allowed.BytesConsumed() != 32 {
		t.Fatalf("names=%v bytes=%d, want [a b] and 32", got, allowed.BytesConsumed())
	}
}

func TestRecordSelectFieldsReservesWorkspaceAndDoesNotForceFields(t *testing.T) {
	calls := 0
	source := lazyRecordValue([]LazyRecordField{
		{Name: "a", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			calls++
			return NumberFromInt64(1), nil
		})},
		{Name: "b", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			calls++
			return NumberFromInt64(2), nil
		})},
	})
	args := []Value{source, ListValue(TextValue("a"))}
	// Derive the exact reservation from a successful invocation so this
	// assertion remains correct when name-list materialization accounting
	// changes independently of SelectFields' own workspace.
	baseline := NewEvaluationContextWithLimits(nil, 10, 1<<20)
	if _, err := recordSelectFields(args, baseline); err != nil {
		t.Fatalf("baseline SelectFields: %v", err)
	}
	exactBudget := baseline.BytesConsumed()
	if exactBudget <= 0 {
		t.Fatalf("baseline SelectFields consumed %d bytes", exactBudget)
	}
	limited := NewEvaluationContextWithLimits(nil, 10, exactBudget-1)
	if _, err := recordSelectFields(args, limited); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("one-byte-short SelectFields error = %v, want byte limit", err)
	}
	if calls != 0 {
		t.Fatalf("rejected SelectFields forced %d fields, want 0", calls)
	}
	allowed := NewEvaluationContextWithLimits(nil, 10, exactBudget)
	if _, err := recordSelectFields(args, allowed); err != nil {
		t.Fatalf("exact-budget SelectFields: %v", err)
	}
	if got := allowed.BytesConsumed(); got != exactBudget {
		t.Fatalf("SelectFields consumed %d bytes, want %d", got, exactBudget)
	}
	if calls != 0 {
		t.Fatalf("successful SelectFields forced %d fields, want 0", calls)
	}
}

func TestRecordShapeFunctionsHonorMissingFieldPolicies(t *testing.T) {
	tests := []struct {
		name string
		source string
		want string
		wantErr bool
	}{
		{"remove default error", `Record.RemoveFields([a = 1], "missing")`, "", true},
		{"remove ignore", `Record.RemoveFields([a = 1], "missing", MissingField.Ignore)`, `[a = 1]`, false},
		{"remove use null behaves as ignore", `Record.RemoveFields([a = 1], "missing", MissingField.UseNull)`, `[a = 1]`, false},
		{"select default error", `Record.SelectFields([a = 1], "missing")`, "", true},
		{"select ignore", `Record.SelectFields([a = 1], {"missing", "a"}, MissingField.Ignore)`, `[a = 1]`, false},
		{"select use null", `Record.SelectFields([a = 1], {"missing", "a"}, MissingField.UseNull)`, `[a = 1, missing = null]`, false},
		{"rename default error", `Record.RenameFields([a = 1], {{"missing", "b"}})`, "", true},
		{"rename ignore", `Record.RenameFields([a = 1], {{"missing", "b"}}, MissingField.Ignore)`, `[a = 1]`, false},
		{"rename use null", `Record.RenameFields([a = 1], {{"missing", "b"}}, MissingField.UseNull)`, `[a = 1, b = null]`, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			program, diagnostics := parser.Parse(test.source)
			if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", test.source, diagnostics) }
			env := NewEnvironment(nil)
			if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
			got, err := NewEvaluator().Evaluate(program.Expression, env)
			if test.wantErr {
				if err == nil { t.Fatalf("%s unexpectedly succeeded: %s", test.source, got) }
				return
			}
			if err != nil { t.Fatalf("%s: %v", test.source, err) }
			if rendered := materializedDiagnostic(t, got); rendered != test.want { t.Fatalf("%s = %s, want %s", test.source, rendered, test.want) }
		})
	}
}

func TestRecordSelectFieldsPreservesInputOrder(t *testing.T) {
	got := evalToString(t, `Record.SelectFields([a = 1, b = 2, c = 3], {"c", "a"})`)
	if want := `[a = 1, c = 3]`; got != want {
		t.Fatalf("SelectFields = %s, want input field order %s", got, want)
	}
}


func TestRecordRenameFieldsAcceptsSinglePairShorthand(t *testing.T) {
	got := evalToString(t, `Record.RenameFields([old = 1, keep = 2], {"old", "new"})`)
	if want := `[new = 1, keep = 2]`; got != want {
		t.Fatalf("single-pair RenameFields = %s, want %s", got, want)
	}
}


func TestRecordRenameFieldsUseNullBudgetsAppendedField(t *testing.T) {
	source := lazyRecordValue(nil)
	renames := ListValue(ListValue(TextValue("missing"), TextValue("added")))
	args := []Value{source, renames, TextValue("UseNull")}
	baseline := NewEvaluationContextWithLimits(nil, 20, 1<<20)
	if _, err := recordRenameFields(args, baseline); err != nil {
		t.Fatalf("baseline RenameFields UseNull: %v", err)
	}
	const appendedFieldBytes = int64(96)
	preAppendBytes := baseline.BytesConsumed() - appendedFieldBytes
	if preAppendBytes < 0 {
		t.Fatalf("baseline consumed fewer than the %d-byte appended-field reservation: %d", appendedFieldBytes, baseline.BytesConsumed())
	}
	limited := NewEvaluationContextWithLimits(nil, 20, preAppendBytes+appendedFieldBytes-1)
	if _, err := recordRenameFields(args, limited); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("one-byte-short missing-field reservation error = %v, want byte limit", err)
	}
	if got := limited.BytesConsumed(); got != preAppendBytes {
		t.Fatalf("bytes consumed after rejected append = %d, want pre-append reservation %d", got, preAppendBytes)
	}

	allowed := NewEvaluationContextWithLimits(nil, 20, preAppendBytes+appendedFieldBytes)
	result, err := recordRenameFields(args, allowed)
	if err != nil {
		t.Fatalf("exact-budget missing-field rename: %v", err)
	}
	field, found, err := result.FieldWithContext("added", NewEvaluationContext())
	if err != nil || !found || field.Kind() != KindNull {
		t.Fatalf("added field = %v, found=%v, err=%v; want null", field, found, err)
	}
	if got := allowed.BytesConsumed(); got != preAppendBytes+appendedFieldBytes {
		t.Fatalf("bytes consumed = %d, want %d", got, preAppendBytes+appendedFieldBytes)
	}
}


func TestRecordSelectFieldsUseNullBudgetsAppendedField(t *testing.T) {
	calls := 0
	source := lazyRecordValue([]LazyRecordField{
		{Name: "present", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			calls++
			return NumberFromInt64(1), nil
		})},
	})
	args := []Value{source, ListValue(TextValue("missing")), TextValue("UseNull")}

	baseline := NewEvaluationContextWithLimits(nil, 20, 1<<20)
	result, err := recordSelectFields(args, baseline)
	if err != nil {
		t.Fatalf("baseline SelectFields UseNull: %v", err)
	}
	field, found, err := result.FieldWithContext("missing", NewEvaluationContext())
	if err != nil || !found || field.Kind() != KindNull {
		t.Fatalf("missing field = %v, found=%v, err=%v; want null", field, found, err)
	}
	baseBytes := baseline.BytesConsumed() - 96
	if baseBytes < 0 {
		t.Fatalf("baseline consumed fewer than the 96-byte appended-field reservation: %d", baseline.BytesConsumed())
	}

	limited := NewEvaluationContextWithLimits(nil, 20, baseBytes+95)
	if _, err := recordSelectFields(args, limited); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("one-byte-short SelectFields UseNull error = %v, want byte limit", err)
	}
	if got := limited.BytesConsumed(); got != baseBytes {
		t.Fatalf("bytes consumed after rejected append = %d, want %d", got, baseBytes)
	}

	allowed := NewEvaluationContextWithLimits(nil, 20, baseBytes+96)
	if _, err := recordSelectFields(args, allowed); err != nil {
		t.Fatalf("exact-budget SelectFields UseNull: %v", err)
	}
	if got := allowed.BytesConsumed(); got != baseBytes+96 {
		t.Fatalf("bytes consumed = %d, want %d", got, baseBytes+96)
	}
	if calls != 0 {
		t.Fatalf("SelectFields UseNull forced %d source values, want 0", calls)
	}
}


func TestRecordSelectFieldsReservesMissingOutputBeforeConstructingSelectedOutput(t *testing.T) {
	calls := 0
	source := lazyRecordValue([]LazyRecordField{
		{Name: "present", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			calls++
			return NumberFromInt64(1), nil
		})},
	})
	args := []Value{source, ListValue(TextValue("present"), TextValue("missing")), TextValue("UseNull")}
	baseline := NewEvaluationContextWithLimits(nil, 20, 1<<20)
	if _, err := recordSelectFields(args, baseline); err != nil {
		t.Fatalf("baseline SelectFields: %v", err)
	}
	const missingOutputBytes = int64(96)
	beforeOutput := baseline.BytesConsumed() - missingOutputBytes
	if beforeOutput < 0 {
		t.Fatalf("baseline consumed fewer than %d missing-output bytes: %d", missingOutputBytes, baseline.BytesConsumed())
	}

	limited := NewEvaluationContextWithLimits(nil, 20, beforeOutput+missingOutputBytes-1)
	if _, err := recordSelectFields(args, limited); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("one-byte-short missing-output reservation = %v, want byte limit", err)
	}
	if got := limited.BytesConsumed(); got != beforeOutput {
		t.Fatalf("rejected missing-output reservation consumed %d bytes, want %d", got, beforeOutput)
	}
	if calls != 0 {
		t.Fatalf("SelectFields forced %d source values during preflight, want 0", calls)
	}
}

func TestRecordSelectFieldsUseNullReservesAllMissingOutputsAtomically(t *testing.T) {
	source := lazyRecordValue([]LazyRecordField{{Name: "present", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
		return NumberFromInt64(1), nil
	})}})
	args := []Value{source, ListValue(TextValue("missingA"), TextValue("missingB")), TextValue("UseNull")}

	baseline := NewEvaluationContextWithLimits(nil, 20, 1<<20)
	result, err := recordSelectFields(args, baseline)
	if err != nil {
		t.Fatalf("baseline SelectFields UseNull: %v", err)
	}
	for _, name := range []string{"missingA", "missingB"} {
		field, found, err := result.FieldWithContext(name, NewEvaluationContext())
		if err != nil || !found || field.Kind() != KindNull {
			t.Fatalf("%s = %v, found=%v, err=%v; want null", name, field, found, err)
		}
	}
	baseBytes := baseline.BytesConsumed() - 2*96
	if baseBytes < 0 {
		t.Fatalf("baseline consumed fewer than two 96-byte output reservations: %d", baseline.BytesConsumed())
	}

	limited := NewEvaluationContextWithLimits(nil, 20, baseBytes+2*96-1)
	if _, err := recordSelectFields(args, limited); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("one-byte-short multi-field reservation error = %v, want byte limit", err)
	}
	if got := limited.BytesConsumed(); got != baseBytes {
		t.Fatalf("bytes consumed after rejected multi-field reservation = %d, want %d", got, baseBytes)
	}

	allowed := NewEvaluationContextWithLimits(nil, 20, baseBytes+2*96)
	if _, err := recordSelectFields(args, allowed); err != nil {
		t.Fatalf("exact-budget multi-field SelectFields UseNull: %v", err)
	}
	if got := allowed.BytesConsumed(); got != baseBytes+2*96 {
		t.Fatalf("bytes consumed = %d, want %d", got, baseBytes+2*96)
	}
}


func TestRecordRenameFieldsUseNullReservesAllMissingOutputsAtomically(t *testing.T) {
	source := lazyRecordValue(nil)
	renames := ListValue(
		ListValue(TextValue("missingA"), TextValue("addedA")),
		ListValue(TextValue("missingB"), TextValue("addedB")),
	)
	args := []Value{source, renames, TextValue("UseNull")}

	baseline := NewEvaluationContextWithLimits(nil, 20, 1<<20)
	result, err := recordRenameFields(args, baseline)
	if err != nil {
		t.Fatalf("baseline RenameFields UseNull: %v", err)
	}
	for _, name := range []string{"addedA", "addedB"} {
		field, found, err := result.FieldWithContext(name, NewEvaluationContext())
		if err != nil || !found || field.Kind() != KindNull {
			t.Fatalf("%s = %v, found=%v, err=%v; want null", name, field, found, err)
		}
	}
	baseBytes := baseline.BytesConsumed() - 2*96
	if baseBytes < 0 {
		t.Fatalf("baseline consumed fewer than two 96-byte output reservations: %d", baseline.BytesConsumed())
	}

	limited := NewEvaluationContextWithLimits(nil, 20, baseBytes+2*96-1)
	if _, err := recordRenameFields(args, limited); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("one-byte-short multi-rename reservation error = %v, want byte limit", err)
	}
	if got := limited.BytesConsumed(); got != baseBytes {
		t.Fatalf("bytes consumed after rejected multi-rename reservation = %d, want %d", got, baseBytes)
	}

	allowed := NewEvaluationContextWithLimits(nil, 20, baseBytes+2*96)
	if _, err := recordRenameFields(args, allowed); err != nil {
		t.Fatalf("exact-budget multi-rename UseNull: %v", err)
	}
	if got := allowed.BytesConsumed(); got != baseBytes+2*96 {
		t.Fatalf("bytes consumed = %d, want %d", got, baseBytes+2*96)
	}
}


func TestRecordShapeOperationsAcceptNilEvaluationContext(t *testing.T) {
	source := lazyRecordValue([]LazyRecordField{{Name: "a", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
		return NumberFromInt64(1), nil
	})}})
	cases := []struct {
		name string
		run  func() (Value, error)
	}{
		{name: "RemoveFields", run: func() (Value, error) {
			return recordRemoveFields([]Value{source, TextValue("missing"), TextValue("Ignore")}, nil)
		}},
		{name: "SelectFields", run: func() (Value, error) {
			return recordSelectFields([]Value{source, TextValue("a")}, nil)
		}},
		{name: "RenameFields", run: func() (Value, error) {
			return recordRenameFields([]Value{source, ListValue(ListValue(TextValue("a"), TextValue("b")))}, nil)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := tc.run(); err != nil {
				t.Fatalf("operation with nil context: %v", err)
			}
		})
	}
}

func TestRecordShapeOperationsPropagateCanceledEvaluationContext(t *testing.T) {
	source := lazyRecordValue([]LazyRecordField{{Name: "a", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
		return NumberFromInt64(1), nil
	})}})
	operations := []struct {
		name string
		run  func(*EvaluationContext) (Value, error)
	}{
		{name: "RemoveFields", run: func(ctx *EvaluationContext) (Value, error) {
			return recordRemoveFields([]Value{source, TextValue("a")}, ctx)
		}},
		{name: "SelectFields", run: func(ctx *EvaluationContext) (Value, error) {
			return recordSelectFields([]Value{source, TextValue("a")}, ctx)
		}},
		{name: "RenameFields", run: func(ctx *EvaluationContext) (Value, error) {
			return recordRenameFields([]Value{source, ListValue(ListValue(TextValue("a"), TextValue("b")))}, ctx)
		}},
	}
	for _, operation := range operations {
		t.Run(operation.name, func(t *testing.T) {
			host, cancel := stdcontext.WithCancel(stdcontext.Background())
			cancel()
			ctx := NewEvaluationContextWithContext(host)
			if _, err := operation.run(ctx); !errors.Is(err, stdcontext.Canceled) {
				t.Fatalf("error = %v, want context.Canceled", err)
			}
		})
	}
}


func TestRecordRemoveFieldsReservesAllWorkspacesAtomically(t *testing.T) {
	args := []Value{lazyRecordValue(nil), TextValue("missing"), TextValue("Ignore")}
	baseline := NewEvaluationContextWithLimits(nil, 20, 1<<20)
	if _, err := recordRemoveFields(args, baseline); err != nil {
		t.Fatalf("baseline RemoveFields: %v", err)
	}
	const resultAndMapWorkspaceBytes = int64(32 + 32)
	beforeWorkspace := baseline.BytesConsumed() - resultAndMapWorkspaceBytes
	if beforeWorkspace < 0 {
		t.Fatalf("baseline consumed fewer than %d workspace bytes: %d", resultAndMapWorkspaceBytes, baseline.BytesConsumed())
	}
	limited := NewEvaluationContextWithLimits(nil, 20, beforeWorkspace+resultAndMapWorkspaceBytes-1)
	if _, err := recordRemoveFields(args, limited); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("one-byte-short combined workspace error = %v, want byte limit", err)
	}
	if got := limited.BytesConsumed(); got != beforeWorkspace {
		t.Fatalf("rejected combined workspace consumed %d bytes, want %d (no partial reservation)", got, beforeWorkspace)
	}
	allowed := NewEvaluationContextWithLimits(nil, 20, beforeWorkspace+resultAndMapWorkspaceBytes)
	if _, err := recordRemoveFields(args, allowed); err != nil {
		t.Fatalf("exact-budget combined workspace: %v", err)
	}
	if got := allowed.BytesConsumed(); got != beforeWorkspace+resultAndMapWorkspaceBytes {
		t.Fatalf("exact-budget RemoveFields consumed %d bytes, want %d", got, beforeWorkspace+resultAndMapWorkspaceBytes)
	}
}

func TestRecordSelectFieldsReservesAllWorkspacesAtomically(t *testing.T) {
	args := []Value{lazyRecordValue(nil), TextValue("missing"), TextValue("Ignore")}
	baseline := NewEvaluationContextWithLimits(nil, 20, 1<<20)
	if _, err := recordSelectFields(args, baseline); err != nil {
		t.Fatalf("baseline SelectFields: %v", err)
	}
	const resultAndMapWorkspaceBytes = int64(64 + 32)
	beforeWorkspace := baseline.BytesConsumed() - resultAndMapWorkspaceBytes
	if beforeWorkspace < 0 {
		t.Fatalf("baseline consumed fewer than %d workspace bytes: %d", resultAndMapWorkspaceBytes, baseline.BytesConsumed())
	}
	limited := NewEvaluationContextWithLimits(nil, 20, beforeWorkspace+resultAndMapWorkspaceBytes-1)
	if _, err := recordSelectFields(args, limited); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("one-byte-short combined workspace error = %v, want byte limit", err)
	}
	if got := limited.BytesConsumed(); got != beforeWorkspace {
		t.Fatalf("rejected combined workspace consumed %d bytes, want %d (no partial reservation)", got, beforeWorkspace)
	}
	allowed := NewEvaluationContextWithLimits(nil, 20, beforeWorkspace+resultAndMapWorkspaceBytes)
	if _, err := recordSelectFields(args, allowed); err != nil {
		t.Fatalf("exact-budget combined workspace: %v", err)
	}
	if got := allowed.BytesConsumed(); got != beforeWorkspace+resultAndMapWorkspaceBytes {
		t.Fatalf("exact-budget SelectFields consumed %d bytes, want %d", got, beforeWorkspace+resultAndMapWorkspaceBytes)
	}
}


func TestRecordRenameFieldsRandomizedPermutationDifferential(t *testing.T) {
	rng := mathrand.New(mathrand.NewSource(1837))
	for iteration := 0; iteration < 80; iteration++ {
		count := 1 + rng.Intn(48)
		names := make([]string, count)
		destinations := make([]string, count)
		fields := make([]LazyRecordField, count)
		calls := 0
		for i := 0; i < count; i++ {
			names[i] = "field_" + strconv.Itoa(i)
			destinations[i] = names[i]
			value := int64(i + 1)
			fields[i] = LazyRecordField{Name: names[i], Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
				calls++
				return NumberFromInt64(value), nil
			})}
		}
		rng.Shuffle(count, func(i, j int) {
			destinations[i], destinations[j] = destinations[j], destinations[i]
		})

		pairs := make([]Value, count)
		for i := 0; i < count; i++ {
			pairs[i] = ListValue(TextValue(names[i]), TextValue(destinations[i]))
		}
		source := lazyRecordValue(fields)
		context := NewEvaluationContextWithLimits(nil, 1000, 1<<30)
		result, err := recordRenameFields([]Value{source, ListValue(pairs...)}, context)
		if err != nil {
			t.Fatalf("iteration %d (%d fields): RenameFields: %v", iteration, count, err)
		}
		if calls != 0 {
			t.Fatalf("iteration %d: RenameFields forced %d source values, want 0", iteration, calls)
		}
		if got, ok := result.RecordFieldCount(); !ok || got != int64(count) {
			t.Fatalf("iteration %d: result field count=(%d,%v), want %d", iteration, got, ok, count)
		}

		for i := 0; i < count; i++ {
			field, err := result.RecordFieldAtWithContext(int64(i), NewEvaluationContext())
			if err != nil {
				t.Fatalf("iteration %d field %d: %v", iteration, i, err)
			}
			if field.Name != destinations[i] {
				t.Fatalf("iteration %d field %d name=%q, want %q", iteration, i, field.Name, destinations[i])
			}
			if got, want := field.Value.String(), strconv.Itoa(i+1); got != want {
				t.Fatalf("iteration %d field %d value=%s, want %s", iteration, i, got, want)
			}
		}
		if calls != count {
			t.Fatalf("iteration %d: forced %d source values, want %d after ordered reads", iteration, calls, count)
		}
	}
}

func TestRecordRenameFieldsHighCardinalityPreservesOrderAndLaziness(t *testing.T) {
	const count = 1024
	fields := make([]LazyRecordField, count)
	pairs := make([]Value, count)
	for i := 0; i < count; i++ {
		oldName := "source_" + strconv.Itoa(i)
		newName := "target_" + strconv.Itoa(count-i-1)
		value := int64(i)
		fields[i] = LazyRecordField{Name: oldName, Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(value), nil
		})}
		pairs[i] = ListValue(TextValue(oldName), TextValue(newName))
	}
	context := NewEvaluationContextWithLimits(nil, 5000, 1<<30)
	result, err := recordRenameFields([]Value{lazyRecordValue(fields), ListValue(pairs...)}, context)
	if err != nil {
		t.Fatalf("high-cardinality RenameFields: %v", err)
	}
	for i := 0; i < count; i++ {
		field, err := result.RecordFieldAtWithContext(int64(i), NewEvaluationContext())
		if err != nil {
			t.Fatalf("field %d: %v", i, err)
		}
		wantName := "target_" + strconv.Itoa(count-i-1)
		if field.Name != wantName {
			t.Fatalf("field %d name=%q, want %q", i, field.Name, wantName)
		}
		if got, want := field.Value.String(), strconv.Itoa(i); got != want {
			t.Fatalf("field %d value=%s, want %s", i, got, want)
		}
	}
}


func TestRecordRemoveAndSelectFieldsRandomizedDifferential(t *testing.T) {
	rng := mathrand.New(mathrand.NewSource(1838))
	for iteration := 0; iteration < 96; iteration++ {
		count := 1 + rng.Intn(40)
		fields := make([]LazyRecordField, count)
		removeSet := make(map[string]bool)
		selectSet := make(map[string]bool)
		for i := 0; i < count; i++ {
			name := "column_" + strconv.Itoa(i)
			value := int64(i * 7)
			fields[i] = LazyRecordField{Name: name, Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
				return NumberFromInt64(value), nil
			})}
			if rng.Intn(3) == 0 {
				removeSet[name] = true
			}
			if rng.Intn(2) == 0 {
				selectSet[name] = true
			}
		}
		// Include absent names to exercise MissingField.Ignore in both paths.
		removeSet["absent_remove"] = true
		selectSet["absent_select"] = true
		removeNames := make([]Value, 0, len(removeSet))
		selectNames := make([]Value, 0, len(selectSet))
		for name := range removeSet {
			removeNames = append(removeNames, TextValue(name))
		}
		for name := range selectSet {
			selectNames = append(selectNames, TextValue(name))
		}
		source := lazyRecordValue(fields)

		removeResult, err := recordRemoveFields([]Value{source, ListValue(removeNames...), TextValue("Ignore")}, NewEvaluationContextWithLimits(nil, 2000, 1<<28))
		if err != nil {
			t.Fatalf("iteration %d RemoveFields: %v", iteration, err)
		}
		selectResult, err := recordSelectFields([]Value{source, ListValue(selectNames...), TextValue("Ignore")}, NewEvaluationContextWithLimits(nil, 2000, 1<<28))
		if err != nil {
			t.Fatalf("iteration %d SelectFields: %v", iteration, err)
		}

		wantRemove := make([]int, 0, count)
		wantSelect := make([]int, 0, count)
		for i := 0; i < count; i++ {
			name := "column_" + strconv.Itoa(i)
			if !removeSet[name] {
				wantRemove = append(wantRemove, i)
			}
			if selectSet[name] {
				wantSelect = append(wantSelect, i)
			}
		}
		for _, check := range []struct {
			name string
			got Value
			want []int
		}{
			{name: "RemoveFields", got: removeResult, want: wantRemove},
			{name: "SelectFields", got: selectResult, want: wantSelect},
		} {
			if got, ok := check.got.RecordFieldCount(); !ok || got != int64(len(check.want)) {
				t.Fatalf("iteration %d %s count=(%d,%v), want %d", iteration, check.name, got, ok, len(check.want))
			}
			for ordinal, sourceIndex := range check.want {
				field, err := check.got.RecordFieldAtWithContext(int64(ordinal), NewEvaluationContext())
				if err != nil {
					t.Fatalf("iteration %d %s field %d: %v", iteration, check.name, ordinal, err)
				}
				wantName := "column_" + strconv.Itoa(sourceIndex)
				if field.Name != wantName {
					t.Fatalf("iteration %d %s field %d name=%q, want %q", iteration, check.name, ordinal, field.Name, wantName)
				}
				if got, want := field.Value.String(), strconv.Itoa(sourceIndex*7); got != want {
					t.Fatalf("iteration %d %s field %d value=%s, want %s", iteration, check.name, ordinal, got, want)
				}
			}
		}
	}
}

func TestRecordShapeOperationsPropagateMidOperationCancellation(t *testing.T) {
	const fieldCount = 256
	fields := make([]LazyRecordField, fieldCount)
	names := make([]Value, fieldCount)
	renames := make([]Value, fieldCount)
	for i := 0; i < fieldCount; i++ {
		name := "field_" + strconv.Itoa(i)
		fields[i] = LazyRecordField{Name: name, Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(1), nil
		})}
		names[i] = TextValue(name)
		renames[i] = ListValue(TextValue(name), TextValue("renamed_"+strconv.Itoa(i)))
	}
	source := lazyRecordValue(fields)
	operations := []struct {
		name string
		run func(*EvaluationContext) (Value, error)
	}{
		{name: "RemoveFields", run: func(ctx *EvaluationContext) (Value, error) {
			return recordRemoveFields([]Value{source, ListValue(names...), TextValue("Ignore")}, ctx)
		}},
		{name: "SelectFields", run: func(ctx *EvaluationContext) (Value, error) {
			return recordSelectFields([]Value{source, ListValue(names...), TextValue("Ignore")}, ctx)
		}},
		{name: "RenameFields", run: func(ctx *EvaluationContext) (Value, error) {
			return recordRenameFields([]Value{source, ListValue(renames...)}, ctx)
		}},
	}
	for _, operation := range operations {
		t.Run(operation.name, func(t *testing.T) {
			host, cancel := stdcontext.WithCancel(stdcontext.Background())
			defer cancel()
			checkpoint := &cancelAfterErrContext{Context: host, cancel: cancel, cancelAt: 24}
			ctx := NewEvaluationContextWithContext(checkpoint)
			if _, err := operation.run(ctx); !errors.Is(err, stdcontext.Canceled) {
				t.Fatalf("operation error = %v, want context.Canceled", err)
			}
			if got := atomic.LoadInt32(&checkpoint.checks); got < checkpoint.cancelAt {
				t.Fatalf("observed %d cancellation checkpoints, want at least %d", got, checkpoint.cancelAt)
			}
		})
	}
}

func TestRecordShapeMissingFieldPoliciesAcrossDuplicateAndCollisionCases(t *testing.T) {
	source := recordValueMustForP10682(
		RecordField{Name: "a", Value: NumberFromInt64(1)},
		RecordField{Name: "b", Value: NumberFromInt64(2)},
	)
	tests := []struct {
		name string
		run func() (Value, error)
		want string
		wantErr bool
	}{
		{name: "remove duplicate missing ignored", run: func() (Value, error) {
			return recordRemoveFields([]Value{source, ListValue(TextValue("missing"), TextValue("missing")), TextValue("Ignore")}, NewEvaluationContext())
		}, want: "[a = 1, b = 2]"},
		{name: "remove duplicate existing ignored", run: func() (Value, error) {
			return recordRemoveFields([]Value{source, ListValue(TextValue("a"), TextValue("a")), TextValue("Ignore")}, NewEvaluationContext())
		}, want: "[b = 2]"},
		{name: "select duplicate rejected even Ignore", run: func() (Value, error) {
			return recordSelectFields([]Value{source, ListValue(TextValue("a"), TextValue("a")), TextValue("Ignore")}, NewEvaluationContext())
		}, wantErr: true},
		{name: "rename duplicate target collision", run: func() (Value, error) {
			return recordRenameFields([]Value{source, ListValue(ListValue(TextValue("a"), TextValue("x")), ListValue(TextValue("b"), TextValue("x")))}, NewEvaluationContext())
		}, wantErr: true},
		{name: "rename missing UseNull target collision", run: func() (Value, error) {
			return recordRenameFields([]Value{source, ListValue(ListValue(TextValue("missing"), TextValue("a"))), TextValue("UseNull")}, NewEvaluationContext())
		}, wantErr: true},
		{name: "rename valid cycle with ignored missing source", run: func() (Value, error) {
			return recordRenameFields([]Value{source, ListValue(ListValue(TextValue("a"), TextValue("b")), ListValue(TextValue("b"), TextValue("a")), ListValue(TextValue("absent"), TextValue("ignored"))), TextValue("Ignore")}, NewEvaluationContext())
		}, want: "[b = 1, a = 2]"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := test.run()
			if test.wantErr {
				if err == nil { t.Fatalf("got %s, want error", got) }
				return
			}
			if err != nil { t.Fatal(err) }
			if rendered := materializedDiagnostic(t, got); rendered != test.want { t.Fatalf("got %s, want %s", rendered, test.want) }
		})
	}
}


func TestRecordRenameFieldsReservesPairProcessingWorkspaceAtomically(t *testing.T) {
	source := lazyRecordValue(nil)
	renames := ListValue(
		ListValue(TextValue("missingA"), TextValue("addedA")),
		ListValue(TextValue("missingB"), TextValue("addedB")),
	)
	args := []Value{source, renames, TextValue("Ignore")}
	baseline := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	if _, err := recordRenameFields(args, baseline); err != nil {
		t.Fatalf("baseline RenameFields: %v", err)
	}
	const normalizedPairWorkspaceBytes = int64(2 * 64)
	const pairValueBytes = int64(2 * 32)
	workspaceBytes := normalizedPairWorkspaceBytes + pairValueBytes
	beforeWorkspace := baseline.BytesConsumed() - workspaceBytes
	if beforeWorkspace < 0 {
		t.Fatalf("baseline consumed fewer than %d pair-workspace bytes: %d", workspaceBytes, baseline.BytesConsumed())
	}

	limited := NewEvaluationContextWithLimits(nil, 100, beforeWorkspace+workspaceBytes-1)
	if _, err := recordRenameFields(args, limited); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("one-byte-short pair-processing workspace error = %v, want byte limit", err)
	}
	if got := limited.BytesConsumed(); got != beforeWorkspace {
		t.Fatalf("rejected pair-processing workspace consumed %d bytes, want %d (no partial reservation)", got, beforeWorkspace)
	}

	allowed := NewEvaluationContextWithLimits(nil, 100, beforeWorkspace+workspaceBytes)
	if _, err := recordRenameFields(args, allowed); err != nil {
		t.Fatalf("exact-budget pair-processing workspace: %v", err)
	}
	if got := allowed.BytesConsumed(); got != beforeWorkspace+workspaceBytes {
		t.Fatalf("exact-budget RenameFields consumed %d bytes, want %d", got, beforeWorkspace+workspaceBytes)
	}
}


func TestRecordRenameFieldsReservesMissingOutputWithReusedNameIndex(t *testing.T) {
	source := lazyRecordValue(nil)
	renames := ListValue(ListValue(TextValue("missing"), TextValue("added")))
	args := []Value{source, renames, TextValue("UseNull")}
	baseline := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	if _, err := recordRenameFields(args, baseline); err != nil {
		t.Fatalf("baseline RenameFields: %v", err)
	}
	const workspaceBytes = int64(96)
	beforeWorkspace := baseline.BytesConsumed() - workspaceBytes
	if beforeWorkspace < 0 {
		t.Fatalf("baseline consumed fewer than %d workspace bytes: %d", workspaceBytes, baseline.BytesConsumed())
	}

	limited := NewEvaluationContextWithLimits(nil, 100, beforeWorkspace+workspaceBytes-1)
	if _, err := recordRenameFields(args, limited); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("one-byte-short combined workspace error = %v, want byte limit", err)
	}
	if got := limited.BytesConsumed(); got != beforeWorkspace {
		t.Fatalf("rejected combined workspace consumed %d bytes, want %d (no partial reservation)", got, beforeWorkspace)
	}

	allowed := NewEvaluationContextWithLimits(nil, 100, beforeWorkspace+workspaceBytes)
	if _, err := recordRenameFields(args, allowed); err != nil {
		t.Fatalf("exact-budget combined workspace: %v", err)
	}
	if got := allowed.BytesConsumed(); got != beforeWorkspace+workspaceBytes {
		t.Fatalf("exact-budget RenameFields consumed %d bytes, want %d", got, beforeWorkspace+workspaceBytes)
	}
}


func TestRecordRenameFieldsRandomizedMissingPolicyDifferential(t *testing.T) {
	rng := mathrand.New(mathrand.NewSource(1850))
	for iteration := 0; iteration < 120; iteration++ {
		fieldCount := 1 + rng.Intn(40)
		operationCount := rng.Intn(48)
		fields := make([]LazyRecordField, fieldCount)
		sourceNames := make([]string, fieldCount)
		calls := 0
		for i := range fields {
			name := "Field_" + strconv.Itoa(i)
			sourceNames[i] = name
			value := int64(i + 100)
			fields[i] = LazyRecordField{Name:name, Thunk:NewThunk(func(*EvaluationContext) (Value, error) {
				calls++
				return NumberFromInt64(value), nil
			})}
		}
		pairs := make([]Value, 0, operationCount)
		wantNames := append([]string(nil), sourceNames...)
		wantValues := make([]string, fieldCount)
		for i := range wantValues { wantValues[i] = strconv.FormatInt(int64(i+100), 10) }
		seenOld := make(map[string]bool, operationCount)
		for i := 0; i < operationCount; i++ {
			oldName := "absent_" + strconv.Itoa(rng.Intn(60))
			if fieldCount > 0 && rng.Intn(2) == 0 { oldName = sourceNames[rng.Intn(fieldCount)] }
			if seenOld[oldName] { oldName = "unique_absent_" + strconv.Itoa(i) }
			seenOld[oldName] = true
			newName := "renamed_" + strconv.Itoa(iteration) + "_" + strconv.Itoa(i)
			pairs = append(pairs, ListValue(TextValue(oldName), TextValue(newName)))
			found := false
			for fieldIndex, name := range wantNames {
				if name == oldName {
					wantNames[fieldIndex] = newName
					found = true
					break
				}
			}
			if !found && iteration%2 == 0 {
				wantNames = append(wantNames, newName)
				wantValues = append(wantValues, "null")
			}
		}
		policy := "Ignore"
		if iteration%2 == 0 { policy = "UseNull" }
		result, err := recordRenameFields([]Value{lazyRecordValue(fields), ListValue(pairs...), TextValue(policy)}, NewEvaluationContextWithLimits(nil, 10000, 1<<30))
		if err != nil { t.Fatalf("iteration %d policy %s: %v", iteration, policy, err) }
		if calls != 0 { t.Fatalf("iteration %d: RenameFields forced %d source thunks", iteration, calls) }
		if got, ok := result.RecordFieldCount(); !ok || got != int64(len(wantNames)) {
			t.Fatalf("iteration %d: field count=(%d,%v), want %d", iteration, got, ok, len(wantNames))
		}
		for i, wantName := range wantNames {
			field, fieldErr := result.RecordFieldAtWithContext(int64(i), NewEvaluationContext())
			if fieldErr != nil { t.Fatalf("iteration %d field %d: %v", iteration, i, fieldErr) }
			if field.Name != wantName { t.Fatalf("iteration %d field %d name=%q, want %q", iteration, i, field.Name, wantName) }
			if got, want := field.Value.String(), wantValues[i]; got != want {
				t.Fatalf("iteration %d field %d value=%s, want %s", iteration, i, got, want)
			}
		}
	}
}


func TestRecordRenameFieldsUsesExactCaseForLookupAndCollision(t *testing.T) {
	source := recordValueMustForP10682(
		RecordField{Name:"Name", Value:TextValue("upper")},
		RecordField{Name:"name", Value:TextValue("lower")},
	)
	result, err := recordRenameFields([]Value{source, ListValue(ListValue(TextValue("Name"), TextValue("NAME")))}, NewEvaluationContext())
	if err != nil { t.Fatalf("case-distinct rename: %v", err) }
	if got, want := materializedDiagnostic(t, result), `[NAME = "upper", name = "lower"]`; got != want {
		t.Fatalf("case-distinct rename = %s, want %s", got, want)
	}
	if _, err := recordRenameFields([]Value{source, ListValue(ListValue(TextValue("Name"), TextValue("name")))}, NewEvaluationContext()); err == nil {
		t.Fatal("RenameFields accepted a case-sensitive final-name collision")
	}
	ignored, err := recordRenameFields([]Value{source, ListValue(ListValue(TextValue("NAME"), TextValue("renamed"))), TextValue("Ignore")}, NewEvaluationContext())
	if err != nil { t.Fatalf("case-mismatched Ignore: %v", err) }
	if got, want := materializedDiagnostic(t, ignored), materializedDiagnostic(t, source); got != want {
		t.Fatalf("case-mismatched Ignore = %s, want unchanged %s", got, want)
	}
	missing, err := recordRenameFields([]Value{source, ListValue(ListValue(TextValue("NAME"), TextValue("renamed"))), TextValue("UseNull")}, NewEvaluationContext())
	if err != nil { t.Fatalf("case-mismatched UseNull: %v", err) }
	if got, want := materializedDiagnostic(t, missing), `[Name = "upper", name = "lower", renamed = null]`; got != want {
		t.Fatalf("case-mismatched UseNull = %s, want %s", got, want)
	}
}

func TestRecordRenameFieldsRandomizedFinalCollisionOracle(t *testing.T) {
	rng := mathrand.New(mathrand.NewSource(18501))
	for iteration := 0; iteration < 100; iteration++ {
		count := 2 + rng.Intn(32)
		fields := make([]LazyRecordField, count)
		pairs := make([]Value, 0, count/2)
		finalNames := make([]string, count)
		for i := 0; i < count; i++ {
			finalNames[i] = "source_" + strconv.Itoa(i)
			fields[i] = LazyRecordField{Name:finalNames[i], Thunk:NewThunk(func(*EvaluationContext) (Value, error) { return NullValue(), nil })}
		}
		operationCount := 1 + rng.Intn(count-1)
		for i := 0; i < operationCount; i++ {
			oldName := "source_" + strconv.Itoa(i)
			newName := "target_" + strconv.Itoa(iteration) + "_" + strconv.Itoa(i)
			if iteration%2 == 0 && i == 0 {
				newName = finalNames[count-1]
			}
			pairs = append(pairs, ListValue(TextValue(oldName), TextValue(newName)))
			finalNames[i] = newName
		}
		seen := make(map[string]struct{}, count)
		wantCollision := false
		for _, name := range finalNames {
			if _, exists := seen[name]; exists { wantCollision = true; break }
			seen[name] = struct{}{}
		}
		_, err := recordRenameFields([]Value{lazyRecordValue(fields), ListValue(pairs...)}, NewEvaluationContextWithLimits(nil, 10000, 1<<30))
		if wantCollision && err == nil {
			t.Fatalf("iteration %d: accepted duplicate final names %v", iteration, finalNames)
		}
		if !wantCollision && err != nil {
			t.Fatalf("iteration %d: rejected unique final names: %v", iteration, err)
		}
	}
}
