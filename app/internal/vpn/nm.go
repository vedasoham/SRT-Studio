package vpn

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
)

const (
	nmDest         = "org.freedesktop.NetworkManager"
	nmPath         = "/org/freedesktop/NetworkManager"
	nmIface        = "org.freedesktop.NetworkManager"
	nmSettingsPath = "/org/freedesktop/NetworkManager/Settings"
	nmSettings     = "org.freedesktop.NetworkManager.Settings"
	nmConn         = "org.freedesktop.NetworkManager.Settings.Connection"
	nmActive       = "org.freedesktop.NetworkManager.Connection.Active"
	nmVPNConn      = "org.freedesktop.NetworkManager.VPN.Connection"
	nmAgentMgrPath = "/org/freedesktop/NetworkManager/AgentManager"
	nmAgentMgr     = "org.freedesktop.NetworkManager.AgentManager"
	nmAgentPath    = "/org/freedesktop/NetworkManager/SecretAgent"
	nmAgentIface   = "org.freedesktop.NetworkManager.SecretAgent"

	openvpnService = "org.freedesktop.NetworkManager.openvpn"

	update2ToDisk   = 0x1
	update2InMemory = 0x2

	activeActivated   = 2
	activeDeactivated = 4
	vpnActivated      = 5
	vpnFailed         = 6
	vpnDisconnected   = 7

	upTimeout = 90 * time.Second
)

// NM drives VPN profiles in NetworkManager (OpenVPN now; Cisco AnyConnect through its plugin later).
type NM struct{}

type settingsMap = map[string]map[string]dbus.Variant

func connect() (*dbus.Conn, error) {
	c, err := dbus.ConnectSystemBus()
	if err != nil {
		return nil, &Error{Msg: "NetworkManager can't be reached: " + err.Error(),
			Hint: "Is NetworkManager running? (systemctl status NetworkManager)", Err: err}
	}
	return c, nil
}

func dbusErr(what string, err error) error {
	var de dbus.Error
	if errors.As(err, &de) {
		switch {
		case strings.HasSuffix(de.Name, ".PermissionDenied") || strings.Contains(de.Name, "NotAuthorized"):
			return &Error{Msg: "NetworkManager refused: " + what + " needs permission.",
				Hint: "Import the profile again with the app (srt vpn import), so it is yours.", Err: err}
		case strings.HasSuffix(de.Name, ".InvalidConnection") || strings.HasSuffix(de.Name, ".UnknownConnection"):
			return &Error{Msg: "The VPN profile isn't in NetworkManager any more.",
				Hint: "Import the .ovpn file again (srt vpn import).", Err: err}
		}
	}
	return &Error{Msg: fmt.Sprintf("NetworkManager: %s failed: %v", what, err), Err: err}
}

func findConn(c *dbus.Conn, uuid string) (dbus.ObjectPath, error) {
	if uuid == "" {
		return "", &Error{Msg: "This VPN profile isn't linked to a NetworkManager profile.", Hint: "Import it again."}
	}
	var p dbus.ObjectPath
	err := c.Object(nmDest, nmSettingsPath).Call(nmSettings+".GetConnectionByUuid", 0, uuid).Store(&p)
	if err != nil {
		return "", dbusErr("finding the VPN profile", err)
	}
	return p, nil
}

func getSettings(c *dbus.Conn, p dbus.ObjectPath) (settingsMap, error) {
	var s settingsMap
	if err := c.Object(nmDest, p).Call(nmConn+".GetSettings", 0).Store(&s); err != nil {
		return nil, dbusErr("reading the VPN profile", err)
	}
	return s, nil
}

func vpnData(s settingsMap) (service string, data map[string]string) {
	v := s["vpn"]
	if v == nil {
		return "", nil
	}
	if st, ok := v["service-type"].Value().(string); ok {
		service = st
	}
	data = map[string]string{}
	if d, ok := v["data"].Value().(map[string]string); ok {
		for k, x := range d {
			data[k] = x
		}
	}
	return service, data
}

