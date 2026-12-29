package semantic

import "testing"

func TestGenericEvidenceParameterName(t *testing.T) {
	tests := []struct {
		path string
		want string
		ok   bool
	}{
		{path: "parameter.payload", want: "payload", ok: true},
		{path: "parameter.payload.field.Items", want: "payload", ok: true},
		{path: "parameter.items.item", want: "items", ok: true},
		{path: "declared.T.upper", ok: false},
		{path: "parameter.", ok: false},
		{path: "", ok: false},
	}
	for _, test := range tests {
		got, ok := genericEvidenceParameterName(test.path)
		if got != test.want || ok != test.ok {
			t.Errorf("genericEvidenceParameterName(%q) = (%q, %v), want (%q, %v)",
				test.path, got, ok, test.want, test.ok)
		}
	}
}

func TestGenericEvidenceParameterNameDoesNotConfuseParameterPrefixes(t *testing.T) {
	// A structural path is split at its first dot, not matched by a loose
	// string prefix: "item" must never claim evidence belonging to "items".
	got, ok := genericEvidenceParameterName("parameter.items.field.value")
	if !ok || got != "items" {
		t.Fatalf("parameter extraction = (%q, %v), want (items, true)", got, ok)
	}
}
