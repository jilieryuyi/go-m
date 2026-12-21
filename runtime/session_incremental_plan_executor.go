package runtime

import (
	"context"
	"fmt"
	goruntime "runtime"

	"github.com/jilieryuyi/go-m/semantic"
)

// IncrementalExecutionReport is the detached outcome of executing an SCC plan.
// ExecuteIncrementalPlanBetweenSessions validates the plan against both
// the previous and current session snapshots before starting any worker. Use
// this entry point when the plan was produced by
// current.IncrementalExecutionPlanFrom(previous); it prevents a structurally
// valid plan with forged or stale previous-side diff metadata from executing.
func (s *EvaluationSession) ExecuteIncrementalPlanBetweenSessions(
	ctx context.Context,
	plan IncrementalExecutionPlan,
	previous *EvaluationSession,
	maxWorkers int,
) (IncrementalExecutionReport, error) {
	report := IncrementalExecutionReport{Results: make(map[semantic.MemberIdentity]IncrementalMemberResult)}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return report, err
	}
	if err := ValidateIncrementalExecutionPlanBetweenSessions(plan, previous, s); err != nil {
		return report, err
	}
	return s.ExecuteIncrementalPlan(ctx, plan, maxWorkers)
}

type IncrementalExecutionReport struct {
	Steps     []IncrementalStepStatus
	Results   map[semantic.MemberIdentity]IncrementalMemberResult
	Completed int
	Failed    int
	Blocked   int
	Canceled  int
}

// ExecuteIncrementalPlan evaluates all runnable SCC steps with bounded
// parallelism. Each worker receives its own EvaluationContext: evaluation
// contexts track a single active thunk chain and must not be shared by
// independent goroutines. A failed step blocks its transitive dependents while
// independent branches continue. The first step error is returned alongside
// the complete partial report.
func (s *EvaluationSession) ExecuteIncrementalPlan(ctx context.Context, plan IncrementalExecutionPlan, maxWorkers int) (IncrementalExecutionReport, error) {
	report := IncrementalExecutionReport{Results: make(map[semantic.MemberIdentity]IncrementalMemberResult)}
	if s == nil || s.result == nil {
		return report, fmt.Errorf("nil M evaluation session")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		if err := ValidateIncrementalExecutionPlanForSession(plan, s); err != nil {
			return report, err
		}
		report.Steps = NewIncrementalExecutionTracker(plan).Snapshot()
		return report, err
	}
	release, err := s.acquireExecution(ctx)
	if err != nil {
		return report, err
	}
	defer release()
	if err := ValidateIncrementalExecutionPlanForSession(plan, s); err != nil {
		return report, err
	}
	// Invalidate the complete plan before any worker can initialize the shared
	// section thunk. Per-step invalidation inside evaluateIncrementalStep is
	// still required for its standalone public entry point, but is too late to
	// order multiple workers' cache removals against the first initialization.
	s.excludeIncrementalPlanMembers(plan)
	if maxWorkers <= 0 {
		maxWorkers = goruntime.GOMAXPROCS(0)
		if maxWorkers < 1 {
			maxWorkers = 1
		}
	}
	if maxWorkers > len(plan.Steps) {
		maxWorkers = len(plan.Steps)
	}
	if maxWorkers == 0 {
		report.Steps = NewIncrementalExecutionTracker(plan).Snapshot()
		// An empty plan has no work to launch, but cancellation remains part
		// of the execution contract and must not be silently discarded.
		return report, ctx.Err()
	}

	tracker := NewIncrementalExecutionTracker(plan)
	type outcome struct {
		index   int
		results []IncrementalMemberResult
		err     error
	}
	outcomes := make(chan outcome, len(plan.Steps))
	running := 0
	startedAny := false
	var firstErr error

	launch := func(index int) {
		running++
		startedAny = true
		go func() {
			// EvaluationContext is intentionally per-step, not shared by workers.
			evalContext := NewEvaluationContextWithContext(ctx)
			results, err := s.evaluateIncrementalStep(plan, index, evalContext, false)
			outcomes <- outcome{index: index, results: results, err: err}
		}()
	}

	for {
		if ctx.Err() == nil {
			for running < maxWorkers {
				// Cancellation may arrive after entering this scheduling pass.
				// Re-check before every claim so no new work starts after cancel.
				if ctx.Err() != nil {
					break
				}
				index, ok := tracker.StartNext()
				if !ok {
					break
				}
				launch(index)
			}
		}
		if running == 0 {
			break
		}
		completed := <-outcomes
		running--
		// A worker may finish successfully just as the caller cancels. Treat
		// cancellation observed before the scheduler's commit decision as a
		// failed step, never as a completed cache publication.
		if completed.err == nil {
			completed.err = ctx.Err()
		}
		if completed.err != nil {
			if ctx.Err() != nil {
				_ = tracker.Cancel(completed.index, ctx.Err())
				if firstErr == nil {
					firstErr = ctx.Err()
				}
			} else {
				_ = tracker.Fail(completed.index, completed.err)
				if firstErr == nil {
					firstErr = completed.err
				}
			}
		} else {
			// Publishing results is the commit point for this SCC. Do not expose
			// values unless the scheduler accepted the corresponding state
			// transition; otherwise the report could contain results for a step
			// that is not recorded as completed.
			if err := tracker.Complete(completed.index); err != nil {
				if firstErr == nil {
					firstErr = err
				}
			} else {
				// The tracker transition is the SCC commit point. Publish the
				// session cache and report only after it accepts completion.
				s.commitIncrementalStepResults(completed.results)
				for _, result := range completed.results {
					report.Results[result.Identity] = result
				}
			}
		}
		if ctx.Err() != nil && firstErr == nil {
			firstErr = ctx.Err()
		}
	}
	if startedAny && ctx.Err() != nil {
		tracker.CancelUnstarted(ctx.Err())
	}
	report.Steps = tracker.Snapshot()
	for _, step := range report.Steps {
		switch step.State {
		case IncrementalStepCompleted:
			report.Completed++
		case IncrementalStepFailed:
			report.Failed++
		case IncrementalStepBlocked:
			report.Blocked++
		case IncrementalStepCanceled:
			report.Canceled++
		}
	}
	if firstErr == nil && ctx.Err() != nil {
		firstErr = ctx.Err()
	}
	return report, firstErr
}
