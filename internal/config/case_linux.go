package config

import (
	"os"

	"golang.org/x/sys/unix"
)

func shouldFoldCase(dir string) bool {
	var fs unix.Statfs_t
	if unix.Statfs(dir, &fs) == nil {
		switch uint32(fs.Type) {
		case unix.MSDOS_SUPER_MAGIC, unix.EXFAT_SUPER_MAGIC:
			return true
		case unix.EXT4_SUPER_MAGIC, unix.F2FS_SUPER_MAGIC:
			// Case folding is a per-directory attribute, even in an empty dir.
			const fsCasefold = 0x40000000 // FS_CASEFOLD_FL in linux/fs.h
			if f, err := os.Open(dir); err == nil {
				defer f.Close()
				if flags, err := unix.IoctlGetInt(int(f.Fd()), unix.FS_IOC_GETFLAGS); err == nil {
					return flags&fsCasefold != 0
				}
			}
		}
	}
	return probeFoldCase(dir)
}
