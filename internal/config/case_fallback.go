//go:build !darwin && !linux

package config

func shouldFoldCase(dir string) bool {
	return probeFoldCase(dir)
}
