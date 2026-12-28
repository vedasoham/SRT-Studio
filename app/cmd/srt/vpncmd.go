package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"text/tabwriter"

	"srtstudio/internal/core"
	"srtstudio/internal/servers"
	"srtstudio/internal/vpn"
)

const vpnHelp = `srt vpn: VPN profiles

  srt vpn ls              each profile, whether it is up and with which login
  srt vpn import FILE     import an OpenVPN .ovpn file
  srt vpn link NAME NM    use a profile you already imported into NetworkManager (Ubuntu)
  srt vpn down NAME       stop a VPN
  srt vpn rm NAME         delete a profile no server uses

A VPN starts by itself when you open a server that needs it, with that server's own login.
`

func cmdVPN(s *core.Session, args []string) error {
	if len(args) == 0 {
		args = []string{"ls"}
	}
	switch args[0] {
	case "ls", "list":
		return vpnList(s)
	case "import":
		if len(args) < 2 {
			return &userError{"Which file?", "srt vpn import ~/vpn/corp.ovpn"}
		}
		return vpnImport(s, args[1])
	case "link":
		if runtime.GOOS == "windows" {
			return &userError{"NetworkManager is on Ubuntu only.", "On Windows, import the .ovpn file: srt vpn import FILE"}
		}
		if len(args) < 3 {
			return &userError{"Which profile?", "srt vpn link corp \"corp\"  (the name in NetworkManager)"}
		}
		return vpnLink(s, args[1], args[2])
	case "down", "stop":
		if len(args) < 2 {
			return &userError{"Which profile?", "srt vpn ls"}
		}
		return vpnDown(s, args[1])
	case "rm", "remove":
		if len(args) < 2 {
			return &userError{"Which profile?", "srt vpn ls"}
		}
		return vpnRemove(s, args[1])
	}
	fmt.Print(vpnHelp)
	return nil
}

func vpnList(s *core.Session) error {
	all, err := s.Book.VPNs()
	if err != nil {
		return err
	}
	if len(all) == 0 {
		con.println("No VPN profiles yet. Import one with: srt vpn import file.ovpn")
		return nil
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
	fmt.Fprintln(w, "NAME\tKIND\tSTATE\tSERVERS")
	for _, it := range all {
		p := it.Value
		state := "down"
		if drv, err := vpn.For(p.Kind); err != nil {
			state = "—"
		} else if st, err := drv.Status(context.Background(), p.Run()); err != nil {
			state = "unknown: " + err.Error()
		} else if st.Up {
			state = "up as " + st.User
		} else if st.Activating {
			state = "starting"
		}
		used, _ := s.Book.UsedBy(it.ID)
		names := make([]string, 0, len(used))
		for _, u := range used {
			names = append(names, u.Value.Name)
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", p.Name, p.Kind, state, strings.Join(names, ", "))
	}
	return w.Flush()
}

func vpnImport(s *core.Session, file string) error {
	abs, err := filepath.Abs(expand(file))
	if err != nil {
		return err
	}
	if !strings.HasSuffix(strings.ToLower(abs), ".ovpn") && !strings.HasSuffix(strings.ToLower(abs), ".conf") {
		return &userError{"Only OpenVPN files (.ovpn) can be imported now.", "Cisco AnyConnect and Fortinet profiles come in milestone 3."}
	}
	im, err := vpn.ImportOpenVPN(abs)
	if err != nil {
		var ve *vpn.Error
		if errors.As(err, &ve) {
			return &userError{ve.Msg, ve.Hint}
		}
		return err
	}
	name := s.Book.FreeVPNName(im.Name)
	if _, err := s.Book.SaveVPN("", servers.VPNProfile{Name: name, Kind: servers.VPNOpenVPN, NMUUID: im.UUID, File: abs, Config: im.Config}); err != nil {
		vpn.ForgetNM(im.UUID) // not kept: don't leave its NetworkManager copy behind
		return err
	}
	s.Log.Info("vpn", "", "Imported "+name+" from "+abs)
	con.printf("%s Imported %q. Only its own networks go through it; lab and internet traffic stay direct.\n", con.good("✓"), name)
	con.println("  Choose it as a server's route with: srt add  (or srt edit NAME)")
	return nil
}

func vpnLink(s *core.Session, name, nm string) error {
	uuid, nmName, svc, err := vpn.FindNM(nm)
	if err != nil {
		var ve *vpn.Error
		if errors.As(err, &ve) {
			return &userError{ve.Msg, ve.Hint}
		}
		return err
	}
	if !strings.HasSuffix(svc, ".openvpn") {
		return &userError{fmt.Sprintf("%q isn't an OpenVPN profile (%s).", nmName, svc), "Only OpenVPN works in this milestone."}
	}
	if _, err := s.Book.SaveVPN("", servers.VPNProfile{Name: name, Kind: servers.VPNOpenVPN, NMUUID: uuid}); err != nil {
		return err
	}
	con.printf("%s %q now drives NetworkManager's %q.\n", con.good("✓"), name, nmName)
	con.printf("  %s\n", con.dim("Tip: keep other traffic off it with: nmcli connection modify \""+nmName+"\" ipv4.never-default yes ipv6.never-default yes"))
	return nil
}

func vpnDown(s *core.Session, name string) error {
	it, err := s.Book.FindVPN(name)
	if err != nil {
		return &userError{fmt.Sprintf("No VPN profile named %q.", name), "List them with: srt vpn ls"}
	}
	drv, err := vpn.For(it.Value.Kind)
	if err != nil {
		return err
	}
	if err := drv.Down(context.Background(), it.Value.Run()); err != nil {
		return err
	}
	s.Log.Info("vpn", "", it.Value.Name+" stopped by you")
	con.printf("%s %s is down.\n", con.good("✓"), it.Value.Name)
	return nil
}

func vpnRemove(s *core.Session, name string) error {
	it, err := s.Book.FindVPN(name)
	if err != nil {
		return &userError{fmt.Sprintf("No VPN profile named %q.", name), "List them with: srt vpn ls"}
	}
	ok, err := con.yes(fmt.Sprintf("Delete the VPN profile %q? (NetworkManager keeps its copy.)", it.Value.Name), false)
	if err != nil || !ok {
		return err
	}
	if err := s.Book.RemoveVPN(it.ID); err != nil {
		return &userError{err.Error() + ".", ""}
	}
	con.printf("%s Deleted %q.\n", con.good("✓"), it.Value.Name)
	return nil
}
