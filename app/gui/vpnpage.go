//go:build desktop

package main

import (
	"context"
	"errors"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"srtstudio/internal/core"
	"srtstudio/internal/servers"
	"srtstudio/internal/vault"
	"srtstudio/internal/vpn"
)

// The VPN & logs page's cards (section 5.9): each VPN profile, its state, and the servers that use
// it, each with its own VPN login and last result.

// VPNUser is a server that goes through a VPN.
type VPNUser struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Color   string `json:"color"`
	VPNUser string `json:"vpnUser"`
	Mark    Mark   `json:"mark"`
	InUse   bool   `json:"inUse"` // the VPN is up with this server's login
	Open    bool   `json:"open"`  // the server has a connection now
}

// VPNCard is one profile.
type VPNCard struct {
	ID    string         `json:"id"`
	Name  string         `json:"name"`
	Kind  string         `json:"kind"`
	File  string         `json:"file"`
	State core.VPNState  `json:"state"`
	Users []VPNUser      `json:"users"`
	Tools map[string]any `json:"tools,omitempty"`
}

// VPNPage reads every profile with its state and its servers.
func (a *App) VPNPage() ([]VPNCard, error) {
	s, err := a.unlocked()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
	defer cancel()
	states, _ := s.VPNStates(ctx)
	byID := map[string]core.VPNState{}
	for _, st := range states {
		byID[st.ID] = st
	}
	vs, err := s.Book.VPNs()
	if err != nil {
		return nil, err
	}
	out := make([]VPNCard, 0, len(vs))
	for _, it := range vs {
		c := VPNCard{ID: it.ID, Name: it.Value.Name, Kind: it.Value.Kind, File: fileName(it.Value.File), State: byID[it.ID], Users: []VPNUser{}}
		used, _ := s.Book.UsedBy(it.ID)
		for _, u := range used {
			open, _ := a.pool.Open(u.ID)
			vu := VPNUser{ID: u.ID, Name: u.Value.Name, Color: u.Value.Color, VPNUser: u.Value.VPNUser, Mark: a.health(s, u.ID).VPN, Open: open}
			vu.InUse = c.State.Up && (c.State.User == "" && len(used) == 1 || c.State.User != "" && c.State.User == u.Value.VPNUser)
			c.Users = append(c.Users, vu)
		}
		sort.Slice(c.Users, func(i, j int) bool { return strings.ToLower(c.Users[i].Name) < strings.ToLower(c.Users[j].Name) })
		out = append(out, c)
	}
	return out, nil
}

// ConnectVPN brings a VPN up with one server's own login. Questions (a code) go to the owner testID.
func (a *App) ConnectVPN(testID, serverID string) TestResult {
	s, err := a.unlocked()
	if err != nil {
		return TestResult{Msg: err.Error()}
	}
	it, err := vault.Get[servers.Server](s.Vault, servers.KindServer, serverID)
	if err != nil {
		return TestResult{Msg: "That server isn't saved any more."}
	}
	ctx, cancel := context.WithTimeout(a.ctx, 3*time.Minute)
	defer cancel()
	a.tests.mu.Lock()
	if a.tests.runs == nil {
		a.tests.runs = map[string]*testRun{}
	}
	a.tests.runs[testID] = &testRun{cancel: cancel}
	a.tests.mu.Unlock()
	defer func() {
		a.tests.mu.Lock()
		delete(a.tests.runs, testID)
		a.tests.mu.Unlock()
	}()
	if err := s.StartVPN(ctx, it, ui{a.terms, testID, ctx}); err != nil {
		r := stepResult(err)
		if ctx.Err() != nil {
			r.Msg, r.Hint = "Cancelled.", ""
		}
		return r
	}
	a.emit("vpn:changed")
	return TestResult{OK: true}
}

// DisconnectVPN stops a VPN. Servers whose connections go through it drop (they reconnect when
// they can, if Settings › Connections says so).
func (a *App) DisconnectVPN(id string) error {
	s, err := a.unlocked()
	if err != nil {
		return err
	}
	it, err := vault.Get[servers.VPNProfile](s.Vault, servers.KindVPN, id)
	if err != nil {
		return err
	}
	p := it.Value
	drv, err := vpn.For(p.Kind)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(a.ctx, 15*time.Second)
	defer cancel()
	if err := drv.Down(ctx, p.Run()); err != nil {
		var ve *vpn.Error
		if errors.As(err, &ve) {
			return errors.New(ve.Msg)
		}
		return err
	}
	s.Log.Info("vpn", "", p.Name+" stopped: you disconnected it")
	a.emit("vpn:changed")
	return nil
}

// RemoveVPNProfile deletes a profile no server uses (its NetworkManager connection stays).
func (a *App) RemoveVPNProfile(id string) error {
	s, err := a.unlocked()
	if err != nil {
		return err
	}
	it, err := vault.Get[servers.VPNProfile](s.Vault, servers.KindVPN, id)
	if err != nil {
		return err
	}
	if used, _ := s.Book.UsedBy(id); len(used) > 0 {
		return errors.New(used[0].Value.Name + " goes through this VPN. Change its route first.")
	}
	if err := s.Book.RemoveVPN(id); err != nil {
		return err
	}
	s.Log.Info("vpn", "", "Removed the VPN profile "+it.Value.Name+" (its NetworkManager connection stays)")
	return nil
}

// fileName is the last part of a VPN profile's file; "" when it has none (a profile linked to one
// NetworkManager has already).
func fileName(p string) string {
	if p == "" {
		return ""
	}
	return filepath.Base(p)
}
