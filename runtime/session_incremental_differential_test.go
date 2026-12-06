package runtime

import (\n\t"context"\n\t"testing"\n\n\t"github.com/jilieryuyi/go-m/semantic"\n)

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
	if _, fullErr := full.Evaluate(); fullErr == nil {
		t.Fatal("full evaluation should fail for the same unresolved identifier")
	}
}
