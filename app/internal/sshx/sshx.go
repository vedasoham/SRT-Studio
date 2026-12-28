// Package sshx opens SSH connections the way Figure 3 of the requirements describes: a TCP probe,
// the SSH handshake with the host key checked against ~/.ssh/known_hosts (shared with plain ssh),
// then the login. Every failure is a *StepError that names its step and what to do.
package sshx

import (
	"context"
	"crypto/ed25519"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// Step names a step of opening a server.
type Step string

const (
	StepVPN     Step = "VPN"
	StepAddress Step = "Address"
	StepNetwork Step = "Network"
	StepHostKey Step = "Host key"
	StepLogin   Step = "Login"
	StepShell   Step = "Terminal"
)

func (s Step) String() string { return string(s) }

// Source is the log source of a step.
func (s Step) Source() string {
	switch s {
	case StepVPN:
		return "vpn"
	case StepShell:
		return "ssh"
	}
	return "ssh"
}

// StepError is a failure in one step, in plain words, with a fix.
type StepError struct {
	Step Step
	Msg  string // what happened
	Hint string // what to do
	Err  error  // the error underneath, for the log
}

func (e *StepError) Error() string { return e.Msg }
func (e *StepError) Unwrap() error { return e.Err }

// Prompter answers what only the person can answer. Nothing it returns is saved.
type Prompter interface {
	// Ask shows a question from the server (a one-time code, a passphrase). echo is false for secrets.
	Ask(question string, echo bool) (string, error)
	// TrustNewKey shows a host key never seen before. Saying yes saves it to known_hosts.
	TrustNewKey(host, keyType, fingerprint string) (bool, error)
}

// Login methods (the same names as package servers uses).
const (
	MethodPassword = "password"
	MethodKey      = "key"
	MethodPrompts  = "prompts"
)

// Login is how to log in.
type Login struct {
	User       string
	Method     string
	Password   string // may be empty: then it is asked
	Key        []byte // PEM, for MethodKey
	Passphrase string // may be empty: then it is asked if the key needs one
}

// Config describes one connection.
type Config struct {
	Host       string // the name the host key is saved under, and the address unless DialHost is set
	DialHost   string // the address to connect to, when Host is a name only the app knows (M9)
	Port       int    // 0 means 22
	Login      Login
	KnownHosts string // default ~/.ssh/known_hosts
	Prompter   Prompter
	Timeout    time.Duration // for the handshake and login, not counting time spent answering prompts; default 20 s
	KeepAlive  time.Duration // default 30 s; negative: none (a drop is then noticed only when a write fails)
	Legacy     bool          // allow old algorithms, for old servers
	// HostKeyOK is told when the host key passed: known before, or new and trusted just now.
	HostKeyOK func(keyType, fingerprint string, isNew bool)
	// Via, when set, opens the TCP link instead of this computer: through a jump host's connection.
	Via func(ctx context.Context, addr string) (net.Conn, error)
}

// DefaultKnownHosts is ~/.ssh/known_hosts.
func DefaultKnownHosts() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".ssh", "known_hosts")
}

func portOr22(p int) int {
	if p == 0 {
		return 22
	}
	return p
}

// Probe checks that host:port answers (the "Check that host:port answers" step; 2 s by default).
func Probe(ctx context.Context, host string, port int, timeout time.Duration) error {
	if timeout == 0 {
		timeout = 2 * time.Second
	}
	d := net.Dialer{Timeout: timeout}
	c, err := d.DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(portOr22(port))))
	if err != nil {
		return networkError(host, portOr22(port), timeout, err)
	}
	c.Close()
	return nil
}

