package core

import (
	"errors"
	"strings"

	"srtstudio/internal/logs"
	"srtstudio/internal/servers"
	"srtstudio/internal/sshx"
)

// FixFor is the error catalogue (requirement L3): for a failed step, the plain fix and the place it
// is made: a field of the server's form, the Keys & passwords page, or the VPN & logs page.
func FixFor(e *sshx.StepError, srv *servers.Server, id string) logs.Fix {
	switch {
	case errors.Is(e.Err, ErrDeclined):
		return logs.Fix{} // your choice: nothing to fix
	case e.Hint == hintAway:
		return logs.Fix{Text: e.Hint} // after Office: open it again, nothing in its form to change
	}
	f := logs.Fix{Text: e.Hint, Page: "server", Server: id}
	low := strings.ToLower(e.Msg)
	switch e.Step {
	case sshx.StepVPN:
		f.Field = "vpnUser"
		switch {
		case strings.Contains(low, "password"), strings.Contains(low, "refused"), strings.Contains(low, "login"):
			f.Field = "vpnPass"
		case strings.Contains(low, "profile is missing"):
			f.Field = "vpn"
		case strings.Contains(low, "installed"), strings.Contains(low, "networkmanager"), strings.Contains(low, "plugin"):
			f = logs.Fix{Text: e.Hint, Page: "vpn"}
		}
	case sshx.StepAddress:
		f.Field = "host"
	case sshx.StepNetwork:
		f.Field = "port"
		switch {
		case strings.Contains(e.Msg, "No route"), strings.Contains(low, "doesn't resolve"):
			f.Field = "host"
		case strings.Contains(low, "old ssh algorithms"):
			f.Field = "legacy"
		}
	case sshx.StepHostKey:
		var ck *sshx.ChangedKey
		if errors.As(e, &ck) || errors.As(e.Err, &ck) || strings.Contains(low, "host key") {
			f = logs.Fix{Text: e.Hint, Page: "keys", Server: id, Section: "hostkeys"}
		}
	case sshx.StepLogin:
		switch {
		case strings.Contains(low, "cancelled"):
			return logs.Fix{}
		case strings.Contains(low, "passphrase"):
			f.Field = "passphrase"
		case strings.Contains(low, "key"):
			f.Field = "keyPath"
		case srv != nil && srv.Auth == servers.AuthPassword:
			f.Field = "password"
		default:
			f.Field = "user"
		}
	default:
		if strings.Contains(low, "start folder") {
			f.Field = "startDir"
		} else {
			f.Field = ""
		}
	}
	if id == "" && f.Page == "server" {
		f.Page = "" // a server not saved yet: nothing to open from the logs
	}
	return f
}
