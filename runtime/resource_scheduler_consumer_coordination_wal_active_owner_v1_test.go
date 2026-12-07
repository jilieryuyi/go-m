package runtime

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWALActiveCreationOwnerV1PersistsAndVerifiesToken(t *testing.T) {
	dir := t.TempDir()
	token := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	if err := persistWALActiveCreationOwnerV1(dir, "active-next.wal", token); err != nil {
		t.Fatal(err)
	}
	if err := verifyWALActiveCreationOwnerV1(dir, "active-next.wal", token); err != nil {
		t.Fatalf("valid ownership proof rejected: %v", err)
	}
	if err := verifyWALActiveCreationOwnerV1(dir, "active-next.wal", token[:62]+"aa"); err == nil {
		t.Fatal("mismatched ownership token was accepted")
	}
	if err := persistWALActiveCreationOwnerV1(dir, "active-next.wal", token); err == nil {
		t.Fatal("ownership sidecar was overwritten")
	}
}

func TestWALActiveCreationOwnerV1RejectsSymlinkSidecar(t *testing.T) {
	dir := t.TempDir()
	token := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, []byte(token+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	sidecar, err := walActiveCreationOwnerPathV1(dir, "active-next.wal")
	if err != nil { t.Fatal(err) }
	if err := os.Symlink(target, sidecar); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := verifyWALActiveCreationOwnerV1(dir, "active-next.wal", token); err == nil {
		t.Fatal("symlink ownership sidecar was accepted")
	}
}

func TestWALRotationIntentV1RejectsMalformedActiveCreationToken(t *testing.T) {
	intent := testWALRotationIntentV1(t)
	intent.ActiveCreationToken = "not-a-256-bit-token"
	if err := ValidateResourceRecoveryTaskConsumerWALRotationIntentV1(intent); err == nil {
		t.Fatal("malformed active creation token was accepted")
	}
}
