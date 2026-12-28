//go:build desktop

package main

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"
	"golang.org/x/crypto/ssh"

	"srtstudio/internal/core"
	"srtstudio/internal/secure"
	"srtstudio/internal/servers"
	"srtstudio/internal/sshx"
	"srtstudio/internal/telemetry"
	"srtstudio/internal/usage"
	"srtstudio/internal/vpn"
)

// terms are the terminal tabs.
type terms struct {
	ctx  context.Context
	app  *App
	mu   sync.Mutex
	tabs map[string]*tab
	asks map[string]chan answer

	vpnStarted map[string]bool // VPN profiles the app started, by id
	stops      sync.WaitGroup  // VPNs being stopped (the app waits a little for them when it quits)
}

type answer struct {
	ok    bool
	value string
}

type tab struct {
	id, name   string
	cols, rows int
	ctx        context.Context // ends when the tab closes
	cancel     context.CancelFunc

	mu          sync.Mutex
	conn        *core.Conn
	lease       *core.Lease    // the server's shared connection
	use         *usage.Session // this tab's usage record
	sh          *sshx.Shell
	closing     bool   // the tab was closed: by the person, or because the app quit
	closeReason string // usage.Closed or usage.Quit
	opened      time.Time
	vpnID       string
	vpnProf     vpn.Profile
	retryNow    chan struct{}      // Try now, while it reconnects
	telStop     context.CancelFunc // the telemetry reader, while the dock shows it
	telGen      int                // which reader telStop belongs to
	info        *telemetry.Info    // read once, for the dock's Info tab
	shPID       int                // the shell's process on the server, once found (Files follows its folder)
	routes      map[string]string  // server name → office or away, as chosen at this tab's first connect (the server and its jump host): its reconnects keep it
}

func newTerms() *terms {
	return &terms{tabs: map[string]*tab{}, asks: map[string]chan answer{}, vpnStarted: map[string]bool{}}
}

func newID() string { return hex.EncodeToString(secure.Random(8)) }

func (t *terms) emit(name string, data ...interface{}) {
	if t.ctx != nil {
		runtime.EventsEmit(t.ctx, name, data...)
	}
}

func (t *terms) get(id string) *tab {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.tabs[id]
}

// ---- questions to the person ----

func (t *terms) ask(ctx context.Context, q map[string]interface{}) (answer, error) {
	id := newID()
	ch := make(chan answer, 1)
	t.mu.Lock()
	t.asks[id] = ch
	t.mu.Unlock()
	defer func() {
		t.mu.Lock()
		delete(t.asks, id)
		t.mu.Unlock()
	}()
	q["ask"] = id
	t.emit("conn:ask", q)
	select {
	case a := <-ch:
		return a, nil
	case <-ctx.Done():
		t.emit("conn:unask", id)
		return answer{}, ctx.Err()
	}
}

func (t *terms) answer(id string, ok bool, value string) {
	t.mu.Lock()
	ch := t.asks[id]
	t.mu.Unlock()
	if ch != nil {
		select {
		case ch <- answer{ok, value}:
		default:
		}
	}
}

// ui is core.UI for one tab.
type ui struct {
	t   *terms
	id  string
	ctx context.Context
}

var errNotAnswered = errors.New("not answered")

func (u ui) Step(step sshx.Step, status, detail string) {
	u.t.emit("conn:step", map[string]interface{}{"id": u.id, "step": step.String(), "status": status, "detail": detail})
}

func (u ui) Ask(question string, echo bool) (string, error) {
	a, err := u.t.ask(u.ctx, map[string]interface{}{"id": u.id, "kind": "question", "text": question, "echo": echo})
	if err != nil {
		return "", err
	}
	if !a.ok {
		return "", errNotAnswered
	}
	return a.value, nil
}

func (u ui) TrustNewKey(host, keyType, fp string) (bool, error) {
	a, err := u.t.ask(u.ctx, map[string]interface{}{"id": u.id, "kind": "hostkey", "host": host, "keyType": keyType, "fp": fp})
	return a.ok, err
}

