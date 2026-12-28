//go:build desktop

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"
	"time"

	"srtstudio/internal/servers"
)

// Files follows the terminal's folder (requirement F9). Each tab's shell gets LC_RC_TAB=<tab id> in
// its environment; Files finds that process on the server once, then reads the folder of whatever
// runs in front in the terminal (the shell, or a shell started inside it) from /proc. Nothing is
// typed into the terminal for it. Servers without /proc, or that don't pass LC_* variables on, can
// still say their folder with OSC 7, which the window reads from the terminal itself.

const tabEnv = "LC_RC_TAB"

// shq quotes a path for a POSIX shell. A leading ~/ stays outside the quotes so the shell expands it.
func shq(p string) string {
	q := func(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
	switch {
	case p == "~":
		return "~"
	case strings.HasPrefix(p, "~/"):
		return "~/" + q(p[2:])
	}
	return q(p)
}

// startLine is what a new shell runs first: the server's start folder, then its command after
// login. A leading space keeps them out of the shell's history (HISTCONTROL=ignorespace, Ubuntu's
// default).
func startLine(s *servers.Server) string {
	var b strings.Builder
	if d := strings.TrimSpace(s.StartDir); d != "" {
		b.WriteString(" cd -- " + shq(d) + "\n")
	}
	if c := strings.TrimSpace(s.Command); c != "" {
		b.WriteString(" " + c + "\n")
	}
	return b.String()
}

// TermFolder is the folder of the terminal in a tab, on its server. "" when it can't be told.
func (a *App) TermFolder(tabID string) (string, error) {
	if _, err := a.unlocked(); err != nil {
		return "", err
	}
	tb := a.terms.get(tabID)
	if tb == nil {
		return "", errors.New("That tab is closed.")
	}
	tb.mu.Lock()
	lease, pid := tb.lease, tb.shPID
	tb.mu.Unlock()
	if lease == nil || lease.Conn.Client.Dropped() {
		return "", nil
	}
	c, err := lease.SFTP()
	if err != nil {
		return "", nil
	}
	if pid < 0 {
		return "", nil // looked before: this server doesn't say
	}
	if pid == 0 {
		ctx, cancel := context.WithTimeout(a.ctx, 8*time.Second)
		pid = findShell(ctx, lease.Conn.Client.Output, tabID)
		cancel()
		if pid == 0 {
			pid = -1
		}
		tb.mu.Lock()
		if tb.lease == lease {
			tb.shPID = pid
		}
		tb.mu.Unlock()
		if pid < 0 {
			return "", nil
		}
	}
	// the process in front: a shell started inside the tab's shell (bash, sudo -s) counts too
	front := pid
	if f, err := c.Open(fmt.Sprintf("/proc/%d/stat", pid)); err == nil {
		b, _ := io.ReadAll(io.LimitReader(f, 4096))
		f.Close()
		if fg := tpgid(string(b)); fg > 0 {
			front = fg
		}
	} else {
		tb.mu.Lock()
		if tb.lease == lease {
			tb.shPID = 0 // the shell ended (a new one after a reconnect): look again next time
		}
		tb.mu.Unlock()
		return "", nil
	}
	for _, p := range []int{front, pid} {
		if dir, err := c.ReadLink(fmt.Sprintf("/proc/%d/cwd", p)); err == nil && path.IsAbs(dir) {
			return strings.TrimSuffix(dir, " (deleted)"), nil
		}
	}
	return "", nil
}

// findShell finds the tab's shell on the server: of the processes marked with the tab's id, the one
// whose parent isn't marked.
func findShell(ctx context.Context, run func(context.Context, string, int) ([]byte, error), tabID string) int {
	if len(tabID) != 16 || strings.Trim(tabID, "0123456789abcdef") != "" {
		return 0
	}
	cmd := `for f in $(grep -lsz '^` + tabEnv + `=` + tabID + `$' /proc/[0-9]*/environ); do p=${f#/proc/}; p=${p%/environ}; ` +
		`echo "$p $(sed 's/.*) //' /proc/$p/stat 2>/dev/null | cut -d' ' -f2)"; done`
	out, _ := run(ctx, cmd, 64<<10)
	marked := map[int]int{}
	for _, line := range strings.Split(string(out), "\n") {
		fs := strings.Fields(line)
		if len(fs) != 2 {
			continue
		}
		p, e1 := strconv.Atoi(fs[0])
		pp, e2 := strconv.Atoi(fs[1])
		if e1 == nil && e2 == nil {
			marked[p] = pp
		}
	}
	best := 0
	for p, pp := range marked {
		if _, ok := marked[pp]; !ok && (best == 0 || p < best) {
			best = p
		}
	}
	return best
}

// tpgid reads the terminal's foreground process group from /proc/PID/stat: the 6th field after the
// program's name, which is in brackets and may hold spaces.
func tpgid(stat string) int {
	i := strings.LastIndex(stat, ")")
	if i < 0 {
		return 0
	}
	fs := strings.Fields(stat[i+1:])
	if len(fs) < 6 {
		return 0
	}
	n, _ := strconv.Atoi(fs[5])
	return n
}
