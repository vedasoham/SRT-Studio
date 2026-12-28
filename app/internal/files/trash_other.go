//go:build !unix && !windows

package files

import "errors"

// The Windows port (milestone 7) uses the Recycle Bin and GetDiskFreeSpaceEx.

func diskFree(string) (int64, int64, error) { return -1, -1, nil }

// ErrNoTrash means an item can't go to the Trash.
var ErrNoTrash = errors.New("no trash here yet")

// Trash isn't there yet on this system: nothing is deleted instead.
func Trash(string) error { return ErrNoTrash }
