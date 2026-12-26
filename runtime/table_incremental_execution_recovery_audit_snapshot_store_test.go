package runtime

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestFileStorePersistsImmutableAuditSnapshot(t *testing.T) {
	coordinator, _, _, _ := prepareAuditFixture(t, "audit-persist", "rows", "schema")
	report, err := coordinator.AuditCommittedRun()
	if err != nil { t.Fatal(err) }
	store, err := NewTableIncrementalExecutionFileStore(t.TempDir())
	if err != nil { t.Fatal(err) }
	if err := store.SaveAuditSnapshot(report); err != nil { t.Fatal(err) }
	if err := store.SaveAuditSnapshot(report); err != nil { t.Fatalf("idempotent save: %v", err) }
	digests, err := store.ListAuditSnapshots(report.RunID)
	if err != nil || len(digests) != 1 || digests[0] != report.SnapshotDigest { t.Fatalf("listed audit digests = %v, %v", digests, err) }
	loaded, err := store.LoadAuditSnapshot(report.RunID, report.SnapshotDigest)
	if err != nil { t.Fatal(err) }
	if loaded.SnapshotDigest != report.SnapshotDigest || loaded.CommittedOperationCount != report.CommittedOperationCount {
		t.Fatalf("loaded report differs: got %#v want %#v", loaded, report)
	}
	loaded.Tasks[0].OperationKeys[0] = "mutated"
	again, err := store.LoadAuditSnapshot(report.RunID, report.SnapshotDigest)
	if err != nil { t.Fatal(err) }
	if again.Tasks[0].OperationKeys[0] == "mutated" { t.Fatal("loaded report aliases store-owned data") }
}

func TestFileStoreAuditSnapshotRejectsIdentityAndCorruption(t *testing.T) {
	coordinator, _, _, _ := prepareAuditFixture(t, "audit-corrupt-persist", "one")
	report, err := coordinator.AuditCommittedRun()
	if err != nil { t.Fatal(err) }
	store, err := NewTableIncrementalExecutionFileStore(t.TempDir())
	if err != nil { t.Fatal(err) }
	if err := store.SaveAuditSnapshot(report); err != nil { t.Fatal(err) }
	if _, err := store.LoadAuditSnapshot("different-run", report.SnapshotDigest); err == nil {
		t.Fatal("expected missing or mismatched snapshot to fail")
	}
	path := store.auditSnapshotPath(report.RunID, report.SnapshotDigest)
	data, err := os.ReadFile(path)
	if err != nil { t.Fatal(err) }
	data[len(data)/2] ^= 0x01
	if err := os.WriteFile(path, data, 0o600); err != nil { t.Fatal(err) }
	if _, err := store.LoadAuditSnapshot(report.RunID, report.SnapshotDigest); err == nil || !strings.Contains(err.Error(), "decode audit snapshot") && !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("corrupt snapshot error = %v", err)
	}
}

func TestFileStoreAuditSnapshotRejectsMalformedReport(t *testing.T) {
	store, err := NewTableIncrementalExecutionFileStore(t.TempDir())
	if err != nil { t.Fatal(err) }
	report := TableIncrementalTaskCompletionAuditReport{RunID:"bad", SnapshotVersion:1, SnapshotDigest:strings.Repeat("a", 64)}
	if err := store.SaveAuditSnapshot(report); err == nil {
		t.Fatal("expected malformed report to be rejected")
	}
}

func TestFileStorePersistsEmptyAuditSnapshot(t *testing.T) {
	run, err := NewTableIncrementalExecutionRun("audit-empty", incrementalTestSchedule())
	if err != nil { t.Fatal(err) }
	coordinator := &TableIncrementalExecutionRecoveryCoordinator{Run:run, Results:NewMemoryTableIncrementalTaskResultStore(), Sink:NewMemoryTableIncrementalTransactionalSink(), Checkpoints:NewTableIncrementalExecutionMemoryStore(), CompletionManifests:NewMemoryTableIncrementalTaskCompletionManifestStore()}
	report, err := coordinator.AuditCommittedRun()
	if err != nil { t.Fatal(err) }
	if len(report.Tasks) != 0 || report.CommittedOperationCount != 0 { t.Fatalf("expected empty audit report: %#v", report) }
	store, err := NewTableIncrementalExecutionFileStore(t.TempDir())
	if err != nil { t.Fatal(err) }
	if err := store.SaveAuditSnapshot(report); err != nil { t.Fatal(err) }
	loaded, err := store.LoadAuditSnapshot(report.RunID, report.SnapshotDigest)
	if err != nil { t.Fatal(err) }
	if len(loaded.Tasks) != 0 || loaded.CommittedOperationCount != 0 { t.Fatalf("loaded empty report = %#v", loaded) }
}

func TestFileStoreAuditSnapshotRejectsDifferentContentForExistingDigest(t *testing.T) {
	coordinator, _, _, _ := prepareAuditFixture(t, "audit-digest-conflict", "one", "two")
	report, err := coordinator.AuditCommittedRun()
	if err != nil { t.Fatal(err) }
	store, err := NewTableIncrementalExecutionFileStore(t.TempDir())
	if err != nil { t.Fatal(err) }
	if err := store.SaveAuditSnapshot(report); err != nil { t.Fatal(err) }
	conflicting := cloneTaskCompletionAuditReport(report)
	// Keep the report structurally valid while changing content under the
	// same immutable digest; otherwise validation rejects it before the
	// existing-digest conflict check is reached.
	conflicting.Tasks[0].OperationKeys[len(conflicting.Tasks[0].OperationKeys)-1] = "zz-conflicting-operation"
	if err := store.SaveAuditSnapshot(conflicting); err == nil || !strings.Contains(err.Error(), "different content") {
		t.Fatalf("conflicting digest save error = %v", err)
	}
}

func TestFileStoreComparesHistoricalAuditSnapshotAndDetectsJournalDrift(t *testing.T) {
	coordinator, results, _, _ := prepareAuditFixture(t, "audit-compare", "rows", "schema")
	original, err := coordinator.AuditCommittedRun()
	if err != nil { t.Fatal(err) }
	if original.JournalRecordCount != 2 || !validAuditSnapshotDigest(original.JournalDigest) {
		t.Fatalf("audit journal identity = count %d digest %q", original.JournalRecordCount, original.JournalDigest)
	}
	store, err := NewTableIncrementalExecutionFileStore(t.TempDir())
	if err != nil { t.Fatal(err) }
	if err := store.SaveAuditSnapshot(original); err != nil { t.Fatal(err) }
	matching, err := store.CompareAuditSnapshot(original.RunID, original.SnapshotDigest, original)
	if err != nil || !matching.Matches { t.Fatalf("matching comparison = %#v, %v", matching, err) }

	results.mu.Lock()
	for key, record := range results.records {
		record.UpdatedAt = record.UpdatedAt.Add(time.Second)
		results.records[key] = record
		break
	}
	results.mu.Unlock()
	changed, err := coordinator.AuditCommittedRun()
	if err != nil { t.Fatal(err) }
	comparison, err := store.CompareAuditSnapshot(original.RunID, original.SnapshotDigest, changed)
	if err != nil { t.Fatal(err) }
	if comparison.Matches || comparison.StoredJournalDigest == comparison.CurrentJournalDigest {
		t.Fatalf("journal drift was not detected: %#v", comparison)
	}
}
