package runtime

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
)

func TestEvaluationSessionRetryFailedSharedLeaseRetriesUnderlyingRelease(t *testing.T) {
	owner := newResourceTestSession(t, 204)
	sentinel := errors.New("shared release failed once")
	var attempts atomic.Int32
	_, err := owner.RegisterSharedResource("shared-owner", func() error {
		if attempts.Add(1) == 1 { return sentinel }
		return nil
	})
	if err != nil { t.Fatal(err) }
	reportID := uint64(0)
	if err := owner.Close(context.Background()); !errors.Is(err, sentinel) {
		t.Fatalf("Close error = %v, want sentinel", err)
	}
	report := owner.CleanupReport()
	if len(report.Resources) != 1 || report.Resources[0].State != SessionResourceFailed {
		t.Fatalf("unexpected initial report: %+v", report)
	}
	reportID = report.Resources[0].ID
	if err := owner.RetryFailedCleanup(reportID); err != nil {
		t.Fatalf("session retry did not retry underlying shared release: %v", err)
	}
	if got := attempts.Load(); got != 2 { t.Fatalf("underlying attempts = %d, want 2", got) }
	if got := owner.CleanupReport().Resources[0].State; got != SessionResourceReleased {
		t.Fatalf("report state = %v, want released", got)
	}
}