func (u ui) ConfirmSwitch(vpnName, current, wanted string) (bool, error) {
	a, err := u.t.ask(u.ctx, map[string]interface{}{"id": u.id, "kind": "switch", "vpn": vpnName, "current": current, "wanted": wanted})
	return a.ok, err
}

// ChooseRoute asks office (straight there) or away (through the VPN). A tab asks once for each
// server it goes to (the server, and a jump host that asks too): its reconnects keep the answers.
func (u ui) ChooseRoute(server, vpnName, last string) (bool, error) {
	u.t.mu.Lock()
	tb := u.t.tabs[u.id]
	u.t.mu.Unlock()
	if tb != nil {
		tb.mu.Lock()
		r := tb.routes[server]
		tb.mu.Unlock()
		if r != "" {
			return r == servers.RouteVPN, nil
		}
	}
	a, err := u.t.ask(u.ctx, map[string]interface{}{"id": u.id, "kind": "route", "server": server, "vpn": vpnName, "last": last})
	if err != nil {
		return false, err
	}
	if !a.ok || (a.value != servers.RouteDirect && a.value != servers.RouteVPN) {
		return false, errNotAnswered
	}
	if tb != nil {
		tb.mu.Lock()
		if tb.routes == nil {
			tb.routes = map[string]string{}
		}
		tb.routes[server] = a.value
		tb.mu.Unlock()
	}
	return a.value == servers.RouteVPN, nil
}

// ---- a tab's life ----

func (t *terms) open(s *core.Session, id, name string, cols, rows int) error {
	if b, err := hex.DecodeString(id); err != nil || len(b) != 8 {
		return errors.New("bad tab id")
	}
	if cols < 20 || rows < 5 {
		cols, rows = 80, 24
	}
	ctx, cancel := context.WithCancel(t.ctx)
	tb := &tab{id: id, name: name, cols: cols, rows: rows, ctx: ctx, cancel: cancel, retryNow: make(chan struct{}, 1)}
	t.mu.Lock()
	if _, dup := t.tabs[id]; dup {
		t.mu.Unlock()
		cancel()
		return errors.New("tab id in use")
	}
	t.tabs[id] = tb
	t.mu.Unlock()
	go t.run(ctx, s, tb)
	return nil
}

func (t *terms) end(tb *tab, reason, msg, hint string) {
	t.mu.Lock()
	delete(t.tabs, tb.id)
	t.mu.Unlock()
	tb.cancel()
	t.emit("term:end", map[string]interface{}{"id": tb.id, "reason": reason, "msg": msg, "hint": hint})
	tb.mu.Lock()
	lease := tb.lease
	tb.lease = nil
	tb.mu.Unlock()
	if lease != nil {
		lease.Release() // the connection stays a while for the next tab, Files or a transfer
	}
}

// connClosed is told by the pool when a server's connection has closed.
func (t *terms) connClosed(c *core.Conn, why string) {
	if t.app != nil {
		t.app.fwd.connClosed(c)
		t.app.mu.Lock()
		cc := t.app.core
		t.app.mu.Unlock()
		if cc != nil && why == core.ClosedIdle {
			cc.Log.Info("ssh", c.Server.Value.Name, "Connection closed: nothing used it for a while")
		}
	}
	if c.VPN != "" {
		t.started(c) // also when it closed before the pool's OnOpen ran
		t.maybeStopVPN(c.VPN, c.VPNProfile)
	}
}

// started records that a connection's VPN was started by the app (for a tab, Files, a forward, a
// display, a transfer or Add server's test), so it can be stopped after the last one closes.
func (t *terms) started(c *core.Conn) {
	if !c.VPNStarted || c.VPN == "" {
		return
	}
	t.mu.Lock()
	t.vpnStarted[c.VPN] = true
	t.mu.Unlock()
}

// openedConn is told by the pool when a connection opened. A connection that already closed was
// handled by connClosed, so it isn't recorded again.
func (t *terms) openedConn(c *core.Conn) {
	if !c.VPNStarted || c.VPN == "" || t.app == nil {
		return
	}
	t.mu.Lock()
	if t.app.pool.Uses(c.VPN) {
		t.vpnStarted[c.VPN] = true
	}
	t.mu.Unlock()
}

// vpnDriver finds the driver that stops a VPN (a test swaps it).
var vpnDriver = vpn.For

