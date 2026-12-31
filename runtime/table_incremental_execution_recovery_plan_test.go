package runtime

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestBuildRecoveryPlanIsDeterministicAndContainsCommittedActions(t *testing.T) {
	coordinator, _, _, lease := prepareAuditFixture(t, "recovery-plan-deterministic", "rows", "schema")
	if err := coordinator.Run.Checkpoint(coordinator.Checkpoints); err != nil { t.Fatal(err) }
	first, err := coordinator.BuildRecoveryPlan()
	if err != nil { t.Fatal(err) }
	second, err := coordinator.BuildRecoveryPlan()
	if err != nil { t.Fatal(err) }
	if first.PlanID == "" || first.PlanID != second.PlanID || !reflect.DeepEqual(first.Actions, second.Actions) {
		t.Fatalf("plan is not deterministic: first=%#v second=%#v", first, second)
	}
	if first.RunID != lease.RunID || len(first.Actions) != 2 || first.AuditDigest == "" || first.JournalDigest == "" {
		t.Fatalf("unexpected recovery plan: %#v", first)
	}
	for _, action := range first.Actions {
		if action.PlanNodeID != lease.PlanNodeID || action.Kind != "apply_committed_output" {
			t.Fatalf("unexpected recovery action: %#v", action)
		}
	}
}

func TestBuildRecoveryPlanRejectsFailedPreflight(t *testing.T) {
	coordinator, _, _, _ := prepareAuditFixture(t, "recovery-plan-no-checkpoint", "rows")
	if _, err := coordinator.BuildRecoveryPlan(); err == nil {
		t.Fatal("plan builder accepted missing checkpoint")
	}
}

func TestRecoveryPlanFileStoreRoundTripImmutableAndCorruptionChecked(t *testing.T) {
	coordinator, _, _, _ := prepareAuditFixture(t, "recovery-plan-file", "rows", "schema")
	if err := coordinator.Run.Checkpoint(coordinator.Checkpoints); err != nil { t.Fatal(err) }
	plan, err := coordinator.BuildRecoveryPlan()
	if err != nil { t.Fatal(err) }
	store, err := NewTableIncrementalExecutionFileStore(t.TempDir())
	if err != nil { t.Fatal(err) }
	if err := store.SaveRecoveryPlan(plan); err != nil { t.Fatal(err) }
	if err := store.SaveRecoveryPlan(plan); err != nil { t.Fatalf("idempotent save: %v", err) }
	loaded, err := store.LoadRecoveryPlan(plan.RunID, plan.PlanID)
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(plan, loaded) { t.Fatalf("loaded plan differs:\n got %#v\nwant %#v", loaded, plan) }
	loaded.Actions[0].Kind = "mutated"
	again, err := store.LoadRecoveryPlan(plan.RunID, plan.PlanID)
	if err != nil { t.Fatal(err) }
	if again.Actions[0].Kind != "apply_committed_output" { t.Fatal("loaded plan was not detached") }

	path := store.recoveryPlanPath(plan.RunID, plan.PlanID)
	if err := os.WriteFile(path, []byte("corrupt"), 0600); err != nil { t.Fatal(err) }
	if _, err := store.LoadRecoveryPlan(plan.RunID, plan.PlanID); err == nil { t.Fatal("corrupt plan accepted") }
}

func TestRecoveryPlanIdentityRejectsActionMutation(t *testing.T) {
	coordinator, _, _, _ := prepareAuditFixture(t, "recovery-plan-validation", "rows")
	if err := coordinator.Run.Checkpoint(coordinator.Checkpoints); err != nil { t.Fatal(err) }
	plan, err := coordinator.BuildRecoveryPlan()
	if err != nil { t.Fatal(err) }
	plan.Actions[0].IdempotencyKey = "other-key"
	if err := validateRecoveryPlan(plan); err == nil { t.Fatal("mutated plan accepted") }
}

func TestRecoveryPlanPathUsesHashedRunIdentity(t *testing.T) {
	store, err := NewTableIncrementalExecutionFileStore(t.TempDir())
	if err != nil { t.Fatal(err) }
	plan := TableIncrementalExecutionRecoveryPlan{RunID:"../unsafe/run",PlanID:"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}
	path := store.recoveryPlanPath(plan.RunID,plan.PlanID)
	if filepath.Dir(path) != store.directory { t.Fatalf("plan path escaped store directory: %s",path) }
}

func TestValidateRecoveryPlanAcceptsCurrentPlanAndRejectsStalePlan(t *testing.T) {
	coordinator, results, _, _ := prepareAuditFixture(t, "recovery-plan-revalidation", "rows", "schema")
	if err := coordinator.Run.Checkpoint(coordinator.Checkpoints); err != nil {
		t.Fatal(err)
	}
	plan, err := coordinator.BuildRecoveryPlan()
	if err != nil {
		t.Fatal(err)
	}
	if report, err := coordinator.ValidateRecoveryPlan(plan); err != nil || !report.Ready {
		t.Fatalf("current plan rejected: report=%#v err=%v", report, err)
	}

	record, err := results.Load(plan.Actions[0].IdempotencyKey)
	if err != nil {
		t.Fatal(err)
	}
	if err := applyCommittedTaskResultByKey(coordinator.Run, record, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if err := coordinator.Run.Checkpoint(coordinator.Checkpoints); err != nil {
		t.Fatal(err)
	}
	if _, err := coordinator.ValidateRecoveryPlan(plan); err == nil {
		t.Fatal("stale plan accepted after scheduler/checkpoint reconciliation")
	}
}

func TestValidateRecoveryPlanRejectsForeignRunBeforeAudit(t *testing.T) {
	coordinator, _, _, _ := prepareAuditFixture(t, "recovery-plan-foreign-run", "rows")
	if err := coordinator.Run.Checkpoint(coordinator.Checkpoints); err != nil {
		t.Fatal(err)
	}
	plan, err := coordinator.BuildRecoveryPlan()
	if err != nil {
		t.Fatal(err)
	}
	plan.RunID = "another-run"
	if _, err := coordinator.ValidateRecoveryPlan(plan); err == nil {
		t.Fatal("foreign-run plan accepted")
	}
}