func networkError(host string, port int, timeout time.Duration, err error) *StepError {
	e := &StepError{Step: StepNetwork, Err: err}
	var dnsErr *net.DNSError
	var nerr net.Error
	switch {
	case errors.As(err, &dnsErr):
		e.Msg = fmt.Sprintf("Can't find %s: the name doesn't resolve.", host)
		e.Hint = "Check the hostname. If it's an inside name, start its VPN first."
	case errors.Is(err, syscall.ECONNREFUSED):
		e.Msg = fmt.Sprintf("Host not answering on port %d: %s refused the connection.", port, host)
		e.Hint = "The machine is up but nothing listens on that port. Check the port."
	case errors.Is(err, syscall.EHOSTUNREACH) || errors.Is(err, syscall.ENETUNREACH):
		e.Msg = fmt.Sprintf("No route to %s.", host)
		e.Hint = "Check the route: does this server need a VPN? Is the address right?"
	case errors.As(err, &nerr) && nerr.Timeout():
		e.Msg = fmt.Sprintf("Host not answering: %s:%d didn't reply within %s.", host, port, timeout.Round(time.Second))
		e.Hint = "Check the route (is the VPN up?) or the address."
	default:
		e.Msg = fmt.Sprintf("Host not answering: %v.", err)
		e.Hint = "Check the route or the address."
	}
	return e
}

// ---- host keys ----

var probeKey = func() ssh.PublicKey {
	pub, _, _ := ed25519.GenerateKey(nil)
	k, _ := ssh.NewPublicKey(pub)
	return k
}()

type hostChecker struct {
	path    string
	cb      ssh.HostKeyCallback
	p       Prompter
	checked atomic.Bool
	problem *StepError
	pause   func(func() error) error
	key     ssh.PublicKey // the key the server showed
	ok      func(keyType, fingerprint string, isNew bool)
}

func newHostChecker(path string, p Prompter) (*hostChecker, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_RDONLY|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	f.Close()
	cb, err := knownhosts.New(path)
	if err != nil {
		return nil, err
	}
	return &hostChecker{path: path, cb: cb, p: p}, nil
}

// algorithms lists the host key algorithms of the keys known for addr, so the server is asked for
// one of those (otherwise a server with several keys might show one we don't know and look changed).
func (h *hostChecker) algorithms(addr string) []string {
	var ke *knownhosts.KeyError
	if err := h.cb(addr, &net.TCPAddr{IP: net.IPv4zero}, probeKey); !errors.As(err, &ke) {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, w := range ke.Want {
		algos := []string{w.Key.Type()}
		if w.Key.Type() == ssh.KeyAlgoRSA {
			algos = []string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSA}
		}
		for _, a := range algos {
			if !seen[a] {
				seen[a] = true
				out = append(out, a)
			}
		}
	}
	return out
}

func (h *hostChecker) check(hostname string, remote net.Addr, key ssh.PublicKey) error {
	h.checked.Store(true)
	h.key = key
	err := h.cb(hostname, remote, key)
	if err == nil {
		if h.ok != nil {
			h.ok(key.Type(), ssh.FingerprintSHA256(key), false)
		}
		return nil
	}
	fp := ssh.FingerprintSHA256(key)
	var re *knownhosts.RevokedError
	if errors.As(err, &re) {
		h.problem = &StepError{StepHostKey, "This server's host key is marked as revoked in known_hosts. The login stopped.",
			"Don't log in. Ask the server's admin.", err}
		return h.problem
	}
	var ke *knownhosts.KeyError
	if !errors.As(err, &ke) {
		return err
	}
	if len(ke.Want) > 0 {
		w := ke.Want[0]
		h.problem = &StepError{StepHostKey,
			fmt.Sprintf("The host key of %s has changed. SRT Studio stopped the login.", hostname),
			fmt.Sprintf("Known: %s %s (%s, line %d). Now: %s %s. This can mean someone is listening in between. "+
				"Compare the fingerprints with the server's admin (Keys & passwords › Known host keys) before you trust the new key.",
				w.Key.Type(), ssh.FingerprintSHA256(w.Key), w.Filename, w.Line, key.Type(), fp),
			&ChangedKey{Host: hostname, OldType: w.Key.Type(), OldFP: ssh.FingerprintSHA256(w.Key), NewType: key.Type(), NewFP: fp,
				NewKey: strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key))), Err: err}}
		return h.problem
	}
	if h.p == nil {
		h.problem = &StepError{StepHostKey, "This server's host key is new, and nobody is here to check it.", "Connect once from the app or a terminal.", err}
		return h.problem
	}
	var ok bool
	perr := h.pause(func() (e error) { ok, e = h.p.TrustNewKey(hostname, key.Type(), fp); return e })
	if perr != nil {
		h.problem = &StepError{StepHostKey, "The host key check was cancelled.", "", perr}
		return h.problem
	}
	if !ok {
		h.problem = &StepError{StepHostKey, "You didn't trust the server's host key, so the login stopped.",
			"Check the fingerprint with the server's admin, then connect again.", err}
		return h.problem
	}
	if err := h.add(hostname, key); err != nil {
		h.problem = &StepError{StepHostKey, "The host key couldn't be saved to known_hosts: " + err.Error(), "Check that ~/.ssh is yours and writable.", err}
		return h.problem
	}
	if h.ok != nil {
		h.ok(key.Type(), fp, true)
	}
	return nil
}

