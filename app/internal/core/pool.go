package core

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pkg/sftp"

	"srtstudio/internal/servers"
	"srtstudio/internal/sshx"
	"srtstudio/internal/vault"
)

// Pool keeps one SSH connection per server, shared by the terminal tabs, Files and transfers
// (section 5.5, Figure 5): one login, one route. A connection nobody uses stays open for a while
// (Linger), so the next tab or listing opens at once; a drop ends it for everyone at the same time.
type Pool struct {
	// Linger says how long a connection stays open once nothing uses it. 0 closes it at once; a
	// negative value keeps it until the app quits.
	Linger func(c *Conn) time.Duration
	// OnClose is told after a connection has closed (unused for too long, dropped, or CloseAll).
	OnClose func(c *Conn, why string)
	// OnOpen is told after a new connection opened (a transfer waiting for it can go on).
	OnOpen func(c *Conn)

	mu    sync.Mutex
	conns map[string]*pooled
}

type pooled struct {
	id     string
	vpn    string        // the server's VPN profile id, for one still opening (it may yet choose Office)
	ready  chan struct{} // closed once the dial has finished
	conn   *Conn
	err    error
	refs   int
	closed bool
	idle   *time.Timer
	why    string // why it was closed by the pool

	sftpMu sync.Mutex
	sftp   *sftp.Client
}

// Lease is one user's hold on a pooled connection. Release it once, when done.
type Lease struct {
	Conn   *Conn
	Reused bool // the connection was open already: no second login
	p      *Pool
	e      *pooled
	once   sync.Once
}

// Closing reasons.
const (
	ClosedIdle    = "idle"
	ClosedDropped = "dropped"
	ClosedAll     = "all"
)

// Get returns the open connection to a saved server, or opens it (once, even when several ask at
// the same time). ui hears the steps and answers the questions of the one who opens it.
func (p *Pool) Get(ctx context.Context, s *Session, it vault.Item[servers.Server], ui UI) (*Lease, error) {
	if it.ID == "" {
		return nil, errors.New("only a saved server can be shared")
	}
	for {
		p.mu.Lock()
		if p.conns == nil {
			p.conns = map[string]*pooled{}
		}
		e := p.conns[it.ID]
		if e != nil {
			select {
			case <-e.ready:
				if e.err == nil && !e.closed && !e.conn.Client.Dropped() {
					e.refs++
					if e.idle != nil {
						e.idle.Stop()
						e.idle = nil
					}
					p.mu.Unlock()
					ui.Step(sshx.StepLogin, "ok", fmt.Sprintf("using the open connection to %s: no second login", it.Value.Name))
					return &Lease{Conn: e.conn, Reused: true, p: p, e: e}, nil
				}
				if p.conns[it.ID] == e {
					delete(p.conns, it.ID)
				}
				p.mu.Unlock()
				continue
			default:
				p.mu.Unlock()
				select { // someone else is opening it: wait for them
				case <-e.ready:
					continue
				case <-ctx.Done():
					return nil, &sshx.StepError{Step: sshx.StepLogin, Msg: "Cancelled.", Err: ctx.Err()}
				}
			}
		}
		e = &pooled{id: it.ID, vpn: it.Value.VPN, ready: make(chan struct{}), refs: 1}
		p.conns[it.ID] = e
		p.mu.Unlock()

		conn, err := s.DialServer(ctx, it, ui)
		p.mu.Lock()
		e.conn, e.err = conn, err
		close(e.ready)
		if err != nil {
			if p.conns[it.ID] == e {
				delete(p.conns, it.ID)
			}
			p.mu.Unlock()
			return nil, err
		}
		p.mu.Unlock()
		go p.watch(e)
		if p.OnOpen != nil {
			go p.OnOpen(conn)
		}
		return &Lease{Conn: conn, p: p, e: e}, nil
	}
}

// Hold takes another hold on a connection that is open now. It never opens one (nor asks anything).
func (p *Pool) Hold(serverID string) (*Lease, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	e := p.conns[serverID]
	if e == nil {
		return nil, false
	}
	select {
	case <-e.ready:
	default:
		return nil, false
	}
	if e.err != nil || e.closed || e.conn.Client.Dropped() {
		return nil, false
	}
	e.refs++
	if e.idle != nil {
		e.idle.Stop()
		e.idle = nil
	}
	return &Lease{Conn: e.conn, Reused: true, p: p, e: e}, true
}

// Adopt puts a connection opened elsewhere (Add server's test, once saved) into the pool, unused:
// it stays open for the linger time. A server already in the pool keeps its connection.
func (p *Pool) Adopt(c *Conn) bool {
	p.mu.Lock()
	if p.conns == nil {
		p.conns = map[string]*pooled{}
	}
	if old := p.conns[c.Server.ID]; old != nil || c.Server.ID == "" {
		p.mu.Unlock()
		return false
	}
	e := &pooled{id: c.Server.ID, ready: make(chan struct{}), conn: c}
	close(e.ready)
	p.conns[c.Server.ID] = e
	p.idleLocked(e)
	p.mu.Unlock()
	go p.watch(e)
	return true
}

// watch waits for the connection to end, for whatever reason.
func (p *Pool) watch(e *pooled) {
	_ = e.conn.Client.Wait()
	p.mu.Lock()
	why := e.why
	if why == "" {
		why = ClosedDropped
	}
	e.closed = true
	if e.idle != nil {
		e.idle.Stop()
		e.idle = nil
	}
	if p.conns[e.id] == e {
		delete(p.conns, e.id)
	}
	p.mu.Unlock()
	e.sftpMu.Lock()
	if e.sftp != nil {
		e.sftp.Close()
		e.sftp = nil
	}
	e.sftpMu.Unlock()
	if p.OnClose != nil {
		p.OnClose(e.conn, why)
	}
}

