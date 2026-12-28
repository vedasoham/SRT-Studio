//go:build desktop

package main

import (
	"context"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"srtstudio/internal/core"
	"srtstudio/internal/logs"
	"srtstudio/internal/servers"
	"srtstudio/internal/store"
	"srtstudio/internal/vpn"
)

// a lock waits for the window's LockReady, or locks anyway once the wait is over
func TestWaitReady(t *testing.T) {
	a := &App{}
	var told atomic.Int32
	start := time.Now()
	a.waitReady(func() { told.Add(1); go a.LockReady() }, 5*time.Second)
	if time.Since(start) > 2*time.Second || told.Load() != 1 {
		t.Fatalf("waited %s, told %d times", time.Since(start), told.Load())
	}

	start = time.Now()
	a.waitReady(func() { told.Add(1) }, 200*time.Millisecond) // no answer
	if d := time.Since(start); d < 200*time.Millisecond || d > 2*time.Second {
		t.Fatalf("no answer: waited %s", d)
	}
	if a.ready != nil {
		t.Fatal("the wait wasn't cleared")
	}
	a.LockReady() // no lock waiting: nothing happens

	// two locks at once tell the window once; one answer ends both waits
	done := make(chan struct{})
	told.Store(0)
	go func() { a.waitReady(func() { told.Add(1) }, 5*time.Second); close(done) }()
	for i := 0; ; i++ {
		a.readyMu.Lock()
		waiting := a.ready != nil
		a.readyMu.Unlock()
		if waiting {
			break
		}
		if i > 200 {
			t.Fatal("the first lock didn't start waiting")
		}
		time.Sleep(5 * time.Millisecond)
	}
	second := make(chan struct{})
	go func() { a.waitReady(func() { told.Add(1) }, 5*time.Second); close(second) }()
	time.Sleep(50 * time.Millisecond)
	a.LockReady()
	for _, ch := range []chan struct{}{done, second} {
		select {
		case <-ch:
		case <-time.After(2 * time.Second):
			t.Fatal("LockReady didn't end the wait")
		}
	}
	if told.Load() != 1 {
		t.Fatalf("the window was told %d times", told.Load())
	}
}

type wiper struct{ wiped bool }

func (w *wiper) Cancel() { w.wiped = true }

func TestWipeKey(t *testing.T) {
	w := &wiper{}
	wipeKey(w)
	if !w.wiped {
		t.Fatal("Cancel wasn't called")
	}
	wipeKey(struct{}{}) // a type that can't wipe: nothing happens
}

func TestRouteOf(t *testing.T) {
	if r := routeOf(&core.Conn{VPN: "v1"}); r != servers.RouteVPN {
		t.Fatalf("through a VPN: %q", r)
	}
	if r := routeOf(&core.Conn{}); r != servers.RouteDirect {
		t.Fatalf("straight there: %q", r)
	}
}

func TestFileName(t *testing.T) {
	if f := fileName(""); f != "" {
		t.Fatalf("no file: %q", f)
	}
	if f := fileName("/home/you/vpn/office.ovpn"); f != "office.ovpn" {
		t.Fatalf("a file: %q", f)
	}
}

// a VPN the app started is recorded for every connection, not only a tab's
func TestVPNStartedRecorded(t *testing.T) {
	a := &App{pool: &core.Pool{}}
	tm := newTerms()
	tm.app = a
	c := &core.Conn{VPN: "v1", VPNStarted: true}
	tm.openedConn(c) // the pool has no such connection now (it closed already): not recorded
	if tm.vpnStarted["v1"] {
		t.Fatal("a closed connection was recorded")
	}
	tm.started(&core.Conn{VPN: "v2"}) // the VPN was up already
	if tm.vpnStarted["v2"] {
		t.Fatal("a VPN the app didn't start was recorded")
	}
	tm.started(c)
	if !tm.vpnStarted["v1"] {
		t.Fatal("not recorded")
	}
}

// a sleep lock doesn't wait long for the window: the computer may not wait
func TestLockWaitFor(t *testing.T) {
	if d := lockWaitFor("sleep"); d != sleepWait || d > 500*time.Millisecond {
		t.Fatalf("sleep waits %s", d)
	}
	for _, why := range []string{"idle", "screen", "manual"} {
		if d := lockWaitFor(why); d != lockWait {
			t.Fatalf("%s waits %s", why, d)
		}
	}
}

type downDriver struct{ down chan string }

func (d downDriver) Status(context.Context, vpn.Profile) (vpn.State, error) { return vpn.State{}, nil }
func (d downDriver) Up(context.Context, vpn.Profile, vpn.Login, vpn.Asker) error {
	return nil
}
func (d downDriver) Down(_ context.Context, p vpn.Profile) error { d.down <- p.Name; return nil }

// a connection that closes before the pool's OnOpen ran still stops the VPN the app started for it
func TestConnClosedStopsVPN(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "rc.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	drv := downDriver{down: make(chan string, 4)}
	old := vpnDriver
	vpnDriver = func(string) (vpn.Driver, error) { return drv, nil }
	defer func() { vpnDriver = old }()

	a := &App{pool: &core.Pool{}, core: &core.App{Log: logs.New(db, nil)}}
	a.prefs.StopVPN = true
	tm := newTerms()
	tm.app = a
	prof := vpn.Profile{Name: "Office", Kind: vpn.OpenVPN}
	tm.connClosed(&core.Conn{VPN: "v1", VPNStarted: true, VPNProfile: prof}, core.ClosedIdle)
	select {
	case name := <-drv.down:
		if name != "Office" {
			t.Fatalf("stopped %q", name)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the VPN wasn't stopped")
	}
	tm.stops.Wait()
	if tm.vpnStarted["v1"] {
		t.Fatal("the record wasn't cleared")
	}

	// a VPN that was up already is left alone
	tm.connClosed(&core.Conn{VPN: "v2", VPNProfile: prof}, core.ClosedIdle)
	tm.stops.Wait()
	select {
	case name := <-drv.down:
		t.Fatalf("stopped %q, which the app didn't start", name)
	default:
	}
}