// add appends a hashed line, like ssh with HashKnownHosts yes.
func (h *hostChecker) add(hostname string, key ssh.PublicKey) error {
	f, err := os.OpenFile(h.path, os.O_RDWR|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	line := knownhosts.HashHostname(knownhosts.Normalize(hostname)) + " " +
		strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key))) + "\n"
	if fi, err := f.Stat(); err == nil && fi.Size() > 0 {
		last := make([]byte, 1)
		if _, err := f.ReadAt(last, fi.Size()-1); err == nil && last[0] != '\n' {
			line = "\n" + line
		}
	}
	_, err = f.WriteString(line)
	return err
}

// ---- login ----

func looksLikePassword(q string) bool { return strings.Contains(strings.ToLower(q), "password") }

func authMethods(l Login, ask func(string, bool) (string, error)) ([]ssh.AuthMethod, error) {
	usedPw := false
	ki := ssh.KeyboardInteractive(func(name, instruction string, questions []string, echos []bool) ([]string, error) {
		answers := make([]string, len(questions))
		for i, q := range questions {
			if !echos[i] && l.Password != "" && !usedPw && looksLikePassword(q) {
				answers[i], usedPw = l.Password, true
				continue
			}
			prompt := strings.TrimSpace(q)
			if in := strings.TrimSpace(instruction); in != "" {
				prompt = in + "\n" + prompt
			}
			a, err := ask(prompt, echos[i])
			if err != nil {
				return nil, err
			}
			answers[i] = a
		}
		return answers, nil
	})
	askPw := ssh.PasswordCallback(func() (string, error) {
		return ask(fmt.Sprintf("Password for %s:", l.User), false)
	})
	switch l.Method {
	case MethodKey:
		signer, err := loadSigner(l, ask)
		if err != nil {
			return nil, err
		}
		return []ssh.AuthMethod{ssh.PublicKeys(signer), ki}, nil
	case MethodPrompts:
		return []ssh.AuthMethod{ki, askPw}, nil
	default:
		if l.Password == "" {
			return []ssh.AuthMethod{ki, askPw}, nil
		}
		return []ssh.AuthMethod{ssh.PasswordCallback(func() (string, error) {
			usedPw = true // so keyboard-interactive doesn't send the same wrong password again
			return l.Password, nil
		}), ki}, nil
	}
}

