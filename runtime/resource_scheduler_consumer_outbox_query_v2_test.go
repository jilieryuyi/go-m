package runtime

import (
	"context"
	"testing"
)

func TestOutboxPageUsesStableExclusiveCursor(t *testing.T) {
	ctx := context.Background()
	_, adapter, token := newOutboxFixture(t)
	for _, id := range []string{"outbox-c", "outbox-a", "outbox-b"} {
		if err := adapter.CommitFencedOutbox(ctx, token, "effect-"+id, id, []byte(id)); err != nil {
			t.Fatal(err)
		}
	}

	first, err := adapter.ListOutboxPage(ctx, ResourceRecoveryTaskConsumerOutboxPending, "", 2)
	if err != nil { t.Fatal(err) }
	if len(first.Records) != 2 || !first.HasMore || first.NextCursor != "outbox-b" {
		t.Fatalf("first page = %+v", first)
	}
	if first.Records[0].ID != "outbox-a" || first.Records[1].ID != "outbox-b" {
		t.Fatalf("first page order = %+v", first.Records)
	}
	first.Records[0].Payload[0] = 'X'

	second, err := adapter.ListOutboxPage(ctx, ResourceRecoveryTaskConsumerOutboxPending, first.NextCursor, 2)
	if err != nil { t.Fatal(err) }
	if len(second.Records) != 1 || second.HasMore || second.Records[0].ID != "outbox-c" {
		t.Fatalf("second page = %+v", second)
	}
	again, err := adapter.ListOutboxPage(ctx, ResourceRecoveryTaskConsumerOutboxPending, "", 3)
	if err != nil { t.Fatal(err) }
	if string(again.Records[0].Payload) != "outbox-a" {
		t.Fatal("page payload aliases persisted outbox data")
	}
}

func TestOutboxPageRejectsInvalidBoundsAndState(t *testing.T) {
	_, adapter, _ := newOutboxFixture(t)
	for _, limit := range []int{0, -1, 1001} {
		if _, err := adapter.ListOutboxPage(context.Background(), "", "", limit); err == nil {
			t.Fatalf("accepted page limit %d", limit)
		}
	}
	if _, err := adapter.ListOutboxPage(context.Background(), "unknown", "", 10); err == nil {
		t.Fatal("accepted unknown outbox state")
	}
}