// maybeStopVPN stops a VPN the app started once no open connection uses it, when Settings ›
// Connections says so.
func (t *terms) maybeStopVPN(id string, prof vpn.Profile) {
	if t.app != nil && t.app.pool.Uses(id) {
		return
	}
	t.mu.Lock()
	started := t.vpnStarted[id]
	delete(t.vpnStarted, id)
	t.mu.Unlock()
	if !started || t.app == nil {
		return
	}
	t.app.mu.Lock()
	stop, c, sess := t.app.prefs.StopVPN, t.app.core, t.app.sess
	t.app.mu.Unlock()
	if !stop || c == nil {
		return
	}
	drv, err := vpnDriver(prof.Kind)
	if err != nil {
		return
	}
	t.stops.Add(1)
	go func() {
		defer t.stops.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		down := func() error { return drv.Down(ctx, prof) }
		stopped, err := true, error(nil)
		if sess != nil {
			// under the profile's start lock: a connect starting it meanwhile keeps it, and one that
			// comes after waits and starts it again
			stopped, err = sess.StopVPNIfUnused(id, func() bool { return !t.app.pool.Uses(id) }, down)
		} else {
			err = down()
		}
		if err != nil {
			c.Log.Warn("vpn", "", prof.Name+" couldn't be stopped after its last session: "+err.Error())
			return
		}
		if !stopped {
			return
		}
		c.Log.Info("vpn", "", prof.Name+" stopped: its last session closed")
	}()
}

// reconnectFor is how long a tab keeps trying after a drop before it gives up and names the step.
const reconnectFor = 5 * time.Minute

// reconnectDelays are the waits between tries: at once, then soon, then every 30 s.
var reconnectDelays = []time.Duration{0, 2 * time.Second, 5 * time.Second, 10 * time.Second, 20 * time.Second, 30 * time.Second}

func (t *terms) reconnects() bool {
	if t.app == nil {
		return false
	}
	t.app.mu.Lock()
	defer t.app.mu.Unlock()
	return !t.app.prefs.NoReconnect
}

// run opens the tab's session and, when the link drops, opens it again by itself (bringing the VPN
// back first): the tab keeps its scrollback, and a new shell starts below it.
func (t *terms) run(ctx context.Context, s *core.Session, tb *tab) {
	var dropped time.Time // when the link dropped; zero for the first open
	try := 0
	for {
		lease, err := t.connect(ctx, s, tb)
		if err != nil {
			var se *sshx.StepError
			errors.As(err, &se)
			// a try that failed on the way there forgets office or away: the computer may have moved
			// (asleep in the office, woken at home), so the next try asks again
			if se != nil && (se.Step == sshx.StepVPN || se.Step == sshx.StepAddress || se.Step == sshx.StepNetwork) {
				tb.mu.Lock()
				tb.routes = nil
				tb.mu.Unlock()
			}
			// a question you declined (Don't connect, a VPN switch refused) ends the tab: trying again
			// would only ask it again
			if dropped.IsZero() || ctx.Err() != nil || errors.Is(err, errNotAnswered) || errors.Is(err, core.ErrDeclined) {
				t.endWith(ctx, tb, err, "")
				return
			}
			if time.Since(dropped) >= reconnectFor {
				t.endWith(ctx, tb, err, fmt.Sprintf("Reconnecting gave up after %s. ", minutes(time.Since(dropped))))
				return
			}
			try++
			wait := reconnectDelays[min(try, len(reconnectDelays)-1)]
			ev := map[string]interface{}{"id": tb.id, "try": try, "next": time.Now().Add(wait).UnixMilli(), "msg": err.Error()}
			if se != nil {
				ev["step"], ev["msg"], ev["hint"] = string(se.Step), se.Msg, se.Hint
			}
			t.emit("term:retry", ev)
			select {
			case <-time.After(wait):
			case <-tb.retryNow:
			case <-ctx.Done():
				t.end(tb, usage.Closed, "", "")
				return
			}
			continue
		}
		if !t.session(ctx, s, tb, lease, !dropped.IsZero()) {
			return
		}
		dropped, try = time.Now(), 0
	}
}

