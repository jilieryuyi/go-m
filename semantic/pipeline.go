package semantic

import "github.com/jilieryuyi/go-m/ast"

// AnalysisOptions controls optional work performed by the composed semantic
// analysis pipeline. The zero value preserves AnalyzeProgram's lightweight,
// dependency-graph-free behavior.
type AnalysisOptions struct {
	// Builtins supplies the versioned builtin signatures used by resolution
	// and type inference. A nil registry means no host builtins are registered.
	Builtins *BuiltinRegistry

	// IncludeDependencies builds the member dependency graph as an additional
	// analysis pass. It is disabled by default to avoid unnecessary graph work.
	IncludeDependencies bool

	// Validate checks cross-pass invariants before the result is returned.
	// When validation fails, the partially useful result is returned alongside
	// the validation error.
	Validate bool
}

// AnalyzeProgramWithOptions runs the composed semantic pipeline with explicit
// control over builtin registration, dependency graph construction, and
// cross-pass validation. The existing AnalyzeProgram API remains unchanged.
func AnalyzeProgramWithOptions(program *ast.Program, options AnalysisOptions) (*AnalysisResult, error) {
	result := AnalyzeProgram(program, options.Builtins)
	if result == nil {
		return nil, nil
	}
	if options.IncludeDependencies {
		result.Dependencies = BuildDependencyGraph(program, result.Resolution)
	}
	if options.Validate {
		if err := result.Validate(); err != nil {
			return result, err
		}
	}
	return result, nil
}
