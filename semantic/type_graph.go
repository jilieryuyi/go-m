package semantic

import (
	"fmt"
	"sort"

	"strings")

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
	root := &typePath{segment: "type"}
	stack := []typeValidationTask{{kind: typeValidationValue, typ: source, path: root}}
	active := make(map[*Type]bool)

	for len(stack) > 0 {
		last := len(stack) - 1
		task := stack[last]
		stack = stack[:last]

		switch task.kind {
		case typeValidationExit:
			delete(active, task.pointer)
		case typeValidationPointer:
			if task.pointer == nil {
				continue
			}
			if active[task.pointer] {
				return fmt.Errorf("recursive semantic type at %s", formatTypePath(task.path))
			}
			active[task.pointer] = true
			stack = append(stack,
				typeValidationTask{kind: typeValidationExit, pointer: task.pointer},
				typeValidationTask{kind: typeValidationValue, typ: *task.pointer, path: task.path},
			)
		case typeValidationValue:
			node := task.typ
			for index := len(node.Parameters) - 1; index >= 0; index-- {
				parameter := node.Parameters[index]
				stack = append(stack, typeValidationTask{
					kind: typeValidationValue,
					typ: parameter.Type,
					path: &typePath{parent: task.path, segment: fmt.Sprintf(".parameters[%d](%s)", index, parameter.Name)},
				})
			}
			for index := len(node.Fields) - 1; index >= 0; index-- {
				field := node.Fields[index]
				stack = append(stack, typeValidationTask{
					kind: typeValidationValue,
					typ: field.Type,
					path: &typePath{parent: task.path, segment: fmt.Sprintf(".fields[%d](%s)", index, field.Name)},
				})
			}
			stack = append(stack,
				typeValidationTask{kind: typeValidationPointer, pointer: node.Return, path: &typePath{parent: task.path, segment: ".return"}},
				typeValidationTask{kind: typeValidationPointer, pointer: node.Row, path: &typePath{parent: task.path, segment: ".row"}},
				typeValidationTask{kind: typeValidationPointer, pointer: node.Item, path: &typePath{parent: task.path, segment: ".item"}},
			)
		}
	}
	return nil
}

type typePath struct {
	parent *typePath
	segment string
}

func formatTypePath(path *typePath) string {
	segments := make([]string, 0, 8)
	for current := path; current != nil; current = current.parent {
		segments = append(segments, current.segment)
	}
	var result strings.Builder
	for index := len(segments) - 1; index >= 0; index-- {
		result.WriteString(segments[index])
	}
	return result.String()
}

type typeValidationTaskKind uint8

const (
	typeValidationValue typeValidationTaskKind = iota
	typeValidationPointer
	typeValidationExit
)

type typeValidationTask struct {
	kind typeValidationTaskKind
	typ Type
	pointer *Type
	path *typePath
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
