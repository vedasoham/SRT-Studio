//go:build desktop

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"srtstudio/internal/core"
	"srtstudio/internal/servers"
)

// ServerView is a saved server as the window shows it: no passwords or keys.
type ServerView struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Host      string `json:"host"`
	Addr      string `json:"addr"` // host:port
	Group     string `json:"group"`
	Color     string `json:"color"`
	VPN       string `json:"vpn"`             // the VPN profile id; "" for the same network
	Route     string `json:"route"`           // "direct" or the VPN profile's name
	RouteKind string `json:"routeKind"`       // direct, vpn or ask (office or away, asked at each connect)
	IP        string `json:"ip,omitempty"`    // the name's IP, kept in the app
	VPNIP     string `json:"vpnIp,omitempty"` // the IP through the VPN, when it isn't the same
	Kind      string `json:"kind"`            // "", openvpn, anyconnect, fortinet
	VPNUser   string `json:"vpnUser,omitempty"`
	User      string `json:"user"`
	Auth      string `json:"auth"` // password, key or prompts
	KeyFile   string `json:"keyFile,omitempty"`
	Jump      string `json:"jump,omitempty"` // the jump host's id
	JumpName  string `json:"jumpName,omitempty"`
	StartDir  string `json:"startDir,omitempty"`
	Command   string `json:"command,omitempty"`
	Forwards  int    `json:"forwards"`
	Display   string `json:"display,omitempty"` // RDP or VNC when it has a remote display
	Created   int64  `json:"created"`
	LastStart int64  `json:"lastStart"` // Unix ms of the last session; 0 if never
}

// Servers lists the saved servers.
func (a *App) Servers() ([]ServerView, error) {
	s, err := a.unlocked()
	if err != nil {
		return nil, err
	}
	items, err := s.Book.Servers()
	if err != nil {
		return nil, err
	}
	vpns := map[string]servers.VPNProfile{}
	if vs, err := s.Book.VPNs(); err == nil {
		for _, v := range vs {
			vpns[v.ID] = v.Value
		}
	}
	last := map[string]int64{}
	if rows, err := s.DB.Usage("", 0, time.Now().Add(time.Hour).UnixMilli()); err == nil {
		for _, r := range rows {
			last[r.Server] = max(last[r.Server], r.Started)
		}
	}
	out := make([]ServerView, 0, len(items))
	for _, it := range items {
		v := it.Value
		sv := ServerView{ID: it.ID, Name: v.Name, Host: v.Host, Addr: v.Addr(), Group: v.Group, Color: v.Color,
			Route: "direct", User: v.User, Auth: v.Auth, Created: v.Created, LastStart: last[it.ID],
			Jump: v.Jump, StartDir: v.StartDir, Command: v.Command, Forwards: len(v.Forwards), RouteKind: v.RouteKind(), IP: v.IP, VPNIP: v.VPNIP}
		if v.Display != nil {
			sv.Display = v.Display.KindLabel()
		}
		for _, j := range items {
			if j.ID == v.Jump {
				sv.JumpName = j.Value.Name
			}
		}
		if v.Auth == servers.AuthKey {
			sv.KeyFile = v.KeyPath
			if v.KeyPEM != "" {
				sv.KeyFile = "a key kept in the vault"
			}
		}
		if p, ok := vpns[v.VPN]; ok {
			sv.VPN, sv.Route, sv.Kind, sv.VPNUser = v.VPN, p.Name, p.Kind, v.VPNUser
		}
		out = append(out, sv)
	}
	return out, nil
}

// SessionRow is one past session of a server (History, and the Servers page).
type SessionRow struct {
	Started int64  `json:"started"`
	Ended   int64  `json:"ended"` // 0 while open (or if the app stopped without saying)
	Used    int64  `json:"used"`  // seconds with activity
	Reason  string `json:"reason"`
}

// ServerHistory lists a server's sessions in the last `days` days, newest first.
func (a *App) ServerHistory(id string, days int) ([]SessionRow, error) {
	s, err := a.unlocked()
	if err != nil {
		return nil, err
	}
	if days <= 0 || days > 3660 {
		days = 90
	}
	now := time.Now()
	rows, err := s.DB.Usage(id, now.AddDate(0, 0, -days).UnixMilli(), now.Add(time.Minute).UnixMilli())
	if err != nil {
		return nil, err
	}
	out := make([]SessionRow, 0, len(rows))
	for i := len(rows) - 1; i >= 0; i-- {
		r := rows[i]
		out = append(out, SessionRow{Started: r.Started, Ended: r.Ended, Used: r.Used, Reason: r.Reason})
	}
	return out, nil
}

// VPNStates reads every VPN profile's state now (the window also gets vpn:states every few seconds).
func (a *App) VPNStates() ([]core.VPNState, error) {
	s, err := a.unlocked()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(a.ctx, 5*time.Second)
	defer cancel()
	return s.VPNStates(ctx)
}

// vpnWatch sends vpn:states while the app is unlocked: at once, then when something changes
// (read every 5 seconds).
func (a *App) vpnWatch(ctx context.Context, s *core.Session) {
	var last []byte
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		rctx, cancel := context.WithTimeout(ctx, 4*time.Second)
		st, err := s.VPNStates(rctx)
		cancel()
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			b, _ := json.Marshal(st)
			if string(b) != string(last) {
				last = b
				a.emit("vpn:states", st)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func plural(n int, one string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %ss", n, one)
}
