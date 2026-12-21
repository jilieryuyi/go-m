package semantic

import (
	"bytes"
	"fmt"
	"strings"
)

// BuiltinDescriptor describes one host-provided intrinsic name. The package
// does not ship an assumed-complete M standard-library inventory.
type BuiltinDescriptor struct {
	Name        string
	Category    string
	Description string
	// Signature is an optional, host-supplied static function type. It is
	// intentionally explicit: the package does not guess versioned M APIs.
	Signature *Type
	// GenericSignature supplies binder and bound metadata for generic
	// intrinsics. When present, Function is the callable type exposed to
	// ordinary expression inference.
	GenericSignature *GenericSignature
}

// BuiltinRegistry is an immutable, versioned set of names supplied by a host.
type BuiltinRegistry struct {
	version     string
	descriptors []BuiltinDescriptor
	byName      map[string]BuiltinDescriptor
}

// NewBuiltinRegistry validates and copies a host-provided builtin inventory.
// Names are case-sensitive, matching M identifier semantics.
func NewBuiltinRegistry(version string, descriptors []BuiltinDescriptor) (*BuiltinRegistry, error) {
	if strings.TrimSpace(version) == "" {
		return nil, fmt.Errorf("builtin registry version must not be empty")
	}
	registry := &BuiltinRegistry{
		version: version,
		descriptors: make([]BuiltinDescriptor, 0, len(descriptors)),
		byName: make(map[string]BuiltinDescriptor, len(descriptors)),
	}
	for i, descriptor := range descriptors {
		if strings.TrimSpace(descriptor.Name) == "" {
			return nil, fmt.Errorf("builtin descriptor at index %d has an empty name", i)
		}
		if _, exists := registry.byName[descriptor.Name]; exists {
			return nil, fmt.Errorf("duplicate builtin name %q", descriptor.Name)
		}
        if descriptor.Signature != nil && descriptor.Signature.Kind != TypeFunction {
            return nil, fmt.Errorf("builtin descriptor %q signature must be a function type", descriptor.Name)
        }
        if descriptor.GenericSignature != nil {
            if err := descriptor.GenericSignature.Validate(); err != nil {
                return nil, fmt.Errorf("builtin descriptor %q has invalid generic signature: %w", descriptor.Name, err)
            }
            if descriptor.Signature != nil && !bytes.Equal(encodeTypeFingerprint(*descriptor.Signature), encodeTypeFingerprint(descriptor.GenericSignature.Function)) {
                return nil, fmt.Errorf("builtin descriptor %q signature differs from its generic function type", descriptor.Name)
            }
        }
        copy := cloneBuiltinDescriptor(descriptor)
        registry.byName[descriptor.Name] = copy
        registry.descriptors = append(registry.descriptors, cloneBuiltinDescriptor(copy))
	}
	return registry, nil
}

// Version identifies the host's builtin inventory revision.
func (r *BuiltinRegistry) Version() string {
	if r == nil { return "" }
	return r.version
}

// Lookup returns a descriptor by its exact, case-sensitive name.
func (r *BuiltinRegistry) Lookup(name string) (BuiltinDescriptor, bool) {
	if r == nil { return BuiltinDescriptor{}, false }
	descriptor, ok := r.byName[name]
	if !ok { return BuiltinDescriptor{}, false }
	return cloneBuiltinDescriptor(descriptor), true
}

// Descriptors returns a defensive copy in registration order.
func (r *BuiltinRegistry) Descriptors() []BuiltinDescriptor {
	if r == nil { return nil }
	result := make([]BuiltinDescriptor, len(r.descriptors))
	for index := range r.descriptors {
		result[index] = cloneBuiltinDescriptor(r.descriptors[index])
	}
	return result
}


// cloneBuiltinDescriptor detaches the only pointer-bearing field in a
// descriptor. Strings are immutable values and can be copied directly.
func cloneBuiltinDescriptor(source BuiltinDescriptor) BuiltinDescriptor {
	result := source
	if source.Signature != nil {
		signature := CloneType(*source.Signature)
		result.Signature = &signature
	}
	if source.GenericSignature != nil {
		generic := cloneBuiltinGenericSignature(*source.GenericSignature)
		result.GenericSignature = &generic
	}
	return result
}


// cloneBuiltinGenericSignature detaches binder bounds, source locations, and
// the callable type from host-owned descriptor memory.
func cloneBuiltinGenericSignature(source GenericSignature) GenericSignature {
	result := GenericSignature{Function: CloneType(source.Function)}
	if source.Parameters != nil {
		result.Parameters = make([]GenericParameter, len(source.Parameters))
		for index, parameter := range source.Parameters {
			copy := parameter
			if parameter.LowerBound != nil {
				bound := CloneType(*parameter.LowerBound)
				copy.LowerBound = &bound
			}
			if parameter.UpperBound != nil {
				bound := CloneType(*parameter.UpperBound)
				copy.UpperBound = &bound
			}
			copy.Location = cloneSourceSpan(parameter.Location)
			copy.LowerBoundLocation = cloneSourceSpan(parameter.LowerBoundLocation)
			copy.UpperBoundLocation = cloneSourceSpan(parameter.UpperBoundLocation)
			result.Parameters[index] = copy
		}
	}
	return result
}
