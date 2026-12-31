package runtime

import (
	"errors"
	"testing"
)

func TestEvaluatorMAsAndIsTypeOperators(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{source: "42 as number", want: "42"},
		{source: "42 is number", want: "true"},
		{source: "\"42\" is number", want: "false"},
		{source: "null is nullable number", want: "true"},
		{source: "[A = 1] is [A = number]", want: "true"},
		{source: "[A = 1, B = 2] is [A = number]", want: "false"},
	}
	for _, test := range tests {
		t.Run(test.source, func(t *testing.T) {
			got, err := evaluateSource(t, test.source)
			if err != nil {
				t.Fatalf("evaluate: %v", err)
			}
			if got.String() != test.want {
				t.Fatalf("evaluate %q = %s, want %s", test.source, got.String(), test.want)
			}
		})
	}
}

func TestEvaluatorMAsAndIsSupportCompositeTypes(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{source: "{1, 2, 3} is {number}", want: "true"},
		{source: "{1, \"x\"} is {number}", want: "false"},
		{source: "{} is {number}", want: "true"},
		{source: "let f = (x as number) as number => x in f as function (x as number) as number", want: "<function>"},
		{source: "let f = (x as number) as number => x in f is function (x as number) as number", want: "true"},
		{source: "let f = (x as number) as number => x in f is function (x as text) as number", want: "false"},
	}
	for _, test := range tests {
		t.Run(test.source, func(t *testing.T) {
			got, err := evaluateSource(t, test.source)
			if err != nil {
				t.Fatalf("evaluate: %v", err)
			}
			if got.String() != test.want {
				t.Fatalf("evaluate %q = %s, want %s", test.source, got.String(), test.want)
			}
		})
	}
}

func TestEvaluatorAsRejectsNonConformingValue(t *testing.T) {
	_, err := evaluateSource(t, "\"not a number\" as number")
	if !errors.Is(err, ErrTypeMismatch) {
		t.Fatalf("as mismatch error = %v, want ErrTypeMismatch", err)
	}
}

func TestEvaluatorAsPreservesValueMetadata(t *testing.T) {
	got, err := evaluateSource(t, "(42 meta [Tag = \"kept\"]) as number")
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if got.Kind() != KindNumber || got.String() != "42" {
		t.Fatalf("as changed value: %v", got)
	}
	metadata, found := got.Metadata()
	if !found {
		t.Fatal("as discarded metadata")
	}
	tag, found, err := metadata.FieldWithContext("Tag", NewEvaluationContext())
	if text, ok := tag.Text(); err != nil || !found || !ok || text != "kept" {
		t.Fatalf("metadata Tag = %v, found=%v, err=%v", tag, found, err)
	}
}

func TestEvaluatorMAsAndIsSupportTableTypes(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{source: "#table(type table [A = number], {{1}, {2}}) is table [A = number]", want: "true"},
		{source: "#table(type table [A = number], {{1}, {2}}) is table [A = text]", want: "false"},
		{source: "#table(type table [A = number], {}) is table [A = number]", want: "true"},
	}
	for _, test := range tests {
		t.Run(test.source, func(t *testing.T) {
			got, err := evaluateSource(t, test.source)
			if err != nil {
				t.Fatalf("evaluate: %v", err)
			}
			if got.String() != test.want {
				t.Fatalf("evaluate %q = %s, want %s", test.source, got.String(), test.want)
			}
		})
	}
}

func TestEvaluatorMAsAndIsValidateTableRowsAndRecordShape(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{source: `#table(type table [A = number], {{"not a number"}}) is table [A = number]`, want: "false"},
		{source: `#table(type table [A = number], {{1}}) is table [A = number, optional B = text]`, want: "true"},
		{source: `#table(type table [A = number, B = text], {{1, "extra"}}) is table [A = number]`, want: "false"},
		{source: `#table(type table [A = number, B = text], {{1, "extra"}}) is table [A = number, ...]`, want: "true"},
	}
	for _, test := range tests {
		t.Run(test.source, func(t *testing.T) {
			got, err := evaluateSource(t, test.source)
			if err != nil {
				t.Fatalf("evaluate: %v", err)
			}
			if got.String() != test.want {
				t.Fatalf("evaluate %q = %s, want %s", test.source, got.String(), test.want)
			}
		})
	}
}

func TestEvaluatorAsRejectsTableWithNonconformingRow(t *testing.T) {
	_, err := evaluateSource(t, `#table(type table [A = number], {{"not a number"}}) as table [A = number]`)
	if !errors.Is(err, ErrTypeMismatch) {
		t.Fatalf("table as mismatch error = %v, want ErrTypeMismatch", err)
	}
}
