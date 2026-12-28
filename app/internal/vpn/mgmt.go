package vpn

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"
)

// mgmt talks to one openvpn process over its management interface (127.0.0.1, with a password
// given on openvpn's stdin). It gives the login when openvpn asks for it, asks the person for
// codes, and follows the state. The connection stays open while the VPN runs: openvpn is started
// with management-signal and remap-usr1 SIGTERM, so it stops when the app lets go of it.
type mgmt struct {
	conn net.Conn
	r    *bufio.Reader

	mu    sync.Mutex
	state string   // CONNECTING, WAIT, AUTH, GET_CONFIG, ASSIGN_IP, CONNECTED, RECONNECTING, EXITING
	logs  []string // openvpn's last log lines, for errors
	done  chan struct{}
	err   error // why it ended

	following bool // follow reads the connection (after CONNECTED)

	pending *[2]string // the login to give next (after a code was asked for)
}

// dialMgmt connects and gives the password; openvpn listens once it has read its options.
func dialMgmt(ctx context.Context, addr, password string) (*mgmt, error) {
	var c net.Conn
	var err error
	for {
		d := net.Dialer{Timeout: 2 * time.Second}
		if c, err = d.DialContext(ctx, "tcp", addr); err == nil {
			break
		}
		select {
		case <-ctx.Done():
			return nil, err
		case <-time.After(200 * time.Millisecond):
		}
	}
	m := &mgmt{conn: c, r: bufio.NewReader(c), done: make(chan struct{})}
	stop := context.AfterFunc(ctx, func() { c.SetDeadline(time.Now()) })
	defer stop()
	// "ENTER PASSWORD:" comes without a newline
	buf := make([]byte, 0, 32)
	for !strings.Contains(string(buf), "ENTER PASSWORD:") {
		b, err := m.r.ReadByte()
		if err != nil {
			c.Close()
			return nil, err
		}
		buf = append(buf, b)
		if len(buf) > 64 {
			buf = buf[len(buf)-32:]
		}
	}
	if _, err := fmt.Fprintf(c, "%s\n", password); err != nil {
		c.Close()
		return nil, err
	}
	line, err := m.r.ReadString('\n')
	if err != nil || !strings.HasPrefix(line, "SUCCESS") {
		c.Close()
		return nil, errors.New("the management password wasn't taken")
	}
	return m, nil
}

// quote is a string for a management command: in double quotes, with \ and " escaped.
func quote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

func (m *mgmt) send(cmd string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, err := fmt.Fprintf(m.conn, "%s\n", cmd)
	return err
}

// errWrongLogin is the server refusing this login.
var errWrongLogin = errors.New("the VPN server refused the login")

// UpLimit is how long openvpn may take to connect, not counting the time the person takes to
// answer a question (a code): openvpn keeps trying a server it can't reach, so up gives up.
var UpLimit = 90 * time.Second

// errSlow is openvpn not connecting within UpLimit.
var errSlow = errors.New("openvpn didn't connect in time")

