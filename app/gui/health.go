//go:build desktop

package main

import (
	"context"
	"errors"
	"net"
	"sync"
	"time"

	"srtstudio/internal/core"
	"srtstudio/internal/files"
	"srtstudio/internal/servers"
	"srtstudio/internal/sshx"
	"srtstudio/internal/vault"
	"srtstudio/internal/xfer"
)

// Every connection says what it learnt about a server's logins (requirement S7): the Keys &
// passwords page shows each login's last test. Records live in the vault, one per server.

const (
	kindHealth  = "health"  // the last result of a server's VPN and SSH logins
	kindHostKey = "hostkey" // a server that showed a changed host key, until you trust it
)

// Mark is one login's last test: r is ok, fail, blocked (an earlier step failed) or "" (not tested).
type Mark struct {
	R   string `json:"r"`
	Why string `json:"why,omitempty"`
	At  int64  `json:"at,omitempty"` // Unix ms
}

// Health is a server's two logins.
type Health struct {
	VPN Mark `json:"vpn"`
	SSH Mark `json:"ssh"`
}

// HostKeyChange is a changed host key waiting for you to compare it.
type HostKeyChange struct {
	Server  string `json:"server"`
	Host    string `json:"host"`
	Port    int    `json:"port"`
	OldType string `json:"oldType"`
	OldFP   string `json:"oldFp"`
	NewType string `json:"newType"`
	NewFP   string `json:"newFp"`
	NewKey  string `json:"newKey"`
	At      int64  `json:"at"`
}

var healthMu sync.Mutex // one change of a health record at a time

func healthID(serverID string) string  { return "h-" + serverID }
func hostKeyID(serverID string) string { return "k-" + serverID }

// wireSession gives a session the app's settings and records.
func (a *App) wireSession(s *core.Session) {
	s.Rules = a.connRules
	s.Health = func(id string, r core.ConnResult) { go a.recordHealth(s, id, r) }
	s.HostKeyChanged = func(id string, port int, ck *sshx.ChangedKey) { go a.recordHostKey(s, id, port, ck) }
	// a jump host is opened like any server: its shared connection, kept while the other one uses it
	s.Via = func(ctx context.Context, jump vault.Item[servers.Server], ui core.UI) (*sshx.Client, func(), error) {
		l, err := a.pool.Get(ctx, s, jump, ui)
		if err != nil {
			return nil, nil, err
		}
		return l.Conn.Client, l.Release, nil
	}
}

func (a *App) connRules() core.ConnRules {
	a.mu.Lock()
	p := a.prefs
	a.mu.Unlock()
	keep := time.Duration(p.KeepAlive) * time.Second
	if p.KeepAlive < 0 {
		keep = -1
	}
	return core.ConnRules{KeepAlive: keep, GiveUp: time.Duration(p.GiveUp) * time.Second}
}

func (a *App) recordHealth(s *core.Session, id string, r core.ConnResult) {
	healthMu.Lock()
	defer healthMu.Unlock()
	if !s.Vault.Open() {
		return
	}
	h := a.health(s, id)
	at := r.At.UnixMilli()
	mark := func(m *Mark, v string) {
		switch v {
		case "":
			return
		case "ok":
			*m = Mark{R: "ok", At: at}
		default:
			*m = Mark{R: v, Why: r.Why, At: at}
		}
	}
	mark(&h.VPN, r.VPN)
	mark(&h.SSH, r.SSH)
	if r.SSH == "blocked" && r.VPN == "fail" {
		h.SSH.Why = "the VPN login failed"
	}
	if _, err := s.Vault.Put(kindHealth, healthID(id), h); err == nil {
		a.emit("health:changed", id)
	}
}

func (a *App) health(s *core.Session, id string) Health {
	it, err := vault.Get[Health](s.Vault, kindHealth, healthID(id))
	if err != nil {
		return Health{}
	}
	return it.Value
}

func (a *App) recordHostKey(s *core.Session, id string, port int, ck *sshx.ChangedKey) {
	if !s.Vault.Open() {
		return
	}
	c := HostKeyChange{Server: id, Host: hostOnly(ck.Host), Port: port, OldType: ck.OldType, OldFP: ck.OldFP,
		NewType: ck.NewType, NewFP: ck.NewFP, NewKey: ck.NewKey, At: time.Now().UnixMilli()}
	if _, err := s.Vault.Put(kindHostKey, hostKeyID(id), c); err == nil {
		a.emit("health:changed", id)
	}
}

// hostOnly takes the host from "host:port" or "[host]:port".
func hostOnly(hp string) string {
	if h, _, err := net.SplitHostPort(hp); err == nil {
		return h
	}
	return hp
}

// forgetServer removes a removed server's records (its health and a pending host key change).
func (a *App) forgetServer(s *core.Session, id string) {
	for _, rid := range []string{healthID(id), hostKeyID(id)} {
		if _, err := s.Vault.DB().Entry(rid); err == nil {
			_ = s.Vault.Delete(rid)
		}
	}
}

// ---- transfers going on after a drop ----

// xferReconnect gives a transfer whose link dropped a new way to its server: the open connection
// if a tab or Files has one, or (when Settings › Connections allows it) a new one opened without
// asking anything. A login that asks a question waits for you.
func (a *App) xferReconnect(ctx context.Context, serverID string) (*xfer.Remote, error) {
	s, err := a.unlocked()
	if err != nil {
		return nil, errors.New("Waiting for you to unlock the app.")
	}
	if l, ok := a.pool.Hold(serverID); ok {
		return remoteFor(l)
	}
	a.mu.Lock()
	no := a.prefs.NoReconnect
	a.mu.Unlock()
	if no {
		return nil, errors.New("Reconnecting by itself is off: open the server in a tab or in Files.")
	}
	it, err := vault.Get[servers.Server](s.Vault, servers.KindServer, serverID)
	if err != nil {
		return nil, errors.New("The server isn't saved any more.")
	}
	l, err := a.pool.Get(ctx, s, it, &core.Unattended{})
	if err != nil {
		var se *sshx.StepError
		if errors.As(err, &se) {
			return nil, errors.New(string(se.Step) + ": " + se.Msg)
		}
		return nil, err
	}
	return remoteFor(l)
}

func remoteFor(l *core.Lease) (*xfer.Remote, error) {
	sc, err := l.SFTP()
	if err != nil {
		l.Release()
		return nil, err
	}
	return remoteOf(l, files.Remote{C: sc}), nil
}
