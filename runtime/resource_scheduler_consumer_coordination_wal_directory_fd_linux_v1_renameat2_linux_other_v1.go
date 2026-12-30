//go:build linux && !amd64

package runtime

import "fmt"

// The raw renameat2 syscall number is architecture-specific. Until an audited
// number is supplied for this architecture, fail closed rather than falling
// back to pathname-based or non-atomic operations.
func resourceRecoveryTaskConsumerWALRenameExchangeAtV1(dirfd int, first, second string) error {
	return fmt.Errorf("atomic WAL directory entry exchange is not implemented on this Linux architecture")
}
