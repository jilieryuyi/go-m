package runtime

import "github.com/jilieryuyi/go-m/semantic"

// IncrementalPlanFrom compares the previous session's dependency graph with
// this session's graph and returns a detached dependency-first work plan.
// Planning is non-forcing: it does not evaluate the top-level result or any
// section member. The caller must retain both sessions while using AST member
// pointers in the plan and must treat their AST snapshots as immutable.
func (s *EvaluationSession) IncrementalPlanFrom(previous *EvaluationSession, options semantic.IncrementalAnalysisOptions) semantic.IncrementalAnalysisPlan {
	if s == nil || previous == nil || s.dependencyGraph == nil || previous.program == nil {
		return semantic.IncrementalAnalysisPlan{}
	}
	previousGraph := previous.dependencyGraph
	if previousGraph == nil {
		previousGraph = semantic.BuildDependencyGraph(previous.program, semantic.Resolve(previous.program))
	}
	diff := semantic.CompareDependencyGraphs(previousGraph, s.dependencyGraph)
	return diff.PlanIncrementalAnalysisWithOptions(previousGraph, s.dependencyGraph, options)
}
