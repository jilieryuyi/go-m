package runtime

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestEvaluationSessionCleanupReportCapturesStatesAndDurations(t *testing.T) {
	session := newResourceTestSession(t, 198)
	sentinel := errors.New("cursor release failed")
	_, _, err := session.RegisterCleanupResource("connection", func() error { return nil })
	if err != nil { t.Fatal(err) }
	_, _, err = session.RegisterCleanupResource("cursor", func() error { return sentinel })
	if err != nil { t.Fatal(err) }

	closeErr := session.Close(context.Background())
	if !errors.Is(closeErr, sentinel) { t.Fatalf("Close error = %v, want sentinel", closeErr) }
	report := session.CleanupReport()
	if report.StartedAt.IsZero() || report.FinishedAt.Before(report.StartedAt) {
		t.Fatalf("invalid report timestamps: %+v", report)
	}
	if len(report.Resources) != 2 { t.Fatalf("report resource count = %d, want 2", len(report.Resources)) }
	if report.Resources[0].Name != "cursor" || report.Resources[0].State != SessionResourceFailed {
		t.Fatalf("first result = %+v, want failed cursor", report.Resources[0])
	}
	if report.Resources[1].Name != "connection" || report.Resources[1].State != SessionResourceReleased {
		t.Fatalf("second result = %+v, want released connection", report.Resources[1])
	}
	if report.Resources[0].Duration < 0 { t.Fatalf("negative cleanup duration: %v", report.Resources[0].Duration) }
	report.Resources[0].Name = "mutated"
	if got := session.CleanupReport().Resources[0].Name; got != "cursor" {
		t.Fatalf("report snapshot was mutable through caller: %q", got)
	}
}

func TestEvaluationSessionContextCleanupHonorsCloseDeadline(t *testing.T) {
	session := newResourceTestSession(t, 199)
	observed := make(chan error, 1)
	_, _, err := session.RegisterCleanupContextResource("cooperative", func(ctx context.Context) error {
		<-ctx.Done()
		observed <- ctx.Err()
		return ctx.Err()
	})
	if err != nil { t.Fatal(err) }
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	closeErr := session.Close(ctx)
	if !errors.Is(closeErr, context.DeadlineExceeded) {
		t.Fatalf("Close error = %v, want context deadline", closeErr)
	}
	select {
	case got := <-observed:
		if !errors.Is(got, context.DeadlineExceeded) { t.Fatalf("callback context error = %v", got) }
	case <-time.After(time.Second):
		t.Fatal("context-aware cleanup did not observe deadline")
	}
	if got := session.State(); got != EvaluationSessionClosed {
		t.Fatalf("state = %v, want closed after cleanup deadline", got)
	}
	report := session.CleanupReport()
	if len(report.Resources) != 1 || report.Resources[0].State != SessionResourceFailed {
		t.Fatalf("unexpected cleanup report: %+v", report)
	}
}

func TestEvaluationSessionCleanupContinuesAfterDependencyFailure(t *testing.T) {
	session := newResourceTestSession(t, 200)
	var order []string
	dependency, _, err := session.RegisterCleanupResource("dependency", func() error {
		order = append(order, "dependency")
		return errors.New("dependency release failed")
	})
	if err != nil { t.Fatal(err) }
	dependent, _, err := session.RegisterCleanupResource("dependent", func() error {
		order = append(order, "dependent")
		return nil
	})
	if err != nil { t.Fatal(err) }
	if err := session.AddCleanupDependency(dependent, dependency); err != nil { t.Fatal(err) }
	_ = session.Close(context.Background())
	if want := []string{"dependent", "dependency"}; !reflect.DeepEqual(order, want) {
		t.Fatalf("cleanup order = %v, want %v", order, want)
	}
	if len(session.CleanupReport().Resources) != 2 {
		t.Fatalf("expected both cleanup results, got %+v", session.CleanupReport())
	}
}