func loadSigner(l Login, ask func(string, bool) (string, error)) (ssh.Signer, error) {
	s, err := ssh.ParsePrivateKey(l.Key)
	var pm *ssh.PassphraseMissingError
	if errors.As(err, &pm) {
		pass := l.Passphrase
		if pass == "" {
			if pass, err = ask("Passphrase for the SSH key:", false); err != nil {
				return nil, &StepError{StepLogin, "No passphrase was given for the SSH key.", "", err}
			}
		}
		s, err = ssh.ParsePrivateKeyWithPassphrase(l.Key, []byte(pass))
		if errors.Is(err, x509.IncorrectPasswordError) {
			return nil, &StepError{StepLogin, "The SSH key's passphrase is wrong.", "Fix the passphrase in this server's login.", err}
		}
	}
	if err != nil {
		return nil, &StepError{StepLogin, "The SSH key can't be read: " + err.Error(), "Choose another key file in this server's login.", err}
	}
	return s, nil
}

// ---- dial ----

// Client is an open connection. Terminal tabs, files and telemetry all run inside it.
type Client struct {
	*ssh.Client
	HostKeyType string // the server's host key, as checked against known_hosts
	HostKeyFP   string // its SHA-256 fingerprint
	done        chan struct{}
	once        sync.Once
	dropped     atomic.Bool
}

