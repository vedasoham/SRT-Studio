//go:build !windows

package private

// UnderWine reports whether this runs under Wine: never off Windows.
func UnderWine() bool { return false }
