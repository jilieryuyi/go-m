package semantic

import "fmt"

// NestedJoinTableSchemas appends a nested table column containing the right
// input's row schema. Key validation is structural; row matching is runtime work.
func NestedJoinTableSchemas(left, right Type, leftKeys, rightKeys []string, newColumn string) (Type, error) {
	leftRow, err := tableRowRecord(left)
	if err != nil { return Type{}, fmt.Errorf("left input: %w", err) }
	rightRow, err := tableRowRecord(right)
	if err != nil { return Type{}, fmt.Errorf("right input: %w", err) }
	if err := validateJoinKeys(leftRow, rightRow, leftKeys, rightKeys); err != nil { return Type{}, err }
	if newColumn == "" { return Type{}, fmt.Errorf("nested join column name must not be empty") }
	if _, exists := findTypeField(leftRow.Fields, newColumn); exists {
		return Type{}, fmt.Errorf("nested join column %q already exists", newColumn)
	}
	result := cloneType(leftRow)
	result.Fields = append(result.Fields, TypeField{Name:newColumn, Type:Type{Kind:TypeTable, Row:typePointer(rightRow)}})
	return Type{Kind:TypeTable, Row:typePointer(result)}, nil
}

// JoinTableSchemas combines left and right row fields. Corresponding key
// columns with identical names are emitted once; other name collisions fail.
func JoinTableSchemas(left, right Type, leftKeys, rightKeys []string) (Type, error) {
	leftRow, err := tableRowRecord(left)
	if err != nil { return Type{}, fmt.Errorf("left input: %w", err) }
	rightRow, err := tableRowRecord(right)
	if err != nil { return Type{}, fmt.Errorf("right input: %w", err) }
	if err := validateJoinKeys(leftRow, rightRow, leftKeys, rightKeys); err != nil { return Type{}, err }
	omitRight := make(map[string]struct{})
	for index, leftKey := range leftKeys {
		if leftKey == rightKeys[index] { omitRight[rightKeys[index]] = struct{}{} }
	}
	result := cloneType(leftRow)
	seen := make(map[string]struct{}, len(result.Fields)+len(rightRow.Fields))
	for _, field := range result.Fields { seen[field.Name] = struct{}{} }
	for _, field := range rightRow.Fields {
		if _, omitted := omitRight[field.Name]; omitted { continue }
		if _, collision := seen[field.Name]; collision {
			return Type{}, fmt.Errorf("join produces duplicate column %q; rename the column before joining", field.Name)
		}
		seen[field.Name] = struct{}{}
		result.Fields = append(result.Fields, cloneTypeField(field))
	}
	result.Open = leftRow.Open || rightRow.Open
	return Type{Kind:TypeTable, Row:typePointer(result)}, nil
}

func validateJoinKeys(left, right Type, leftKeys, rightKeys []string) error {
	if len(leftKeys) == 0 || len(rightKeys) == 0 || len(leftKeys) != len(rightKeys) {
		return fmt.Errorf("join key lists must be non-empty and have equal lengths")
	}
	leftSeen, rightSeen := make(map[string]struct{}), make(map[string]struct{})
	for index := range leftKeys {
		if _, duplicate := leftSeen[leftKeys[index]]; duplicate {
			return fmt.Errorf("left join key %q is repeated", leftKeys[index])
		}
		if _, duplicate := rightSeen[rightKeys[index]]; duplicate {
			return fmt.Errorf("right join key %q is repeated", rightKeys[index])
		}
		leftSeen[leftKeys[index]], rightSeen[rightKeys[index]] = struct{}{}, struct{}{}
		if _, exists := findTypeField(left.Fields, leftKeys[index]); !exists {
			return fmt.Errorf("left table has no join key column %q", leftKeys[index])
		}
		if _, exists := findTypeField(right.Fields, rightKeys[index]); !exists {
			return fmt.Errorf("right table has no join key column %q", rightKeys[index])
		}
	}
	return nil
}
