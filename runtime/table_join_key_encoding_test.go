package runtime

import "testing"

func TestJoinOrderPredicateKeysRejectAmbiguousSeparator(t *testing.T) {
	tests := []struct {
		name      string
		predicate JoinOrderPredicate
	}{
		{
			name: "separator in single left key",
			predicate: JoinOrderPredicate{LeftKey: "a\x1fb", RightKey: "c"},
		},
		{
			name: "separator in single right key",
			predicate: JoinOrderPredicate{LeftKey: "a", RightKey: "b\x1fc"},
		},
		{
			name: "separator in composite component",
			predicate: JoinOrderPredicate{LeftKeys: []string{"a\x1fb", "c"}, RightKeys: []string{"x", "y"}},
		},
		{
			name: "valid composite keys",
			predicate: JoinOrderPredicate{LeftKeys: []string{"a", "b"}, RightKeys: []string{"x", "y"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			left, right, valid := joinOrderPredicateKeys(tt.predicate)
			wantValid := tt.name == "valid composite keys"
			if valid != wantValid {
				t.Fatalf("valid = %v, want %v (left=%v right=%v)", valid, wantValid, left, right)
			}
		})
	}
}

func TestJoinOrderKeyNameCompositeEncodingRemainsUnambiguous(t *testing.T) {
	first := joinOrderKeyName([]string{"customer", "region"})
	second := joinOrderKeyName([]string{"customer\x1fregion"})
	if first == second {
		t.Fatalf("composite key encoding collision: %q", first)
	}
}
