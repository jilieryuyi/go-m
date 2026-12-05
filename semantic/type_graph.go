package semantic

import (
	"fmt"
	"sort"
)

// CloneType returns a detached copy of a semantic type graph.
// It preserves recursive pointer cycles and shared subgraphs while ensuring
// that all mutable slices and pointer nodes belong to the returned graph.
func CloneType(source Type) Type {
	return cloneTypeGraph(source)
}

// ValidateAcyclicType rejects recursive pointer graphs in semantic types.
// Shared acyclic subtrees are allowed; only a pointer encountered again on
// the current traversal path is considered a cycle.
func ValidateAcyclicType(source Type) error {
	return validateAcyclicTypeAt(source, "type", make(map[*Type]bool))
}

func validateAcyclicTypeAt(source Type, path string, active map[*Type]bool) error {
	if source.Item != nil {
		if err := validateTypePointerAt(source.Item, path+".item", active); err != nil { return err }
	}
	if source.Row != nil {
		if err := validateTypePointerAt(source.Row, path+".row", active); err != nil { return err }
	}
	if source.Return != nil {
		if err := validateTypePointerAt(source.Return, path+".return", active); err != nil { return err }
	}
	for index, field := range source.Fields {
		if err := validateAcyclicTypeAt(field.Type, fmt.Sprintf("%s.fields[%d](%s)", path, index, field.Name), active); err != nil { return err }
	}
	for index, parameter := range source.Parameters {
		if err := validateAcyclicTypeAt(parameter.Type, fmt.Sprintf("%s.parameters[%d](%s)", path, index, parameter.Name), active); err != nil { return err }
	}
	return nil
}

func validateTypePointerAt(pointer *Type, path string, active map[*Type]bool) error {
	if active[pointer] {
		return fmt.Errorf("recursive semantic type at %s", path)
	}
	active[pointer] = true
	err := validateAcyclicTypeAt(*pointer, path, active)
	delete(active, pointer)
	return err
}

// SubstituteTypeChecked validates the source and every replacement before
// recursively substituting. It returns an error instead of recursing forever
// when a caller supplies a cyclic semantic type graph.
func validateGenericInstantiationInputs(source Type, substitution map[string]Type) error {
	if err := ValidateAcyclicType(source); err != nil {
		return err
	}
	names := make([]string, 0, len(substitution))
	for name := range substitution {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if err := ValidateAcyclicType(substitution[name]); err != nil {
			return fmt.Errorf("invalid replacement for %s: %w", name, err)
		}
	}
	return nil
}

func SubstituteTypeChecked(source Type, substitution map[string]Type) (Type, error) {
	if err := validateGenericInstantiationInputs(source, substitution); err != nil {
		return Type{}, err
	}
	return SubstituteType(source, substitution), nil
}

// InstantiateGenericTypeChecked is the error-reporting form of generic type
// instantiation. It rejects cyclic source or replacement type graphs.
func InstantiateGenericTypeChecked(signature Type, substitution map[string]Type) (Type, error) {
	return SubstituteTypeChecked(signature, substitution)
}
