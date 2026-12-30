package runtime

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInspectJoinOrderAccuracyPersistenceReportsMissingFiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "accuracy.json")
	report, err := InspectJoinOrderAccuracyPersistence(path)
	if err != nil {
		t.Fatal(err)
	}
	if report.Primary.Present || report.Previous.Present {
		t.Fatalf("missing snapshots reported as present: %+v", report)
	}
	if report.Locks.Lifecycle.Exists || report.Locks.IO.Exists {
		t.Fatalf("missing locks reported as present: %+v", report.Locks)
	}
}

func TestInspectJoinOrderAccuracyPersistenceReportsValidAndCorruptSlots(t *testing.T) {
	path := filepath.Join(t.TempDir(), "accuracy.json")
	tracker, err := NewJoinOrderAccuracyTracker(4)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := tracker.Export()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, marshalSealedJoinAccuracySnapshotForTest(t, snapshot), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".previous", []byte("{broken"), 0600); err != nil {
		t.Fatal(err)
	}

	report, err := InspectJoinOrderAccuracyPersistence(path)
	if err != nil {
		t.Fatal(err)
	}
	if !report.Primary.Present || !report.Primary.Valid {
		t.Fatalf("primary should be valid: %+v", report.Primary)
	}
	if !report.Previous.Present || report.Previous.Valid || report.Previous.Error == "" {
		t.Fatalf("previous should report corruption: %+v", report.Previous)
	}
}

func TestInspectJoinOrderAccuracyPersistenceIncludesLockState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "accuracy.json")
	store := &FileJoinOrderAccuracyStore{Path: path}
	release, err := store.AcquireLifecycleLock()
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := release(); err != nil {
			t.Errorf("release lifecycle lock: %v", err)
		}
	}()

	report, err := InspectJoinOrderAccuracyPersistence(path)
	if err != nil {
		t.Fatal(err)
	}
	if !report.Locks.Lifecycle.Exists || report.Locks.Lifecycle.Empty || report.Locks.Lifecycle.OwnerToken == "" {
		t.Fatalf("lifecycle lock details missing: %+v", report.Locks.Lifecycle)
	}
}

func TestInspectJoinOrderAccuracyPersistenceRejectsSnapshotDirectory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "accuracy.json")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	report, err := InspectJoinOrderAccuracyPersistence(path)
	if err != nil {
		t.Fatal(err)
	}
	if !report.Primary.Present || report.Primary.Valid || report.Primary.Error == "" {
		t.Fatalf("directory should be reported as invalid snapshot file: %+v", report.Primary)
	}
}