// idleLocked starts the linger clock of a connection nobody uses. The caller holds p.mu.
func (p *Pool) idleLocked(e *pooled) {
	d := 10 * time.Minute
	if p.Linger != nil {
		d = p.Linger(e.conn)
	}
	switch {
	case d < 0:
		return
	case d == 0:
		e.why = ClosedIdle
		go e.conn.Client.Close()
		return
	}
	e.idle = time.AfterFunc(d, func() {
		p.mu.Lock()
		if e.refs > 0 || e.closed {
			p.mu.Unlock()
			return
		}
		e.why = ClosedIdle
		p.mu.Unlock()
		e.conn.Client.Close()
	})
}

// Release gives the lease back. The last one starts the linger clock.
func (l *Lease) Release() {
	l.once.Do(func() {
		p := l.p
		p.mu.Lock()
		defer p.mu.Unlock()
		l.e.refs--
		if l.e.refs == 0 && !l.e.closed {
			p.idleLocked(l.e)
		}
	})
}

// SFTP is the file channel of this connection, opened once and shared by Files and transfers.
func (l *Lease) SFTP() (*sftp.Client, error) {
	e := l.e
	e.sftpMu.Lock()
	defer e.sftpMu.Unlock()
	if e.sftp != nil {
		return e.sftp, nil
	}
	c, err := sftp.NewClient(l.Conn.Client.Client,
		sftp.MaxConcurrentRequestsPerFile(64), sftp.UseConcurrentWrites(true), sftp.UseConcurrentReads(true))
	if err != nil {
		return nil, &sshx.StepError{Step: "Files", Msg: "The server didn't open a file channel (SFTP): " + err.Error(),
			Hint: "Its SSH server may have SFTP turned off. Ask its admin for the sftp subsystem.", Err: err}
	}
	e.sftp = c
	go func() { // a broken file channel is dropped, so the next user opens a new one
		_ = c.Wait()
		e.sftpMu.Lock()
		if e.sftp == c {
			e.sftp = nil
		}
		e.sftpMu.Unlock()
	}()
	return c, nil
}

// Open says whether a server has a connection now, and how many use it.
func (p *Pool) Open(serverID string) (open bool, users int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	e := p.conns[serverID]
	if e == nil {
		return false, 0
	}
	select {
	case <-e.ready:
		return e.err == nil && !e.closed, e.refs
	default:
		return false, e.refs
	}
}

// Uses says whether any open connection routes through a VPN profile, or one still opening may.
func (p *Pool) Uses(vpnID string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, e := range p.conns {
		select {
		case <-e.ready:
			if e.err == nil && !e.closed && e.conn.VPN == vpnID {
				return true
			}
		default:
			if vpnID != "" && e.vpn == vpnID {
				return true
			}
		}
	}
	return false
}

// CloseIdle closes a server's connection now if nothing uses it (it would close after its linger
// time). It says whether one was closed.
func (p *Pool) CloseIdle(serverID string) bool {
	p.mu.Lock()
	e := p.conns[serverID]
	if e == nil || e.refs > 0 || e.closed {
		p.mu.Unlock()
		return false
	}
	select {
	case <-e.ready:
	default:
		p.mu.Unlock()
		return false // still opening: someone is waiting for it
	}
	if e.err != nil {
		p.mu.Unlock()
		return false
	}
	if e.idle != nil {
		e.idle.Stop()
	}
	e.why = ClosedIdle
	p.mu.Unlock()
	e.conn.Client.Close()
	return true
}

// CloseAll closes every connection (the app quits, or you sign out).
func (p *Pool) CloseAll() {
	p.mu.Lock()
	var all []*pooled
	for _, e := range p.conns {
		all = append(all, e)
	}
	p.mu.Unlock()
	for _, e := range all {
		select {
		case <-e.ready:
		default:
			continue // still opening: its opener cancels it
		}
		if e.err == nil {
			p.mu.Lock()
			if e.why == "" {
				e.why = ClosedAll
			}
			p.mu.Unlock()
			e.conn.Client.Close()
		}
	}
}

// Wait waits (up to d) until every connection has closed.
func (p *Pool) Wait(d time.Duration) {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		p.mu.Lock()
		n := len(p.conns)
		p.mu.Unlock()
		if n == 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// ErrNeedsYou is returned by an Unattended connect that met a question: a code, a new host key, or
// a VPN in use with another login. Only a person can answer it.
var ErrNeedsYou = errors.New("this connection needs you: it asks a question")

// Unattended is the UI of a connect nobody watches (a transfer reconnecting by itself): it hears the
// steps and never answers a question. Use it as a pointer.
type Unattended struct {
	OnStep func(step sshx.Step, status, detail string)
	asked  atomic.Bool
}

func (u *Unattended) Step(step sshx.Step, status, detail string) {
	if u.OnStep != nil {
		u.OnStep(step, status, detail)
	}
}
func (u *Unattended) Ask(string, bool) (string, error) { u.asked.Store(true); return "", ErrNeedsYou }
func (u *Unattended) TrustNewKey(string, string, string) (bool, error) {
	u.asked.Store(true)
	return false, ErrNeedsYou
}
func (u *Unattended) ConfirmSwitch(string, string, string) (bool, error) {
	u.asked.Store(true)
	return false, ErrNeedsYou
}

func (u *Unattended) ChooseRoute(string, string, string) (bool, error) {
	u.asked.Store(true)
	return false, ErrNeedsYou
}

// Asked says a question came up, so the connect needs a person.
func (u *Unattended) Asked() bool { return u.asked.Load() }

var _ UI = (*Unattended)(nil)
