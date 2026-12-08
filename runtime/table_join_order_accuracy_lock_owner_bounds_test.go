package runtime

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadJoinAccuracyLockOwnerRejectsNonRegularAndOversizedFiles(t *testing.T) {
	t.Run("directory", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "owner")
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
		if _, err := readJoinAccuracyLockOwner(path); err == nil || !strings.Contains(err.Error(), "not a regular file") {
			t.Fatalf("directory owner must be rejected, got %v", err)
		}
	})

	t.Run("oversized", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "owner")
		if err := os.WriteFile(path, make([]byte, maxJoinAccuracyLockOwnerBytes+1), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := readJoinAccuracyLockOwner(path); err == nil || !strings.Contains(err.Error(), "exceeds") {
			t.Fatalf("oversized owner must be rejected, got %v", err)
		}
	})
}
