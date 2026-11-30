package runtime

import "testing"

func TestEvaluatorLazyRecordFieldAccess(t *testing.T) {
	tests := []struct{ source, want string }{
		{"[a = 1, b = 2][a]", "1"},
		{"let r = [bad = missing, good = 9] in r[good]", "9"},
		{"[a = 1][missing]?", "null"},
		{"[a = 1][a]", "1"},
	}
	for _, test := range tests {
		got, err := evaluateSource(t, test.source)
		if err != nil || got.String() != test.want {
			t.Errorf("Evaluate(%q) = %v, %v; want %s", test.source, got, err, test.want)
		}
	}
}

func TestEvaluatorRecordDoesNotForceUnselectedFields(t *testing.T) {
	got, err := evaluateSource(t, "let r = [first = missing, selected = 42, last = alsoMissing] in r[selected]")
	if err != nil || got.String() != "42" {
		t.Fatalf("selected record field forced another field: %v, %v", got, err)
	}
}

func TestEvaluatorRecordDuplicateFields(t *testing.T) {
	_, err := evaluateSource(t, "[a = 1, a = 2]")
	if err == nil { t.Fatal("duplicate record fields unexpectedly succeeded") }
}

func TestLazyRecordMaterialization(t *testing.T) {
	value, err := evaluateSource(t, "[a = 1, b = 2]")
	if err != nil { t.Fatal(err) }
	fields, err := value.FieldsWithContext(NewEvaluationContext())
	if err != nil || len(fields) != 2 || fields[1].Value.String() != "2" {
		t.Fatalf("materialized fields = %#v, %v", fields, err)
	}
}
