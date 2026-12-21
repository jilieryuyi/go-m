package runtime

import (
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestIncrementalExecutionTrackerReleasesDependentsInOrder(t *testing.T) {
	a := semantic.MemberIdentity{Section:"Main", Member:"A"}
	b := semantic.MemberIdentity{Section:"Main", Member:"B"}
	c := semantic.MemberIdentity{Section:"Main", Member:"C"}
	d := semantic.MemberIdentity{Section:"Main", Member:"D"}
	plan := IncrementalExecutionPlan{Steps: []IncrementalExecutionStep{
		{Index:0, Members: []EvaluationPlanMember{{Identity:a}}},
		{Index:1, Members: []EvaluationPlanMember{{Identity:b, Dependencies: []semantic.MemberIdentity{a}}}},
		{Index:2, Members: []EvaluationPlanMember{{Identity:c, Dependencies: []semantic.MemberIdentity{b}}}},
		{Index:3, Members: []EvaluationPlanMember{{Identity:d}}},
	}}
	tracker := NewIncrementalExecutionTracker(plan)
	if got, want := tracker.Ready(), []int{0,3}; !reflect.DeepEqual(got,want) { t.Fatalf("ready = %v, want %v",got,want) }
	if err := tracker.Start(1); err == nil { t.Fatal("dependent started before prerequisite") }
	if err := tracker.Start(0); err != nil { t.Fatal(err) }
	if err := tracker.Complete(0); err != nil { t.Fatal(err) }
	if got, want := tracker.Ready(), []int{1,3}; !reflect.DeepEqual(got,want) { t.Fatalf("ready = %v, want %v",got,want) }
	if err := tracker.Start(1); err != nil { t.Fatal(err) }
	if err := tracker.Complete(1); err != nil { t.Fatal(err) }
	if got, want := tracker.Ready(), []int{2,3}; !reflect.DeepEqual(got,want) { t.Fatalf("ready = %v, want %v",got,want) }
}

func TestIncrementalExecutionTrackerFailureBlocksTransitiveDependents(t *testing.T) {
	a := semantic.MemberIdentity{Section:"Main", Member:"A"}
	b := semantic.MemberIdentity{Section:"Main", Member:"B"}
	c := semantic.MemberIdentity{Section:"Main", Member:"C"}
	d := semantic.MemberIdentity{Section:"Main", Member:"D"}
	plan := IncrementalExecutionPlan{Steps: []IncrementalExecutionStep{
		{Index:0, Members: []EvaluationPlanMember{{Identity:a}}},
		{Index:1, Members: []EvaluationPlanMember{{Identity:b, Dependencies: []semantic.MemberIdentity{a}}}},
		{Index:2, Members: []EvaluationPlanMember{{Identity:c, Dependencies: []semantic.MemberIdentity{b}}}},
		{Index:3, Members: []EvaluationPlanMember{{Identity:d}}},
	}}
	tracker := NewIncrementalExecutionTracker(plan)
	if got, want := tracker.Ready(), []int{0,3}; !reflect.DeepEqual(got,want) { t.Fatalf("initial ready = %v, want %v",got,want) }
	if err := tracker.Start(0); err != nil { t.Fatal(err) }
	cause := errors.New("evaluation failed")
	if err := tracker.Fail(0,cause); err != nil { t.Fatal(err) }
	got := tracker.Snapshot()
	if got[0].State != IncrementalStepFailed || got[0].Error != cause.Error() { t.Fatalf("failed step = %+v",got[0]) }
	if got[1].State != IncrementalStepBlocked || got[2].State != IncrementalStepBlocked { t.Fatalf("dependent states = %+v",got) }
	if got[3].State != IncrementalStepReady { t.Fatalf("independent step was affected: %+v",got[3]) }
	if ready, want := tracker.Ready(), []int{3}; !reflect.DeepEqual(ready,want) { t.Fatalf("ready after failure = %v, want %v",ready,want) }
	// Snapshot slices are detached: callers cannot corrupt tracker dependencies.
	got[3].Prerequisites = append(got[3].Prerequisites, 99)
	got[3].Dependents = append(got[3].Dependents, 99)
	again := tracker.Snapshot()
	if len(again[3].Prerequisites) != 0 || len(again[3].Dependents) != 0 { t.Fatalf("snapshot mutation leaked into tracker: %+v",again[3]) }
}

func TestIncrementalExecutionTrackerTreatsUnaffectedDependenciesAsSatisfied(t *testing.T) {
	base := semantic.MemberIdentity{Section:"Main", Member:"Base"}
	changed := semantic.MemberIdentity{Section:"Main", Member:"Changed"}
	tracker := NewIncrementalExecutionTracker(IncrementalExecutionPlan{Steps: []IncrementalExecutionStep{
		{Index:0, Members: []EvaluationPlanMember{{Identity:changed, Dependencies: []semantic.MemberIdentity{base}}}},
	}, Unaffected: []semantic.MemberIdentity{base}})
	if got := tracker.Ready(); !reflect.DeepEqual(got, []int{0}) { t.Fatalf("ready = %v, want [0]",got) }
}


func TestIncrementalExecutionTrackerRejectsInvalidTransitions(t *testing.T) {
	identity := semantic.MemberIdentity{Section:"Main", Member:"A"}
	tracker := NewIncrementalExecutionTracker(IncrementalExecutionPlan{Steps: []IncrementalExecutionStep{
		{Index:0, Members: []EvaluationPlanMember{{Identity:identity}}},
	}})

	if err := tracker.Start(-1); err == nil { t.Fatal("Start(-1) should fail") }
	if err := tracker.Start(1); err == nil { t.Fatal("Start(out of range) should fail") }
	if err := tracker.Complete(0); err == nil { t.Fatal("Complete(ready) should fail") }
	if err := tracker.Fail(0, errors.New("not running")); err == nil { t.Fatal("Fail(ready) should fail") }

	if err := tracker.Start(0); err != nil { t.Fatal(err) }
	if err := tracker.Start(0); err == nil { t.Fatal("starting a running step twice should fail") }
	if err := tracker.Fail(0, errors.New("failure")); err != nil { t.Fatal(err) }
	if err := tracker.Complete(0); err == nil { t.Fatal("completing a failed step should fail") }
	if err := tracker.Fail(0, errors.New("second failure")); err == nil { t.Fatal("failing a failed step twice should fail") }

	got := tracker.Snapshot()
	if got[0].State != IncrementalStepFailed || got[0].Error != "failure" {
		t.Fatalf("invalid transitions changed terminal state: %+v", got[0])
	}
}

func TestIncrementalExecutionTrackerDeduplicatesAndSortsEdges(t *testing.T) {
	a := semantic.MemberIdentity{Section:"Main", Member:"A"}
	b := semantic.MemberIdentity{Section:"Main", Member:"B"}
	c := semantic.MemberIdentity{Section:"Main", Member:"C"}
	tracker := NewIncrementalExecutionTracker(IncrementalExecutionPlan{Steps: []IncrementalExecutionStep{
		{Index:0, Members: []EvaluationPlanMember{{Identity:a}}},
		{Index:1, Members: []EvaluationPlanMember{{Identity:b}}},
		{Index:2, Members: []EvaluationPlanMember{{Identity:c, Dependencies: []semantic.MemberIdentity{b,a,b,a}}}},
	}})
	got := tracker.Snapshot()
	if want := []int{0,1}; !reflect.DeepEqual(got[2].Prerequisites,want) {
		t.Fatalf("prerequisites = %v, want %v",got[2].Prerequisites,want)
	}
	if want := []int{2}; !reflect.DeepEqual(got[0].Dependents,want) {
		t.Fatalf("A dependents = %v, want %v",got[0].Dependents,want)
	}
	if want := []int{2}; !reflect.DeepEqual(got[1].Dependents,want) {
		t.Fatalf("B dependents = %v, want %v",got[1].Dependents,want)
	}
}

func TestIncrementalExecutionTrackerCancellationBlocksDependents(t *testing.T) {
	a := semantic.MemberIdentity{Section: "Main", Member: "A"}
	b := semantic.MemberIdentity{Section: "Main", Member: "B"}
	c := semantic.MemberIdentity{Section: "Main", Member: "C"}
	d := semantic.MemberIdentity{Section: "Main", Member: "D"}
	tracker := NewIncrementalExecutionTracker(IncrementalExecutionPlan{Steps: []IncrementalExecutionStep{
		{Index: 0, Members: []EvaluationPlanMember{{Identity: a}}},
		{Index: 1, Members: []EvaluationPlanMember{{Identity: b, Dependencies: []semantic.MemberIdentity{a}}}},
		{Index: 2, Members: []EvaluationPlanMember{{Identity: c, Dependencies: []semantic.MemberIdentity{b}}}},
		{Index: 3, Members: []EvaluationPlanMember{{Identity: d}}},
	}})
	if err := tracker.Start(0); err != nil { t.Fatal(err) }
	cause := errors.New("caller canceled execution")
	if err := tracker.Cancel(0, cause); err != nil { t.Fatal(err) }
	got := tracker.Snapshot()
	if got[0].State != IncrementalStepCanceled || got[0].Error != cause.Error() {
		t.Fatalf("canceled step = %+v", got[0])
	}
	if got[1].State != IncrementalStepBlocked || got[2].State != IncrementalStepBlocked {
		t.Fatalf("transitive dependents not blocked: %+v", got)
	}
	if got[1].Error != "blocked by canceled prerequisite step 0" {
		t.Fatalf("dependent reason = %q", got[1].Error)
	}
	if got[3].State != IncrementalStepReady {
		t.Fatalf("independent step changed after cancellation: %+v", got[3])
	}
	if err := tracker.Complete(0); err == nil { t.Fatal("canceled step must not complete") }
	if err := tracker.Fail(0, errors.New("late failure")); err == nil { t.Fatal("canceled step must not become failed") }
}


func TestIncrementalExecutionTrackerStartNextFollowsDependencyQueue(t *testing.T) {
	a := semantic.MemberIdentity{Section: "Main", Member: "A"}
	b := semantic.MemberIdentity{Section: "Main", Member: "B"}
	c := semantic.MemberIdentity{Section: "Main", Member: "C"}
	d := semantic.MemberIdentity{Section: "Main", Member: "D"}
	tracker := NewIncrementalExecutionTracker(IncrementalExecutionPlan{Steps: []IncrementalExecutionStep{
		{Index: 0, Members: []EvaluationPlanMember{{Identity: a}}},
		{Index: 1, Members: []EvaluationPlanMember{{Identity: b, Dependencies: []semantic.MemberIdentity{a}}}},
		{Index: 2, Members: []EvaluationPlanMember{{Identity: c, Dependencies: []semantic.MemberIdentity{b}}}},
		{Index: 3, Members: []EvaluationPlanMember{{Identity: d}}},
	}})
	first, ok := tracker.StartNext()
	if !ok || first != 0 {
		t.Fatalf("first StartNext = (%d,%v), want (0,true)", first, ok)
	}
	second, ok := tracker.StartNext()
	if !ok || second != 3 {
		t.Fatalf("second StartNext = (%d,%v), want (3,true)", second, ok)
	}
	if _, ok := tracker.StartNext(); ok {
		t.Fatal("no additional step should be ready")
	}
	if err := tracker.Complete(0); err != nil {
		t.Fatal(err)
	}
	third, ok := tracker.StartNext()
	if !ok || third != 1 {
		t.Fatalf("third StartNext = (%d,%v), want (1,true)", third, ok)
	}
	if err := tracker.Complete(1); err != nil {
		t.Fatal(err)
	}
	fourth, ok := tracker.StartNext()
	if !ok || fourth != 2 {
		t.Fatalf("fourth StartNext = (%d,%v), want (2,true)", fourth, ok)
	}
	if err := tracker.Complete(2); err != nil {
		t.Fatal(err)
	}
	if _, ok := tracker.StartNext(); ok {
		t.Fatal("completed tracker unexpectedly returned another step")
	}
}


func TestIncrementalExecutionTrackerMixesManualAndQueuedClaims(t *testing.T) {
	identities := []semantic.MemberIdentity{
		{Section:"Main", Member:"A"},
		{Section:"Main", Member:"B"},
		{Section:"Main", Member:"C"},
		{Section:"Main", Member:"D"},
	}
	tracker := NewIncrementalExecutionTracker(IncrementalExecutionPlan{Steps: []IncrementalExecutionStep{
		{Index:0, Members: []EvaluationPlanMember{{Identity: identities[0]}}},
		{Index:1, Members: []EvaluationPlanMember{{Identity: identities[1]}}},
		{Index:2, Members: []EvaluationPlanMember{{Identity: identities[2], Dependencies: []semantic.MemberIdentity{identities[0]}}}},
		{Index:3, Members: []EvaluationPlanMember{{Identity: identities[3]}}},
	}})

	// Claim index 1 through the compatibility API. Its queued entry must
	// become stale and must not be returned a second time by StartNext.
	if err := tracker.Start(1); err != nil { t.Fatal(err) }
	if index, ok := tracker.StartNext(); !ok || index != 0 {
		t.Fatalf("first queued claim = (%d,%v), want (0,true)", index, ok)
	}
	if index, ok := tracker.StartNext(); !ok || index != 3 {
		t.Fatalf("second queued claim = (%d,%v), want (3,true)", index, ok)
	}
	if _, ok := tracker.StartNext(); ok {
		t.Fatal("stale manually claimed entry was returned again")
	}
	if err := tracker.Complete(0); err != nil { t.Fatal(err) }
	if index, ok := tracker.StartNext(); !ok || index != 2 {
		t.Fatalf("released dependent claim = (%d,%v), want (2,true)", index, ok)
	}
	for _, index := range []int{1, 2, 3} {
		if err := tracker.Complete(index); err != nil { t.Fatalf("complete %d: %v", index, err) }
	}
	for _, step := range tracker.Snapshot() {
		if step.State != IncrementalStepCompleted {
			t.Fatalf("step %d ended in %s", step.Index, step.State)
		}
	}
}

func TestIncrementalExecutionTrackerFailureWithMultipleRunningPrerequisites(t *testing.T) {
	a := semantic.MemberIdentity{Section:"Main", Member:"A"}
	b := semantic.MemberIdentity{Section:"Main", Member:"B"}
	c := semantic.MemberIdentity{Section:"Main", Member:"C"}
	d := semantic.MemberIdentity{Section:"Main", Member:"D"}
	tracker := NewIncrementalExecutionTracker(IncrementalExecutionPlan{Steps: []IncrementalExecutionStep{
		{Index:0, Members: []EvaluationPlanMember{{Identity:a}}},
		{Index:1, Members: []EvaluationPlanMember{{Identity:b}}},
		{Index:2, Members: []EvaluationPlanMember{{Identity:c, Dependencies: []semantic.MemberIdentity{a,b}}}},
		{Index:3, Members: []EvaluationPlanMember{{Identity:d, Dependencies: []semantic.MemberIdentity{c}}}},
	}})
	for _, expected := range []int{0,1} {
		index, ok := tracker.StartNext()
		if !ok || index != expected { t.Fatalf("claim = (%d,%v), want (%d,true)", index, ok, expected) }
	}
	if err := tracker.Fail(0, errors.New("A failed")); err != nil { t.Fatal(err) }
	if err := tracker.Complete(1); err != nil { t.Fatal(err) }
	got := tracker.Snapshot()
	if got[0].State != IncrementalStepFailed || got[1].State != IncrementalStepCompleted {
		t.Fatalf("prerequisite states = %s, %s", got[0].State, got[1].State)
	}
	if got[2].State != IncrementalStepBlocked || got[3].State != IncrementalStepBlocked {
		t.Fatalf("multi-prerequisite dependent closure = %+v", got)
	}
	if _, ok := tracker.StartNext(); ok {
		t.Fatal("blocked dependents must never be queued")
	}
}

func TestIncrementalExecutionTrackerCompactsConsumedReadyQueue(t *testing.T) {
	const count = 2048
	plan := IncrementalExecutionPlan{Steps: make([]IncrementalExecutionStep, count)}
	for index := range plan.Steps {
		identity := semantic.MemberIdentity{Section:"Bench", Member:fmt.Sprintf("M%d", index)}
		plan.Steps[index] = IncrementalExecutionStep{
			Index:index,
			Members: []EvaluationPlanMember{{Identity:identity}},
		}
	}
	tracker := NewIncrementalExecutionTracker(plan)
	for expected := 0; expected < 1024; expected++ {
		index, ok := tracker.StartNext()
		if !ok || index != expected {
			t.Fatalf("claim %d = (%d,%v)", expected, index, ok)
		}
	}
	if tracker.readyQueueHead != 0 || len(tracker.readyQueue) != count-1024 {
		t.Fatalf("queue was not compacted: head=%d len=%d", tracker.readyQueueHead, len(tracker.readyQueue))
	}
	for expected := 1024; expected < count; expected++ {
		index, ok := tracker.StartNext()
		if !ok || index != expected {
			t.Fatalf("claim %d = (%d,%v)", expected, index, ok)
		}
	}
	if tracker.readyQueueHead != 0 || len(tracker.readyQueue) != 0 {
		t.Fatalf("exhausted queue retained entries: head=%d len=%d", tracker.readyQueueHead, len(tracker.readyQueue))
	}
}


func TestIncrementalExecutionTrackerMultipleFailuresShareBlockedClosure(t *testing.T) {
	a := semantic.MemberIdentity{Section:"Main", Member:"A"}
	b := semantic.MemberIdentity{Section:"Main", Member:"B"}
	c := semantic.MemberIdentity{Section:"Main", Member:"C"}
	d := semantic.MemberIdentity{Section:"Main", Member:"D"}
	e := semantic.MemberIdentity{Section:"Main", Member:"E"}
	tracker := NewIncrementalExecutionTracker(IncrementalExecutionPlan{Steps: []IncrementalExecutionStep{
		{Index:0, Members: []EvaluationPlanMember{{Identity:a}}},
		{Index:1, Members: []EvaluationPlanMember{{Identity:b}}},
		{Index:2, Members: []EvaluationPlanMember{{Identity:c, Dependencies: []semantic.MemberIdentity{a,b}}}},
		{Index:3, Members: []EvaluationPlanMember{{Identity:d, Dependencies: []semantic.MemberIdentity{c}}}},
		{Index:4, Members: []EvaluationPlanMember{{Identity:e}}},
	}})
	for _, expected := range []int{0,1,4} {
		index, ok := tracker.StartNext()
		if !ok || index != expected { t.Fatalf("claim = (%d,%v), want (%d,true)", index, ok, expected) }
	}
	if err := tracker.Fail(0, errors.New("A failed")); err != nil { t.Fatal(err) }
	if err := tracker.Fail(1, errors.New("B failed")); err != nil { t.Fatal(err) }
	if err := tracker.Complete(4); err != nil { t.Fatal(err) }
	got := tracker.Snapshot()
	want := []IncrementalStepState{
		IncrementalStepFailed, IncrementalStepFailed,
		IncrementalStepBlocked, IncrementalStepBlocked,
		IncrementalStepCompleted,
	}
	for index, state := range want {
		if got[index].State != state {
			t.Errorf("step %d state=%s want=%s", index, got[index].State, state)
		}
	}
	if got[2].Error != "blocked by failed prerequisite step 0" {
		t.Errorf("shared dependent error changed after second failure: %q", got[2].Error)
	}
	if _, ok := tracker.StartNext(); ok {
		t.Fatal("failed or blocked work was unexpectedly made runnable")
	}
}

func TestIncrementalExecutionTrackerHighFanInAndFanOut(t *testing.T) {
	const roots = 32
	const leaves = 512
	plan := IncrementalExecutionPlan{Steps: make([]IncrementalExecutionStep, 1+roots+1+leaves)}
	center := semantic.MemberIdentity{Section:"Graph", Member:"Center"}
	plan.Steps[0] = IncrementalExecutionStep{Index:0, Members: []EvaluationPlanMember{{Identity:center}}}
	rootIDs := make([]semantic.MemberIdentity, roots)
	for i := 0; i < roots; i++ {
		rootIDs[i] = semantic.MemberIdentity{Section:"Graph", Member:fmt.Sprintf("Root%d", i)}
		plan.Steps[i+1] = IncrementalExecutionStep{
			Index:i+1,
			Members: []EvaluationPlanMember{{Identity:rootIDs[i], Dependencies: []semantic.MemberIdentity{center}}},
		}
	}
	// A high-fan-in node depends on every root, followed by a high-fan-out
	// layer. It is intentionally separate from the center's direct fan-out.
	hub := semantic.MemberIdentity{Section:"Graph", Member:"Hub"}
	hubDependencies := append([]semantic.MemberIdentity(nil), rootIDs...)
	plan.Steps[roots+1] = IncrementalExecutionStep{
		Index:roots+1,
		Members: []EvaluationPlanMember{{Identity:hub, Dependencies:hubDependencies}},
	}
	for i := 0; i < leaves; i++ {
		identity := semantic.MemberIdentity{Section:"Graph", Member:fmt.Sprintf("Leaf%d", i)}
		plan.Steps[roots+2+i] = IncrementalExecutionStep{
			Index:roots+2+i,
			Members: []EvaluationPlanMember{{Identity:identity, Dependencies: []semantic.MemberIdentity{hub}}},
		}
	}

	tracker := NewIncrementalExecutionTracker(plan)
	index, ok := tracker.StartNext()
	if !ok || index != 0 { t.Fatalf("center claim=(%d,%v)", index, ok) }
	if err := tracker.Complete(0); err != nil { t.Fatal(err) }
	for expected := 1; expected <= roots; expected++ {
		index, ok = tracker.StartNext()
		if !ok || index != expected { t.Fatalf("root claim=(%d,%v), want %d", index, ok, expected) }
		if err := tracker.Complete(index); err != nil { t.Fatal(err) }
	}
	index, ok = tracker.StartNext()
	if !ok || index != roots+1 { t.Fatalf("hub claim=(%d,%v)", index, ok) }
	if err := tracker.Complete(index); err != nil { t.Fatal(err) }
	for expected := roots+2; expected < len(plan.Steps); expected++ {
		index, ok = tracker.StartNext()
		if !ok || index != expected { t.Fatalf("leaf claim=(%d,%v), want %d", index, ok, expected) }
		if err := tracker.Complete(index); err != nil { t.Fatal(err) }
	}
	for _, step := range tracker.Snapshot() {
		if step.State != IncrementalStepCompleted {
			t.Fatalf("step %d ended in %s", step.Index, step.State)
		}
	}
}


// A converging dependency graph must visit each blocked node once even when
// many paths reach the same downstream node.
func TestIncrementalExecutionTrackerFailurePropagationDeduplicatesDiamondClosure(t *testing.T) {
	const branches = 64
	const leaves = 256
	plan := IncrementalExecutionPlan{Steps: make([]IncrementalExecutionStep, 1+branches+1+leaves)}
	root := semantic.MemberIdentity{Section: "Graph", Member: "Root"}
	plan.Steps[0] = IncrementalExecutionStep{Index: 0, Members: []EvaluationPlanMember{{Identity: root}}}
	branchIDs := make([]semantic.MemberIdentity, branches)
	for i := 0; i < branches; i++ {
		branchIDs[i] = semantic.MemberIdentity{Section: "Graph", Member: fmt.Sprintf("Branch%d", i)}
		plan.Steps[i+1] = IncrementalExecutionStep{
			Index: i+1,
			Members: []EvaluationPlanMember{{Identity: branchIDs[i], Dependencies: []semantic.MemberIdentity{root}}},
		}
	}
	hub := semantic.MemberIdentity{Section: "Graph", Member: "Hub"}
	plan.Steps[branches+1] = IncrementalExecutionStep{
		Index: branches+1,
		Members: []EvaluationPlanMember{{Identity: hub, Dependencies: branchIDs}},
	}
	for i := 0; i < leaves; i++ {
		identity := semantic.MemberIdentity{Section: "Graph", Member: fmt.Sprintf("Leaf%d", i)}
		plan.Steps[branches+2+i] = IncrementalExecutionStep{
			Index: branches+2+i,
			Members: []EvaluationPlanMember{{Identity: identity, Dependencies: []semantic.MemberIdentity{hub}}},
		}
	}

	tracker := NewIncrementalExecutionTracker(plan)
	if index, ok := tracker.StartNext(); !ok || index != 0 {
		t.Fatalf("root claim = (%d,%v)", index, ok)
	}
	if err := tracker.Fail(0, errors.New("root failed")); err != nil {
		t.Fatal(err)
	}
	for index, step := range tracker.Snapshot() {
		if index == 0 {
			if step.State != IncrementalStepFailed {
				t.Fatalf("root state = %s", step.State)
			}
			continue
		}
		if step.State != IncrementalStepBlocked {
			t.Fatalf("step %d state = %s, want blocked", index, step.State)
		}
		if step.Error != "blocked by failed prerequisite step 0" {
			t.Fatalf("step %d reason = %q", index, step.Error)
		}
	}
	if _, ok := tracker.StartNext(); ok {
		t.Fatal("blocked closure unexpectedly produced runnable work")
	}
}


// Failure and cancellation propagation share a scratch queue. Reusing the
// same backing array avoids one queue allocation for every later traversal.
func TestIncrementalExecutionTrackerReusesBlockedQueue(t *testing.T) {
	ids := []semantic.MemberIdentity{
		{Section: "Main", Member: "A"},
		{Section: "Main", Member: "B"},
		{Section: "Main", Member: "C"},
		{Section: "Main", Member: "D"},
		{Section: "Main", Member: "E"},
		{Section: "Main", Member: "F"},
	}
	plan := IncrementalExecutionPlan{Steps: []IncrementalExecutionStep{
		{Index: 0, Members: []EvaluationPlanMember{{Identity: ids[0]}}},
		{Index: 1, Members: []EvaluationPlanMember{{Identity: ids[1], Dependencies: []semantic.MemberIdentity{ids[0]}}}},
		{Index: 2, Members: []EvaluationPlanMember{{Identity: ids[2], Dependencies: []semantic.MemberIdentity{ids[1]}}}},
		{Index: 3, Members: []EvaluationPlanMember{{Identity: ids[3]}}},
		{Index: 4, Members: []EvaluationPlanMember{{Identity: ids[4], Dependencies: []semantic.MemberIdentity{ids[3]}}}},
		{Index: 5, Members: []EvaluationPlanMember{{Identity: ids[5], Dependencies: []semantic.MemberIdentity{ids[4]}}}},
	}}
	tracker := NewIncrementalExecutionTracker(plan)
	if err := tracker.Start(0); err != nil { t.Fatal(err) }
	if err := tracker.Fail(0, errors.New("first failure")); err != nil { t.Fatal(err) }
	if len(tracker.blockedQueue) != 0 || cap(tracker.blockedQueue) == 0 {
		t.Fatalf("scratch queue not reset/retained after first traversal: len=%d cap=%d", len(tracker.blockedQueue), cap(tracker.blockedQueue))
	}
	firstBuffer := &tracker.blockedQueue[:cap(tracker.blockedQueue)][0]

	if err := tracker.Start(3); err != nil { t.Fatal(err) }
	if err := tracker.Cancel(3, errors.New("second cancellation")); err != nil { t.Fatal(err) }
	if len(tracker.blockedQueue) != 0 {
		t.Fatalf("scratch queue retained logical entries: len=%d", len(tracker.blockedQueue))
	}
	secondBuffer := &tracker.blockedQueue[:cap(tracker.blockedQueue)][0]
	if firstBuffer != secondBuffer {
		t.Fatal("propagation allocated a new queue instead of reusing the tracker buffer")
	}
	got := tracker.Snapshot()
	if got[1].State != IncrementalStepBlocked || got[2].State != IncrementalStepBlocked ||
		got[4].State != IncrementalStepBlocked || got[5].State != IncrementalStepBlocked {
		t.Fatalf("unexpected propagation states: %+v", got)
	}
}
