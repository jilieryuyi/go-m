package runtime

import (
	"runtime"
	"testing"
)

// hostEnforcesPosixFileModes reports whether the host records the POSIX
// permission bits a file was created with. Windows only tracks the read-only
// attribute, so os.Stat always reports 0666 for writable files.
func hostEnforcesPosixFileModes() bool {
	return runtime.GOOS != "windows"
}

// requireUnlinkWithOpenHandle skips a test that deliberately unlinks or renames
// over a path the package still holds open. POSIX permits that; Windows fails
// with "The process cannot access the file because it is being used by another
// process", so the simulated external tampering cannot be reproduced.
func requireUnlinkWithOpenHandle(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("host refuses to unlink a path with an open handle")
	}
}

// requireCrossInstanceWriterGate skips tests that depend on two repository
// instances excluding each other through the resource-recovery WAL writer
// lifecycle gate. Only the Linux build implements that gate with flock; the
// fallback build returns an unconditional no-op, so independent instances
// cannot serialize and the assertions describe behavior the host does not
// provide.
func requireCrossInstanceWriterGate(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("cross-instance writer lifecycle gate is only implemented on Linux")
	}
}
