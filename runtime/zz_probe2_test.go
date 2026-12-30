package runtime

import (
	stdcontext "context"
	"fmt"
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func memberIdentityForProbe(section, member string) semantic.MemberIdentity {
	return semantic.MemberIdentity{Section: section, Member: member}
}

func TestZZProbeIncrementalSeed0(t *testing.T) {
	input := []byte{3, 7, 11, 2, 19, 5, 23, 1}
	environment := NewEnvironment(nil)
	var previous *EvaluationSession

	for revision, seed := range input {
		count := 4 + int(seed%7)
		source := "section Graph; "
		for i := 0; i < count; i++ {
			name := fmt.Sprintf("M%d", i)
			if i == 0 || (input[(revision+i)%len(input)]%5 == 0) {
				literal := int((seed + byte(i*13) + byte(revision*7)) % 37)
				source += fmt.Sprintf("shared %s = %d; ", name, literal)
				continue
			}
			selector := input[(revision+i*3)%len(input)]
			left := int(selector) % i
			right := int(input[(revision+i*5+1)%len(input)]) % i
			if right == left || input[(revision+i*7+2)%len(input)]%2 == 0 {
				offset := int(input[(revision+i*11+3)%len(input)] % 19)
				source += fmt.Sprintf("shared %s = M%d + %d; ", name, left, offset)
			} else {
				source += fmt.Sprintf("shared %s = M%d + M%d; ", name, left, right)
			}
		}

		program := parseSessionProgram(t, source)
		var incremental *EvaluationSession
		var err error
		var retention MemberValueCacheRetentionReport
		if previous == nil {
			incremental, err = NewEvaluationSession(nil, program, environment, uint64(revision+1))
		} else {
			var diff semantic.DependencyGraphDiff
			incremental, diff, retention, err = NewIncrementalEvaluationSessionWithOptions(
				previous, program, environment, uint64(revision+1),
				EvaluationSessionOptions{MaxCacheHistoryVersions: 5},
			)
			if revision == 5 {
				t.Logf("rev5 retention: %+v", retention)
				t.Logf("rev5 diff: %+v", diff)
			}
		}
		if err != nil {
			t.Fatalf("revision %d create incremental session: %v", revision, err)
		}
		full, err := NewEvaluationSession(nil, program, environment, uint64(revision+1))
		if err != nil {
			t.Fatalf("revision %d create full session: %v", revision, err)
		}
		if previous != nil {
			plan := incremental.IncrementalExecutionPlanFrom(previous)
			if err := ValidateIncrementalExecutionPlanForSession(plan, incremental); err != nil {
				t.Fatalf("revision %d validate incremental plan: %v (source %q)", revision, err, source)
			}
			workers := int(seed%4) + 1
			idM0 := memberIdentityForProbe("Graph", "M0")
			_, hasM0 := incremental.memberValues[idM0]
			_, exclM0 := incremental.memberCacheExcluded[idM0]
			t.Logf("revision %d pre-exec: memberValues=%d hasM0=%v excludedM0=%v thunks=%d resultState=%d",
				revision, len(incremental.memberValues), hasM0, exclM0, len(incremental.memberThunks), incremental.result.state)
			report, executeErr := incremental.ExecuteIncrementalPlan(stdcontext.Background(), plan, workers)
			t.Logf("revision %d post-exec: thunks=%d resultState=%d", revision, len(incremental.memberThunks), incremental.result.state)
			for id := range incremental.memberThunks {
				t.Logf("  thunk %s!%s", id.Section, id.Member)
			}
			for id := range incremental.memberValues {
				t.Logf("  cached %s!%s", id.Section, id.Member)
			}
			for id := range incremental.memberCacheExcluded {
				t.Logf("  excluded %s!%s", id.Section, id.Member)
			}
			if executeErr != nil {
				t.Fatalf("revision %d execute incremental plan with %d workers: %v (report %+v)", revision, workers, executeErr, report)
			}
			if report.Completed != len(plan.Steps) {
				t.Fatalf("revision %d completed %d of %d planned steps (report %+v)", revision, report.Completed, len(plan.Steps), report)
			}
		}
		incrementalValue, err := incremental.Evaluate()
		if err != nil {
			t.Fatalf("revision %d incremental evaluate: %v (source %q)", revision, err, source)
		}
		fullValue, err := full.Evaluate()
		if err != nil {
			t.Fatalf("revision %d full evaluate: %v (source %q)", revision, err, source)
		}

		for i := 0; i < count; i++ {
			name := fmt.Sprintf("M%d", i)
			got, found, err := incrementalValue.FieldWithContext(name, NewEvaluationContext())
			if err != nil || !found {
				t.Fatalf("revision %d incremental %s: found=%v err=%v", revision, name, found, err)
			}
			want, found, err := fullValue.FieldWithContext(name, NewEvaluationContext())
			if err != nil || !found {
				t.Fatalf("revision %d full %s: found=%v err=%v", revision, name, found, err)
			}
			if got.String() != want.String() {
				t.Fatalf("revision %d %s incremental=%s full=%s source=%q",
					revision, name, got.String(), want.String(), source)
			}
		}
		previous = incremental
	}
}