// withLogin returns a copy of the settings that carries this login's user and makes NetworkManager
// ask an agent for the password every time (password-flags 2: never saved by NetworkManager).
func withLogin(s settingsMap, user string) settingsMap {
	out := settingsMap{}
	for k, v := range s {
		m := map[string]dbus.Variant{}
		for kk, vv := range v {
			m[kk] = vv
		}
		out[k] = m
	}
	_, data := vpnData(s)
	if user != "" {
		data["username"] = user
	}
	data["password-flags"] = "2"
	if out["vpn"] == nil {
		out["vpn"] = map[string]dbus.Variant{}
	}
	out["vpn"]["data"] = dbus.MakeVariant(data)
	// the deprecated forms come back from GetSettings next to the new ones; send only the new ones
	for _, ip := range []string{"ipv4", "ipv6"} {
		if m := out[ip]; m != nil {
			if _, ok := m["address-data"]; ok {
				delete(m, "addresses")
			}
			if _, ok := m["route-data"]; ok {
				delete(m, "routes")
			}
		}
	}
	return out
}

type activeConn struct {
	path  dbus.ObjectPath
	state uint32
	vpn   uint32
}

func findActive(c *dbus.Conn, uuid string) (*activeConn, error) {
	v, err := c.Object(nmDest, nmPath).GetProperty(nmIface + ".ActiveConnections")
	if err != nil {
		return nil, dbusErr("listing active connections", err)
	}
	paths, _ := v.Value().([]dbus.ObjectPath)
	for _, p := range paths {
		o := c.Object(nmDest, p)
		u, err := o.GetProperty(nmActive + ".Uuid")
		if err != nil || u.Value() != uuid {
			continue
		}
		a := &activeConn{path: p}
		if st, err := o.GetProperty(nmActive + ".State"); err == nil {
			a.state, _ = st.Value().(uint32)
		}
		if vs, err := o.GetProperty(nmVPNConn + ".VpnState"); err == nil {
			a.vpn, _ = vs.Value().(uint32)
		}
		return a, nil
	}
	return nil, nil
}

// Status says whether the profile is up, and with which user.
func (n *NM) Status(ctx context.Context, p Profile) (State, error) {
	c, err := connect()
	if err != nil {
		return State{}, err
	}
	defer c.Close()
	path, err := findConn(c, p.NMUUID)
	if err != nil {
		return State{}, err
	}
	a, err := findActive(c, p.NMUUID)
	if err != nil || a == nil {
		return State{}, err
	}
	st := State{Up: a.vpn == vpnActivated || (a.vpn == 0 && a.state == activeActivated),
		Activating: a.state == 1 || (a.vpn > 0 && a.vpn < vpnActivated)}
	if s, err := getSettings(c, path); err == nil {
		_, data := vpnData(s)
		st.User = data["username"]
	}
	return st, nil
}

// agent answers NetworkManager's request for this one profile's password.
type agent struct {
	mu       sync.Mutex
	uuid     string
	password string
	asked    bool
}

func (a *agent) GetSecrets(conn settingsMap, path dbus.ObjectPath, setting string, hints []string, flags uint32) (settingsMap, *dbus.Error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	uuid, _ := conn["connection"]["uuid"].Value().(string)
	if uuid != a.uuid || setting != "vpn" {
		return nil, dbus.NewError(nmAgentIface+".NoSecrets", []any{"not ours"})
	}
	a.asked = true
	return settingsMap{"vpn": {"secrets": dbus.MakeVariant(map[string]string{"password": a.password})}}, nil
}

func (a *agent) CancelGetSecrets(path dbus.ObjectPath, setting string) *dbus.Error { return nil }
func (a *agent) SaveSecrets(conn settingsMap, path dbus.ObjectPath) *dbus.Error    { return nil }
func (a *agent) DeleteSecrets(conn settingsMap, path dbus.ObjectPath) *dbus.Error  { return nil }

func (a *agent) wipe() {
	a.mu.Lock()
	a.password = ""
	a.mu.Unlock()
}

var vpnReasons = map[uint32]string{
	2: "it was stopped", 3: "the network device went away", 4: "the VPN service stopped",
	5: "the VPN sent unusable addresses", 6: "the VPN didn't answer in time", 7: "the VPN service didn't start in time",
	8: "the VPN service didn't start", 9: "no password was given", 10: "the VPN refused the login",
	11: "the profile was removed",
}

