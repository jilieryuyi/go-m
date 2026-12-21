package runtime

import (
	"math/big"
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestIncrementalCacheOwnershipTransferKeepsParentValuesDetached(t *testing.T) {
	environment := NewEnvironment(nil)
	program := parseSessionProgram(t, `section Main; shared A = 1 / 3;`)
	parent, err := NewEvaluationSession(nil, program, environment, 1)
	if err != nil {
		t.Fatal(err)
	}
	parentValue, err := parent.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	if _, found, err := parentValue.FieldWithContext("A", NewEvaluationContext()); err != nil || !found {
		t.Fatalf("force parent A: found=%v err=%v", found, err)
	}

	child, _, report, err := NewIncrementalEvaluationSessionWithOptions(
		parent, program, environment, 2,
		EvaluationSessionOptions{MaxCacheHistoryVersions: 0},
	)
	if err != nil {
		t.Fatal(err)
	}
	if report.Retained != 1 {
		t.Fatalf("retained values=%d; want 1", report.Retained)
	}

	parent.mu.Lock()
	var identityFound bool
	identity := semantic.MemberIdentity{Section: "Main", Member: "A"}
	if thunk := parent.memberThunks[identity]; thunk != nil {
		if value, completed := thunk.CompletedValue(); completed && value.number != nil {
			value.number.SetInt64(999)
			parent.memberValues[identity] = value
			identityFound = true
		}
	}
	parent.mu.Unlock()
	if !identityFound {
		t.Fatal("parent cached rational scalar missing")
	}

	childValue, err := child.Evaluate()
	if err != nil {
		t.Fatal(err)
	}
	got, found, err := childValue.FieldWithContext("A", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("read child A: found=%v err=%v", found, err)
	}
	want := new(big.Rat).SetFrac64(1, 3)
	if got.number == nil || got.number.Cmp(want) != 0 {
		t.Fatalf("child A=%v; want %s after mutating parent cache", got, want.RatString())
	}
}
