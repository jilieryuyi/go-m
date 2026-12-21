package runtime

import "testing"

func TestCombinerTextByDelimiterRejectsMissingDelimiter(t *testing.T) {
	if _, err := combinerTextByDelimiter(nil, NewEvaluationContext()); err == nil {
		t.Fatal("missing delimiter returned nil error")
	}
}

func TestCombinerTextByDelimiterResultRejectsMissingValues(t *testing.T) {
	function, err := combinerTextByDelimiter([]Value{TextValue(",")}, NewEvaluationContext())
	if err != nil {
		t.Fatalf("create combiner: %v", err)
	}
	if _, err := invokeMFunction(function, nil, NewEvaluationContext()); err == nil {
		t.Fatal("missing values returned nil error")
	}
}
