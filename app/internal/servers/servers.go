// Package servers is the address book: servers and VPN profiles, kept in the vault. A server's
// profile is encrypted too, so nobody can point "aws-prod" at another machine by editing the file.
package servers

import (
	"errors"
	"fmt"
	"net"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"srtstudio/internal/vault"
	"srtstudio/internal/vpn"
)

// Vault entry kinds.
const (
	KindServer = "server"
	KindVPN    = "vpn"
)

// Login methods for SSH.
const (
	AuthPassword = "password" // a saved password (or asked each time when none is saved)
	AuthKey      = "key"      // an SSH key, with or without a passphrase
	AuthPrompts  = "prompts"  // everything asked at each login (one-time codes)
)

// VPN kinds.
const (
	VPNOpenVPN    = "openvpn"
	VPNAnyConnect = "anyconnect"
	VPNFortinet   = "fortinet"
)

// Server is one saved server.
type Server struct {
	Name  string `json:"name"`
	Host  string `json:"host"`           // an IP address or a hostname
	Port  int    `json:"port,omitempty"` // 0 means 22
	Group string `json:"group,omitempty"`
	Color string `json:"color,omitempty"`

	// Route: no VPN (same network), or a VPN profile with this server's own VPN login.
	VPN     string `json:"vpn,omitempty"` // VPN profile id
	VPNUser string `json:"vpn_user,omitempty"`
	VPNPass string `json:"vpn_pass,omitempty"`
	// AskRoute (M9), with a VPN: each connect asks first, office (straight there, no VPN) or away
	// (through the VPN). Without it, a server with a VPN always goes through it.
	AskRoute bool `json:"ask_route,omitempty"`

	// IP (M9) is the address of Host when Host is a name that only a hosts-file line knows: the app
	// connects to IP, and the name stays the server's name (its host key is saved under it). VPNIP,
	// when set, is used instead when the connection goes through the VPN.
	IP    string `json:"ip,omitempty"`
	VPNIP string `json:"vpn_ip,omitempty"`

	// SSH login.
	User       string `json:"user"`
	Auth       string `json:"auth"`
	Password   string `json:"password,omitempty"`
	KeyPath    string `json:"key_path,omitempty"` // a key file on this computer
	KeyPEM     string `json:"key_pem,omitempty"`  // or a key kept in the vault
	KeyID      string `json:"key_id,omitempty"`   // or one of the vault's keys (Keys & passwords)
	Passphrase string `json:"passphrase,omitempty"`

	// Jump: go through another saved server first (its own route and login). One hop only.
	Jump string `json:"jump,omitempty"` // server id

	// Port forwards: a port on this computer to a port the server can reach.
	Forwards []Forward `json:"forwards,omitempty"`

	// More (rarely needed).
	KeepAlive int    `json:"keepalive,omitempty"` // seconds: 15, 30 or 60; 0 follows Settings › Connections
	StartDir  string `json:"start_dir,omitempty"`
	Command   string `json:"command,omitempty"`
	Legacy    bool   `json:"legacy,omitempty"` // old algorithms for old servers

	// Remote display (M8): the server's desktop, through its SSH connection, in this computer's
	// own RDP or VNC viewer. Nil: none.
	Display *Display `json:"display,omitempty"`

	// Files: folders pinned in Places.
	Pins []string `json:"pins,omitempty"`

	Created int64 `json:"created"`
}

// Forward is one port forward: 127.0.0.1:Local on this computer to Host:Port as the server sees it,
// inside the server's SSH connection. It never listens for other computers.
type Forward struct {
	ID    string `json:"id"`
	Name  string `json:"name,omitempty"` // what it is: "Jupyter", "TensorBoard"
	Local int    `json:"local"`
	Host  string `json:"host"` // "localhost", or a machine the server reaches
	Port  int    `json:"port"`
	Auto  bool   `json:"auto,omitempty"` // starts with the server's first session
}

// Target is Host:Port.
func (f *Forward) Target() string { return net.JoinHostPort(f.Host, strconv.Itoa(f.Port)) }