// Dial opens the connection: handshake, host key, login. The address should answer (see Probe).
func Dial(ctx context.Context, cfg Config) (*Client, error) {
	port := portOr22(cfg.Port)
	addr := net.JoinHostPort(cfg.Host, strconv.Itoa(port))
	dial := addr
	if cfg.DialHost != "" {
		dial = net.JoinHostPort(cfg.DialHost, strconv.Itoa(port))
	}
	timeout := cfg.Timeout
	if timeout == 0 {
		timeout = 20 * time.Second
	}
	path := cfg.KnownHosts
	if path == "" {
		path = DefaultKnownHosts()
	}
	hc, err := newHostChecker(path, cfg.Prompter)
	if err != nil {
		return nil, &StepError{StepHostKey, "The known_hosts file can't be read: " + err.Error(), "Check " + path + ".", err}
	}

	var conn net.Conn
	if cfg.Via != nil {
		c, err := cfg.Via(ctx, dial)
		if err != nil {
			return nil, err
		}
		conn = &timerConn{Conn: c}
	} else {
		d := net.Dialer{Timeout: timeout}
		c, err := d.DialContext(ctx, "tcp", dial)
		if err != nil {
			return nil, networkError(cfg.Host, port, timeout, err)
		}
		conn = c
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	// The deadline covers the handshake and login, but not the time the person spends answering.
	conn.SetDeadline(time.Now().Add(timeout))
	var promptMu sync.Mutex
	pause := func(f func() error) error {
		promptMu.Lock()
		defer promptMu.Unlock()
		conn.SetDeadline(time.Time{})
		defer conn.SetDeadline(time.Now().Add(timeout))
		return f()
	}
	hc.pause = pause
	hc.ok = cfg.HostKeyOK
	ask := func(q string, echo bool) (a string, err error) {
		if cfg.Prompter == nil {
			return "", errors.New("the server asked a question and nobody is here to answer it")
		}
		err = pause(func() (e error) { a, e = cfg.Prompter.Ask(q, echo); return e })
		return a, err
	}
	auth, err := authMethods(cfg.Login, ask)
	if err != nil {
		conn.Close()
		return nil, err
	}
	conf := &ssh.ClientConfig{
		User:              cfg.Login.User,
		Auth:              auth,
		HostKeyCallback:   hc.check,
		HostKeyAlgorithms: hc.algorithms(addr),
		Timeout:           timeout,
	}
	if cfg.Legacy {
		sup, old := ssh.SupportedAlgorithms(), ssh.InsecureAlgorithms()
		conf.KeyExchanges = append(sup.KeyExchanges, old.KeyExchanges...)
		conf.Ciphers = append(sup.Ciphers, old.Ciphers...)
		conf.MACs = append(sup.MACs, old.MACs...)
		if conf.HostKeyAlgorithms == nil {
			conf.HostKeyAlgorithms = append(sup.HostKeys, old.HostKeys...)
		}
	}
	c, chans, reqs, err := ssh.NewClientConn(conn, addr, conf)
	if err != nil {
		conn.Close()
		if ctx.Err() != nil {
			return nil, &StepError{StepLogin, "Cancelled.", "", ctx.Err()}
		}
		return nil, classify(err, hc, cfg)
	}
	conn.SetDeadline(time.Time{})
	cl := &Client{Client: ssh.NewClient(c, chans, reqs), done: make(chan struct{})}
	if hc.key != nil {
		cl.HostKeyType, cl.HostKeyFP = hc.key.Type(), ssh.FingerprintSHA256(hc.key)
	}
	every := cfg.KeepAlive
	if every == 0 {
		every = 30 * time.Second
	}
	if every > 0 {
		go cl.keepAlive(every)
	}
	go func() { // a connection that ends without Close (the server or the network ended it) dropped
		_ = cl.Client.Wait()
		select {
		case <-cl.done:
		default:
			cl.dropped.Store(true)
		}
	}()
	return cl, nil
}

// timerConn gives deadlines to a link that has none (an SSH channel through a jump host): when one
// passes, the link is closed and its reads and writes fail as timeouts.
type timerConn struct {
	net.Conn
	mu    sync.Mutex
	t     *time.Timer
	fired atomic.Bool
}

type timeoutError struct{}

func (timeoutError) Error() string   { return "i/o timeout" }
func (timeoutError) Timeout() bool   { return true }
func (timeoutError) Temporary() bool { return true }

func (c *timerConn) SetDeadline(t time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.t != nil {
		c.t.Stop()
		c.t = nil
	}
	if !t.IsZero() {
		c.t = time.AfterFunc(time.Until(t), func() { c.fired.Store(true); c.Conn.Close() })
	}
	return nil
}
func (c *timerConn) SetReadDeadline(t time.Time) error  { return c.SetDeadline(t) }
func (c *timerConn) SetWriteDeadline(t time.Time) error { return c.SetDeadline(t) }

func (c *timerConn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	if err != nil && c.fired.Load() {
		err = timeoutError{}
	}
	return n, err
}

func (c *timerConn) Write(b []byte) (int, error) {
	n, err := c.Conn.Write(b)
	if err != nil && c.fired.Load() {
		err = timeoutError{}
	}
	return n, err
}

func classify(err error, hc *hostChecker, cfg Config) error {
	if hc.problem != nil {
		return hc.problem
	}
	var se *StepError
	if errors.As(err, &se) {
		return se
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "unable to authenticate"):
		return &StepError{StepLogin, fmt.Sprintf("Login refused for %s.", cfg.Login.User),
			"Check the user and the password or key in this server's login.", err}
	case strings.Contains(msg, "no common algorithm for host key"):
		return &StepError{StepHostKey, "The server doesn't offer the kind of host key you trusted before.",
			"Its host key may have changed. Ask the server's admin before you remove the old key from known_hosts.", err}
	case strings.Contains(msg, "no common algorithm"):
		return &StepError{StepNetwork, "The server only speaks old SSH algorithms.",
			"Turn on Old algorithms in this server's settings.", err}
	case !hc.checked.Load():
		var nerr net.Error
		if errors.As(err, &nerr) && nerr.Timeout() {
			return &StepError{StepNetwork, fmt.Sprintf("%s answered, but the SSH handshake timed out.", cfg.Host),
				"Check that this port runs SSH, and the route.", err}
		}
		return &StepError{StepNetwork, fmt.Sprintf("%s answered, but not as an SSH server.", cfg.Host),
			"Check the port: does it run SSH?", err}
	}
	return &StepError{StepLogin, "Login failed: " + msg, "Check this server's login.", err}
}

