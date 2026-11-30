package semantic

import (
	"fmt"
	"strings"
)

// BuiltinDescriptor describes one host-provided intrinsic name. The package
// does not ship an assumed-complete M standard-library inventory.
type BuiltinDescriptor struct {
	Name        string
	Category    string
	Description string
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
		registry.byName[descriptor.Name] = descriptor
		registry.descriptors = append(registry.descriptors, descriptor)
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
	return descriptor, ok
}

// Descriptors returns a defensive copy in registration order.
func (r *BuiltinRegistry) Descriptors() []BuiltinDescriptor {
	if r == nil { return nil }
	return append([]BuiltinDescriptor(nil), r.descriptors...)
}
