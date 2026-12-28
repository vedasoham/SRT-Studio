package core

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"srtstudio/internal/logs"
	"srtstudio/internal/secure"
	"srtstudio/internal/servers"
	"srtstudio/internal/sshx"
	"srtstudio/internal/store"
	"srtstudio/internal/vault"
)

type sealer struct{ key []byte }

func (s *sealer) SealKey() []byte                    { return s.key }
func (s *sealer) LoadSeal() (store.SealState, error) { return store.SealState{}, nil }
func (s *sealer) SaveSeal(store.SealState) error     { return nil }

// testSession is a Session on a temp data file; it records log lines and health marks.
type testSession struct {
	*Session
	mu     sync.Mutex
	rows   []store.LogRow
	health []ConnResult
}

func newTestSession(t *testing.T) *testSession {
	db, err := store.Open(filepath.Join(t.TempDir(), "rc.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	db.SetSealer(&sealer{key: secure.Random(32)})
	db.SetRecordKey(secure.Random(32))
	v := vault.New(db, secure.Random(32))
	ts := &testSession{}
	lg := logs.New(db, nil)
	lg.OnAdd = func(r store.LogRow) { ts.mu.Lock(); ts.rows = append(ts.rows, r); ts.mu.Unlock() }
	ts.Session = (&App{DB: db, Log: lg}).NewSession(v)
	ts.Health = func(_ string, r ConnResult) { ts.mu.Lock(); ts.health = append(ts.health, r); ts.mu.Unlock() }
	return ts
}

func (ts *testSession) levels() map[string]int {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	n := map[string]int{}
	for _, r := range ts.rows {
		n[r.Level]++
	}
	return n
}

// personUI is a person at a tab. It has Asked, as the window's UIs may, and that must not make it
// count as unattended.
type personUI struct {
	mu        sync.Mutex
	routeErr  error
	routeAsks int
	steps     []string
}

func (u *personUI) Step(step sshx.Step, status, detail string) {
	u.mu.Lock()
	u.steps = append(u.steps, step.String()+":"+status)
	u.mu.Unlock()
}
func (u *personUI) Ask(string, bool) (string, error)                   { return "", errors.New("no") }
func (u *personUI) TrustNewKey(string, string, string) (bool, error)   { return false, nil }
func (u *personUI) ConfirmSwitch(string, string, string) (bool, error) { return false, nil }
func (u *personUI) ChooseRoute(string, string, string) (bool, error) {
	u.mu.Lock()
	u.routeAsks++
	u.mu.Unlock()
	return false, u.routeErr
}
func (u *personUI) Asked() bool { return false }

func askServer() vault.Item[servers.Server] {
	return vault.Item[servers.Server]{ID: "s1", Value: servers.Server{Name: "box", Host: "127.0.0.1", Port: 1,
		User: "you", Auth: servers.AuthPassword, VPN: "vpn1", AskRoute: true}}
}

func TestIsUnattended(t *testing.T) {
	p := &personUI{}
	for _, c := range []struct {
		ui   UI
		want bool
	}{
		{&Unattended{}, true},
		{&jumpUI{UI: &Unattended{}, name: "j"}, true},
		{p, false},
		{&jumpUI{UI: p, name: "j"}, false},
	} {
		if got := isUnattended(c.ui); got != c.want {
			t.Errorf("isUnattended(%T) = %v, want %v", c.ui, got, c.want)
		}
	}
}

// A jump host that asks, opened for a server in a tab, asks again though a choice was made before.
func TestJumpHostAsksWhenAPersonIsThere(t *testing.T) {
	ts := newTestSession(t)
	ts.routes.Store("s1", servers.RouteDirect)
	no := errors.New("not answered")
	p := &personUI{routeErr: no}
	_, err := ts.DialServer(context.Background(), askServer(), &jumpUI{UI: p, name: "box"})
	if p.routeAsks != 1 {
		t.Fatalf("asked %d times, want 1", p.routeAsks)
	}
	if !errors.Is(err, ErrDeclined) || !errors.Is(err, no) {
		t.Fatalf("err = %v", err)
	}
}

// Reconnecting by itself keeps the choice made before, also as a jump host.
func TestUnattendedKeepsTheLastRoute(t *testing.T) {
	ts := newTestSession(t)
	ts.routes.Store("s1", servers.RouteDirect)
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // stops it at the probe, after the route step
	_, err := ts.DialServer(ctx, askServer(), &jumpUI{UI: &Unattended{}, name: "box"})
	if err == nil || errors.Is(err, ErrNeedsYou) {
		t.Fatalf("err = %v: want a cancelled probe, not a question", err)
	}
}

// Cancel in the office/away question: no health mark, no error line, no fix.
func TestDeclinedRouteIsNotAFailure(t *testing.T) {
	ts := newTestSession(t)
	p := &personUI{routeErr: errors.New("not answered")}
	_, err := ts.DialServer(context.Background(), askServer(), p)
	var se *sshx.StepError
	if !errors.As(err, &se) || !errors.Is(err, ErrDeclined) || se.Step != sshx.StepVPN {
		t.Fatalf("err = %#v", err)
	}
	if len(ts.health) != 0 {
		t.Fatalf("health recorded: %+v", ts.health)
	}
	if lv := ts.levels(); lv["error"] != 0 || lv["info"] < 2 {
		t.Fatalf("log levels: %v", lv)
	}
	for _, r := range ts.rows {
		if r.Act != "" {
			t.Fatalf("a fix was logged: %+v", r)
		}
	}
	srv := askServer().Value
	if f := FixFor(se, &srv, "s1"); f != (logs.Fix{}) {
		t.Fatalf("FixFor = %+v", f)
	}
	found := false
	for _, s := range p.steps {
		found = found || s == sshx.StepVPN.String()+":skip"
	}
	if !found {
		t.Fatalf("steps: %v", p.steps)
	}
}

func TestFixForOfficeHint(t *testing.T) {
	srv := askServer().Value
	f := FixFor(&sshx.StepError{Step: sshx.StepNetwork, Msg: "127.0.0.1:1 doesn't answer.", Hint: hintAway}, &srv, "s1")
	if f.Page != "" || f.Field != "" || f.Text != hintAway {
		t.Fatalf("after Office: %+v", f)
	}
	f = FixFor(&sshx.StepError{Step: sshx.StepNetwork, Msg: "127.0.0.1:1 doesn't answer.", Hint: "Check the port."}, &srv, "s1")
	if f.Page != "server" || f.Field != "port" {
		t.Fatalf("other network failure: %+v", f)
	}
	f = FixFor(&sshx.StepError{Step: sshx.StepVPN, Msg: "Stopped: x is up with a's login, and you chose to keep it.", Err: declined(nil)}, &srv, "s1")
	if f != (logs.Fix{}) {
		t.Fatalf("declined switch: %+v", f)
	}
}

// After Office, a refused port is the machine answering: the port hint stays, not "choose Away".
func TestOfficeRefusedKeepsThePortHint(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close() // nothing listens there now
	ts := newTestSession(t)
	it := askServer()
	it.Value.Port = port
	_, err = ts.DialServer(context.Background(), it, &personUI{}) // personUI chooses Office
	var se *sshx.StepError
	if !errors.As(err, &se) || se.Step != sshx.StepNetwork || !refused(se) {
		t.Fatalf("err = %v", err)
	}
	if se.Hint == hintAway {
		t.Fatalf("hint after a refusal: %q", se.Hint)
	}
	if f := FixFor(se, &it.Value, "s1"); f.Field != "port" {
		t.Fatalf("FixFor = %+v", f)
	}
	if !refused(&sshx.StepError{Msg: "Host not answering: dial tcp 10.0.0.1:22: connectex: No connection could be made because the target machine actively refused it."}) {
		t.Fatal("Windows wording isn't a refusal")
	}
}

// Stopping a VPN after its last session: not while a connect starts it, not when it is used again,
// and a connect that comes meanwhile waits for the stop.
func TestStopUnused(t *testing.T) {
	s := &Session{}
	ctx := context.Background()
	downs := 0
	down := func() error { downs++; return nil }

	unlock, err := s.lockVPN(ctx, "a", nil) // a connect is starting it
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := s.stopUnused("a", nil, down); ok || err != nil || downs != 0 {
		t.Fatalf("stopped while starting: %v %v %d", ok, err, downs)
	}
	unlock()

	if ok, _ := s.stopUnused("a", func() bool { return false }, down); ok || downs != 0 {
		t.Fatal("stopped while in use again")
	}

	started := make(chan struct{})
	waited := make(chan struct{})
	ok, err := s.stopUnused("a", func() bool { return true }, func() error {
		go func() {
			u, err := s.lockVPN(ctx, "a", func() { close(waited) })
			if err == nil {
				u()
			}
			close(started)
		}()
		<-waited // the connect waits while Down runs
		downs++
		return nil
	})
	if !ok || err != nil || downs != 1 {
		t.Fatalf("stop: %v %v %d", ok, err, downs)
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("the connect wasn't let through after the stop")
	}

	fail := errors.New("down failed")
	if ok, err := s.stopUnused("a", nil, func() error { return fail }); ok || err != fail {
		t.Fatalf("failed stop: %v %v", ok, err)
	}
}

func TestLockVPN(t *testing.T) {
	s := &Session{}
	ctx := context.Background()
	unlock, err := s.lockVPN(ctx, "a", func() { t.Error("waited for a free lock") })
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.lockVPN(ctx, "b", nil) // another profile doesn't wait
	if err != nil {
		t.Fatal(err)
	}
	other()

	cctx, cancel := context.WithTimeout(ctx, 30*time.Millisecond)
	defer cancel()
	waited := false
	if _, err := s.lockVPN(cctx, "a", func() { waited = true }); !errors.Is(err, context.DeadlineExceeded) || !waited {
		t.Fatalf("held lock: err %v, waited %v", err, waited)
	}

	got := make(chan struct{})
	go func() {
		u, err := s.lockVPN(ctx, "a", nil)
		if err == nil {
			u()
		}
		close(got)
	}()
	select {
	case <-got:
		t.Fatal("took a held lock")
	case <-time.After(30 * time.Millisecond):
	}
	unlock()
	select {
	case <-got:
	case <-time.After(2 * time.Second):
		t.Fatal("lock not handed on")
	}
}

func TestUsesCountsConnectsStillOpening(t *testing.T) {
	p := &Pool{conns: map[string]*pooled{}}
	p.conns["s1"] = &pooled{id: "s1", vpn: "vpn1", ready: make(chan struct{})}
	if !p.Uses("vpn1") {
		t.Fatal("a connect still opening through vpn1 isn't counted")
	}
	if p.Uses("vpn2") {
		t.Fatal("vpn2 counted")
	}
	done := &pooled{id: "s2", vpn: "vpn2", ready: make(chan struct{}), conn: &Conn{VPN: ""}} // chose Office
	close(done.ready)
	p.conns["s2"] = done
	if p.Uses("vpn2") {
		t.Fatal("an open connection that went straight there counted for its VPN")
	}
}
