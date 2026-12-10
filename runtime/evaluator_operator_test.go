package runtime

import (
	"errors"
	"testing"
)

func TestEvaluatorScalarOperators(t *testing.T) {
	tests := []struct { source, want string }{
		{"1 + 2 * 3", "7"},
		{"(1 + 2) * 3", "9"},
		{"7 / 2", "7/2"},
		{"-2 + +5", "3"},
		{"not false", "true"},
		{"1 < 2", "true"},
		{"2 >= 2", "true"},
		{"\"a\" & \"b\"", "\"ab\""},
		{"1 = 1.0", "true"},
		{"null ?? 9", "9"},
		{"4 ?? missing", "4"},
		{"if 2 > 1 then 10 else 20", "10"},
		{"if false then missing else 20", "20"},
		{"false and missing", "false"},
		{"true or missing", "true"},
	}
	for _, test := range tests {
		got, err := evaluateSource(t, test.source)
		if err != nil || got.String() != test.want {
			t.Errorf("Evaluate(%q) = %v, %v; want %s", test.source, got, err, test.want)
		}
	}
}

func TestEvaluatorOperatorErrors(t *testing.T) {
	for _, source := range []string{"1 / 0", "1 + true", "not 1", "if 1 then 2 else 3"} {
		_, err := evaluateSource(t, source)
		if err == nil { t.Errorf("Evaluate(%q) unexpectedly succeeded", source) }
	}
	_, err := evaluateSource(t, "1 / 0")
	if !errors.Is(err, ErrDivisionByZero) { t.Fatalf("division error = %v", err) }
}

func TestEvaluatorClosurePreservesThunkContext(t *testing.T) {
	_, err := evaluateSource(t, "let a = f(), f = () => a in a")
	if !errors.Is(err, ErrCyclicThunk) {
		t.Fatalf("recursive function dependency = %v, want ErrCyclicThunk", err)
	}
}

func TestEvaluatorMetaOperatorMergesExistingMetadata(t *testing.T) {
	value, err := evaluateSource(t, `"Mozart" meta [Rating = 5] meta [Tags = {"Classical"}, Rating = 6]`)
	if err != nil {
		t.Fatal(err)
	}
	if value.String() != `"Mozart"` {
		t.Fatalf("metadata changed underlying value: %s", value)
	}
	metadata, ok := value.Metadata()
	if !ok {
		t.Fatal("metadata missing")
	}
	rating, found, err := metadata.FieldWithContext("Rating", NewEvaluationContext())
	if err != nil || !found || rating.String() != "6" {
		t.Fatalf("Rating = %v, %v, %v; want 6", rating, found, err)
	}
	tags, found, err := metadata.FieldWithContext("Tags", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("Tags = %v, %v, %v", tags, found, err)
	}
	items, err := tags.List()
	if err != nil || len(items) != 1 || items[0].String() != `"Classical"` {
		t.Fatalf("Tags items = %v, %v; want [Classical]", items, err)
	}
}

func TestValueReplaceMetadataDoesNotMerge(t *testing.T) {
	value, err := evaluateSource(t, `Value.ReplaceMetadata("Mozart" meta [Rating = 5], [Tags = {"Classical"}])`)
	if err != nil {
		t.Fatal(err)
	}
	metadata, ok := value.Metadata()
	if !ok {
		t.Fatal("replacement metadata missing")
	}
	if _, found, err := metadata.FieldWithContext("Rating", NewEvaluationContext()); err != nil || found {
		t.Fatalf("old Rating survived replacement: found=%v err=%v", found, err)
	}
	if _, found, err := metadata.FieldWithContext("Tags", NewEvaluationContext()); err != nil || !found {
		t.Fatalf("replacement Tags missing: found=%v err=%v", found, err)
	}
}
