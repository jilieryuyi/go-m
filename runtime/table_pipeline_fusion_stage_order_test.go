package runtime

import (
	"errors"
	"reflect"
	"testing"
)

func TestFusedProjectionFilterOrdersPreservePredicateVisibilityAndShortCircuit(t *testing.T) {
	rows := []Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(1)},
			RecordField{Name: "keep", Value: LogicalValue(false)},
			RecordField{Name: "secret", Value: TextValue("reject")},
		),
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(2)},
			RecordField{Name: "keep", Value: LogicalValue(true)},
			RecordField{Name: "secret", Value: TextValue("accept")},
		),
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(3)},
			RecordField{Name: "keep", Value: LogicalValue(true)},
			RecordField{Name: "secret", Value: TextValue("accept")},
		),
	}

	t.Run("project-before-filter", func(t *testing.T) {
		var firstSeen, secondSeen []string
		first := retryTestFunction("project-filter-first", func(args []Value) (Value, error) {
			keep, found := args[0].Field("keep")
			if !found { return Value{}, errors.New("projected predicate cannot see keep") }
			id, _ := args[0].Field("id")
			firstSeen = append(firstSeen, id.String())
			return keep, nil
		})
		second := retryTestFunction("project-filter-second", func(args []Value) (Value, error) {
			id, found := args[0].Field("id")
			if !found { return Value{}, ErrTypeMismatch }
			secondSeen = append(secondSeen, id.String())
			if id.String() == "1" { return Value{}, errors.New("short-circuit failed: rejected row reached second predicate") }
			return LogicalValue(true), nil
		})
		iterator := &filterProjectDistinctTableIterator{
			inner: &sliceTableIterator{rows: append([]Value(nil), rows...)},
			names: []string{"id", "keep"},
			predicates: []Value{first, second},
			indexes: []int{0, 0},
			distinct: distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{})},
		}
		got := collectTableIteratorRows(t, iterator)
		if ids, want := tableRowIDs(t, got), []string{"2", "3"}; !reflect.DeepEqual(ids, want) {
			t.Fatalf("output ids=%v, want %v", ids, want)
		}
		if !reflect.DeepEqual(firstSeen, []string{"1", "2", "3"}) {
			t.Fatalf("first predicate saw %v", firstSeen)
		}
		if !reflect.DeepEqual(secondSeen, []string{"2", "3"}) {
			t.Fatalf("second predicate saw %v; rejected rows must short-circuit", secondSeen)
		}
		for _, row := range got {
			if _, found := row.Field("secret"); found {
				t.Fatal("Project -> Filter output unexpectedly contains source-only secret")
			}
		}
	})

	t.Run("filter-before-project", func(t *testing.T) {
		var firstSeen, secondSeen []string
		first := retryTestFunction("filter-project-first", func(args []Value) (Value, error) {
			secret, found := args[0].Field("secret")
			if !found { return Value{}, errors.New("source predicate cannot see secret") }
			id, _ := args[0].Field("id")
			firstSeen = append(firstSeen, id.String())
			value, _ := secret.Text()
			return LogicalValue(value == "accept"), nil
		})
		second := retryTestFunction("filter-project-second", func(args []Value) (Value, error) {
			id, found := args[0].Field("id")
			if !found { return Value{}, ErrTypeMismatch }
			secondSeen = append(secondSeen, id.String())
			if id.String() == "1" { return Value{}, errors.New("short-circuit failed: rejected row reached second predicate") }
			if _, found := args[0].Field("secret"); !found {
				return Value{}, errors.New("Filter -> Project predicate must see the complete source row")
			}
			return LogicalValue(true), nil
		})
		iterator := &filterThenProjectDistinctTableIterator{
			inner: &sliceTableIterator{rows: append([]Value(nil), rows...)},
			predicates: []Value{first, second},
			indexes: []int{0, 0},
			names: []string{"id"},
			distinct: distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{})},
		}
		got := collectTableIteratorRows(t, iterator)
		if ids, want := tableRowIDs(t, got), []string{"2", "3"}; !reflect.DeepEqual(ids, want) {
			t.Fatalf("output ids=%v, want %v", ids, want)
		}
		if !reflect.DeepEqual(firstSeen, []string{"1", "2", "3"}) {
			t.Fatalf("first predicate saw %v", firstSeen)
		}
		if !reflect.DeepEqual(secondSeen, []string{"2", "3"}) {
			t.Fatalf("second predicate saw %v; rejected rows must short-circuit", secondSeen)
		}
	})
}
