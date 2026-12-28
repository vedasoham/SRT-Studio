package sshx

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

type prompter struct {
	mu      sync.Mutex
	trust   bool
	answers map[string]string
	asked   []string
	trusted int
}

func (p *prompter) Ask(q string, echo bool) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.asked = append(p.asked, q)
	for k, v := range p.answers {
		if strings.Contains(q, k) {
			return v, nil
		}
	}
	return "", errors.New("no answer")
}

func (p *prompter) TrustNewKey(host, typ, fp string) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.trusted++
	return p.trust, nil
}

type server struct {
	host, port string
	mu         sync.Mutex
	cols, rows uint32
	env        map[string]string
}

var (
	bobKey  ed25519.PrivateKey
	bobPub  ssh.PublicKey
	edHost  ssh.Signer
	rsaHost ssh.Signer
)

func init() {
	_, bobKey, _ = ed25519.GenerateKey(rand.Reader)
	bobPub, _ = ssh.NewPublicKey(bobKey.Public())
	_, hk, _ := ed25519.GenerateKey(rand.Reader)
	edHost, _ = ssh.NewSignerFromKey(hk)
	rk, _ := rsa.GenerateKey(rand.Reader, 2048)
	rsaHost, _ = ssh.NewSignerFromKey(rk)
}

func codeCB(c ssh.ConnMetadata, ch ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
	a, err := ch("", "Two-step check", []string{"Verification code: "}, []bool{false})
	if err == nil && len(a) == 1 && a[0] == "123456" {
		return nil, nil
	}
	return nil, errors.New("bad code")
}

func serverConfig(hostKeys ...ssh.Signer) *ssh.ServerConfig {
	c := &ssh.ServerConfig{
		PasswordCallback: func(c ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
			switch {
			case c.User() == "alice" && string(p) == "right password":
				return nil, nil
			case c.User() == "carol" && string(p) == "carol pw": // then a one-time code
				return nil, &ssh.PartialSuccessError{Next: ssh.ServerAuthCallbacks{KeyboardInteractiveCallback: codeCB}}
			}
			return nil, errors.New("denied")
		},
		PublicKeyCallback: func(c ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
			if c.User() == "bob" && bytes.Equal(k.Marshal(), bobPub.Marshal()) {
				return nil, nil
			}
			return nil, errors.New("denied")
		},
		KeyboardInteractiveCallback: func(c ssh.ConnMetadata, ch ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
			if c.User() != "dave" { // a PAM-style server: the password comes as a question
				return nil, errors.New("denied")
			}
			a, err := ch("", "", []string{"Password: "}, []bool{false})
			if err == nil && len(a) == 1 && a[0] == "dave pw" {
				return nil, nil
			}
			return nil, errors.New("denied")
		},
	}
	for _, k := range hostKeys {
		c.AddHostKey(k)
	}
	return c
}

func startServer(t *testing.T, conf *ssh.ServerConfig) *server {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	h, p, _ := net.SplitHostPort(ln.Addr().String())
	s := &server{host: h, port: p, env: map[string]string{}}
	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			go s.serve(nc, conf)
		}
	}()
	return s
}

func (s *server) serve(nc net.Conn, conf *ssh.ServerConfig) {
	sc, chans, reqs, err := ssh.NewServerConn(nc, conf)
	if err != nil {
		nc.Close()
		return
	}
	defer sc.Close()
	go ssh.DiscardRequests(reqs)
	for nch := range chans {
		if nch.ChannelType() == "direct-tcpip" { // a jump host: go on to another address
			var d struct {
				Host     string
				Port     uint32
				OrigHost string
				OrigPort uint32
			}
			if ssh.Unmarshal(nch.ExtraData(), &d) != nil {
				nch.Reject(ssh.ConnectionFailed, "bad request")
				continue
			}
			tc, err := net.Dial("tcp", net.JoinHostPort(d.Host, strconv.Itoa(int(d.Port))))
			if err != nil {
				nch.Reject(ssh.ConnectionFailed, "connect failed (Connection refused)")
				continue
			}
			ch, reqs2, err := nch.Accept()
			if err != nil {
				tc.Close()
				continue
			}
			go ssh.DiscardRequests(reqs2)
			go func() { io.Copy(ch, tc); ch.CloseWrite() }()
			go func() { io.Copy(tc, ch); tc.Close() }()
			continue
		}
		if nch.ChannelType() != "session" {
			nch.Reject(ssh.UnknownChannelType, "")
			continue
		}
		ch, creqs, err := nch.Accept()
		if err != nil {
			return
		}
		go func() {
			for r := range creqs {
				switch r.Type {
				case "env":
					var kv struct{ K, V string }
					ssh.Unmarshal(r.Payload, &kv)
					s.mu.Lock()
					s.env[kv.K] = kv.V
					s.mu.Unlock()
					r.Reply(true, nil)
				case "pty-req":
					r.Reply(true, nil)
				case "window-change":
					var wc struct{ W, H, PW, PH uint32 }
					ssh.Unmarshal(r.Payload, &wc)
					s.mu.Lock()
					s.cols, s.rows = wc.W, wc.H
					s.mu.Unlock()
				case "shell":
					r.Reply(true, nil)
					go func() {
						io.WriteString(ch, "hello from test\r\n")
						buf := make([]byte, 256)
						for {
							n, err := ch.Read(buf)
							if err != nil {
								return
							}
							if bytes.Contains(buf[:n], []byte("exit")) {
								ch.SendRequest("exit-status", false, ssh.Marshal(struct{ C uint32 }{0}))
								ch.Close()
								return
							}
							ch.Write(buf[:n])
						}
					}()
				default:
					r.Reply(false, nil)
				}
			}
		}()
	}
}

