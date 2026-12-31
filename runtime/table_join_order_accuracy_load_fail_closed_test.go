package runtime

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestFileJoinOrderAccuracyStoreLoadFailsClosedOnUnsafeSlot(t *testing.T) {
	for _, unsafeSlot := range []string{"primary", "previous"} {
		t.Run(unsafeSlot, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "accuracy.json")
			store := &FileJoinOrderAccuracyStore{Path: path}

			tracker, err := NewJoinOrderAccuracyTracker(3)
			if err != nil {
				t.Fatal(err)
			}
			snapshot, err := tracker.Export()
			if err != nil {
				t.Fatal(err)
			}
			// Two successful saves establish a valid primary and a valid
			// recovery generation before one slot is replaced by a directory.
			if err := store.Save(snapshot); err != nil {
				t.Fatal(err)
			}
			if err := store.Save(snapshot); err != nil {
				t.Fatal(err)
			}

			target := path
			if unsafeSlot == "previous" {
				target += ".previous"
			}
			quarantine := target + ".regular-file"
			if err := os.Rename(target, quarantine); err != nil {
				t.Fatalf("move regular %s slot aside: %v", unsafeSlot, err)
			}
			if err := os.Mkdir(target, 0700); err != nil {
				t.Fatalf("replace %s slot with directory: %v", unsafeSlot, err)
			}

			_, err = store.LoadWithReport()
			if err == nil {
				t.Fatalf("LoadWithReport accepted valid peer while %s slot was unsafe", unsafeSlot)
			}
			if !errors.Is(err, errJoinAccuracySnapshotUnsafePath) {
				t.Fatalf("LoadWithReport error = %v, want unsafe-path classification", err)
			}
		})
	}
}
