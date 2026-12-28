//go:build desktop

package main

import (
	"context"
	"net"
	"testing"
	"time"
)

// the tunnel closes once the viewer has gone, or never came
func TestWatchDisplay(t *testing.T) {
	oi, of := displayIdle, displayFirst
	t.Cleanup(func() { displayIdle, displayFirst = oi, of })
	displayIdle, displayFirst = 1500*time.Millisecond, 6*time.Second

	start := func(a *App, id string) (*dispRun, *fwdRun) {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		fr := &fwdRun{a: a, serverID: id, ln: ln, ctx: ctx, cancel: cancel, conns: map[net.Conn]bool{}}
		a.fwd.mu.Lock()
		if a.fwd.runs == nil {
			a.fwd.runs = map[string]*fwdRun{}
		}
		a.fwd.runs[fwdKey(id, displayFID)] = fr
		a.fwd.mu.Unlock()
		r := &dispRun{serverID: id, name: id, since: time.Now(), done: make(chan struct{})}
		a.disp.mu.Lock()
		if a.disp.runs == nil {
			a.disp.runs = map[string]*dispRun{}
		}
		a.disp.runs[id] = r
		a.disp.mu.Unlock()
		go a.watchDisplay(r)
		return r, fr
	}
	on := func(a *App, id string) bool {
		a.disp.mu.Lock()
		defer a.disp.mu.Unlock()
		return a.disp.runs[id] != nil
	}

	a := &App{}
	_, fr := start(a, "s1")
	fr.open.Add(1)
	time.Sleep(2500 * time.Millisecond)
	if !on(a, "s1") {
		t.Fatal("closed while the viewer was connected")
	}
	fr.open.Add(-1)
	deadline := time.Now().Add(4 * time.Second)
	for on(a, "s1") && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	if on(a, "s1") {
		t.Fatal("still open after the viewer disconnected")
	}
	if a.fwd.run("s1", displayFID) != nil {
		t.Error("the tunnel is left")
	}

	// a viewer that came and went between two looks
	_, fr = start(a, "s3")
	fr.total.Add(1)
	deadline = time.Now().Add(4 * time.Second) // the idle wait, not the first one (6 s)
	for on(a, "s3") && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	if on(a, "s3") {
		t.Fatal("a short visit wasn't counted")
	}

	_, fr = start(a, "s2") // never connects
	time.Sleep(4 * time.Second)
	if !on(a, "s2") {
		t.Fatal("closed before the first wait was over")
	}
	time.Sleep(3500 * time.Millisecond)
	if on(a, "s2") {
		t.Fatal("still open though the viewer never connected")
	}
}
