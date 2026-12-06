package runtime

import (
	"fmt"

	"github.com/jilieryuyi/go-m/semantic"
)

// ValidateIncrementalExecutionPlan checks structural invariants required by
// the tracker and evaluator. It is intentionally non-forcing.
func ValidateIncrementalExecutionPlan(plan IncrementalExecutionPlan, currentRevision uint64) error {
	if plan.CurrentRevision != currentRevision {
		return fmt.Errorf("incremental plan revision %d does not match session revision %d", plan.CurrentRevision, currentRevision)
	}
	stepOf := make(map[semantic.MemberIdentity]int)
	for i, step := range plan.Steps {
		if step.Index != i {
			return fmt.Errorf("incremental step at position %d declares index %d", i, step.Index)
		}
		if len(step.Members) == 0 {
			return fmt.Errorf("incremental step %d has no members", i)
		}
		for _, member := range step.Members {
			if member.Identity.Section == "" || member.Identity.Member == "" {
				return fmt.Errorf("incremental step %d contains an empty member identity", i)
			}
			if previous, exists := stepOf[member.Identity]; exists {
				return fmt.Errorf("member %s!%s occurs in steps %d and %d", member.Identity.Section, member.Identity.Member, previous, i)
			}
			stepOf[member.Identity] = i
		}
	}
	unaffected := make(map[semantic.MemberIdentity]struct{}, len(plan.Unaffected))
	for _, identity := range plan.Unaffected {
		if identity.Section == "" || identity.Member == "" {
			return fmt.Errorf("unaffected list contains an empty member identity")
		}
		if _, exists := stepOf[identity]; exists {
			return fmt.Errorf("member %s!%s is both scheduled and unaffected", identity.Section, identity.Member)
		}
		if _, exists := unaffected[identity]; exists {
			return fmt.Errorf("unaffected member %s!%s occurs more than once", identity.Section, identity.Member)
		}
		unaffected[identity] = struct{}{}
	}
	for stepIndex, step := range plan.Steps {
		for _, member := range step.Members {
			seen := make(map[semantic.MemberIdentity]struct{}, len(member.Dependencies))
			for _, dependency := range member.Dependencies {
				if _, duplicate := seen[dependency]; duplicate {
					continue
				}
				seen[dependency] = struct{}{}
				dependencyStep, scheduled := stepOf[dependency]
				if !scheduled {
					if _, retained := unaffected[dependency]; !retained {
						return fmt.Errorf("dependency %s!%s of %s!%s is neither scheduled nor unaffected",
							dependency.Section, dependency.Member, member.Identity.Section, member.Identity.Member)
					}
					continue
				}
				if dependencyStep == stepIndex {
					continue // Internal SCC edge.
				}
				if dependencyStep > stepIndex {
					return fmt.Errorf("plan is not dependency-first: step %d depends on later step %d", stepIndex, dependencyStep)
				}
			}
		}
	}
	return nil
}
