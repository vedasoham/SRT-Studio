//go:build windows

package main

import "time"

// watchResize polls the console size (Windows has no SIGWINCH).
func watchResize(f func()) (stop func()) {
	done := make(chan struct{})
	go func() {
		t := time.NewTicker(500 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				f()
			case <-done:
				return
			}
		}
	}()
	return func() { close(done) }
}
