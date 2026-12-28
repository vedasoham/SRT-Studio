// Package vpn starts and stops the VPNs that servers route through. One driver per VPN type sits
// behind the same steps: is it up, and with which login; start; stop.
//
// On Windows, OpenVPN runs through its Interactive Service (service_windows.go).
//
// On Ubuntu, OpenVPN runs through NetworkManager over D-Bus: no sudo. The app sets this server's
// VPN user for this start only (in memory, the profile on disk is left alone) and answers
// NetworkManager's password request itself, as a secret agent, so the password never appears on a
// command line or in a file. Cisco AnyConnect and Fortinet come in milestone 3.
package vpn

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Kinds of VPN.
const (
	OpenVPN    = "openvpn"
	AnyConnect = "anyconnect"
	Fortinet   = "fortinet"
)

// Profile is the part of a VPN profile the drivers need.
type Profile struct {
	Name   string
	Kind   string
	NMUUID string // NetworkManager's connection (Ubuntu)
	Config string // the whole .ovpn file, files inside (Windows starts openvpn with it)
}

// RunDir is a private folder for the files a VPN start needs for a moment (Windows). The app sets
// it to a folder in its data folder.
var RunDir string

// Login is one server's VPN login.
type Login struct {
	User     string
	Password string
}

// State is what a driver sees.
type State struct {
	Up         bool
	Activating bool
	User       string // the login it is up with, when known
}

// Asker asks the person for a code (FortiToken, Duo, authenticator). Nothing it returns is saved.
type Asker func(prompt string, secret bool) (string, error)

// Driver runs one kind of VPN.
type Driver interface {
	Status(ctx context.Context, p Profile) (State, error)
	Up(ctx context.Context, p Profile, l Login, ask Asker) error
	Down(ctx context.Context, p Profile) error
}

// Error is a VPN failure in plain words, with a fix and the tool's own log lines.
type Error struct {
	Msg  string
	Hint string
	Raw  string // log lines from the VPN tool, unmasked: the caller masks them before writing
	Err  error
}

func (e *Error) Error() string { return e.Msg }
func (e *Error) Unwrap() error { return e.Err }

// ErrNotYet is for VPN kinds that come in a later milestone.
var ErrNotYet = errors.New("not yet")

// For returns the driver for a kind of VPN.
func For(kind string) (Driver, error) {
	switch kind {
	case OpenVPN:
		return openVPNDriver(), nil
	case AnyConnect, Fortinet:
		return nil, &Error{Msg: "Cisco AnyConnect and Fortinet VPNs come in milestone 3.",
			Hint: "Start this VPN yourself for now; the app then sees the route and connects.", Err: ErrNotYet}
	}
	return nil, &Error{Msg: fmt.Sprintf("Unknown VPN kind %q.", kind)}
}

// Imported is an OpenVPN file brought into the app.
type Imported struct {
	UUID    string   // the NetworkManager connection made from it (Ubuntu)
	Name    string   // the profile's name
	Config  string   // the file with what it names inside it, kept in the vault
	Dropped []string // options left out of Config
}

// ImportOpenVPN brings in an .ovpn file: its whole text goes to Config (see Bundle), and on Ubuntu
// it is also added to NetworkManager, which runs it there.
func ImportOpenVPN(file string) (Imported, error) {
	cfg, dropped, berr := Bundle(file)
	im, err := importOpenVPN(file)
	if err != nil {
		return im, err
	}
	if berr != nil && im.UUID == "" {
		return im, berr // nothing else can run it
	}
	im.Config, im.Dropped = cfg, dropped
	if im.Name == "" {
		im.Name = strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
	}
	return im, nil
}

// recentLog returns the VPN tool's log lines since t, when the journal is readable (members of
// the adm group can read it on Ubuntu). It is best effort and never fails.
func recentLog(ident string, since time.Time) string {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "journalctl", "--no-pager", "-q", "-o", "short-iso", "-t", ident,
		"--since", "@"+fmt.Sprint(since.Add(-2*time.Second).Unix())).Output()
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) > 40 {
		lines = lines[len(lines)-40:]
	}
	return strings.Join(lines, "\n")
}
