package semantic

// MemberDependencyKind classifies how a section member references another
// member. The values are bit flags so callers can request either dependency
// class or their union when calculating incremental invalidation.
type MemberDependencyKind uint8

const (
	// MemberDependencyValue is a reference evaluated as an M value.
	MemberDependencyValue MemberDependencyKind = 1 << iota
	// MemberDependencyType is a reference occurring inside an M type expression.
	MemberDependencyType
)
