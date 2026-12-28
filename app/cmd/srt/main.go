// Command srt opens your saved servers from any terminal, through the same core as the
// SRT Studio window: your PIN first (and your password every 3 or 4 days), then the server's
// VPN with its own login, then SSH with the host key checked.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"srtstudio/internal/core"
	"srtstudio/internal/servers"
)

// version is set at build time (-ldflags "-X main.version=...").
var version = "0.1.0-m1"

const help = `srt: open your saved servers from any terminal (SRT Studio)

  srt NAME             open a server: its VPN if it has one, then SSH
                            (-office or -away: answer a server that asks office or away)
  srt ls               list your servers
  srt add              add a server (address, route, login, then a test)
  srt edit NAME        change a server
  srt rm NAME          delete a server

  srt vpn              VPN profiles: ls, import FILE, link NAME NM, down NAME, rm NAME
  srt logs             recent log lines  (-n 50, -errors, -server NAME, -raw)
  srt usage            your sessions     (-days 7, -server NAME)

  srt status           your account: sign-in, PIN, recovery code
  srt pin              change your PIN
  srt code             print a new recovery code (the old one stops working)
  srt signout          end the sign-in: the password is asked next time
  srt check [-accept]  check the data file's seal

The PIN is asked every time, the password every 3 or 4 days. On the first start, srt makes
your account. Passwords reach the VPN and SSH only through D-Bus and the SSH connection: never a
command line or a temporary file.
`

func main() { os.Exit(run(os.Args[1:])) }

func run(args []string) int {
	if len(args) > 0 {
		switch args[0] {
		case "help", "-h", "--help", "-help":
			fmt.Print(help)
			return 0
		case "version", "--version", "-v":
			fmt.Println("srt", version)
			return 0
		case "windows-setup": // the Windows installer's own steps (not in the help)
			return windowsSetup(args[1:])
		}
	}
	app, err := core.Open()
	if err != nil {
		return report(err)
	}
	defer app.Close()
	return report(dispatch(app, args))
}

func dispatch(app *core.App, args []string) error {
	// commands that don't open the vault
	if len(args) > 0 {
		switch args[0] {
		case "check":
			return cmdCheck(app, args[1:])
		case "signout":
			return cmdSignOut(app)
		}
	}
	if len(args) == 0 {
		if has, _ := app.DB.HasAccount(); has {
			fmt.Print(help)
			return nil
		}
	}
	s, err := open(app)
	if err != nil {
		return err
	}
	defer s.Lock()
	if len(args) == 0 {
		con.println("Next: add a server with  srt add")
		return nil
	}
	cmd, rest := args[0], args[1:]
	need := func(what string) (string, error) {
		if len(rest) == 0 || strings.TrimSpace(rest[0]) == "" {
			return "", &userError{"Which " + what + "?", "srt " + cmd + " NAME  (srt ls lists them)"}
		}
		return strings.Join(rest, " "), nil
	}
	switch cmd {
	case "signup", "signin":
		con.println("You're signed in.")
		return nil
	case "ls", "list":
		return cmdList(s)
	case "add":
		return cmdAdd(s)
	case "edit":
		name, err := need("server")
		if err != nil {
			return err
		}
		return cmdEdit(s, name)
	case "rm", "remove", "delete":
		name, err := need("server")
		if err != nil {
			return err
		}
		return cmdRemove(s, name)
	case "vpn":
		return cmdVPN(s, rest)
	case "logs", "log":
		return cmdLogs(s, rest)
	case "usage":
		return cmdUsage(s, rest)
	case "status":
		return cmdStatus(s)
	case "pin":
		return cmdPIN(s)
	case "code":
		return cmdCode(s)
	case "connect", "open":
		args = args[1:]
	}
	route, rest2, err := routeFlag(args)
	if err != nil {
		return err
	}
	if len(rest2) == 0 {
		return &userError{"Which server?", "srt NAME, or srt ls to see them."}
	}
	return cmdConnect(s, strings.Join(rest2, " "), route)
}

// routeFlag takes -office or -away (also with --) out of the arguments.
func routeFlag(args []string) (route string, rest []string, err error) {
	for _, a := range args {
		r := ""
		switch strings.TrimLeft(a, "-") {
		case "office":
			r = servers.RouteDirect
		case "away":
			r = servers.RouteVPN
		}
		if r == "" || !strings.HasPrefix(a, "-") {
			rest = append(rest, a)
			continue
		}
		if route != "" && route != r {
			return "", nil, &userError{"Give -office or -away, not both.", "srt -office NAME, or srt -away NAME"}
		}
		route = r
	}
	return route, rest, nil
}

// report prints an error in plain words and gives the exit code.
func report(err error) int {
	if err == nil {
		return 0
	}
	var ue *userError
	var fe interface{ Error() string }
	switch {
	case errors.Is(err, flag.ErrHelp): // the flags' help was asked for and printed
		return 0
	case errors.Is(err, errStop):
		con.println("Stopped.")
		return 130
	case errors.As(err, &ue):
		if ue.msg != "" || ue.hint != "" {
			con.fail(ue.msg, ue.hint)
		}
		return 1
	case errors.Is(err, servers.ErrNotFound):
		con.fail(err.Error(), "List them with: srt ls")
		return 1
	}
	fe = err
	con.fail(fe.Error(), "")
	return 1
}
