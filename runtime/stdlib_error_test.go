package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func evalErrorLibrary(t *testing.T, source string) Value {
	t.Helper()
	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 {
		t.Fatalf("parse %q: %v", source, diagnostics)
	}
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	value, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil {
		t.Fatalf("evaluate %q: %v", source, err)
	}
	return value
}

func TestErrorStandardLibraryRecordAndAccessors(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{`Error.Reason(Error.Record("DataFormat.Error", "invalid value", 42))`, `"DataFormat.Error"`},
		{`Error.Message(Error.Record("DataFormat.Error", "invalid value"))`, `"invalid value"`},
		{`Error.Detail(Error.Record("DataFormat.Error", "invalid value"))`, `null`},
	}
	for _, test := range tests {
		if got := evalErrorLibrary(t, test.source).String(); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
	detail := evalErrorLibrary(t, `Error.Detail(Error.Record("DataFormat.Error", "invalid value", [row = 7]))`)
	row, found, err := detail.FieldWithContext("row", NewEvaluationContext())
	if err != nil || !found || row.String() != "7" {
		t.Fatalf("Error.Detail record field row = %v, %v, %v", row, found, err)
	}
}

func TestErrorRecordCanBeRaisedAndCaught(t *testing.T) {
	got := evalErrorLibrary(t, `try error Error.Record("DataFormat.Error", "bad row", [index = 3])`)
	hasError, found := got.Field("HasError")
	if !found {
		t.Fatal("try result has no HasError field")
	}
	if value, _ := hasError.Logical(); !value {
		t.Fatal("try result did not report error")
	}
	record, found := got.Field("Error")
	if !found {
		t.Fatal("try result has no Error field")
	}
	if reason := evalErrorLibrary(t, `let caught = try error Error.Record("DataFormat.Error", "bad row", [index = 3]) in Error.Reason(caught[Error])`); reason.String() != `"DataFormat.Error"` {
		t.Fatalf("caught reason = %s", reason.String())
	}
	if message := evalErrorLibrary(t, `let caught = try error Error.Record("DataFormat.Error", "bad row", [index = 3]) in Error.Message(caught[Error])`); message.String() != `"bad row"` {
		t.Fatalf("caught message = %s", message.String())
	}
	if detail, ok := record.Field("Detail"); !ok || detail.Kind() != KindRecord {
		t.Fatalf("caught detail = %v, %v; want record", detail, ok)
	} else {
		row, found, fieldErr := detail.FieldWithContext("index", NewEvaluationContext())
		if fieldErr != nil || !found || row.String() != "3" {
			t.Fatalf("caught detail index = %v, %v, %v", row, found, fieldErr)
		}
	}
}

func TestErrorStandardLibraryRejectsInvalidRecords(t *testing.T) {
	for _, source := range []string{
		`Error.Record(1, "message")`,
		`Error.Record("reason", 2)`,
		`Error.Reason([Message = "missing reason"])`,
		`Error.Message([Reason = "missing message"])`,
		`Error.Detail("not a record")`,
		`Error.Reason([Reason = 1])`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", source, diagnostics)
		}
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil {
			t.Fatal(err)
		}
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
			t.Errorf("%s: expected error", source)
		}
	}
}
