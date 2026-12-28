//go:build !windows

package private

import "os"

func lock(path string) error { return os.Chmod(path, 0o700) }

func check(path string) (bool, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return false, err
	}
	return fi.Mode().Perm()&0o077 == 0, nil
}
