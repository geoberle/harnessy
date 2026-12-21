package cmd

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

// LockStateDir takes an exclusive lock on the state dir, creating it when
// missing, so that runs for different config dirs never write the state dir
// and T3's settings file at the same time. It fails right away when another
// run holds the lock. Closing the returned file, or the process ending,
// releases the lock.
func (o *ValidatedOptions) LockStateDir() (*os.File, error) {
	if err := os.MkdirAll(o.StateDir, 0755); err != nil {
		return nil, err
	}
	dir, err := os.Open(o.StateDir)
	if err != nil {
		return nil, err
	}
	if err := unix.Flock(int(dir.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		dir.Close()
		if errors.Is(err, unix.EWOULDBLOCK) {
			return nil, fmt.Errorf("state dir %s is locked by another apply, transfer or forget", o.StateDir)
		}
		return nil, fmt.Errorf("lock state dir %s: %w", o.StateDir, err)
	}
	return dir, nil
}
