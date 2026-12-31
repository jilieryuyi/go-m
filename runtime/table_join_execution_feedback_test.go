package runtime

import "testing"

func TestNewJoinExecutionFeedbackCopiesObservations(t *testing.T) {
	actual := []uint64{12, 8, 3}
	feedback, err := NewJoinExecutionFeedback("plan-42", actual)
	if err != nil {
		t.Fatal(err)
	}
	actual[0] = 999
	if feedback.ActualRowsAfterStep[0] != 12 {
		t.Fatalf("feedback changed with caller slice: %+v", feedback)
	}
	clone := feedback.Clone()
	clone.ActualRowsAfterStep[1] = 777
	if feedback.ActualRowsAfterStep[1] != 8 {
		t.Fatalf("clone aliases original: %+v", feedback)
	}
}

func TestNewJoinExecutionFeedbackRequiresPlanID(t *testing.T) {
	if _, err := NewJoinExecutionFeedback("", []uint64{1}); err == nil {
		t.Fatal("expected empty plan ID to fail")
	}
}

func TestAnalyzeJoinExecutionFeedbackChecksPlanIdentity(t *testing.T) {
	plan := JoinOrderPlan{EstimatedRowsAfterStep: []uint64{100, 20}}
	feedback, err := NewJoinExecutionFeedback("plan-a", []uint64{100, 40})
	if err != nil {
		t.Fatal(err)
	}
	steps, summary, err := AnalyzeJoinExecutionFeedback("plan-a", plan, feedback)
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) != 2 || summary.UnderestimatedSteps != 1 || summary.ExactSteps != 1 {
		t.Fatalf("analysis = %+v, %+v", steps, summary)
	}
	if _, _, err := AnalyzeJoinExecutionFeedback("plan-b", plan, feedback); err == nil {
		t.Fatal("expected plan identity mismatch")
	}
}

func TestAnalyzeJoinExecutionFeedbackRejectsStepMismatch(t *testing.T) {
	plan := JoinOrderPlan{EstimatedRowsAfterStep: []uint64{100, 20}}
	feedback, err := NewJoinExecutionFeedback("plan-a", []uint64{100})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := AnalyzeJoinExecutionFeedback("plan-a", plan, feedback); err == nil {
		t.Fatal("expected observation count mismatch")
	}
}


func TestNewJoinExecutionFeedbackForExecutionRequiresIdentityAndCopiesValues(t *testing.T) {
	if _, err := NewJoinExecutionFeedbackForExecution("plan", "", []uint64{1}); err == nil {
		t.Fatal("expected empty execution ID to fail")
	}
	values := []uint64{9, 4}
	feedback, err := NewJoinExecutionFeedbackForExecution("plan", "exec-1", values)
	if err != nil { t.Fatal(err) }
	values[0] = 100
	if feedback.ExecutionID != "exec-1" || feedback.ActualRowsAfterStep[0] != 9 {
		t.Fatalf("execution feedback was not independently captured: %+v", feedback)
	}
	clone := feedback.Clone()
	if clone.ExecutionID != feedback.ExecutionID {
		t.Fatalf("clone lost execution ID: %+v", clone)
	}
}