// Up starts the profile with this login. NetworkManager owns the tunnel afterwards: it stays up
// when the app or srt ends, until it is stopped.
func (n *NM) Up(ctx context.Context, p Profile, l Login, ask Asker) error {
	c, err := connect()
	if err != nil {
		return err
	}
	defer c.Close()
	path, err := findConn(c, p.NMUUID)
	if err != nil {
		return err
	}
	s, err := getSettings(c, path)
	if err != nil {
		return err
	}
	if svc, _ := vpnData(s); svc != openvpnService {
		return &Error{Msg: fmt.Sprintf("%q isn't an OpenVPN profile in NetworkManager.", p.Name), Hint: "Import the .ovpn file again."}
	}
	// this server's VPN user, for this start only (in memory; the file on disk is left alone)
	err = c.Object(nmDest, path).Call(nmConn+".Update2", 0, withLogin(s, l.User), uint32(update2InMemory),
		map[string]dbus.Variant{}).Err
	if err != nil {
		return dbusErr("setting this server's VPN user", err)
	}

	ag := &agent{uuid: p.NMUUID, password: l.Password}
	defer ag.wipe()
	if err := c.Export(ag, nmAgentPath, nmAgentIface); err != nil {
		return dbusErr("offering the VPN password", err)
	}
	id := fmt.Sprintf("org.srtstudio.agent.p%d", os.Getpid())
	if err := c.Object(nmDest, nmAgentMgrPath).Call(nmAgentMgr+".RegisterWithCapabilities", 0, id, uint32(1)).Err; err != nil {
		return dbusErr("offering the VPN password", err)
	}
	defer c.Object(nmDest, nmAgentMgrPath).Call(nmAgentMgr+".Unregister", 0)

	sig := make(chan *dbus.Signal, 16)
	c.Signal(sig)
	started := time.Now()
	var active dbus.ObjectPath
	if err := c.Object(nmDest, nmPath).Call(nmIface+".ActivateConnection", 0, path, dbus.ObjectPath("/"), dbus.ObjectPath("/")).Store(&active); err != nil {
		return dbusErr("starting the VPN", err)
	}
	_ = c.AddMatchSignal(dbus.WithMatchObjectPath(active), dbus.WithMatchInterface(nmVPNConn), dbus.WithMatchMember("VpnStateChanged"))

	fail := func(reason uint32) error {
		why := vpnReasons[reason]
		if why == "" {
			why = "it stopped while starting"
		}
		e := &Error{Msg: fmt.Sprintf("VPN failed: %s.", why), Raw: recentLog("nm-openvpn", started)}
		switch reason {
		case 9, 10:
			e.Hint = "Check this server's VPN user and password."
		case 6, 7:
			e.Hint = "Check the internet connection, and that the VPN server is up."
		default:
			e.Hint = "See the VPN's log lines below."
		}
		return e
	}
	deadline := time.After(upTimeout)
	tick := time.NewTicker(300 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			c.Object(nmDest, nmPath).Call(nmIface+".DeactivateConnection", 0, active)
			return &Error{Msg: "Cancelled.", Err: ctx.Err()}
		case <-deadline:
			c.Object(nmDest, nmPath).Call(nmIface+".DeactivateConnection", 0, active)
			return &Error{Msg: fmt.Sprintf("VPN failed: no answer within %s.", upTimeout), Hint: "Check the internet connection and the VPN server.",
				Raw: recentLog("nm-openvpn", started)}
		case s := <-sig:
			if s.Path == active && s.Name == nmVPNConn+".VpnStateChanged" && len(s.Body) == 2 {
				st, _ := s.Body[0].(uint32)
				reason, _ := s.Body[1].(uint32)
				switch st {
				case vpnActivated:
					return nil
				case vpnFailed, vpnDisconnected:
					return fail(reason)
				}
			}
		case <-tick.C:
			a, err := findActive(c, p.NMUUID)
			if err != nil {
				return err
			}
			if a == nil || a.state == activeDeactivated {
				return fail(0)
			}
			if a.vpn == vpnActivated {
				return nil
			}
		}
	}
}