// connect takes the server's shared connection (opening it when needed) for the tab.
func (t *terms) connect(ctx context.Context, s *core.Session, tb *tab) (*core.Lease, error) {
	it, err := s.Book.Find(tb.name)
	if err != nil {
		return nil, err
	}
	lease, err := t.app.pool.Get(ctx, s, it, ui{t, tb.id, ctx})
	if err != nil {
		return nil, err
	}
	tb.mu.Lock()
	tb.lease = lease
	if it.Value.RouteKind() == servers.RouteAsk {
		// the route this connection took, also when Files or another tab opened it: reconnects keep it
		if tb.routes == nil {
			tb.routes = map[string]string{}
		}
		tb.routes[it.Value.Name] = routeOf(lease.Conn)
	}
	tb.mu.Unlock()
	return lease, nil
}

// routeOf is office (direct) or away (VPN), as a connection went.
func routeOf(c *core.Conn) string {
	if c.VPN != "" {
		return servers.RouteVPN
	}
	return servers.RouteDirect
}

// endWith ends a tab whose connect failed. lead goes before the message (a reconnect giving up).
func (t *terms) endWith(ctx context.Context, tb *tab, err error, lead string) {
	reason := usage.Failed
	if lead != "" {
		reason = usage.Dropped
	}
	var se *sshx.StepError
	switch {
	case ctx.Err() != nil:
		t.end(tb, usage.Closed, "", "")
	case errors.As(err, &se):
		t.end(tb, reason, lead+se.Msg, se.Hint)
	default:
		t.end(tb, reason, lead+err.Error(), "")
	}
}

// session runs one shell on the lease. It returns true when the link dropped and the tab should
// reconnect; otherwise the tab has ended.
func (t *terms) session(ctx context.Context, s *core.Session, tb *tab, lease *core.Lease, again bool) bool {
	conn := lease.Conn
	use, err := usage.Start(s.DB, conn.Server.ID, nil)
	if err != nil {
		t.end(tb, usage.Failed, "The session couldn't be recorded: "+err.Error(), "")
		return false
	}
	tb.mu.Lock()
	tb.use = use
	tb.mu.Unlock()
	srv := conn.Server.Value
	// LC_RC_TAB marks this tab's shell, so Files can find its folder (servers pass LC_* on by default)
	env := map[string]string{"COLORTERM": "truecolor", tabEnv: tb.id}
	for _, k := range []string{"LANG", "LC_ALL", "LC_CTYPE"} {
		if v := os.Getenv(k); v != "" {
			env[k] = v
		}
	}
	tb.mu.Lock()
	cols, rows := tb.cols, tb.rows
	tb.mu.Unlock()
	sh, err := conn.Client.Shell("xterm-256color", cols, rows, env)
	if err != nil {
		if again && conn.Client.Dropped() {
			use.End(usage.Dropped)
			t.letGo(tb)
			return t.reconnects()
		}
		use.End(usage.Failed)
		var se *sshx.StepError
		if errors.As(err, &se) {
			t.end(tb, usage.Failed, se.Msg, se.Hint)
		} else {
			t.end(tb, usage.Failed, err.Error(), "")
		}
		return false
	}
	if line := startLine(&srv); line != "" {
		_, _ = io.WriteString(sh.Stdin, line) // the shell runs it once it is ready, as if typed
	}
	tb.mu.Lock()
	tb.conn, tb.sh, tb.opened = conn, sh, time.Now()
	tb.shPID = 0
	tb.vpnID, tb.vpnProf = conn.VPN, conn.VPNProfile
	closing := tb.closing
	tb.mu.Unlock()
	if closing {
		sh.Close()
		use.End(usage.Closed)
		t.end(tb, usage.Closed, "", "")
		return false
	}
	if again {
		s.Log.OK("ssh", srv.Name, "Reconnected by itself after the drop: a new shell in the same tab")
	}
	t.emit("term:ready", map[string]interface{}{"id": tb.id, "name": srv.Name, "addr": srv.Addr(), "user": srv.User,
		"serverId": conn.Server.ID, "route": conn.VPNProfile.Name, "kind": conn.VPNProfile.Kind, "vpnUser": srv.VPNUser,
		"hostKeyType": conn.Client.HostKeyType, "hostKeyFp": conn.Client.HostKeyFP, "since": tb.opened.UnixMilli(), "again": again,
		"jump": conn.Jump})
	if !again {
		go t.app.autoForwards(s, conn.Server.ID)
	}

	t.pump(tb, sh.Stdout, use)
	werr := sh.Wait()

	tb.mu.Lock()
	closing = tb.closing
	closeReason := tb.closeReason
	tb.sh = nil
	tb.mu.Unlock()
	reason := usage.Closed
	var exit *ssh.ExitError
	switch {
	case closing:
		if closeReason != "" {
			reason = closeReason
		}
	case conn.Client.Dropped():
		reason = usage.Dropped
	case werr == nil, errors.As(werr, &exit):
	default:
		if conn.Client.Alive(3 * time.Second) {
			break // the shell ended, the link is fine
		}
		reason = usage.Dropped
	}
	used := use.Used()
	use.End(reason)
	took := time.Since(tb.opened)
	if reason == usage.Dropped {
		if t.reconnects() && ctx.Err() == nil {
			s.Log.Warn("ssh", srv.Name, fmt.Sprintf("The link dropped after %s; reconnecting by itself", minutes(took)))
			t.letGo(tb)
			t.emit("term:dropped", map[string]interface{}{"id": tb.id, "msg": fmt.Sprintf("The link to %s dropped.", srv.Name)})
			return true
		}
		s.Log.Warn("ssh", srv.Name, "The link dropped after "+minutes(took))
		t.end(tb, reason, fmt.Sprintf("The link to %s dropped: the server stopped answering.", srv.Name),
			"Check the VPN and the network, then open it again.")
		return false
	}
	what := "Session closed"
	if reason == usage.Quit {
		what = "Session ended because the app quit"
	}
	s.Log.Info("ssh", srv.Name, fmt.Sprintf("%s: open %s, in use %s", what, minutes(took), minutes(used)))
	t.end(tb, reason, "", "")
	return false
}

