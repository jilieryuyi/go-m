//go:build linux && amd64

package runtime

import (
	"fmt"
	"syscall"
	"unsafe"
)

const resourceRecoveryTaskConsumerWALSYSRenameat2V1 = 316
const resourceRecoveryTaskConsumerWALRenameExchangeV1 = 2

func resourceRecoveryTaskConsumerWALRenameExchangeAtV1(dirfd int, first, second string) error {
	firstPtr, err := syscall.BytePtrFromString(first)
	if err != nil { return fmt.Errorf("encode first WAL directory entry: %w", err) }
	secondPtr, err := syscall.BytePtrFromString(second)
	if err != nil { return fmt.Errorf("encode second WAL directory entry: %w", err) }
	_, _, errno := syscall.Syscall6(
		resourceRecoveryTaskConsumerWALSYSRenameat2V1,
		uintptr(dirfd), uintptr(unsafe.Pointer(firstPtr)),
		uintptr(dirfd), uintptr(unsafe.Pointer(secondPtr)),
		resourceRecoveryTaskConsumerWALRenameExchangeV1, 0,
	)
	if errno != 0 {
		return fmt.Errorf("atomically exchange WAL directory entries: %w", errno)
	}
	return nil
}