// Check cleans a forward and says what is wrong with it.
func (f *Forward) Check() error {
	f.Name = strings.TrimSpace(f.Name)
	f.Host = strings.TrimSpace(f.Host)
	if f.Host == "" {
		f.Host = "localhost"
	}
	if len(f.Name) > 40 {
		return &FieldError{"name", "Use a name of at most 40 characters."}
	}
	if f.Local < 1024 || f.Local > 65535 {
		return &FieldError{"local", "Use a port on this computer from 1024 to 65535 (lower ones need root)."}
	}
	if f.Port < 1 || f.Port > 65535 {
		return &FieldError{"port", "Ports go from 1 to 65535."}
	}
	if h, err := CleanHost(f.Host); err != nil {
		return &FieldError{"host", "Enter localhost, an IP address or a hostname the server can reach."}
	} else {
		f.Host = h
	}
	return nil
}

// Display kinds.
const (
	DisplayRDP = "rdp"
	DisplayVNC = "vnc"
)

// Display is a server's remote desktop: Host:Port as the server sees it (RDP or VNC), reached from
// 127.0.0.1:Local on this computer inside the server's SSH connection, so the desktop's own port
// never has to be open to the network. Its password is never saved: the viewer asks for it.
type Display struct {
	Kind  string `json:"kind"`           // rdp or vnc
	Host  string `json:"host"`           // "localhost", or a machine the server reaches (a Windows PC behind it)
	Port  int    `json:"port,omitempty"` // 0: 3389 for RDP, 5900 for VNC
	User  string `json:"user,omitempty"` // the desktop's login (RDP), filled into the viewer
	Local int    `json:"local"`          // kept, so the viewer knows the desktop's certificate next time
}

// PortOrDefault is the port to reach.
func (d *Display) PortOrDefault() int {
	switch {
	case d.Port != 0:
		return d.Port
	case d.Kind == DisplayVNC:
		return 5900
	}
	return 3389
}

// Target is Host:Port.
func (d *Display) Target() string {
	return net.JoinHostPort(d.Host, strconv.Itoa(d.PortOrDefault()))
}

// KindLabel is RDP or VNC.
func (d *Display) KindLabel() string { return strings.ToUpper(d.Kind) }

// Check cleans a display and says what is wrong with it.
func (d *Display) Check() error {
	d.Host = strings.TrimSpace(d.Host)
	d.User = strings.TrimSpace(d.User)
	if d.Host == "" {
		d.Host = "localhost"
	}
	switch d.Kind {
	case DisplayRDP, DisplayVNC:
	default:
		return &FieldError{"kind", "Choose RDP or VNC."}
	}
	if d.Port < 0 || d.Port > 65535 {
		return &FieldError{"dport", "Ports go from 1 to 65535. Leave it empty for the usual one."}
	}
	if d.Local < 1024 || d.Local > 65535 {
		return &FieldError{"dlocal", "Use a port on this computer from 1024 to 65535."}
	}
	if h, err := CleanHost(d.Host); err != nil {
		return &FieldError{"dhost", "Enter localhost, an IP address or a hostname the server can reach."}
	} else {
		d.Host = h
	}
	if len(d.User) > 64 {
		return &FieldError{"duser", "Use a user name of at most 64 characters."}
	}
	// it goes into the viewer's connection file and its command line: one plain line, no option
	for _, r := range d.User {
		if r < 0x20 || r == 0x7f || r == '"' || r == ':' {
			return &FieldError{"duser", "The user name can't have quotes, colons or control characters."}
		}
	}
	if strings.HasPrefix(d.User, "-") || strings.HasPrefix(d.User, "/") {
		return &FieldError{"duser", "The user name can't start with - or /."}
	}
	return nil
}

// VPNProfile is one VPN the app can start.
type VPNProfile struct {
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	NMUUID  string `json:"nm_uuid,omitempty"` // the NetworkManager connection it drives
	File    string `json:"file,omitempty"`    // where the profile was imported from
	Config  string `json:"config,omitempty"`  // the whole .ovpn file, the files it names inside it (vpn.Bundle)
	Created int64  `json:"created"`
}

