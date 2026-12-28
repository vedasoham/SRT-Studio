//go:build desktop && linux

package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"syscall"

	"github.com/godbus/dbus/v5"

	"srtstudio/internal/core"
)

// ---- lock when the computer sleeps or the screen locks (requirement A7) ----

// watchLock calls lock("sleep") just before the computer sleeps, and lock("screen") when the screen
// locks. Best effort: without a bus (a container, say) it watches nothing.
func watchLock(ctx context.Context, lock func(why string)) {
	go watchSystemBus(ctx, lock)
	go watchSessionBus(ctx, lock)
}

// loginSession finds this login session in logind: by process, else the user's display session.
func loginSession(conn *dbus.Conn) dbus.ObjectPath {
	mgr := conn.Object("org.freedesktop.login1", "/org/freedesktop/login1")
	var p dbus.ObjectPath
	if mgr.Call("org.freedesktop.login1.Manager.GetSessionByPID", 0, uint32(os.Getpid())).Store(&p) == nil && p != "" {
		return p
	}
	// apps started from GNOME run in the user's own scope, outside the session: use its display session
	v, err := conn.Object("org.freedesktop.login1", "/org/freedesktop/login1/user/self").
		GetProperty("org.freedesktop.login1.User.Display")
	if err == nil {
		if pair, ok := v.Value().([]interface{}); ok && len(pair) == 2 {
			if path, ok := pair[1].(dbus.ObjectPath); ok && path != "/" {
				return path
			}
		}
	}
	if id := os.Getenv("XDG_SESSION_ID"); id != "" {
		if mgr.Call("org.freedesktop.login1.Manager.GetSession", 0, id).Store(&p) == nil {
			return p
		}
	}
	return ""
}

// inhibitSleep asks logind to hold the next sleep until the app has locked (a delay lock: logind
// waits at most InhibitDelayMaxSec, 5 s by default). It returns -1 when logind says no.
func inhibitSleep(conn *dbus.Conn) int {
	if !conn.SupportsUnixFDs() {
		return -1
	}
	var fd dbus.UnixFD
	err := conn.Object("org.freedesktop.login1", "/org/freedesktop/login1").Call("org.freedesktop.login1.Manager.Inhibit", 0,
		"sleep", "SRT Studio", "Lock before sleep", "delay").Store(&fd)
	if err != nil || fd < 0 {
		return -1
	}
	return int(fd)
}

func watchSystemBus(ctx context.Context, lock func(string)) {
	conn, err := dbus.ConnectSystemBus()
	if err != nil {
		return
	}
	defer conn.Close()
	held := inhibitSleep(conn) // without it the computer may sleep before the lock lands
	release := func() {
		if held >= 0 {
			_ = syscall.Close(held)
			held = -1
		}
	}
	defer release()
	_ = conn.AddMatchSignal(dbus.WithMatchInterface("org.freedesktop.login1.Manager"), dbus.WithMatchMember("PrepareForSleep"))
	sess := loginSession(conn)
	if sess != "" {
		_ = conn.AddMatchSignal(dbus.WithMatchObjectPath(sess), dbus.WithMatchInterface("org.freedesktop.login1.Session"),
			dbus.WithMatchMember("Lock"))
		_ = conn.AddMatchSignal(dbus.WithMatchObjectPath(sess), dbus.WithMatchInterface("org.freedesktop.DBus.Properties"),
			dbus.WithMatchMember("PropertiesChanged"))
	}
	ch := make(chan *dbus.Signal, 16)
	conn.Signal(ch)
	for {
		select {
		case <-ctx.Done():
			return
		case s, ok := <-ch:
			if !ok {
				return
			}
			switch s.Name {
			case "org.freedesktop.login1.Manager.PrepareForSleep":
				if len(s.Body) > 0 && s.Body[0] == true {
					lock("sleep")
					release() // locked: the computer can sleep now
				} else if held < 0 {
					held = inhibitSleep(conn) // awake again: hold the next sleep too
				}
			case "org.freedesktop.login1.Session.Lock":
				if s.Path == sess {
					lock("screen")
				}
			case "org.freedesktop.DBus.Properties.PropertiesChanged":
				if s.Path != sess || len(s.Body) < 2 || s.Body[0] != "org.freedesktop.login1.Session" {
					continue
				}
				if changed, ok := s.Body[1].(map[string]dbus.Variant); ok {
					if v, ok := changed["LockedHint"]; ok && v.Value() == true {
						lock("screen")
					}
				}
			}
		}
	}
}

func watchSessionBus(ctx context.Context, lock func(string)) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return
	}
	defer conn.Close()
	for _, iface := range []string{"org.gnome.ScreenSaver", "org.freedesktop.ScreenSaver"} {
		_ = conn.AddMatchSignal(dbus.WithMatchInterface(iface), dbus.WithMatchMember("ActiveChanged"))
	}
	ch := make(chan *dbus.Signal, 16)
	conn.Signal(ch)
	for {
		select {
		case <-ctx.Done():
			return
		case s, ok := <-ch:
			if !ok {
				return
			}
			if (s.Name == "org.gnome.ScreenSaver.ActiveChanged" || s.Name == "org.freedesktop.ScreenSaver.ActiveChanged") &&
				len(s.Body) > 0 && s.Body[0] == true {
				lock("screen")
			}
		}
	}
}

// ---- one window per data folder; a reset link goes to the window that is open ----

const (
	busIface = "local.remote_connect.Window"
	busPath  = dbus.ObjectPath("/local/remote_connect/Window")
)

// busName is per data folder, so a test or second profile never talks to your own window.
func busName() string {
	h := sha256.Sum256([]byte(core.DataDir()))
	return "local.remote_connect.w" + hex.EncodeToString(h[:6])
}

type linkServer struct{ open func(link string) }

// Open is called by a second start: it brings this window forward and hands over its link.
func (l linkServer) Open(link string) *dbus.Error {
	go l.open(link)
	return nil
}

// singleWindow makes this start the only window for its data folder. If another window has it, the
// link (if any) is handed over and handedOver is true: this start should end. open receives links
// from later starts.
func singleWindow(link string, open func(link string)) (handedOver bool) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return false // no session bus: just run
	}
	if err := conn.Export(linkServer{open}, busPath, busIface); err != nil {
		conn.Close()
		return false
	}
	reply, err := conn.RequestName(busName(), dbus.NameFlagDoNotQueue)
	if err != nil {
		conn.Close()
		return false
	}
	if reply == dbus.RequestNameReplyExists {
		err := conn.Object(busName(), busPath).Call(busIface+".Open", 0, link).Err
		conn.Close()
		return err == nil
	}
	return false // keep conn open: it holds the name for the life of the app
}