// letGo gives back the tab's dropped connection before it reconnects.
func (t *terms) letGo(tb *tab) {
	tb.mu.Lock()
	lease := tb.lease
	tb.lease, tb.conn = nil, nil
	tb.mu.Unlock()
	if lease != nil {
		lease.Release()
	}
}

// retry makes a reconnecting tab try at once (its Try now button).
func (t *terms) retry(id string) {
	if tb := t.get(id); tb != nil {
		select {
		case tb.retryNow <- struct{}{}:
		default:
		}
	}
}

// pump sends the server's output to the window in batches (every 8 ms at most), base64-encoded so
// that no byte is lost on the way.
func (t *terms) pump(tb *tab, r io.Reader, u *usage.Session) {
	chunks := make(chan []byte, 64)
	go func() {
		defer close(chunks)
		buf := make([]byte, 32*1024)
		for {
			n, err := r.Read(buf)
			if n > 0 {
				chunks <- append([]byte(nil), buf[:n]...)
			}
			if err != nil {
				return
			}
		}
	}()
	var pend []byte
	flush := func() {
		if len(pend) > 0 {
			u.Activity()
			t.emit("term:out", tb.id, base64.StdEncoding.EncodeToString(pend))
			pend = pend[:0]
		}
	}
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	armed := false
	for {
		select {
		case b, ok := <-chunks:
			if !ok {
				flush()
				return
			}
			pend = append(pend, b...)
			if len(pend) >= 256*1024 {
				flush()
			} else if !armed {
				timer.Reset(8 * time.Millisecond)
				armed = true
			}
		case <-timer.C:
			armed = false
			flush()
		}
	}
}

func (t *terms) write(id, data string) error {
	tb := t.get(id)
	if tb == nil {
		return nil
	}
	tb.mu.Lock()
	sh, use := tb.sh, tb.use
	tb.mu.Unlock()
	if sh == nil {
		return nil
	}
	use.Activity()
	_, err := sh.Stdin.Write([]byte(data))
	return err
}