// Down stops the profile if it is up.
func (n *NM) Down(ctx context.Context, p Profile) error {
	c, err := connect()
	if err != nil {
		return err
	}
	defer c.Close()
	a, err := findActive(c, p.NMUUID)
	if err != nil || a == nil {
		return err
	}
	if err := c.Object(nmDest, nmPath).Call(nmIface+".DeactivateConnection", 0, a.path).Err; err != nil {
		return dbusErr("stopping the VPN", err)
	}
	return nil
}

var importedRe = regexp.MustCompile(`\(([0-9a-fA-F-]{36})\)`)

// importNM adds an .ovpn file to NetworkManager (its plugin reads the file), then makes the
// profile yours, keeps lab and internet traffic off the tunnel (split tunnel), and tells
// NetworkManager never to keep its password: each server's own login comes from the vault.
func importNM(file string) (uuid, name string, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	src, done, err := importable(file)
	if err != nil {
		return "", "", &Error{Msg: "Couldn't read the file: " + err.Error(), Err: err}
	}
	out, err := exec.CommandContext(ctx, "nmcli", "connection", "import", "type", "openvpn", "file", src).CombinedOutput()
	done()
	if err != nil {
		return "", "", &Error{Msg: "NetworkManager couldn't import the file: " + strings.TrimSpace(string(out)),
			Hint: "Is network-manager-openvpn installed? Is it an .ovpn file?", Err: err}
	}
	m := importedRe.FindStringSubmatch(string(out))
	if m == nil {
		return "", "", &Error{Msg: "NetworkManager imported the file but didn't say its id: " + strings.TrimSpace(string(out))}
	}
	uuid = m[1]
	c, err := connect()
	if err != nil {
		return uuid, "", err
	}
	defer c.Close()
	path, err := findConn(c, uuid)
	if err != nil {
		return uuid, "", err
	}
	s, err := getSettings(c, path)
	if err != nil {
		return uuid, "", err
	}
	name, _ = s["connection"]["id"].Value().(string)
	s = withLogin(s, "")
	if u, err := user.Current(); err == nil {
		s["connection"]["permissions"] = dbus.MakeVariant([]string{"user:" + u.Username + ":"})
	}
	for _, ip := range []string{"ipv4", "ipv6"} {
		if s[ip] == nil {
			s[ip] = map[string]dbus.Variant{}
		}
		s[ip]["never-default"] = dbus.MakeVariant(true)
	}
	if err := c.Object(nmDest, path).Call(nmConn+".Update2", 0, s, uint32(update2ToDisk), map[string]dbus.Variant{}).Err; err != nil {
		return uuid, name, dbusErr("setting up the imported profile", err)
	}
	return uuid, name, nil
}

// FindNM looks up a NetworkManager VPN profile by name or uuid (for profiles imported by hand).
func FindNM(nameOrUUID string) (uuid, name, service string, err error) {
	c, err := connect()
	if err != nil {
		return "", "", "", err
	}
	defer c.Close()
	var paths []dbus.ObjectPath
	if err := c.Object(nmDest, nmSettingsPath).Call(nmSettings+".ListConnections", 0).Store(&paths); err != nil {
		return "", "", "", dbusErr("listing profiles", err)
	}
	for _, p := range paths {
		s, err := getSettings(c, p)
		if err != nil {
			continue
		}
		id, _ := s["connection"]["id"].Value().(string)
		u, _ := s["connection"]["uuid"].Value().(string)
		svc, _ := vpnData(s)
		if svc != "" && (u == nameOrUUID || id == nameOrUUID) {
			return u, id, svc, nil
		}
	}
	return "", "", "", &Error{Msg: fmt.Sprintf("NetworkManager has no VPN profile called %q.", nameOrUUID),
		Hint: "List them with: nmcli connection show"}
}

// ForgetNM removes the NetworkManager connection an import just added, when the import isn't kept
// (its profile didn't save). Best effort: nmcli import always adds a new connection, so this never
// touches one that was there before.
func ForgetNM(uuid string) {
	if uuid == "" {
		return
	}
	c, err := connect()
	if err != nil {
		return
	}
	defer c.Close()
	if p, err := findConn(c, uuid); err == nil {
		_ = c.Object(nmDest, p).Call(nmConn+".Delete", 0).Err
	}
}
