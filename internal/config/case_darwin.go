package config

import "syscall"

// Ask the volume about names we cannot stat yet.
func shouldFoldCase(dir string) bool {
	const pcCaseSensitive = 11 // _PC_CASE_SENSITIVE in sys/unistd.h
	sensitive, err := syscall.Pathconf(dir, pcCaseSensitive)
	if err != nil || sensitive < 0 {
		return probeFoldCase(dir)
	}
	return sensitive == 0
}