func (c *Client) keepAlive(every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-c.done:
			return
		case <-t.C:
			res := make(chan error, 1)
			go func() { _, _, err := c.SendRequest("keepalive@openssh.com", true, nil); res <- err }()
			select {
			case err := <-res:
				if err != nil {
					c.drop()
					return
				}
			case <-time.After(max(every, 15*time.Second)):
				c.drop()
				return
			case <-c.done:
				return
			}
		}
	}
}

func (c *Client) drop() {
	c.dropped.Store(true)
	c.Client.Close()
}

// Dropped says the link went: the keep-alive got no answer, or the connection ended by itself.
func (c *Client) Dropped() bool { return c.dropped.Load() }

// Alive asks the server now (one keep-alive, up to timeout). No answer in time counts as a drop.
func (c *Client) Alive(timeout time.Duration) bool {
	if c.dropped.Load() {
		return false
	}
	res := make(chan error, 1)
	go func() { _, _, err := c.SendRequest("keepalive@openssh.com", true, nil); res <- err }()
	select {
	case err := <-res:
		if err == nil {
			return true
		}
	case <-time.After(timeout):
	case <-c.done:
		return false
	}
	select {
	case <-c.done: // closed by us meanwhile: not a drop
		return false
	default:
	}
	c.drop()
	return false
}

// Close closes the connection.
func (c *Client) Close() error {
	c.once.Do(func() { close(c.done) })
	return c.Client.Close()
}

// ---- terminal ----

// Shell is an interactive shell on a pseudo-terminal.
type Shell struct {
	sess   *ssh.Session
	Stdin  io.WriteCloser
	Stdout io.Reader
}

// Shell opens a terminal. env is sent too (servers may refuse names they don't accept).
func (c *Client) Shell(term string, cols, rows int, env map[string]string) (*Shell, error) {
	sess, err := c.NewSession()
	if err != nil {
		return nil, &StepError{StepShell, "The server didn't open a session: " + err.Error(), "", err}
	}
	for k, v := range env {
		_ = sess.Setenv(k, v)
	}
	modes := ssh.TerminalModes{ssh.ECHO: 1, ssh.TTY_OP_ISPEED: 115200, ssh.TTY_OP_OSPEED: 115200}
	if err := sess.RequestPty(term, rows, cols, modes); err != nil {
		sess.Close()
		return nil, &StepError{StepShell, "The server refused a terminal: " + err.Error(), "", err}
	}
	stdin, _ := sess.StdinPipe()
	stdout, _ := sess.StdoutPipe()
	sess.Stderr = nil // with a terminal, the server sends everything on stdout
	if err := sess.Shell(); err != nil {
		sess.Close()
		return nil, &StepError{StepShell, "The server didn't start a shell: " + err.Error(), "", err}
	}
	return &Shell{sess: sess, Stdin: stdin, Stdout: stdout}, nil
}

// Resize tells the server the terminal's new size.
func (s *Shell) Resize(cols, rows int) error { return s.sess.WindowChange(rows, cols) }

// Wait waits for the shell to end. A nil error or an *ssh.ExitError means it ended normally.
func (s *Shell) Wait() error { return s.sess.Wait() }

// Close ends the shell.
func (s *Shell) Close() error { return s.sess.Close() }

// Output runs a short command on the server (no terminal) and returns what it printed, at most
// limit bytes. The command is cut off when ctx ends.
func (c *Client) Output(ctx context.Context, cmd string, limit int) ([]byte, error) {
	sess, err := c.NewSession()
	if err != nil {
		return nil, err
	}
	defer sess.Close()
	out, _ := sess.StdoutPipe()
	if err := sess.Start(cmd); err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { sess.Close() })
	defer stop()
	b, rerr := io.ReadAll(io.LimitReader(out, int64(limit)))
	if len(b) >= limit {
		sess.Close() // enough: the rest would only fill the channel
		return b, nil
	}
	werr := sess.Wait()
	if ctx.Err() != nil {
		return b, ctx.Err()
	}
	if rerr != nil {
		return b, rerr
	}
	return b, werr
}