func (s *server) cfg(t *testing.T, l Login, p Prompter) Config {
	port, _ := strconv.Atoi(s.port)
	return Config{Host: s.host, Port: port, Login: l, Prompter: p, Timeout: 5 * time.Second,
		KnownHosts: filepath.Join(t.TempDir(), "known_hosts")}
}

func stepOf(err error) Step {
	var se *StepError
	if errors.As(err, &se) {
		return se.Step
	}
	return ""
}

func TestNewHostKeyIsAskedOnceAndSavedHashed(t *testing.T) {
	s := startServer(t, serverConfig(edHost))
	p := &prompter{trust: true}
	cfg := s.cfg(t, Login{User: "alice", Password: "right password"}, p)
	c, err := Dial(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	if p.trusted != 1 {
		t.Fatalf("asked %d times", p.trusted)
	}
	b, _ := os.ReadFile(cfg.KnownHosts)
	if !strings.HasPrefix(string(b), "|1|") || strings.Contains(string(b), s.host) {
		t.Fatalf("known_hosts line not hashed: %s", b)
	}
	c, err = Dial(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	if p.trusted != 1 {
		t.Fatal("asked again for a known key")
	}
}

func TestRefusedAndChangedHostKey(t *testing.T) {
	s := startServer(t, serverConfig(edHost))
	cfg := s.cfg(t, Login{User: "alice", Password: "right password"}, &prompter{trust: false})
	if _, err := Dial(context.Background(), cfg); stepOf(err) != StepHostKey {
		t.Fatalf("refused key: %v", err)
	}
	// known_hosts holds another key for this address: a changed key blocks the login, no question asked
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	op, _ := ssh.NewPublicKey(other.Public())
	os.WriteFile(cfg.KnownHosts, []byte(knownhosts.Line([]string{net.JoinHostPort(s.host, s.port)}, op)+"\n"), 0o600)
	p := &prompter{trust: true}
	cfg.Prompter = p
	_, err := Dial(context.Background(), cfg)
	if stepOf(err) != StepHostKey || !strings.Contains(err.Error(), "changed") || p.trusted != 0 {
		t.Fatalf("changed key: %v (asked %d)", err, p.trusted)
	}
	// revoked
	os.WriteFile(cfg.KnownHosts, []byte("@revoked * "+strings.TrimSpace(string(ssh.MarshalAuthorizedKey(edHost.PublicKey())))+"\n"), 0o600)
	if _, err := Dial(context.Background(), cfg); stepOf(err) != StepHostKey || !strings.Contains(err.Error(), "revoked") {
		t.Fatalf("revoked key: %v", err)
	}
}

// A server with an RSA and an Ed25519 key, of which we know only the RSA one: the client must ask
// for RSA instead of taking the Ed25519 key for a changed one.
func TestKnownKeyTypeIsAskedFor(t *testing.T) {
	s := startServer(t, serverConfig(edHost, rsaHost))
	cfg := s.cfg(t, Login{User: "alice", Password: "right password"}, &prompter{})
	os.WriteFile(cfg.KnownHosts, []byte(knownhosts.Line([]string{net.JoinHostPort(s.host, s.port)}, rsaHost.PublicKey())+"\n"), 0o600)
	c, err := Dial(context.Background(), cfg)
	if err != nil {
		t.Fatalf("known RSA key: %v", err)
	}
	c.Close()
}

func trusted(t *testing.T, s *server, l Login, p *prompter) Config {
	cfg := s.cfg(t, l, p)
	os.WriteFile(cfg.KnownHosts, []byte(knownhosts.Line([]string{net.JoinHostPort(s.host, s.port)}, edHost.PublicKey())+"\n"), 0o600)
	return cfg
}

func TestLogins(t *testing.T) {
	s := startServer(t, serverConfig(edHost))
	block, _ := ssh.MarshalPrivateKeyWithPassphrase(bobKey, "bob", []byte("key pass"))
	keyPEM := pem.EncodeToMemory(block)
	cases := []struct {
		name  string
		login Login
		p     *prompter
		ok    bool
		asked string
	}{
		{"password", Login{User: "alice", Password: "right password"}, &prompter{}, true, ""},
		{"wrong password", Login{User: "alice", Password: "nope"}, &prompter{}, false, ""},
		{"password asked", Login{User: "alice"}, &prompter{answers: map[string]string{"Password for alice": "right password"}}, true, "Password for alice"},
		{"key with passphrase", Login{User: "bob", Method: MethodKey, Key: keyPEM, Passphrase: "key pass"}, &prompter{}, true, ""},
		{"passphrase asked", Login{User: "bob", Method: MethodKey, Key: keyPEM}, &prompter{answers: map[string]string{"Passphrase": "key pass"}}, true, "Passphrase"},
		{"wrong passphrase", Login{User: "bob", Method: MethodKey, Key: keyPEM, Passphrase: "x"}, &prompter{}, false, ""},
		{"password then code", Login{User: "carol", Password: "carol pw"}, &prompter{answers: map[string]string{"Verification code": "123456"}}, true, "Verification code"},
		{"code not given", Login{User: "carol", Password: "carol pw"}, &prompter{}, false, "Verification code"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cl, err := Dial(context.Background(), trusted(t, s, c.login, c.p))
			if c.ok != (err == nil) {
				t.Fatalf("ok=%v err=%v", c.ok, err)
			}
			if err == nil {
				cl.Close()
			} else if stepOf(err) != StepLogin {
				t.Fatalf("step %q: %v", stepOf(err), err)
			}
			if c.asked != "" && (len(c.p.asked) == 0 || !strings.Contains(strings.Join(c.p.asked, "|"), c.asked)) {
				t.Fatalf("not asked %q: %v", c.asked, c.p.asked)
			}
			if c.asked == "" && len(c.p.asked) > 0 {
				t.Fatalf("asked %v", c.p.asked)
			}
		})
	}
}

// A PAM-style server offers no "password" method: the password comes as a keyboard-interactive
// question, and the saved password answers it without asking.
func TestPasswordAsAQuestion(t *testing.T) {
	conf := serverConfig(edHost)
	conf.PasswordCallback = nil
	s := startServer(t, conf)
	p := &prompter{}
	c, err := Dial(context.Background(), trusted(t, s, Login{User: "dave", Password: "dave pw"}, p))
	if err != nil || len(p.asked) > 0 {
		t.Fatalf("err=%v asked=%v", err, p.asked)
	}
	c.Close()
	_, err = Dial(context.Background(), trusted(t, s, Login{User: "dave", Password: "wrong"}, p))
	if stepOf(err) != StepLogin {
		t.Fatalf("wrong password: %v", err)
	}
}

func TestNetworkSteps(t *testing.T) {
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	p, _ := strconv.Atoi(port)
	ln.Close()
	if err := Probe(context.Background(), "127.0.0.1", p, time.Second); stepOf(err) != StepNetwork || !strings.Contains(err.Error(), "refused") {
		t.Fatalf("closed port: %v", err)
	}
	if err := Probe(context.Background(), "no-such-host.invalid", 22, time.Second); stepOf(err) != StepNetwork {
		t.Fatalf("bad name: %v", err)
	}
	// a port that isn't SSH
	web, _ := net.Listen("tcp", "127.0.0.1:0")
	defer web.Close()
	go func() {
		for {
			c, err := web.Accept()
			if err != nil {
				return
			}
			io.WriteString(c, "HTTP/1.1 400 Bad Request\r\n\r\n")
			c.Close()
		}
	}()
	_, wport, _ := net.SplitHostPort(web.Addr().String())
	wp, _ := strconv.Atoi(wport)
	_, err := Dial(context.Background(), Config{Host: "127.0.0.1", Port: wp, Login: Login{User: "x", Password: "y"},
		KnownHosts: filepath.Join(t.TempDir(), "kh"), Timeout: 3 * time.Second})
	if stepOf(err) != StepNetwork || !strings.Contains(err.Error(), "not as an SSH server") {
		t.Fatalf("web port: %v", err)
	}
}

func TestShell(t *testing.T) {
	s := startServer(t, serverConfig(edHost))
	c, err := Dial(context.Background(), trusted(t, s, Login{User: "alice", Password: "right password"}, &prompter{}))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	sh, err := c.Shell("xterm-256color", 120, 40, map[string]string{"LANG": "en_US.UTF-8"})
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 64)
	n, _ := io.ReadAtLeast(sh.Stdout, buf, len("hello from test"))
	if !strings.Contains(string(buf[:n]), "hello from test") {
		t.Fatalf("got %q", buf[:n])
	}
	io.WriteString(sh.Stdin, "ping")
	n, _ = io.ReadAtLeast(sh.Stdout, buf, 4)
	if string(buf[:n]) != "ping" {
		t.Fatalf("echo %q", buf[:n])
	}
	if err := sh.Resize(100, 30); err != nil {
		t.Fatal(err)
	}
	io.WriteString(sh.Stdin, "exit")
	if err := sh.Wait(); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cols != 100 || s.rows != 30 || s.env["LANG"] != "en_US.UTF-8" {
		t.Fatalf("size %dx%d env %v", s.cols, s.rows, s.env)
	}
}

