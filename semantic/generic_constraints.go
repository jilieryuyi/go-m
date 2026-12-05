package semantic

import (
	"fmt"
	"sort"
	"strings"
)

// GenericConstraintSet accumulates lower/upper type bounds and subtype
// relations for generic variables. It is independent of AST traversal so
// inference sites can collect evidence first and solve it atomically later.
type GenericConstraintSet struct {
	variables map[string]genericVariableBounds
	relations []GenericTypeRelation
}

type genericVariableBounds struct {
	lower []Type
	upper []Type
}

// GenericTypeRelation states that the subtype variable must be assignable to
// the supertype variable (Sub <: Super).
type GenericTypeRelation struct {
	Sub   string
	Super string
}

// NewGenericConstraintSet creates an empty constraint system.
func NewGenericConstraintSet() *GenericConstraintSet {
	return &GenericConstraintSet{variables: make(map[string]genericVariableBounds)}
}

// AddLowerBound records evidence L <: T for the named generic variable T.
func (s *GenericConstraintSet) AddLowerBound(name string, lower Type) error {
	if s == nil { return fmt.Errorf("nil generic constraint set") }
	if err := validateGenericConstraintName(name); err != nil { return err }
	if lower.Kind == TypeUnknown { return nil }
	if lower.Kind == TypeVariable { return fmt.Errorf("lower bound for %q must be concrete, got type variable %q", name, lower.Name) }
	if s.variables == nil { s.variables = make(map[string]genericVariableBounds) }
	bounds := s.variables[name]
	bounds.lower = appendUniqueGenericTypes(bounds.lower, lower)
	s.variables[name] = bounds
	return nil
}

// AddUpperBound records evidence T <: U for the named generic variable T.
func (s *GenericConstraintSet) AddUpperBound(name string, upper Type) error {
	if s == nil { return fmt.Errorf("nil generic constraint set") }
	if err := validateGenericConstraintName(name); err != nil { return err }
	if upper.Kind == TypeUnknown { return nil }
	if upper.Kind == TypeVariable { return fmt.Errorf("upper bound for %q must be concrete, got type variable %q", name, upper.Name) }
	if s.variables == nil { s.variables = make(map[string]genericVariableBounds) }
	bounds := s.variables[name]
	bounds.upper = appendUniqueGenericTypes(bounds.upper, upper)
	s.variables[name] = bounds
	return nil
}

// AddSubtypeRelation records Sub <: Super. Bounds flow from Sub to Super;
// upper bounds flow in the reverse direction.
func (s *GenericConstraintSet) AddSubtypeRelation(sub, super string) error {
	if s == nil { return fmt.Errorf("nil generic constraint set") }
	if err := validateGenericConstraintName(sub); err != nil { return err }
	if err := validateGenericConstraintName(super); err != nil { return err }
	if sub == super { return nil }
	for _, relation := range s.relations {
		if relation.Sub == sub && relation.Super == super { return nil }
	}
	s.relations = append(s.relations, GenericTypeRelation{Sub: sub, Super: super})
	return nil
}

// Solve computes a detached substitution map. It propagates relational bounds
// to a fixed point, merges compatible lower evidence, and checks every upper
// bound. Variables with only upper bounds remain unresolved and are omitted.
func (s *GenericConstraintSet) Solve() (map[string]Type, error) {
	result := make(map[string]Type)
	if s == nil { return result, nil }

	bounds := make(map[string]genericVariableBounds, len(s.variables))
	for name, current := range s.variables {
		bounds[name] = genericVariableBounds{
			lower: cloneTypeSlice(current.lower),
			upper: cloneTypeSlice(current.upper),
		}
	}
	for _, relation := range s.relations {
		if _, ok := bounds[relation.Sub]; !ok { bounds[relation.Sub] = genericVariableBounds{} }
		if _, ok := bounds[relation.Super]; !ok { bounds[relation.Super] = genericVariableBounds{} }
	}

	// Each propagation only copies an existing finite bound. Deduplication
	// makes the process converge even when the relation graph contains cycles.
	for changed := true; changed; {
		changed = false
		for _, relation := range s.relations {
			sub := bounds[relation.Sub]
			super := bounds[relation.Super]
			for _, lower := range sub.lower {
				next, added := appendUniqueGenericType(super.lower, lower)
				if added { super.lower = next; changed = true }
			}
			for _, upper := range super.upper {
				next, added := appendUniqueGenericType(sub.upper, upper)
				if added { sub.upper = next; changed = true }
			}
			bounds[relation.Sub] = sub
			bounds[relation.Super] = super
		}
	}

	names := make([]string, 0, len(bounds))
	for name := range bounds { names = append(names, name) }
	sort.Strings(names)
	for _, name := range names {
		current := bounds[name]
		if len(current.lower) == 0 { continue }
		candidate := cloneType(current.lower[0])
		for _, evidence := range current.lower[1:] {
			merged, compatible := mergeGenericConstraintTypes(candidate, evidence)
			if !compatible {
				return nil, fmt.Errorf("generic %s has incompatible lower bounds %s and %s", name, candidate.String(), evidence.String())
			}
			candidate = merged
		}
		for _, upper := range current.upper {
			if !IsAssignable(candidate, upper) {
				return nil, fmt.Errorf("generic %s lower bound %s is not assignable to upper bound %s", name, candidate.String(), upper.String())
			}
		}
		result[name] = cloneType(candidate)
	}
	return result, nil
}

func validateGenericConstraintName(name string) error {
	if strings.TrimSpace(name) == "" { return fmt.Errorf("generic variable name cannot be empty") }
	return nil
}

func cloneTypeSlice(source []Type) []Type {
	if source == nil { return nil }
	result := make([]Type, len(source))
	for index, typ := range source { result[index] = cloneType(typ) }
	return result
}

func appendUniqueGenericTypes(source []Type, candidate Type) []Type {
	result, _ := appendUniqueGenericType(source, candidate)
	return result
}

func appendUniqueGenericType(source []Type, candidate Type) ([]Type, bool) {
	key := candidate.String()
	for _, existing := range source {
		if existing.String() == key { return source, false }
	}
	return append(source, cloneType(candidate)), true
}