func (t *terms) resize(id string, cols, rows int) {
	tb := t.get(id)
	if tb == nil || cols < 2 || rows < 2 {
		return
	}
	tb.mu.Lock()
	tb.cols, tb.rows = cols, rows
	sh := tb.sh
	tb.mu.Unlock()
	if sh != nil {
		sh.Resize(cols, rows)
	}
}

func (t *terms) closeTab(id string) {
	tb := t.get(id)
	if tb == nil {
		return
	}
	tb.mu.Lock()
	tb.closing, tb.closeReason = true, usage.Closed
	sh := tb.sh
	tb.mu.Unlock()
	tb.cancel() // stops a tab that is still opening
	if sh != nil {
		sh.Close()
	}
}

func (t *terms) closeAll(reason string) {
	t.mu.Lock()
	all := make([]*tab, 0, len(t.tabs))
	for _, tb := range t.tabs {
		all = append(all, tb)
	}
	t.mu.Unlock()
	for _, tb := range all {
		tb.mu.Lock()
		tb.closing, tb.closeReason = true, reason
		sh := tb.sh
		tb.mu.Unlock()
		tb.cancel()
		if sh != nil {
			sh.Close()
		}
	}
}

func minutes(d time.Duration) string {
	m := int(d.Minutes())
	switch {
	case m == 0:
		return "under a minute"
	case m == 1:
		return "1 minute"
	case m < 60:
		return fmt.Sprintf("%d minutes", m)
	}
	return fmt.Sprintf("%dh %02dm", m/60, m%60)
}

// ---- the dock's Telemetry and Info tabs ----

// telemetry starts or stops a tab's readings (every 2 seconds, over its own connection).
func (t *terms) telemetry(id string, on bool) {
	tb := t.get(id)
	if tb == nil {
		return
	}
	tb.mu.Lock()
	defer tb.mu.Unlock()
	if !on || tb.conn == nil {
		if tb.telStop != nil {
			tb.telStop()
			tb.telStop = nil
		}
		return
	}
	if tb.telStop != nil {
		return // already reading
	}
	ctx, cancel := context.WithCancel(tb.ctx)
	tb.telGen++
	gen := tb.telGen
	tb.telStop = cancel
	cl := tb.conn.Client.Client
	go func() {
		err := telemetry.Watch(ctx, cl, 2*time.Second, func(s telemetry.Sample) { t.emit("tel:sample", id, s) })
		if err != nil && ctx.Err() == nil {
			t.emit("tel:error", id, err.Error())
		}
		cancel()
		tb.mu.Lock()
		if tb.telGen == gen {
			tb.telStop = nil
		}
		tb.mu.Unlock()
	}()
}

// stopTelemetry stops every tab's readings (the app locked).
func (t *terms) stopTelemetry() {
	t.mu.Lock()
	all := make([]*tab, 0, len(t.tabs))
	for _, tb := range t.tabs {
		all = append(all, tb)
	}
	t.mu.Unlock()
	for _, tb := range all {
		tb.mu.Lock()
		if tb.telStop != nil {
			tb.telStop()
			tb.telStop = nil
		}
		tb.mu.Unlock()
	}
}

// info reads the server's system facts once per tab.
func (t *terms) info(id string) (*telemetry.Info, error) {
	tb := t.get(id)
	if tb == nil {
		return nil, errors.New("This session isn't open.")
	}
	tb.mu.Lock()
	in, conn := tb.info, tb.conn
	tb.mu.Unlock()
	if in != nil {
		return in, nil
	}
	if conn == nil {
		return nil, errors.New("This session isn't open yet.")
	}
	ctx, cancel := context.WithTimeout(t.ctx, 10*time.Second)
	defer cancel()
	got, err := telemetry.ReadInfo(ctx, conn.Client.Client)
	if err != nil {
		return nil, err
	}
	tb.mu.Lock()
	tb.info = &got
	tb.mu.Unlock()
	return &got, nil
}

// waitClosed waits (up to d) until every tab has ended.
func (t *terms) waitClosed(d time.Duration) {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		t.mu.Lock()
		n := len(t.tabs)
		t.mu.Unlock()
		if n == 0 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// waitStops waits (up to d) for VPNs being stopped.
func (t *terms) waitStops(d time.Duration) {
	done := make(chan struct{})
	go func() { t.stops.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(d):
	}
}