func TestThroughAJumpHost(t *testing.T) {
	jump := startServer(t, serverConfig(edHost))
	target := startServer(t, serverConfig(edHost))
	jc, err := Dial(context.Background(), trusted(t, jump, Login{User: "alice", Password: "right password"}, &prompter{}))
	if err != nil {
		t.Fatal(err)
	}
	defer jc.Close()
	cfg := trusted(t, target, Login{User: "alice", Password: "right password"}, &prompter{})
	cfg.Via = func(ctx context.Context, addr string) (net.Conn, error) { return jc.DialContext(ctx, "tcp", addr) }
	c, err := Dial(context.Background(), cfg)
	if err != nil {
		t.Fatalf("through the jump host: %v", err)
	}
	sess, err := c.NewSession()
	if err != nil {
		t.Fatalf("no session through the jump host: %v", err)
	}
	sess.Close()
	c.Close()

	// a target that never answers times out, though the jump host's channel has no deadlines
	silent, _ := net.Listen("tcp", "127.0.0.1:0")
	defer silent.Close()
	go func() {
		for {
			nc, err := silent.Accept()
			if err != nil {
				return
			}
			defer nc.Close()
		}
	}()
	h, p, _ := net.SplitHostPort(silent.Addr().String())
	port, _ := strconv.Atoi(p)
	cfg2 := Config{Host: h, Port: port, Login: Login{User: "alice", Password: "x"}, Prompter: &prompter{}, Timeout: 700 * time.Millisecond,
		KnownHosts: filepath.Join(t.TempDir(), "known_hosts"),
		Via:        func(ctx context.Context, addr string) (net.Conn, error) { return jc.DialContext(ctx, "tcp", addr) }}
	start := time.Now()
	if _, err := Dial(context.Background(), cfg2); err == nil {
		t.Fatal("a silent target logged in")
	} else if stepOf(err) != StepNetwork {
		t.Fatalf("silent target: step %q (%v)", stepOf(err), err)
	}
	if time.Since(start) > 5*time.Second {
		t.Fatal("the handshake through the jump host didn't time out")
	}
}

func TestDialHostKeepsTheNameForTheHostKey(t *testing.T) {
	s := startServer(t, serverConfig(edHost))
	p := &prompter{trust: true}
	cfg := s.cfg(t, Login{User: "alice", Password: "right password"}, p)
	cfg.Host, cfg.DialHost = "db.office.invalid", s.host // the name only a hosts-file line would know
	c, err := Dial(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	port, _ := strconv.Atoi(s.port)
	if k, _ := KnownKeys(cfg.KnownHosts, "db.office.invalid", port); len(k) != 1 {
		t.Fatal("the key isn't saved under the name:", k)
	}
	if k, _ := KnownKeys(cfg.KnownHosts, s.host, port); len(k) != 0 {
		t.Fatal("the key is saved under the IP too")
	}
	// a second IP (through a VPN) for the same name: the same key, so no question
	if c, err = Dial(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	c.Close()
	if p.trusted != 1 {
		t.Fatal("asked again:", p.trusted)
	}
}
