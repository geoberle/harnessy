package config

import "syscall"

// Ask the volume about names we cannot stat yet.
func caseInsensitive(dir string) bool {
	const pcCaseSensitive = 11 // _PC_CASE_SENSITIVE in sys/unistd.h
	sensitive, err := syscall.Pathconf(dir, pcCaseSensitive)
	return err == nil && sensitive == 0
}
