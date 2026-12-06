package runtime

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func TestEvaluationSessionCleanupDependenciesOverrideLIFO(t *testing.T) {
	session, err := NewEvaluationSession(nil, parseSessionProgram(t, `section Main; A = 1;`), NewEnvironment(nil), 194)
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	connection, _, err := session.RegisterCleanupResource("connection", func() error {
		order = append(order, "connection")
		return nil
	})
	if err != nil { t.Fatal(err) }
	cursor, _, err := session.RegisterCleanupResource("cursor", func() error {
		order = append(order, "cursor")
		return nil
	})
	if err != nil { t.Fatal(err) }
	transaction, _, err := session.RegisterCleanupResource("transaction", func() error {
		order = append(order, "transaction")
		return nil
	})
	if err != nil { t.Fatal(err) }

	if err := session.AddCleanupDependency(cursor, transaction); err != nil { t.Fatal(err) }
	if err := session.AddCleanupDependency(transaction, connection); err != nil { t.Fatal(err) }
	if err := session.Close(context.Background()); err != nil { t.Fatal(err) }
	if want := []string{"cursor", "transaction", "connection"}; !reflect.DeepEqual(order, want) {
		t.Fatalf("cleanup order = %v, want %v", order, want)
	}
}

func TestEvaluationSessionCleanupDependencyCycleRejected(t *testing.T) {
	session, err := NewEvaluationSession(nil, parseSessionProgram(t, `section Main; A = 1;`), NewEnvironment(nil), 195)
	if err != nil { t.Fatal(err) }
	a, _, err := session.RegisterCleanupResource("a", func() error { return nil })
	if err != nil { t.Fatal(err) }
	b, _, err := session.RegisterCleanupResource("b", func() error { return nil })
	if err != nil { t.Fatal(err) }
	if err := session.AddCleanupDependency(a, b); err != nil { t.Fatal(err) }
	if err := session.AddCleanupDependency(b, a); err == nil {
		t.Fatal("cycle-forming dependency was accepted")
	}
	if err := session.Close(context.Background()); err != nil { t.Fatal(err) }
}

func TestEvaluationSessionCleanupDependencyHandlesAreSessionBound(t *testing.T) {
	one, err := NewEvaluationSession(nil, parseSessionProgram(t, `section Main; A = 1;`), NewEnvironment(nil), 196)
	if err != nil { t.Fatal(err) }
	two, err := NewEvaluationSession(nil, parseSessionProgram(t, `section Main; A = 1;`), NewEnvironment(nil), 197)
	if err != nil { t.Fatal(err) }
	a, _, err := one.RegisterCleanupResource("a", func() error { return nil })
	if err != nil { t.Fatal(err) }
	b, _, err := two.RegisterCleanupResource("b", func() error { return nil })
	if err != nil { t.Fatal(err) }
	if err := one.AddCleanupDependency(a, b); err == nil {
		t.Fatal("cross-session dependency was accepted")
	}
	if err := one.Close(context.Background()); err != nil { t.Fatal(err) }
	if err := two.Close(context.Background()); err != nil { t.Fatal(err) }
}

var _ = errors.Is