// Run is what the VPN driver needs to start or stop it.
func (v VPNProfile) Run() vpn.Profile {
	return vpn.Profile{Name: v.Name, Kind: v.Kind, NMUUID: v.NMUUID, Config: v.Config}
}

// PortOr22 is the port to dial.
func (s *Server) PortOr22() int {
	if s.Port == 0 {
		return 22
	}
	return s.Port
}

// Addr is host:port, with brackets for IPv6.
func (s *Server) Addr() string { return net.JoinHostPort(s.Host, strconv.Itoa(s.PortOr22())) }

// Routes a server can have (RouteKind).
const (
	RouteDirect = "direct" // no VPN: same network
	RouteVPN    = "vpn"    // always through its VPN
	RouteAsk    = "ask"    // asked at each connect: office (direct) or away (VPN)
)

// RouteKind is the server's route: RouteDirect, RouteVPN or RouteAsk.
func (s *Server) RouteKind() string {
	switch {
	case s.VPN == "":
		return RouteDirect
	case s.AskRoute:
		return RouteAsk
	}
	return RouteVPN
}

// DialHost is the address to connect to: VPNIP through the VPN when there is one, else IP, else Host.
func (s *Server) DialHost(viaVPN bool) string {
	if viaVPN && s.VPNIP != "" {
		return s.VPNIP
	}
	if s.IP != "" {
		return s.IP
	}
	return s.Host
}

// cleanIP checks an optional IP field.
func cleanIP(field, ip string) (string, error) {
	ip = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(ip), "["), "]"))
	if ip == "" {
		return "", nil
	}
	if net.ParseIP(ip) == nil {
		return "", &FieldError{field, "Enter an IP address, like 10.20.1.5."}
	}
	return ip, nil
}

// FieldError names the field to fix.
type FieldError struct{ Field, Msg string }

func (e *FieldError) Error() string { return e.Msg }

var hostRe = regexp.MustCompile(`^([A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?)(\.([A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?))*\.?$`)

// CleanHost accepts an IP address or a hostname (IPv6 may come in brackets).
func CleanHost(h string) (string, error) {
	h = strings.TrimSpace(h)
	h = strings.TrimSuffix(strings.TrimPrefix(h, "["), "]")
	switch {
	case h == "":
		return "", &FieldError{"host", "Enter an IP address or a hostname."}
	case net.ParseIP(h) != nil:
		return h, nil
	case len(h) <= 253 && hostRe.MatchString(h):
		return strings.ToLower(h), nil
	}
	return "", &FieldError{"host", "That isn't an IP address or a hostname. Check for spaces or a typo."}
}

// Check validates a server and fills in defaults.
func (s *Server) Check() error {
	h, err := CleanHost(s.Host)
	if err != nil {
		return err
	}
	s.Host = h
	s.Name = strings.TrimSpace(s.Name)
	if s.Name == "" {
		s.Name = s.Host
	}
	if len(s.Name) > 64 {
		return &FieldError{"name", "Use a name of at most 64 characters."}
	}
	if s.Port < 0 || s.Port > 65535 {
		return &FieldError{"port", "Ports go from 1 to 65535. Leave it empty for 22."}
	}
	s.User = strings.TrimSpace(s.User)
	if s.User == "" {
		return &FieldError{"user", "Enter the user to log in as."}
	}
	switch s.Auth {
	case "":
		s.Auth = AuthPassword
	case AuthPassword, AuthPrompts:
	case AuthKey:
		if s.KeyPath == "" && s.KeyPEM == "" && s.KeyID == "" {
			return &FieldError{"key", "Choose a key file."}
		}
	default:
		return &FieldError{"auth", "Choose password, key or prompts."}
	}
	if s.VPN == "" {
		s.VPNUser, s.VPNPass, s.AskRoute, s.VPNIP = "", "", false, ""
	}
	if s.IP, err = cleanIP("ip", s.IP); err != nil {
		return err
	}
	if s.VPNIP, err = cleanIP("vpnIp", s.VPNIP); err != nil {
		return err
	}
	if s.IP != "" && net.ParseIP(s.Host) != nil {
		return &FieldError{"ip", "The address is an IP already: leave this empty."}
	}
	switch s.KeepAlive {
	case 0, 15, 30, 60:
	default:
		return &FieldError{"keepalive", "Choose 15, 30 or 60 seconds."}
	}
	seen := map[int]bool{}
	for i := range s.Forwards {
		f := &s.Forwards[i]
		if err := f.Check(); err != nil {
			return err
		}
		if seen[f.Local] {
			return &FieldError{"local", fmt.Sprintf("Port %d on this computer is used by another forward of this server.", f.Local)}
		}
		seen[f.Local] = true
	}
	if d := s.Display; d != nil {
		if err := d.Check(); err != nil {
			return err
		}
		if seen[d.Local] {
			return &FieldError{"dlocal", fmt.Sprintf("Port %d on this computer is used by a forward of this server.", d.Local)}
		}
	}
	return nil
}

