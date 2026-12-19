//go:build !darwin && !linux

package config

func caseInsensitive(dir string) bool {
	return probeDir(dir)
}
