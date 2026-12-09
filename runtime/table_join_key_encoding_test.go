package runtime

import "testing"

func TestJoinOrderPredicateKeysRejectAmbiguousSeparator(t *testing.T) {
	tests := []struct {
		name      string
		predicate JoinOrderPredicate
		wantValid bool
	}{
		{name: "separator in single left key", predicate: JoinOrderPredicate{LeftKey: "a\x1fb", RightKey: "c"}},
		{name: "separator in single right key", predicate: JoinOrderPredicate{LeftKey: "a", RightKey: "b\x1fc"}},
		{name: "separator in composite left component", predicate: JoinOrderPredicate{LeftKeys: []string{"a\x1fb", "c"}, RightKeys: []string{"x", "y"}}},
		{name: "separator in composite right component", predicate: JoinOrderPredicate{LeftKeys: []string{"a", "b"}, RightKeys: []string{"x", "y\x1fz"}}},
		{name: "mixed left scalar and vector", predicate: JoinOrderPredicate{LeftKey: "customer", LeftKeys: []string{"customer"}, RightKey: "customer_id"}},
		{name: "mixed right scalar and vector", predicate: JoinOrderPredicate{LeftKey: "customer", RightKey: "customer_id", RightKeys: []string{"customer_id"}}},
		{name: "valid single keys", predicate: JoinOrderPredicate{LeftKey: "customer", RightKey: "customer_id"}, wantValid: true},
		{name: "valid composite keys", predicate: JoinOrderPredicate{LeftKeys: []string{"customer", "region"}, RightKeys: []string{"customer_id", "region_id"}}, wantValid: true},
		{name: "mismatched composite arity", predicate: JoinOrderPredicate{LeftKeys: []string{"a", "b"}, RightKeys: []string{"x"}}},
		{name: "empty component", predicate: JoinOrderPredicate{LeftKeys: []string{"a", ""}, RightKeys: []string{"x", "y"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			left, right, valid := joinOrderPredicateKeys(tt.predicate)
			if valid != tt.wantValid {
				t.Fatalf("valid = %v, want %v (left=%v right=%v)", valid, tt.wantValid, left, right)
			}
		})
	}
}
