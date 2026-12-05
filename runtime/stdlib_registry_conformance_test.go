package runtime

import (
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)


// compareDeclaredBuiltinType checks only concrete, non-generic declarations.
// Unknown runtime metadata and semantic type variables are intentionally
// treated as uncovered metadata rather than guessed from executable validators.
func compareDeclaredBuiltinType(expected, actual semantic.Type) (comparable bool, matches bool) {
	if expected.Kind == semantic.TypeUnknown || expected.Kind == semantic.TypeVariable ||
		actual.Kind == semantic.TypeUnknown || actual.Kind == semantic.TypeVariable {
		return false, true
	}
	if expected.Kind != actual.Kind {
		return true, false
	}
	switch expected.Kind {
	case semantic.TypePrimitive:
		return true, expected.Name == actual.Name
	case semantic.TypeAny, semantic.TypeNull, semantic.TypeNever:
		return true, true
	default:
		// Composite and polymorphic types require structural generic unification;
		// defer those comparisons until the registry has explicit type variables.
		return false, true
	}
}

func TestSemanticStandardLibraryBuiltinsHaveRuntimeImplementations(t *testing.T) {
	registry, err := semantic.StandardLibraryRegistry()
	if err != nil {
		t.Fatalf("build semantic standard-library registry: %v", err)
	}
	modules, err := NewStandardLibrary()
	if err != nil {
		t.Fatalf("build runtime standard library: %v", err)
	}

	for _, descriptor := range registry.Descriptors() {
		moduleName, memberName, found := strings.Cut(descriptor.Name, ".")
		if !found {
			t.Errorf("semantic builtin %q has no module separator", descriptor.Name)
			continue
		}
		module, ok := modules[moduleName]
		if !ok {
			t.Errorf("semantic builtin %q: runtime module %q is missing", descriptor.Name, moduleName)
			continue
		}
		value, ok := module.Field(memberName)
		if !ok {
			t.Errorf("semantic builtin %q: runtime member is missing", descriptor.Name)
			continue
		}
		if value.Kind() != KindFunction {
			t.Errorf("semantic builtin %q: runtime member kind = %v, want function", descriptor.Name, value.Kind())
			continue
		}
		callable, ok := value.Function()
		if !ok {
			t.Errorf("semantic builtin %q: runtime callable metadata is missing", descriptor.Name)
			continue
		}
		native, ok := callable.(*NativeFunction)
		if !ok {
			t.Errorf("semantic builtin %q: runtime callable type = %T, want *NativeFunction", descriptor.Name, callable)
			continue
		}
		if descriptor.Signature == nil {
			t.Errorf("semantic builtin %q: semantic signature is missing", descriptor.Name)
			continue
		}
		runtimeSignature := native.FunctionType()
		if runtimeSignature.Kind != semantic.TypeFunction {
			t.Errorf("semantic builtin %q: runtime signature kind = %v, want function", descriptor.Name, runtimeSignature.Kind)
			continue
		}
		if len(runtimeSignature.Parameters) != len(descriptor.Signature.Parameters) {
			t.Errorf("semantic builtin %q: runtime parameter count = %d, semantic parameter count = %d", descriptor.Name, len(runtimeSignature.Parameters), len(descriptor.Signature.Parameters))
			continue
		}
		for index, semanticParameter := range descriptor.Signature.Parameters {
			runtimeParameter := runtimeSignature.Parameters[index]
			if runtimeParameter.Name != semanticParameter.Name {
				t.Errorf("semantic builtin %q parameter %d: runtime name=%q, semantic name=%q",
					descriptor.Name, index, runtimeParameter.Name, semanticParameter.Name)
			}
			if runtimeParameter.Optional != semanticParameter.Optional {
				t.Errorf("semantic builtin %q parameter %d (%s): runtime optional=%t, semantic optional=%t",
					descriptor.Name, index, semanticParameter.Name, runtimeParameter.Optional, semanticParameter.Optional)
			}
			if comparable, matches := compareDeclaredBuiltinType(semanticParameter.Type, runtimeParameter.Type); comparable && !matches {
				t.Errorf("semantic builtin %q parameter %d (%s): runtime type=%s, semantic type=%s",
					descriptor.Name, index, semanticParameter.Name, runtimeParameter.Type.String(), semanticParameter.Type.String())
			}
		}
		if descriptor.Signature.Return != nil && runtimeSignature.Return != nil {
			if comparable, matches := compareDeclaredBuiltinType(*descriptor.Signature.Return, *runtimeSignature.Return); comparable && !matches {
				t.Errorf("semantic builtin %q: runtime return type=%s, semantic return type=%s",
					descriptor.Name, runtimeSignature.Return.String(), descriptor.Signature.Return.String())
			}
		}
	}
}
