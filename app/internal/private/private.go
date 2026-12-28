// Package private makes folders that only this user can open: mode 0700 on Ubuntu; on Windows an
// access list with only this user and SYSTEM, not inherited from the folder above, which files made
// inside inherit.
package private

import "os"

// Dir makes the folder (and its parents) if needed and makes it private, also when something else
// made it first.
func Dir(path string) error {
	if err := os.MkdirAll(path, 0o700); err != nil {
		return err
	}
	return lock(path)
}

// Check reports whether only this user (and on Windows SYSTEM) can open the folder.
func Check(path string) (bool, error) { return check(path) }
