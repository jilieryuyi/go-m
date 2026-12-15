package runtime

import (
	"context"
	"fmt"
	"math/rand"
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestIncrementalSessionMatchesFullEvaluationAcrossEditAndRollbackSequence(t *testing.T) {
	type revisionCase struct {
		name    string
		source  string
		members map[string]string
	}
	revisions := []revisionCase{
		{
			name: "initial",
			source: `section Main; shared A = 1; shared B = A + 2; shared C = B + 3; shared D = 100;`,
			members: map[string]string{"A": "1", "B": "3", "C": "6", "D": "100"},
		},
		{
			name: "modify ancestor literal",
			source: `section Main; shared A = 10; shared B = A + 2; shared C = B + 3; shared D = 100;`,
			members: map[string]string{"A": "10", "B": "12", "C": "15", "D": "100"},
		},
		{
			name: "rename member and add dependent",
			source: `section Main; shared A = 10; shared X = A + 2; shared C = X + 3; shared D = 100; shared E = X + D;`,
			members: map[string]string{"A": "10", "X": "12", "C": "15", "D": "100", "E": "112"},
		},
		{
			name: "remove independent member and rewire dependency",
			source: `section Main; shared A = 10; shared X = A + 7; shared C = X + 3; shared E = X + 5;`,
			members: map[string]string{"A": "10", "X": "17", "C": "20", "E": "22"},
		},
		{
			name: "rollback to initial source",
			source: `section Main; shared A = 1; shared B = A + 2; shared C = B + 3; shared D = 100;`,
			members: map[string]string{"A": "1", "B": "3", "C": "6", "D": "100"},
		},
		{
			name: "re-add renamed member with changed dependency",
			source: `section Main; shared A = 1; shared B = A + 4; shared C = B + 3; shared D = 100; shared F = C + D;`,
			members: map[string]string{"A": "1", "B": "5", "C": "8", "D": "100", "F": "108"},
		},
	}

	for _, historyLimit := range []int{0, 1, 4} {
		t.Run(map[int]string{0: "no-ancestor-history", 1: "one-ancestor", 4: "four-ancestors"}[historyLimit], func(t *testing.T) {
			environment := NewEnvironment(nil)
			var previous *EvaluationSession
			for revision, tc := range revisions {
				program := parseSessionProgram(t, tc.source)
				var incremental *EvaluationSession
				var err error
				if previous == nil {
					incremental, err = NewEvaluationSession(nil, program, environment, uint64(revision+1))
				} else {
					incremental, _, _, err = NewIncrementalEvaluationSessionWithOptions(
						previous, program, environment, uint64(revision+1),
						EvaluationSessionOptions{MaxCacheHistoryVersions: historyLimit},
					)
				}
				if err != nil {
					t.Fatalf("%s: create incremental session: %v", tc.name, err)
				}
				full, err := NewEvaluationSession(nil, program, environment, uint64(revision+1))
				if err != nil {
					t.Fatalf("%s: create full session: %v", tc.name, err)
				}
				incrementalValue, err := incremental.Evaluate()
				if err != nil {
					t.Fatalf("%s: incremental evaluation: %v", tc.name, err)
				}
				fullValue, err := full.Evaluate()
				if err != nil {
					t.Fatalf("%s: full evaluation: %v", tc.name, err)
				}

				for name, expected := range tc.members {
					got, found, err := incrementalValue.FieldWithContext(name, NewEvaluationContext())
					if err != nil || !found {
						t.Fatalf("%s: incremental %s found=%v err=%v", tc.name, name, found, err)
					}
					if got.String() != expected {
						t.Fatalf("%s: incremental %s=%s; expected %s", tc.name, name, got.String(), expected)
					}
					want, found, err := fullValue.FieldWithContext(name, NewEvaluationContext())
					if err != nil || !found {
						t.Fatalf("%s: full %s found=%v err=%v", tc.name, name, found, err)
					}
					if got.String() != want.String() {
						t.Fatalf("%s: %s incremental=%s full=%s", tc.name, name, got.String(), want.String())
					}
				}
				previous = incremental
			}
		})
	}
}


func readDifferentialMembers(t *testing.T, session *EvaluationSession, names ...string) map[semantic.MemberIdentity]string {
	t.Helper()
	record, err := session.Evaluate()
	if err != nil { t.Fatalf("evaluate session: %v", err) }
	values := make(map[semantic.MemberIdentity]string, len(names))
	for _, name := range names {
		value, found, err := record.FieldWithContext(name, NewEvaluationContext())
		if err != nil { t.Fatalf("read member %s: %v", name, err) }
		if !found { t.Fatalf("member %s not found", name) }
		values[semantic.MemberIdentity{Section:"Main", Member:name}] = value.String()
	}
	return values
}

func TestIncrementalPlanExecutionMatchesFullEvaluationAcrossWorkerCounts(t *testing.T) {
	environment := NewEnvironment(nil)
	oldProgram := parseSessionProgram(t, `section Main;
shared Stable = 100;
shared A = 1;
shared B = A + 10;
shared C = B * 2;
shared D = 7;
shared E = D + 1;
`)
	newProgram := parseSessionProgram(t, `section Main;
shared Stable = 100;
shared A = 2;
shared B = A + 10;
shared C = B * 2;
shared D = 7;
shared E = D + 1;
`)
	previous, err := NewEvaluationSession(nil, oldProgram, environment, 100)
	if err != nil { t.Fatal(err) }
	readDifferentialMembers(t, previous, "Stable", "A", "B", "C", "D", "E")

	for _, workers := range []int{1, 2, 8} {
		t.Run(map[int]string{1:"serial",2:"parallel",8:"oversubscribed"}[workers], func(t *testing.T) {
			incremental, _, err := NewIncrementalEvaluationSession(previous, newProgram, environment, uint64(100+workers))
			if err != nil { t.Fatal(err) }
			plan := incremental.IncrementalExecutionPlanFrom(previous)
			if err := ValidateIncrementalExecutionPlanForSession(plan, incremental); err != nil { t.Fatal(err) }
			report, runErr := incremental.ExecuteIncrementalPlan(context.Background(), plan, workers)
			if runErr != nil { t.Fatalf("execute incremental plan: %v; report=%+v", runErr, report) }

			full, err := NewEvaluationSession(nil, newProgram, environment, uint64(200+workers))
			if err != nil { t.Fatal(err) }
			fullValues := readDifferentialMembers(t, full, "Stable", "A", "B", "C", "D", "E")
			incrementalValues := readDifferentialMembers(t, incremental, "Stable", "A", "B", "C", "D", "E")
			for identity, want := range fullValues {
				if got := incrementalValues[identity]; got != want {
					t.Errorf("%s incremental=%s full=%s", identity, got, want)
				}
			}
			if got := incrementalValues[semantic.MemberIdentity{Section:"Main", Member:"C"}]; got != "24" {
				t.Errorf("C = %s, want 24", got)
			}
			if incremental.Stats().ReusedMembers == 0 {
				t.Error("expected unchanged members to be inherited from prior cache")
			}
			if report.Completed == 0 { t.Errorf("no execution steps completed: %+v", report) }
		})
	}
}

func TestIncrementalPlanAndFullEvaluationAgreeOnFailure(t *testing.T) {
	environment := NewEnvironment(nil)
	oldProgram := parseSessionProgram(t, `section Main; shared A = 1; shared B = A + 1;`)
	newProgram := parseSessionProgram(t, `section Main; shared A = MissingName; shared B = A + 1;`)
	previous, err := NewEvaluationSession(nil, oldProgram, environment, 300)
	if err != nil { t.Fatal(err) }
	readDifferentialMembers(t, previous, "A", "B")

	incremental, _, err := NewIncrementalEvaluationSession(previous, newProgram, environment, 301)
	if err != nil { t.Fatal(err) }
	plan := incremental.IncrementalExecutionPlanFrom(previous)
	report, incrementalErr := incremental.ExecuteIncrementalPlan(context.Background(), plan, 2)
	if incrementalErr == nil { t.Fatal("expected incremental execution failure") }
	if report.Failed == 0 { t.Fatalf("expected failed incremental step: %+v", report) }

	full, err := NewEvaluationSession(nil, newProgram, environment, 302)
	if err != nil { t.Fatal(err) }
	fullRecord, fullErr := full.Evaluate()
	if fullErr == nil {
		_, _, fullErr = fullRecord.FieldWithContext("A", NewEvaluationContext())
	}
	if fullErr == nil {
		t.Fatal("full evaluation should fail for the same unresolved identifier")
	}
}


// generatedDifferentialProgram builds a deterministic acyclic dependency graph.
// The first member is the edit seed; periodic literal-only members form
// independent branches that should remain eligible for cache reuse.
func generatedDifferentialProgram(seed int64, base int) (string, []string) {
	rng := rand.New(rand.NewSource(seed))
	const count = 18
	var source strings.Builder
	source.WriteString("section Main;\n")
	names := make([]string, 0, count)
	for i := 0; i < count; i++ {
		name := fmt.Sprintf("M%02d", i)
		names = append(names, name)
		switch {
		case i == 0:
			fmt.Fprintf(&source, "shared %s = %d;\n", name, base)
		case i%5 == 0:
			fmt.Fprintf(&source, "shared %s = %d;\n", name, rng.Intn(20)+1)
		default:
			left := rng.Intn(i)
			if i%3 == 0 && i > 1 {
				right := rng.Intn(i - 1)
				if right >= left { right++ }
				fmt.Fprintf(&source, "shared %s = M%02d + M%02d + %d;\n", name, left, right, rng.Intn(7)+1)
			} else {
				fmt.Fprintf(&source, "shared %s = M%02d * 2 + %d;\n", name, left, rng.Intn(7)+1)
			}
		}
	}
	return source.String(), names
}

func TestIncrementalPlanGeneratedDAGsMatchFullEvaluation(t *testing.T) {
	for _, seed := range []int64{3, 11, 29, 47, 101, 211, 997, 2029} {
		t.Run(fmt.Sprintf("seed-%d", seed), func(t *testing.T) {
			environment := NewEnvironment(nil)
			oldSource, names := generatedDifferentialProgram(seed, 2)
			newSource, _ := generatedDifferentialProgram(seed, 13)
			oldProgram := parseSessionProgram(t, oldSource)
			newProgram := parseSessionProgram(t, newSource)
			previous, err := NewEvaluationSession(nil, oldProgram, environment, uint64(seed*10))
			if err != nil { t.Fatal(err) }
			_ = readDifferentialMembers(t, previous, names...)

			for _, workers := range []int{1, 3, 8} {
				t.Run(fmt.Sprintf("workers-%d", workers), func(t *testing.T) {
					incremental, _, err := NewIncrementalEvaluationSession(previous, newProgram, environment, uint64(seed*10+int64(workers)))
					if err != nil { t.Fatal(err) }
					plan := incremental.IncrementalExecutionPlanFrom(previous)
					if err := ValidateIncrementalExecutionPlanForSession(plan, incremental); err != nil {
						t.Fatalf("validate generated plan: %v", err)
					}
					report, err := incremental.ExecuteIncrementalPlan(context.Background(), plan, workers)
					if err != nil { t.Fatalf("execute generated plan: %v; report=%+v", err, report) }

					full, err := NewEvaluationSession(nil, newProgram, environment, uint64(seed*10+100+int64(workers)))
					if err != nil { t.Fatal(err) }
					want := readDifferentialMembers(t, full, names...)
					got := readDifferentialMembers(t, incremental, names...)
					for identity, expected := range want {
						if actual := got[identity]; actual != expected {
							t.Errorf("%s: incremental=%s full=%s", identity, actual, expected)
						}
					}
					if report.Completed != len(plan.Steps) {
						t.Errorf("completed steps=%d, planned=%d; report=%+v", report.Completed, len(plan.Steps), report)
					}
				})
			}
		})
	}
}


func TestIncrementalPlanExecutionMatchesFullEvaluationAcrossRevisions(t *testing.T) {
	const seed int64 = 73021
	const revisions = 8
	environment := NewEnvironment(nil)
	var previous *EvaluationSession
	var names []string

	for revision := 0; revision < revisions; revision++ {
		source, currentNames := generatedDifferentialProgram(seed, revision*3+2)
		if revision == 0 { names = currentNames }
		program := parseSessionProgram(t, source)
		var incremental *EvaluationSession
		var err error
		if previous == nil {
			incremental, err = NewEvaluationSession(nil, program, environment, uint64(revision+1))
		} else {
			incremental, _, err = NewIncrementalEvaluationSession(previous, program, environment, uint64(revision+1))
		}
		if err != nil { t.Fatalf("revision %d create session: %v", revision, err) }

		if previous != nil {
			plan := incremental.IncrementalExecutionPlanFrom(previous)
			if err := ValidateIncrementalExecutionPlanForSession(plan, incremental); err != nil {
				t.Fatalf("revision %d validate plan: %v", revision, err)
			}
			workers := []int{1, 3, 8}[revision%3]
			report, runErr := incremental.ExecuteIncrementalPlan(context.Background(), plan, workers)
			if runErr != nil {
				t.Fatalf("revision %d execute plan with %d workers: %v; report=%+v", revision, workers, runErr, report)
			}
			if report.Completed != len(plan.Steps) {
				t.Fatalf("revision %d completed=%d planned=%d; report=%+v", revision, report.Completed, len(plan.Steps), report)
			}
		}

		full, err := NewEvaluationSession(nil, program, environment, uint64(revision+100))
		if err != nil { t.Fatalf("revision %d create full session: %v", revision, err) }
		want := readDifferentialMembers(t, full, names...)
		got := readDifferentialMembers(t, incremental, names...)
		for identity, expected := range want {
			if actual := got[identity]; actual != expected {
				t.Errorf("revision %d %s incremental=%s full=%s", revision, identity, actual, expected)
			}
		}
		if revision > 0 && incremental.Stats().ReusedMembers == 0 {
			t.Errorf("revision %d expected unchanged members to be inherited", revision)
		}
		previous = incremental
	}
}


func TestIncrementalPlanGeneratedDAGsMatchFullEvaluationAcrossHistoryAndWorkers(t *testing.T) {
	const seed int64 = 20261206
	const revisions = 7
	environment := NewEnvironment(nil)
	for _, historyLimit := range []int{0, 1, 4} {
		t.Run(fmt.Sprintf("history-%d", historyLimit), func(t *testing.T) {
			var previous *EvaluationSession
			var names []string
			for revision := 0; revision < revisions; revision++ {
				source, currentNames := generatedDifferentialProgram(seed, revision*5+3)
				if revision == 0 {
					names = currentNames
				}
				program := parseSessionProgram(t, source)
				var incremental *EvaluationSession
				var err error
				if previous == nil {
					incremental, err = NewEvaluationSession(nil, program, environment, uint64(revision+1))
				} else {
					incremental, _, _, err = NewIncrementalEvaluationSessionWithOptions(
						previous, program, environment, uint64(revision+1),
						EvaluationSessionOptions{MaxCacheHistoryVersions: historyLimit},
					)
				}
				if err != nil {
					t.Fatalf("revision %d create session: %v", revision, err)
				}

				if previous != nil {
					plan := incremental.IncrementalExecutionPlanFrom(previous)
					if err := ValidateIncrementalExecutionPlanForSession(plan, incremental); err != nil {
						t.Fatalf("revision %d validate plan: %v", revision, err)
					}
					workers := []int{1, 2, 4, 8}[(revision-1)%4]
					report, runErr := incremental.ExecuteIncrementalPlan(context.Background(), plan, workers)
					if runErr != nil {
						t.Fatalf("revision %d execute with %d workers: %v; report=%+v", revision, workers, runErr, report)
					}
					if report.Completed != len(plan.Steps) {
						t.Fatalf("revision %d completed=%d planned=%d; report=%+v", revision, report.Completed, len(plan.Steps), report)
					}
				}

				full, err := NewEvaluationSession(nil, program, environment, uint64(revision+100))
				if err != nil {
					t.Fatalf("revision %d create full session: %v", revision, err)
				}
				want := readDifferentialMembers(t, full, names...)
				got := readDifferentialMembers(t, incremental, names...)
				for identity, expected := range want {
					if actual := got[identity]; actual != expected {
						t.Errorf("revision %d %s incremental=%s full=%s", revision, identity, actual, expected)
					}
				}
				if historyLimit == 0 && len(incremental.cacheHistory) != 0 {
					t.Fatalf("revision %d retained %d history snapshots with history disabled", revision, len(incremental.cacheHistory))
				}
				if historyLimit > 0 && len(incremental.cacheHistory) > historyLimit {
					t.Fatalf("revision %d history length=%d exceeds limit %d", revision, len(incremental.cacheHistory), historyLimit)
				}
				previous = incremental
			}
		})
	}
}


func TestIncrementalFailureRepairReusesOnlyCommittedIndependentResults(t *testing.T) {
	environment := NewEnvironment(nil)
	oldProgram := parseSessionProgram(t, `section Main;
		shared A = 1;
		shared B = A + 1;
		shared D = 40 + 2;
	`)
	previous, err := NewEvaluationSession(nil, oldProgram, environment, 810)
	if err != nil { t.Fatal(err) }
	readDifferentialMembers(t, previous, "A", "B", "D")

	failedProgram := parseSessionProgram(t, `section Main;
		shared A = MissingName;
		shared B = A + 1;
		shared D = 40 + 2;
	`)
	failed, _, err := NewIncrementalEvaluationSession(previous, failedProgram, environment, 811)
	if err != nil { t.Fatal(err) }
	failedPlan := failed.IncrementalExecutionPlanFrom(previous)
	failedReport, failedErr := failed.ExecuteIncrementalPlan(context.Background(), failedPlan, 3)
	if failedErr == nil { t.Fatal("expected unresolved-name failure") }
	if failedReport.Failed != 1 || failedReport.Blocked != 1 || failedReport.Completed != 0 {
		t.Fatalf("expected failed branch and blocked dependent only: %+v", failedReport)
	}
	d := semantic.MemberIdentity{Section:"Main", Member:"D"}
	if result, ok := failed.ExportCompletedMemberValues().Lookup(d); !ok || result.String() != "42" {
		t.Fatalf("independent D result = %#v, want 42 from inherited cache", result)
	}
	for _, identity := range []semantic.MemberIdentity{
		{Section:"Main", Member:"A"},
		{Section:"Main", Member:"B"},
	} {
		if _, ok := failed.ExportCompletedMemberValues().Lookup(identity); ok {
			t.Fatalf("failed branch member %v leaked into reusable cache", identity)
		}
	}

	repairedProgram := parseSessionProgram(t, `section Main;
		shared A = 10;
		shared B = A + 1;
		shared D = 40 + 2;
	`)
	repaired, _, err := NewIncrementalEvaluationSession(failed, repairedProgram, environment, 812)
	if err != nil { t.Fatal(err) }
	if repaired.Stats().ReusedMembers != 1 {
		t.Fatalf("repaired session reused %d members, want only independent D", repaired.Stats().ReusedMembers)
	}
	if _, ok := repaired.memberValues[d]; !ok {
		t.Fatal("repaired session did not inherit committed independent D")
	}
	for _, identity := range []semantic.MemberIdentity{
		{Section:"Main", Member:"A"},
		{Section:"Main", Member:"B"},
	} {
		if _, ok := repaired.memberValues[identity]; ok {
			t.Fatalf("repaired session incorrectly inherited failed member %v", identity)
		}
	}

	repairedPlan := repaired.IncrementalExecutionPlanFrom(failed)
	repairedReport, err := repaired.ExecuteIncrementalPlan(context.Background(), repairedPlan, 2)
	if err != nil { t.Fatalf("execute repaired plan: %v; report=%+v", err, repairedReport) }
	if repairedReport.Completed != len(repairedPlan.Steps) {
		t.Fatalf("repaired completed=%d planned=%d: %+v", repairedReport.Completed, len(repairedPlan.Steps), repairedReport)
	}

	full, err := NewEvaluationSession(nil, repairedProgram, environment, 813)
	if err != nil { t.Fatal(err) }
	want := readDifferentialMembers(t, full, "A", "B", "D")
	got := readDifferentialMembers(t, repaired, "A", "B", "D")
	for identity, expected := range want {
		if actual := got[identity]; actual != expected {
			t.Errorf("%s repaired=%s full=%s", identity, actual, expected)
		}
	}
	if got[semantic.MemberIdentity{Section:"Main", Member:"A"}] != "10" ||
		got[semantic.MemberIdentity{Section:"Main", Member:"B"}] != "11" ||
		got[d] != "42" {
		t.Fatalf("unexpected repaired values: %#v", got)
	}
}


// generatedTopologyProgram changes dependency edges and declaration membership
// between revisions while keeping every generated graph acyclic.
func generatedTopologyProgram(seed int64, revision int) (string, []string) {
	rng := rand.New(rand.NewSource(seed))
	const count = 24
	active := make([]int, 0, count)
	for i := 0; i < count; i++ {
		if i == 0 || (i+revision)%13 != 0 {
			active = append(active, i)
		}
	}
	var source strings.Builder
	source.WriteString("section Main;\n")
	names := make([]string, 0, len(active))
	for position, index := range active {
		name := fmt.Sprintf("T%02d", index)
		names = append(names, name)
		if position == 0 {
			fmt.Fprintf(&source, "shared %s = %d;\n", name, revision+1)
			continue
		}
		available := active[:position]
		dependencyCount := 1 + rng.Intn(2)
		if len(available) < dependencyCount {
			dependencyCount = len(available)
		}
		selected := make(map[int]struct{}, dependencyCount)
		for len(selected) < dependencyCount {
			selected[available[rng.Intn(len(available))]] = struct{}{}
		}
		fmt.Fprintf(&source, "shared %s = ", name)
		first := true
		for _, dependency := range available {
			if _, chosen := selected[dependency]; !chosen {
				continue
			}
			if !first {
				source.WriteString(" + ")
			}
			fmt.Fprintf(&source, "T%02d", dependency)
			first = false
		}
		fmt.Fprintf(&source, " + %d;\n", rng.Intn(9)+1)
	}
	return source.String(), names
}

func TestIncrementalPlanTopologyEditsMatchFullEvaluation(t *testing.T) {
	const seed int64 = 2026120601
	const revisions = 9
	environment := NewEnvironment(nil)
	var previous *EvaluationSession
	var previousNames []string

	for revision := 0; revision < revisions; revision++ {
		source, names := generatedTopologyProgram(seed+int64(revision*97), revision)
		program := parseSessionProgram(t, source)
		var incremental *EvaluationSession
		var err error
		if previous == nil {
			incremental, err = NewEvaluationSession(nil, program, environment, uint64(900+revision))
		} else {
			incremental, _, err = NewIncrementalEvaluationSession(previous, program, environment, uint64(900+revision))
		}
		if err != nil {
			t.Fatalf("revision %d create session: %v", revision, err)
		}

		if previous != nil {
			plan := incremental.IncrementalExecutionPlanFrom(previous)
			if err := ValidateIncrementalExecutionPlanBetweenSessions(plan, previous, incremental); err != nil {
				t.Fatalf("revision %d validate topology plan against both snapshots: %v", revision, err)
			}
			workers := []int{1, 2, 5, 9}[revision%4]
			report, runErr := incremental.ExecuteIncrementalPlan(context.Background(), plan, workers)
			if runErr != nil {
				t.Fatalf("revision %d execute topology plan: %v; report=%+v", revision, runErr, report)
			}
			if report.Completed != len(plan.Steps) {
				t.Fatalf("revision %d completed=%d planned=%d; report=%+v", revision, report.Completed, len(plan.Steps), report)
			}
		}

		full, err := NewEvaluationSession(nil, program, environment, uint64(1900+revision))
		if err != nil {
			t.Fatalf("revision %d create full session: %v", revision, err)
		}
		want := readDifferentialMembers(t, full, names...)
		got := readDifferentialMembers(t, incremental, names...)
		for identity, expected := range want {
			if actual, exists := got[identity]; !exists || actual != expected {
				t.Errorf("revision %d %s incremental=%q full=%q exists=%t", revision, identity, actual, expected, exists)
			}
		}
		if len(got) != len(want) {
			t.Errorf("revision %d incremental member count=%d full member count=%d", revision, len(got), len(want))
		}
		if revision > 0 {
			currentSet := make(map[string]struct{}, len(names))
			for _, name := range names {
				currentSet[name] = struct{}{}
			}
			removed := 0
			for _, name := range previousNames {
				if _, exists := currentSet[name]; !exists {
					removed++
				}
			}
			if removed == 0 {
				t.Errorf("revision %d generator did not remove any declaration", revision)
			}
		}
		previous = incremental
		previousNames = append(previousNames[:0], names...)
	}
}