// Book reads and writes servers and VPN profiles in the vault.
type Book struct{ V *vault.Vault }

// ErrNotFound: no such server or profile.
var ErrNotFound = errors.New("not found")

// Servers lists every server, sorted by name.
func (b *Book) Servers() ([]vault.Item[Server], error) {
	all, err := vault.List[Server](b.V, KindServer)
	if err != nil {
		return nil, err
	}
	sort.Slice(all, func(i, j int) bool {
		return strings.ToLower(all[i].Value.Name) < strings.ToLower(all[j].Value.Name)
	})
	return all, nil
}

// Find looks a server up by name (any case), then by host.
func (b *Book) Find(name string) (vault.Item[Server], error) {
	all, err := b.Servers()
	if err != nil {
		return vault.Item[Server]{}, err
	}
	name = strings.TrimSpace(name)
	for _, it := range all {
		if strings.EqualFold(it.Value.Name, name) {
			return it, nil
		}
	}
	for _, it := range all {
		if strings.EqualFold(it.Value.Host, name) {
			return it, nil
		}
	}
	return vault.Item[Server]{}, fmt.Errorf("%w: no server named %q", ErrNotFound, name)
}

// Save adds a server (id "") or replaces one, after checking it. Names are unique, in any case.
func (b *Book) Save(id string, s Server) (string, error) {
	if err := s.Check(); err != nil {
		return "", err
	}
	all, err := b.Servers()
	if err != nil {
		return "", err
	}
	for _, it := range all {
		if it.ID != id && strings.EqualFold(it.Value.Name, s.Name) {
			return "", &FieldError{"name", fmt.Sprintf("A server is already called %q. Choose another name.", s.Name)}
		}
	}
	if s.VPN != "" {
		if _, err := vault.Get[VPNProfile](b.V, KindVPN, s.VPN); err != nil {
			return "", &FieldError{"vpn", "That VPN profile doesn't exist any more. Choose another."}
		}
	}
	if s.Jump != "" {
		if s.Jump == id {
			return "", &FieldError{"jump", "A server can't jump through itself."}
		}
		j, err := vault.Get[Server](b.V, KindServer, s.Jump)
		if err != nil {
			return "", &FieldError{"jump", "That jump host isn't saved any more. Choose another."}
		}
		if j.Value.Jump != "" {
			return "", &FieldError{"jump", fmt.Sprintf("%s goes through a jump host itself. Choose a server reached directly.", j.Value.Name)}
		}
	}
	for _, it := range all { // one hop only: a server others jump through can't have a jump host
		if id != "" && s.Jump != "" && it.Value.Jump == id {
			return "", &FieldError{"jump", fmt.Sprintf("%s jumps through this server, so it can't use a jump host itself.", it.Value.Name)}
		}
	}
	if s.Created == 0 {
		s.Created = time.Now().UnixMilli()
	}
	return b.V.Put(KindServer, id, s)
}

// JumpedBy lists the servers that go through a server.
func (b *Book) JumpedBy(id string) ([]vault.Item[Server], error) {
	all, err := b.Servers()
	if err != nil {
		return nil, err
	}
	var out []vault.Item[Server]
	for _, it := range all {
		if it.Value.Jump == id {
			out = append(out, it)
		}
	}
	return out, nil
}