// up releases openvpn's hold and answers its questions until it is connected, it fails, or ctx
// ends. Afterwards a reader goroutine follows the state until the process ends (m.done).
func (m *mgmt) up(ctx context.Context, l Login, ask Asker) error {
	stop := context.AfterFunc(ctx, func() { m.conn.SetReadDeadline(time.Now()) })
	defer stop()
	// limit (again) gives openvpn UpLimit from now; a cancel that came first still wins
	limit := func() error {
		m.conn.SetReadDeadline(time.Now().Add(UpLimit))
		return ctx.Err()
	}
	if err := limit(); err != nil {
		return err
	}
	if ask != nil {
		ask = askUntil(ctx, ask)
	}
	for _, c := range []string{"log on", "state on", "hold release"} {
		if err := m.send(c); err != nil {
			return err
		}
	}
	tries := 0
	for {
		line, err := m.r.ReadString('\n')
		if err != nil {
			var ne net.Error
			switch {
			case ctx.Err() != nil:
				return ctx.Err()
			case errors.As(err, &ne) && ne.Timeout():
				return errSlow
			}
			return fmt.Errorf("openvpn ended: %w", err)
		}
		line = strings.TrimRight(line, "\r\n")
		m.note(line)
		switch {
		case strings.HasPrefix(line, ">STATE:"):
			if st := m.State(); st == "CONNECTED" {
				m.conn.SetReadDeadline(time.Time{})
				m.mu.Lock()
				m.following = true
				m.mu.Unlock()
				go m.follow()
				return nil
			} else if st == "EXITING" {
				return errors.New("openvpn stopped")
			}
		case strings.HasPrefix(line, ">FATAL:"):
			return errors.New(strings.TrimPrefix(line, ">FATAL:"))
		case strings.HasPrefix(line, ">INFOMSG:WEB_AUTH") || strings.HasPrefix(line, ">INFOMSG:OPEN_URL"):
			return &Error{Msg: "This VPN signs in through a web page (single sign-on).",
				Hint: "SRT Studio can't open that sign-in yet: start this VPN with OpenVPN Connect for now."}
		case strings.HasPrefix(line, ">PASSWORD:Verification Failed:"):
			if i := strings.Index(line, "CRV1:"); i >= 0 { // a dynamic challenge: the server asks for a code
				crv := strings.TrimRight(line[i+5:], "']")
				parts := strings.SplitN(crv, ":", 4) // flags:state_id:user_b64:text
				if len(parts) == 4 && ask != nil {
					code, err := ask(parts[3], !strings.Contains(parts[0], "E"))
					if err != nil {
						return err
					}
					if err := limit(); err != nil {
						return err
					}
					user := l.User
					if b, err := base64.StdEncoding.DecodeString(parts[2]); err == nil && len(b) > 0 {
						user = string(b)
					}
					m.pending = &[2]string{user, "CRV1::" + parts[1] + "::" + code}
					continue
				}
			}
			if strings.Contains(line, "'Auth'") {
				return errWrongLogin
			}
			return errors.New(strings.TrimPrefix(line, ">PASSWORD:"))
		case strings.HasPrefix(line, ">PASSWORD:Need 'Auth' username/password"):
			tries++
			if tries > 3 {
				return errWrongLogin
			}
			user, pass := l.User, l.Password
			if m.pending != nil {
				user, pass = m.pending[0], m.pending[1]
				m.pending = nil
			} else if i := strings.Index(line, " SC:"); i >= 0 { // a static challenge: password and a code
				sc := line[i+4:]
				flag, text, _ := strings.Cut(sc, ",")
				if ask == nil {
					return errors.New("the VPN asks for a code and nobody is there to answer")
				}
				code, err := ask(text, !strings.Contains(flag, "1"))
				if err != nil {
					return err
				}
				if err := limit(); err != nil {
					return err
				}
				pass = "SCRV1:" + base64.StdEncoding.EncodeToString([]byte(l.Password)) + ":" +
					base64.StdEncoding.EncodeToString([]byte(code))
			}
			if err := m.send("username \"Auth\" " + quote(user)); err != nil {
				return err
			}
			if err := m.send("password \"Auth\" " + quote(pass)); err != nil {
				return err
			}
		case strings.HasPrefix(line, ">PASSWORD:Need 'Private Key' password"):
			if ask == nil {
				return errors.New("the VPN's key has a passphrase and nobody is there to give it")
			}
			pp, err := ask("The VPN's private key passphrase", true)
			if err != nil {
				return err
			}
			if err := limit(); err != nil {
				return err
			}
			if err := m.send("password \"Private Key\" " + quote(pp)); err != nil {
				return err
			}
		case strings.HasPrefix(line, ">PASSWORD:Need 'HTTP Proxy'"):
			return &Error{Msg: "The VPN goes through a proxy that wants a login.", Hint: "SRT Studio can't give a proxy login yet."}
		}
	}
}

// askUntil makes ask end when ctx does, so a Down isn't held up by a question nobody answers. An
// answer that comes later is dropped.
func askUntil(ctx context.Context, ask Asker) Asker {
	type answer struct {
		s   string
		err error
	}
	return func(prompt string, secret bool) (string, error) {
		ch := make(chan answer, 1)
		go func() {
			s, err := ask(prompt, secret)
			ch <- answer{s, err}
		}()
		select {
		case a := <-ch:
			return a.s, a.err
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
}

// note keeps the state and the last log lines. Lines with a password are never kept.
func (m *mgmt) note(line string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case strings.HasPrefix(line, ">STATE:"):
		f := strings.Split(strings.TrimPrefix(line, ">STATE:"), ",")
		if len(f) > 1 {
			m.state = f[1]
		}
	case strings.HasPrefix(line, ">LOG:"):
		f := strings.SplitN(strings.TrimPrefix(line, ">LOG:"), ",", 3)
		msg := f[len(f)-1]
		m.logs = append(m.logs, msg)
		if len(m.logs) > 40 {
			m.logs = m.logs[len(m.logs)-40:]
		}
	}
}

// State is openvpn's last state.
func (m *mgmt) State() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state
}

// Logs is openvpn's last log lines.
func (m *mgmt) Logs() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return strings.Join(m.logs, "\n")
}

// follow reads until openvpn ends.
func (m *mgmt) follow() {
	for {
		line, err := m.r.ReadString('\n')
		if err != nil {
			m.mu.Lock()
			m.err = err
			m.state = "EXITING"
			m.mu.Unlock()
			close(m.done)
			return
		}
		m.note(strings.TrimRight(line, "\r\n"))
	}
}

// stop asks openvpn to end and waits a little for it: openvpn closes the connection as it ends.
// It is never called while up runs.
func (m *mgmt) stop() {
	_ = m.send("signal SIGTERM")
	m.mu.Lock()
	following := m.following
	m.mu.Unlock()
	if following {
		select {
		case <-m.done:
		case <-time.After(5 * time.Second):
		}
	} else { // a start that failed: nobody reads, so read here until the end
		m.conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		for {
			line, err := m.r.ReadString('\n')
			if err != nil {
				break
			}
			m.note(strings.TrimRight(line, "\r\n"))
		}
	}
	m.conn.Close()
}
