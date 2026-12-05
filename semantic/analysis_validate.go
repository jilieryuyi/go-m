package semantic

import (
	"fmt"
	"reflect"

	"github.com/jilieryuyi/go-m/ast"
)

// Validate checks the cross-pass invariants of an analysis result without
// modifying or repairing any pass. Partial results are supported: absent
// passes are skipped, while every relationship that is present must agree.
func (a *AnalysisResult) Validate() error {
	if a == nil {
		return fmt.Errorf("nil analysis result")
	}
	if a.Model != nil && a.Resolution != nil && a.Resolution.Model != nil {
		if a.Model != a.Resolution.Model {
			return fmt.Errorf("analysis model and resolution model are different snapshots")
		}
		if a.Model.Program != a.Resolution.Model.Program {
			return fmt.Errorf("analysis model and resolution refer to different AST programs")
		}
	}

	if resolution := a.Resolution; resolution != nil {
		for node, binding := range resolution.NodeBindings {
			if node == nil {
				return fmt.Errorf("resolution contains a nil node-binding key")
			}
			if binding == nil {
				return fmt.Errorf("resolution contains a nil binding record")
			}
			if binding.Node != node {
				return fmt.Errorf("resolution binding node does not match its index key")
			}
			if binding.Symbol == nil {
				return fmt.Errorf("resolution binding for %T has no symbol", node)
			}
			if binding.Scope == nil {
				return fmt.Errorf("resolution binding for %T has no scope", node)
			}
			if symbol, ok := binding.Scope.Lookup(binding.Symbol.Name); !ok || symbol != binding.Symbol {
				return fmt.Errorf("resolution binding for %q does not reference the symbol in its lexical scope", binding.Symbol.Name)
			}
			if identifier, ok := node.(*ast.Identifier); ok {
				if symbol, exists := resolution.Bindings[identifier]; !exists || symbol != binding.Symbol {
					return fmt.Errorf("identifier compatibility binding for %q disagrees with node binding", identifier.Name)
				}
			}
		}
		for identifier, symbol := range resolution.Bindings {
			if identifier == nil {
				return fmt.Errorf("resolution contains a nil identifier-binding key")
			}
			binding := resolution.NodeBindings[identifier]
			if binding == nil || binding.Symbol != symbol {
				return fmt.Errorf("identifier binding for %q has no matching node binding", identifier.Name)
			}
		}
		for declaration, symbol := range resolution.DeclarationSymbols {
			if declaration == nil || symbol == nil {
				return fmt.Errorf("resolution contains an incomplete declaration-symbol entry")
			}
			if symbol.Declaration != declaration {
				return fmt.Errorf("declaration-symbol entry for %T points at a different declaration", declaration)
			}
		}
	}

	if inference := a.Inference; inference != nil {
		for expression := range inference.Types {
			if isNilSemanticNode(expression) {
				return fmt.Errorf("type inference contains a typed-nil expression key")
			}
		}
	}
	if a.Resolution != nil && a.Inference != nil {
		expected := a.Inference.AllDiagnostics(a.Resolution)
		if !reflect.DeepEqual(a.Diagnostics, expected) {
			return fmt.Errorf("analysis diagnostic stream does not match the deduplicated pass diagnostics")
		}
	}
	if a.Dependencies != nil {
		if err := a.Dependencies.Validate(); err != nil {
			return fmt.Errorf("dependency graph: %w", err)
		}
	}
	return nil
}