// Remove deletes a server. Only when the person asks (and confirms). A jump host others use stays.
func (b *Book) Remove(id string) error {
	used, err := b.JumpedBy(id)
	if err != nil {
		return err
	}
	if len(used) > 0 {
		names := make([]string, len(used))
		for i, it := range used {
			names[i] = it.Value.Name
		}
		return fmt.Errorf("%s go through this server. Change their jump host first", strings.Join(names, ", "))
	}
	return b.V.Delete(id)
}

// VPNs lists the VPN profiles, sorted by name.
func (b *Book) VPNs() ([]vault.Item[VPNProfile], error) {
	all, err := vault.List[VPNProfile](b.V, KindVPN)
	if err != nil {
		return nil, err
	}
	sort.Slice(all, func(i, j int) bool {
		return strings.ToLower(all[i].Value.Name) < strings.ToLower(all[j].Value.Name)
	})
	return all, nil
}

// FreeVPNName gives name, or name (2), (3)…, whichever no VPN profile has yet (an import of a
// renewed file, whose name is taken by the profile it renews).
func (b *Book) FreeVPNName(name string) string {
	name = strings.TrimSpace(name)
	all, err := b.VPNs()
	if err != nil {
		return name
	}
	taken := map[string]bool{}
	for _, it := range all {
		taken[strings.ToLower(it.Value.Name)] = true
	}
	if !taken[strings.ToLower(name)] {
		return name
	}
	for n := 2; ; n++ {
		if c := fmt.Sprintf("%s (%d)", name, n); !taken[strings.ToLower(c)] {
			return c
		}
	}
}

// FindVPN looks a VPN profile up by name (any case) or id.
func (b *Book) FindVPN(name string) (vault.Item[VPNProfile], error) {
	all, err := b.VPNs()
	if err != nil {
		return vault.Item[VPNProfile]{}, err
	}
	for _, it := range all {
		if it.ID == name || strings.EqualFold(it.Value.Name, strings.TrimSpace(name)) {
			return it, nil
		}
	}
	return vault.Item[VPNProfile]{}, fmt.Errorf("%w: no VPN profile named %q", ErrNotFound, name)
}

// SaveVPN adds or replaces a VPN profile.
func (b *Book) SaveVPN(id string, p VPNProfile) (string, error) {
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		return "", &FieldError{"name", "Name the VPN profile."}
	}
	switch p.Kind {
	case VPNOpenVPN, VPNAnyConnect, VPNFortinet:
	default:
		return "", &FieldError{"kind", "Choose OpenVPN, Cisco AnyConnect or Fortinet."}
	}
	all, err := b.VPNs()
	if err != nil {
		return "", err
	}
	for _, it := range all {
		if it.ID != id && strings.EqualFold(it.Value.Name, p.Name) {
			return "", &FieldError{"name", fmt.Sprintf("A VPN profile is already called %q.", p.Name)}
		}
	}
	if p.Created == 0 {
		p.Created = time.Now().UnixMilli()
	}
	return b.V.Put(KindVPN, id, p)
}

// UsedBy lists the servers that go through a VPN profile.
func (b *Book) UsedBy(vpnID string) ([]vault.Item[Server], error) {
	all, err := b.Servers()
	if err != nil {
		return nil, err
	}
	var out []vault.Item[Server]
	for _, it := range all {
		if it.Value.VPN == vpnID {
			out = append(out, it)
		}
	}
	return out, nil
}

// RemoveVPN deletes a VPN profile that no server uses.
func (b *Book) RemoveVPN(id string) error {
	used, err := b.UsedBy(id)
	if err != nil {
		return err
	}
	if len(used) > 0 {
		names := make([]string, len(used))
		for i, u := range used {
			names[i] = u.Value.Name
		}
		return fmt.Errorf("%d server(s) still use this VPN: %s. Change their route first", len(used), strings.Join(names, ", "))
	}
	return b.V.Delete(id)
}
