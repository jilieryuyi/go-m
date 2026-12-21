package runtime

import (
	"context"
	"errors"
	"sync"
	"testing"
)

func TestEvaluationSessionResourceEventsAndStats(t *testing.T) {
	session := newResourceTestSession(t, 205)
	handle, unregister, err := session.RegisterCleanupResource("audit-target", func() error { return errors.New("release failed") })
	if err != nil { t.Fatal(err) }
	if got := session.ResourceEvents(handle.ID()); len(got) != 1 || got[0].Kind != SessionResourceEventRegistered {
		t.Fatalf("registration events = %+v", got)
	}
	if err := session.Close(context.Background()); err == nil { t.Fatal("Close should report failed release") }
	events := session.ResourceEvents(handle.ID())
	want := []SessionResourceEventKind{
		SessionResourceEventRegistered,
		SessionResourceEventReleaseStarted,
		SessionResourceEventReleaseFailed,
	}
	if len(events) != len(want) { t.Fatalf("events = %+v", events) }
	for i, kind := range want {
		if events[i].Kind != kind { t.Fatalf("event[%d] = %v, want %v", i, events[i].Kind, kind) }
		if i > 0 && events[i].Sequence <= events[i-1].Sequence { t.Fatal("event sequence is not increasing") }
	}
	if err := session.RetryFailedCleanup(handle.ID()); err == nil { t.Fatal("retry should still fail") }
	stats := session.ResourceStats()
	if stats.Registered != 1 || stats.ReleaseAttempts != 1 || stats.ReleaseFailed != 1 || stats.RetryAttempts != 1 || stats.RetryFailed != 1 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
	// The unregister closure is safe after Close and must not invent an event.
	unregister()
	if got := len(session.ResourceEvents(handle.ID())); got != 5 { t.Fatalf("event count after late unregister = %d, want 5", got) }
}

func TestEvaluationSessionResourceEventHistoryIsBounded(t *testing.T) {
	session := newResourceTestSession(t, 206)
	for i := 0; i < maxSessionResourceEvents/2+10; i++ {
		_, unregister, err := session.RegisterCleanupResource("short-lived", func() error { return nil })
		if err != nil { t.Fatal(err) }
		unregister()
	}
	stats := session.ResourceStats()
	if stats.EventsTotal <= maxSessionResourceEvents { t.Fatalf("events total = %d, want > %d", stats.EventsTotal, maxSessionResourceEvents) }
	if stats.EventsDropped == 0 { t.Fatal("expected old events to be evicted") }
	if got := len(session.ResourceEvents(0)); got != maxSessionResourceEvents {
		t.Fatalf("retained events = %d, want %d", got, maxSessionResourceEvents)
	}
}

func TestEvaluationSessionConcurrentRetryIsSingleFlight(t *testing.T) {
	session := newResourceTestSession(t, 207)
	entered := make(chan struct{})
	release := make(chan struct{})
	calls := 0
	var mu sync.Mutex
	handle, _, err := session.RegisterCleanupResource("blocked", func() error {
		mu.Lock()
		calls++
		n := calls
		mu.Unlock()
		if n == 1 { return errors.New("initial failure") }
		close(entered)
		<-release
		return nil
	})
	if err != nil { t.Fatal(err) }
	_ = session.Close(context.Background())
	first := make(chan error, 1)
	go func() { first <- session.RetryFailedCleanup(handle.ID()) }()
	<-entered
	if err := session.RetryFailedCleanup(handle.ID()); err == nil {
		t.Fatal("concurrent retry should be rejected")
	}
	close(release)
	if err := <-first; err != nil { t.Fatalf("first retry failed: %v", err) }
	mu.Lock()
	defer mu.Unlock()
	if calls != 2 { t.Fatalf("callback calls = %d, want 2", calls) }
}
