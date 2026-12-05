package runtime

import (
	"testing"\n\t"strings"

	"github.com/jilieryuyi/go-m/semantic"
)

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
		}
	}
}
