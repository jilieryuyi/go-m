package runtime

import (
	"context"
	"testing"
)

func TestSessionSharedResourceStatsTrackHolders(t *testing.T) {
	owner := newResourceTestSession(t, 208)
	child := newResourceTestSession(t, 209)
	resource, err := owner.RegisterSharedResource("shared", func() error { return nil })
	if err != nil { t.Fatal(err) }
	if stats := resource.Stats(); stats.References != 1 || stats.Holders != 1 || stats.Released {
		t.Fatalf("owner stats = %+v", stats)
	}
	if _, err := owner.ShareTo(child, resource, "borrowed"); err != nil { t.Fatal(err) }
	if stats := resource.Stats(); stats.References != 2 || stats.Holders != 2 {
		t.Fatalf("shared stats = %+v", stats)
	}
	if err := owner.Close(context.Background()); err != nil { t.Fatal(err) }
	if stats := resource.Stats(); stats.References != 1 || stats.Holders != 1 || stats.Released {
		t.Fatalf("after owner close stats = %+v", stats)
	}
	if err := child.Close(context.Background()); err != nil { t.Fatal(err) }
	if stats := resource.Stats(); stats.References != 0 || stats.Holders != 0 || !stats.Released {
		t.Fatalf("after final close stats = %+v", stats)
	}
}
