package runtime

import (
	"context"
	"testing"
	"time"
)

func TestOutboxSnapshotPagePinsCoordinationRevision(t *testing.T) {
	ctx := context.Background()
	store, adapter, token := newOutboxFixture(t)
	for _, id := range []string{"snap-a", "snap-b", "snap-c"} {
		if err := adapter.CommitFencedOutbox(ctx, token, "effect-"+id, id, []byte(id)); err != nil {
			t.Fatal(err)
		}
	}
	first, err := adapter.ListOutboxSnapshotPage(ctx, ResourceRecoveryTaskConsumerOutboxPending, "", 1)
	if err != nil { t.Fatal(err) }
	if len(first.Records) != 1 || !first.HasMore || first.Revision == 0 || first.NextCursor == "" {
		t.Fatalf("first snapshot page = %+v", first)
	}
	second, err := adapter.ListOutboxSnapshotPage(ctx, ResourceRecoveryTaskConsumerOutboxPending, first.NextCursor, 1)
	if err != nil { t.Fatal(err) }
	if len(second.Records) != 1 || second.Revision != first.Revision || second.Records[0].ID != "snap-b" {
		t.Fatalf("second snapshot page = %+v", second)
	}

	if _, ok, err := adapter.ClaimOutbox(ctx, "snapshot-mutator", time.Minute); err != nil || !ok {
		t.Fatalf("mutating claim = %v, %v", ok, err)
	}
	if _, err := adapter.ListOutboxSnapshotPage(ctx, ResourceRecoveryTaskConsumerOutboxPending, second.NextCursor, 1); err == nil {
		t.Fatal("accepted cursor after coordination revision changed")
	}
	_ = store
}

func TestOutboxSnapshotPageRejectsCursorQueryMismatch(t *testing.T) {
	ctx := context.Background()
	_, adapter, token := newOutboxFixture(t)
	for _, id := range []string{"state-a", "state-b"} {
		if err := adapter.CommitFencedOutbox(ctx, token, "effect-"+id, id, []byte(id)); err != nil { t.Fatal(err) }
	}
	page, err := adapter.ListOutboxSnapshotPage(ctx, ResourceRecoveryTaskConsumerOutboxPending, "", 1)
	if err != nil { t.Fatal(err) }
	if _, err := adapter.ListOutboxSnapshotPage(ctx, ResourceRecoveryTaskConsumerOutboxDelivered, page.NextCursor, 1); err == nil {
		t.Fatal("accepted cursor for a different state filter")
	}
}

func TestOutboxSnapshotPageRejectsMalformedCursor(t *testing.T) {
	_, adapter, _ := newOutboxFixture(t)
	if _, err := adapter.ListOutboxSnapshotPage(context.Background(), "", "not-a-valid-cursor", 10); err == nil {
		t.Fatal("accepted malformed cursor")
	}
}
