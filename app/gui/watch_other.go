//go:build desktop && !linux && !windows

package main

import (
	"context"
	"errors"
)

// Windows comes in milestone 7: until then these do nothing there.

func watchLock(ctx context.Context, lock func(why string))               {}
func singleWindow(link string, open func(link string)) (handedOver bool) { return false }
func linksOpenApp() bool                                                 { return false }
func registerLinks() error {
	return errors.New("opening reset links comes with the Windows version (milestone 7)")
}
