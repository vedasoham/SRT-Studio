package mail

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	netmail "net/mail"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	testUser = "you@example.com"
	testPass = "Correct-Horse-9-Battery"
)

// ---- certificates ----

// authority is a certificate authority made for one test.
type authority struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
	pool *x509.CertPool // trusts just this authority
}

func newAuthority(t *testing.T, name string) *authority {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		Subject:               pkix.Name{CommonName: name},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	return &authority{cert: cert, key: key, pool: pool}
}

// issue makes a server certificate for names (host names or IP addresses).
func (a *authority) issue(t *testing.T, names ...string) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		Subject:     pkix.Name{CommonName: names[0]},
		NotBefore:   time.Now().Add(-time.Hour),
		NotAfter:    time.Now().Add(time.Hour),
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	for _, n := range names {
		if ip := net.ParseIP(n); ip != nil {
			tmpl.IPAddresses = append(tmpl.IPAddresses, ip)
		} else {
			tmpl.DNSNames = append(tmpl.DNSNames, n)
		}
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, a.cert, &key.PublicKey, a.key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

// trust makes Send trust pool (nil: the system's authorities) for the rest of the test.
func trust(t *testing.T, pool *x509.CertPool) {
	old := rootCAs
	rootCAs = pool
	t.Cleanup(func() { rootCAs = old })
}

// ---- a fake SMTP server ----

// fake is an SMTP server on 127.0.0.1 that records what clients send.
type fake struct {
	mode       string // "starttls" (default), "tls", "plain" (no STARTTLS offered) or "silent" (never answers)
	mechs      string // AUTH mechanisms offered, before TLS too (as bait); "" offers none
	user, pass string // the one login it takes
	echo       bool   // its 535 repeats what the client sent, like a careless server
	rejectRcpt bool   // it refuses every recipient
	cert       tls.Certificate

	ln net.Listener
	wg sync.WaitGroup

	mu     sync.Mutex
	closed bool
	conns  []net.Conn
	lines  []sent   // every line the client sent, except the message itself
	logins []string // "MECH user:pass", one per AUTH
	mails  []mailIn // messages taken
}

type sent struct {
	text   string
	secure bool // it came over TLS
}

type mailIn struct {
	from string
	to   []string
	data string
}

// start listens and returns a Config that points at f.
func (f *fake) start(t *testing.T) Config {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f.ln = ln
	if f.mode == "" {
		f.mode = "starttls"
	}
	f.wg.Add(1)
	go f.serve()
	t.Cleanup(f.stop)
	sec := "starttls"
	if f.mode == "tls" {
		sec = "tls"
	}
	return Config{Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, Security: sec, User: testUser}
}

// stop closes the listener and every connection and waits for them to end. Calling it twice is fine.
func (f *fake) stop() {
	f.mu.Lock()
	f.closed = true
	f.ln.Close()
	for _, c := range f.conns {
		c.Close()
	}
	f.mu.Unlock()
	f.wg.Wait()
}

func (f *fake) serve() {
	defer f.wg.Done()
	for {
		c, err := f.ln.Accept()
		if err != nil {
			return
		}
		f.mu.Lock()
		if f.closed {
			f.mu.Unlock()
			c.Close()
			return
		}
		f.conns = append(f.conns, c)
		f.wg.Add(1)
		f.mu.Unlock()
		go func() {
			defer f.wg.Done()
			defer c.Close()
			f.handle(c)
		}()
	}
}

func (f *fake) handle(c net.Conn) {
	c.SetDeadline(time.Now().Add(10 * time.Second))
	if f.mode == "silent" {
		io.Copy(io.Discard, c)
		return
	}
	conf := &tls.Config{Certificates: []tls.Certificate{f.cert}}
	secure := false
	if f.mode == "tls" {
		tc := tls.Server(c, conf)
		if tc.Handshake() != nil {
			return
		}
		c, secure = tc, true
	}
	r := bufio.NewReader(c)
	say := func(lines ...string) { io.WriteString(c, strings.Join(lines, "\r\n")+"\r\n") }
	read := func(record bool) (string, bool) {
		l, err := r.ReadString('\n')
		if err != nil {
			return "", false
		}
		l = strings.TrimRight(l, "\r\n")
		if record {
			f.mu.Lock()
			f.lines = append(f.lines, sent{l, secure})
			f.mu.Unlock()
		}
		return l, true
	}

	say("220 mail.example.com ESMTP fake")
	var from string
	var to []string
	for {
		l, ok := read(true)
		if !ok {
			return
		}
		verb, arg, _ := strings.Cut(l, " ")
		switch strings.ToUpper(verb) {
		case "EHLO":
			ext := []string{"250-mail.example.com"}
			if f.mode == "starttls" && !secure {
				ext = append(ext, "250-STARTTLS")
			}
			if f.mechs != "" {
				ext = append(ext, "250-AUTH "+f.mechs)
			}
			say(append(ext, "250 8BITMIME")...)
		case "HELO":
			say("250 mail.example.com")
		case "STARTTLS":
			say("220 2.0.0 Ready to start TLS")
			tc := tls.Server(c, conf)
			if tc.Handshake() != nil {
				return
			}
			c, secure, r = tc, true, bufio.NewReader(tc)
		case "AUTH":
			mech, initial, _ := strings.Cut(arg, " ")
			var user, pass string
			switch strings.ToUpper(mech) {
			case "PLAIN":
				if initial == "" {
					say("334 ")
					if initial, ok = read(true); !ok {
						return
					}
				}
				b, _ := base64.StdEncoding.DecodeString(initial)
				if p := strings.Split(string(b), "\x00"); len(p) == 3 {
					user, pass = p[1], p[2]
				}
			case "LOGIN":
				say("334 VXNlcm5hbWU6") // "Username:"
				u, ok1 := read(true)
				say("334 UGFzc3dvcmQ6") // "Password:"
				p, ok2 := read(true)
				if !ok1 || !ok2 {
					return
				}
				ub, _ := base64.StdEncoding.DecodeString(u)
				pb, _ := base64.StdEncoding.DecodeString(p)
				user, pass, initial = string(ub), string(pb), u+" "+p
			default:
				say("504 5.5.4 Unrecognized authentication type")
				continue
			}
			f.mu.Lock()
			f.logins = append(f.logins, strings.ToUpper(mech)+" "+user+":"+pass)
			f.mu.Unlock()
			switch {
			case user == f.user && pass == f.pass:
				say("235 2.7.0 Authentication successful")
			case f.echo:
				say("535 5.7.8 Login " + user + ":" + pass + " refused (" + initial + ")")
			default:
				say("535 5.7.8 Authentication credentials invalid")
			}
		case "MAIL":
			from, to = between(arg), nil
			say("250 2.1.0 Ok")
		case "RCPT":
			if f.rejectRcpt {
				say("550 5.1.1 No such user here")
				continue
			}
			to = append(to, between(arg))
			say("250 2.1.5 Ok")
		case "DATA":
			say("354 End data with <CR><LF>.<CR><LF>")
			var b strings.Builder
			for {
				l, ok := read(false)
				if !ok {
					return
				}
				if l == "." {
					break
				}
				b.WriteString(strings.TrimPrefix(l, ".")) // undo dot-stuffing
				b.WriteString("\r\n")
			}
			f.mu.Lock()
			f.mails = append(f.mails, mailIn{from, to, b.String()})
			f.mu.Unlock()
			say("250 2.0.0 Ok: queued")
		case "RSET", "NOOP":
			say("250 2.0.0 Ok")
		case "QUIT":
			say("221 2.0.0 Bye")
			return
		default:
			say("502 5.5.2 Command not recognized")
		}
	}
}

// between is the text between < and >.
func between(s string) string {
	_, s, _ = strings.Cut(s, "<")
	s, _, _ = strings.Cut(s, ">")
	return s
}

// verbs lists the commands the client sent, in order; "+" marks the ones that came over TLS.
func (f *fake) verbs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, l := range f.lines {
		v, _, _ := strings.Cut(l.text, " ")
		if l.secure {
			v += "+"
		}
		out = append(out, v)
	}
	return out
}

func (f *fake) record() (lines []sent, logins []string, mails []mailIn, conns int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.lines), slices.Clone(f.logins), slices.Clone(f.mails), len(f.conns)
}

// neverSaw fails the test if the password, in any form, ever reached the server.
func (f *fake) neverSaw(t *testing.T, password string) {
	t.Helper()
	lines, logins, _, _ := f.record()
	for _, l := range lines {
		for _, s := range secrets(testUser, password) {
			if strings.Contains(l.text, s) {
				t.Errorf("the server got the password: %q", l.text)
			}
		}
	}
	if len(logins) > 0 {
		t.Errorf("the server got a login: %q", logins)
	}
}

// ---- helpers ----

func asError(t *testing.T, err error) *Error {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("got %T %v, want *Error", err, err)
	}
	if e.Msg == "" {
		t.Errorf("empty Msg in %#v", e)
	}
	return e
}

func describe(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return fmt.Sprintf("%q (hint %q, err %v)", e.Msg, e.Hint, e.Err)
	}
	return fmt.Sprint(err)
}

// checkLines fails the test if the message isn't 7-bit text in lines of at most 78 characters.
func checkLines(t *testing.T, data string) {
	t.Helper()
	for i, l := range strings.Split(data, "\r\n") {
		if len(l) > 78 {
			t.Errorf("line %d is %d characters long: %q", i+1, len(l), l)
		}
		for _, c := range []byte(l) {
			if c >= 0x80 {
				t.Errorf("line %d isn't 7-bit: %q", i+1, l)
				break
			}
		}
	}
}

// readPart reads one part (or the whole body) in quoted-printable, with \n line ends.
func readQP(t *testing.T, r io.Reader) string {
	t.Helper()
	b, err := io.ReadAll(quotedprintable.NewReader(r))
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(b), "\r\n", "\n")
}

// ---- tests ----

func TestSendSTARTTLS(t *testing.T) {
	ca := newAuthority(t, "Test CA")
	trust(t, ca.pool)
	f := &fake{mechs: "LOGIN PLAIN", user: testUser, pass: testPass, cert: ca.issue(t, "127.0.0.1", "localhost")}
	cfg := f.start(t)

	subject := "Réinitialiser votre mot de passe ✓ — SRT Studio vous envoie un code à usage unique"
	text := "Bonjour Zoë,\n\nVotre code : 123456\n\n" +
		strings.Repeat("This is a long line that has to be wrapped by quoted-printable. ", 6) + "\n" +
		".A line that starts with a dot.\n" +
		"srtstudio://reset/AbC123-xyz\n— SRT Studio ✓\n"
	html := "<p>Bonjour Zoë,</p>\n<p>Votre code : <b>123456</b></p>\n<p>" + strings.Repeat("très long ", 40) + "</p>"
	err := Send(context.Background(), cfg, testPass, Message{To: "friend@example.com", Subject: subject, Text: text, HTML: html})
	if err != nil {
		t.Fatalf("Send: %s", describe(err))
	}
	f.stop()

	if got, want := f.verbs(), []string{"EHLO", "STARTTLS", "EHLO+", "AUTH+", "MAIL+", "RCPT+", "DATA+", "QUIT+"}; !slices.Equal(got, want) {
		t.Errorf("commands %q, want %q", got, want)
	}
	_, logins, mails, _ := f.record()
	if want := []string{"PLAIN " + testUser + ":" + testPass}; !slices.Equal(logins, want) {
		t.Errorf("logins %q, want %q (PLAIN is preferred)", logins, want)
	}
	if len(mails) != 1 {
		t.Fatalf("%d messages arrived, want 1", len(mails))
	}
	m := mails[0]
	if m.from != testUser || !slices.Equal(m.to, []string{"friend@example.com"}) {
		t.Errorf("envelope from %q to %q", m.from, m.to)
	}
	checkLines(t, m.data)

	msg, err := netmail.ReadMessage(strings.NewReader(m.data))
	if err != nil {
		t.Fatal(err)
	}
	h := msg.Header
	for k, want := range map[string]string{"From": testUser, "To": "friend@example.com", "MIME-Version": "1.0"} {
		if got := h.Get(k); got != want {
			t.Errorf("%s: %q, want %q", k, got, want)
		}
	}
	if !strings.HasPrefix(h.Get("Subject"), "=?UTF-8?q?") {
		t.Errorf("Subject isn't encoded: %q", h.Get("Subject"))
	}
	if got, err := new(mime.WordDecoder).DecodeHeader(h.Get("Subject")); err != nil || got != subject {
		t.Errorf("Subject decodes to %q (%v), want %q", got, err, subject)
	}
	if d, err := netmail.ParseDate(h.Get("Date")); err != nil || time.Since(d).Abs() > time.Minute {
		t.Errorf("Date %q: %v", h.Get("Date"), err)
	}
	if id := h.Get("Message-ID"); !regexp.MustCompile(`^<[0-9a-f]{32}@example\.com>$`).MatchString(id) {
		t.Errorf("Message-ID %q", id)
	}
	mt, params, err := mime.ParseMediaType(h.Get("Content-Type"))
	if err != nil || mt != "multipart/alternative" || params["boundary"] == "" {
		t.Fatalf("Content-Type %q: %v", h.Get("Content-Type"), err)
	}
	mr := multipart.NewReader(msg.Body, params["boundary"])
	for _, want := range []struct{ typ, body string }{{"text/plain", text}, {"text/html", html}} {
		p, err := mr.NextRawPart()
		if err != nil {
			t.Fatalf("%s part: %v", want.typ, err)
		}
		if got := p.Header.Get("Content-Type"); got != want.typ+"; charset=UTF-8" {
			t.Errorf("part Content-Type %q", got)
		}
		if got := p.Header.Get("Content-Transfer-Encoding"); got != "quoted-printable" {
			t.Errorf("part Content-Transfer-Encoding %q", got)
		}
		if got := readQP(t, p); got != want.body {
			t.Errorf("%s body:\n%q\nwant\n%q", want.typ, got, want.body)
		}
	}
	if _, err := mr.NextRawPart(); err != io.EOF {
		t.Errorf("after two parts: %v, want EOF", err)
	}
}

func TestSendImplicitTLS(t *testing.T) {
	ca := newAuthority(t, "Test CA")
	trust(t, ca.pool)
	f := &fake{mode: "tls", mechs: "LOGIN", user: testUser, pass: testPass, cert: ca.issue(t, "127.0.0.1", "localhost")}
	cfg := f.start(t)

	text := "Your code is 123456.\nOr open srtstudio://reset/AbC123-xyz\n"
	err := Send(context.Background(), cfg, testPass, Message{To: testUser, Subject: "Reset your password", Text: text})
	if err != nil {
		t.Fatalf("Send: %s", describe(err))
	}
	f.stop()

	lines, logins, mails, _ := f.record()
	for _, l := range lines {
		if !l.secure {
			t.Errorf("%q came without TLS", l.text)
		}
	}
	if want := []string{"LOGIN " + testUser + ":" + testPass}; !slices.Equal(logins, want) {
		t.Errorf("logins %q, want %q", logins, want)
	}
	if len(mails) != 1 {
		t.Fatalf("%d messages arrived, want 1", len(mails))
	}
	checkLines(t, mails[0].data)
	msg, err := netmail.ReadMessage(strings.NewReader(mails[0].data))
	if err != nil {
		t.Fatal(err)
	}
	if got := msg.Header.Get("Subject"); got != "Reset your password" {
		t.Errorf("Subject %q", got)
	}
	if got := msg.Header.Get("Content-Type"); got != "text/plain; charset=UTF-8" {
		t.Errorf("Content-Type %q", got)
	}
	if got := msg.Header.Get("Content-Transfer-Encoding"); got != "quoted-printable" {
		t.Errorf("Content-Transfer-Encoding %q", got)
	}
	if got := readQP(t, msg.Body); got != text {
		t.Errorf("body %q, want %q", got, text)
	}
}

func TestSendWithoutLogin(t *testing.T) {
	ca := newAuthority(t, "Test CA")
	trust(t, ca.pool)
	f := &fake{cert: ca.issue(t, "127.0.0.1")} // offers no AUTH
	cfg := f.start(t)
	if err := Send(context.Background(), cfg, testPass, Message{To: testUser, Subject: "Hi", Text: "Hello"}); err != nil {
		t.Fatalf("Send: %s", describe(err))
	}
	f.stop()
	if got, want := f.verbs(), []string{"EHLO", "STARTTLS", "EHLO+", "MAIL+", "RCPT+", "DATA+", "QUIT+"}; !slices.Equal(got, want) {
		t.Errorf("commands %q, want %q", got, want)
	}
	f.neverSaw(t, testPass)
}

func TestSendRefusesWithoutSTARTTLS(t *testing.T) {
	f := &fake{mode: "plain", mechs: "PLAIN LOGIN", user: testUser, pass: testPass}
	cfg := f.start(t)
	err := Send(context.Background(), cfg, testPass, Message{To: testUser, Subject: "Hi", Text: "Hello"})
	e := asError(t, err)
	if want := "This mail server doesn't offer an encrypted connection (STARTTLS), so nothing was sent."; e.Msg != want {
		t.Errorf("Msg %q, want %q", e.Msg, want)
	}
	if !strings.Contains(e.Hint, "465") {
		t.Errorf("Hint %q doesn't mention port 465", e.Hint)
	}
	f.stop()
	if got := f.verbs(); !slices.Equal(got, []string{"EHLO"}) {
		t.Errorf("commands %q, want just EHLO", got)
	}
	f.neverSaw(t, testPass)
}

func TestSendRefusesBadCertificate(t *testing.T) {
	ca := newAuthority(t, "Test CA")
	other := newAuthority(t, "Other CA")
	tests := []struct {
		name, mode string
		pool       *x509.CertPool
		cert       tls.Certificate
		hint       string
	}{
		{"unknown authority, STARTTLS", "starttls", other.pool, ca.issue(t, "127.0.0.1"), "doesn't trust"},
		{"unknown authority, TLS", "tls", other.pool, ca.issue(t, "127.0.0.1"), "doesn't trust"},
		{"system authorities, STARTTLS", "starttls", nil, ca.issue(t, "127.0.0.1"), "server name"},
		{"wrong name, STARTTLS", "starttls", ca.pool, ca.issue(t, "mail.example.com"), "another name"},
		{"wrong name, TLS", "tls", ca.pool, ca.issue(t, "mail.example.com"), "another name"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			trust(t, tt.pool)
			f := &fake{mode: tt.mode, mechs: "PLAIN LOGIN", user: testUser, pass: testPass, cert: tt.cert}
			cfg := f.start(t)
			err := Send(context.Background(), cfg, testPass, Message{To: testUser, Subject: "Hi", Text: "Hello"})
			e := asError(t, err)
			if want := "The mail server's certificate isn't valid for 127.0.0.1, so nothing was sent."; e.Msg != want {
				t.Errorf("Msg %q, want %q (err %v)", e.Msg, want, e.Err)
			}
			if !strings.Contains(e.Hint, tt.hint) {
				t.Errorf("Hint %q, want one about %q", e.Hint, tt.hint)
			}
			f.stop()
			f.neverSaw(t, testPass)
			if _, _, mails, _ := f.record(); len(mails) > 0 {
				t.Errorf("a message arrived")
			}
		})
	}
}

func TestSendWrongPassword(t *testing.T) {
	tests := []struct{ mechs, wrong string }{
		{"PLAIN", "Wrong-Password-42"},
		{"LOGIN", "Wrong-Password-42"},
		// Go quotes server text in errors (%q), and the message tidies spaces: neither may let it through.
		{"PLAIN", `Wr"ong \ Pässwörd  42`},
		{"LOGIN", `Wr"ong \ Pässwörd  42`},
	}
	for _, tt := range tests {
		t.Run(tt.mechs+" "+tt.wrong, func(t *testing.T) {
			ca := newAuthority(t, "Test CA")
			trust(t, ca.pool)
			// The server echoes the login back, so this also checks that it is taken out.
			f := &fake{mechs: tt.mechs, user: testUser, pass: testPass, echo: true, cert: ca.issue(t, "127.0.0.1")}
			cfg := f.start(t)
			wrong := tt.wrong
			err := Send(context.Background(), cfg, wrong, Message{To: testUser, Subject: "Hi", Text: "Hello"})
			e := asError(t, err)
			if want := "The mail server refused the login for you@example.com."; e.Msg != want {
				t.Errorf("Msg %q, want %q", e.Msg, want)
			}
			if !strings.Contains(e.Hint, "app password") {
				t.Errorf("Hint %q", e.Hint)
			}
			if e.Err == nil || !strings.Contains(e.Err.Error(), "535") || !strings.Contains(e.Err.Error(), "***") {
				t.Errorf("Err %v, want the server's 535 with the echoed password hidden", e.Err)
			}
			for _, s := range secrets(testUser, wrong) {
				q := strconv.Quote(s)
				for _, form := range []string{s, q[1 : len(q)-1], strings.Join(strings.Fields(s), " ")} {
					for _, text := range []string{e.Msg, e.Hint, e.Err.Error(), err.Error(), fmt.Sprintf("%+v", e)} {
						if strings.Contains(text, form) {
							t.Errorf("the password (%q) is in %q", form, text)
						}
					}
				}
			}
			f.stop()
			if _, _, mails, _ := f.record(); len(mails) > 0 {
				t.Errorf("a message arrived")
			}
			if slices.Contains(f.verbs(), "MAIL+") {
				t.Errorf("MAIL was sent after a refused login")
			}
		})
	}
}

func TestSendRecipientRefused(t *testing.T) {
	ca := newAuthority(t, "Test CA")
	trust(t, ca.pool)
	f := &fake{mechs: "PLAIN", user: testUser, pass: testPass, rejectRcpt: true, cert: ca.issue(t, "127.0.0.1")}
	cfg := f.start(t)
	err := Send(context.Background(), cfg, testPass, Message{To: "nobody@example.com", Subject: "Hi", Text: "Hello"})
	e := asError(t, err)
	if want := "The mail server refused to send to nobody@example.com."; e.Msg != want {
		t.Errorf("Msg %q, want %q", e.Msg, want)
	}
	if e.Err == nil || !strings.Contains(e.Err.Error(), "550") {
		t.Errorf("Err %v, want the server's 550", e.Err)
	}
}

func TestSendRejectsHeaderInjection(t *testing.T) {
	ca := newAuthority(t, "Test CA")
	trust(t, ca.pool)
	f := &fake{mechs: "PLAIN", user: testUser, pass: testPass, cert: ca.issue(t, "127.0.0.1")}
	cfg := f.start(t)
	ok := Message{To: testUser, Subject: "Hi", Text: "Hello"}
	tests := []struct {
		name string
		from string
		m    func(*Message)
	}{
		{"CRLF in the subject", "", func(m *Message) { m.Subject = "Hi\r\nBcc: someone@example.com" }},
		{"LF in the subject", "", func(m *Message) { m.Subject = "Hi\nBcc: someone@example.com" }},
		{"CR in the subject", "", func(m *Message) { m.Subject = "Hi\rBcc: someone@example.com" }},
		{"CRLF in To", "", func(m *Message) { m.To = "you@example.com\r\nBcc: someone@example.com" }},
		{"LF at the end of To", "", func(m *Message) { m.To = "you@example.com\n" }},
		{"CRLF in From", "you@example.com\r\nBcc: someone@example.com", nil},
		{"two addresses in To", "", func(m *Message) { m.To = "you@example.com, someone@example.com" }},
		{"a name in To", "", func(m *Message) { m.To = "You <you@example.com>" }},
		{"no To", "", func(m *Message) { m.To = " " }},
		{"no text", "", func(m *Message) { m.Text = " \n" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, m := cfg, ok
			c.From = tt.from
			if tt.m != nil {
				tt.m(&m)
			}
			asError(t, Send(context.Background(), c, testPass, m))
		})
	}
	f.stop()
	if _, _, _, conns := f.record(); conns != 0 {
		t.Errorf("Send connected %d times, want never", conns)
	}
}

func TestSendGivesUp(t *testing.T) {
	f := &fake{mode: "silent"} // takes the connection, then never says a word
	cfg := f.start(t)
	m := Message{To: testUser, Subject: "Hi", Text: "Hello"}

	t.Run("deadline", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		defer cancel()
		start := time.Now()
		err := Send(ctx, cfg, testPass, m)
		if d := time.Since(start); d > 5*time.Second {
			t.Errorf("Send took %v", d)
		}
		e := asError(t, err)
		if want := "The mail server didn't answer in time."; e.Msg != want {
			t.Errorf("Msg %q, want %q", e.Msg, want)
		}
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("Err %v, want context.DeadlineExceeded", e.Err)
		}
	})
	t.Run("cancel", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		time.AfterFunc(100*time.Millisecond, cancel)
		start := time.Now()
		err := Send(ctx, cfg, testPass, m)
		if d := time.Since(start); d > 5*time.Second {
			t.Errorf("Send took %v", d)
		}
		e := asError(t, err)
		if e.Msg != "Cancelled." || !errors.Is(err, context.Canceled) {
			t.Errorf("got %s, want Cancelled.", describe(err))
		}
	})
	t.Run("cancelled before", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if e := asError(t, Send(ctx, cfg, testPass, m)); e.Msg != "Cancelled." {
			t.Errorf("Msg %q, want Cancelled.", e.Msg)
		}
	})
}

func TestSendUnreachable(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close() // now nothing listens there
	cfg := Config{Host: "127.0.0.1", Port: port, User: testUser}
	e := asError(t, Send(context.Background(), cfg, testPass, Message{To: testUser, Subject: "Hi", Text: "Hello"}))
	if want := fmt.Sprintf("Couldn't reach the mail server 127.0.0.1:%d.", port); e.Msg != want {
		t.Errorf("Msg %q, want %q", e.Msg, want)
	}
	if want := "Check the server name and port, and the network."; e.Hint != want {
		t.Errorf("Hint %q, want %q", e.Hint, want)
	}
}

func TestSendTLSToPlainPort(t *testing.T) {
	ca := newAuthority(t, "Test CA")
	trust(t, ca.pool)
	f := &fake{mechs: "PLAIN", user: testUser, pass: testPass, cert: ca.issue(t, "127.0.0.1")}
	cfg := f.start(t)
	cfg.Security = "tls" // but the server speaks plain SMTP first
	e := asError(t, Send(context.Background(), cfg, testPass, Message{To: testUser, Subject: "Hi", Text: "Hello"}))
	if want := fmt.Sprintf("127.0.0.1:%d answered, but not with TLS, so nothing was sent.", cfg.Port); e.Msg != want {
		t.Errorf("Msg %q, want %q", e.Msg, want)
	}
	if !strings.Contains(e.Hint, "STARTTLS") {
		t.Errorf("Hint %q", e.Hint)
	}
	f.stop()
	f.neverSaw(t, testPass)
}

func TestConfigCheck(t *testing.T) {
	good := []struct {
		in, want Config
	}{
		{Config{Host: " SMTP.Example.COM ", User: " you@example.com "},
			Config{Host: "smtp.example.com", Port: 587, Security: "starttls", User: "you@example.com"}},
		{Config{Host: "smtp.example.com.", Security: " TLS ", User: "you@example.com"},
			Config{Host: "smtp.example.com", Port: 465, Security: "tls", User: "you@example.com"}},
		{Config{Host: "smtp.example.com", Port: 2525, Security: "starttls", User: "jsmith", From: " you@example.com "},
			Config{Host: "smtp.example.com", Port: 2525, Security: "starttls", User: "jsmith", From: "you@example.com"}},
		{Config{Host: "[::1]", Security: "tls", Port: 10465, User: "you@example.com"},
			Config{Host: "::1", Port: 10465, Security: "tls", User: "you@example.com"}},
		{Config{Host: "127.0.0.1", User: "you@example.com"},
			Config{Host: "127.0.0.1", Port: 587, Security: "starttls", User: "you@example.com"}},
		{Config{Host: "localhost", User: "you@example.com"},
			Config{Host: "localhost", Port: 587, Security: "starttls", User: "you@example.com"}},
	}
	for _, tt := range good {
		c := tt.in
		if err := c.Check(); err != nil {
			t.Errorf("%+v: %v", tt.in, err)
			continue
		}
		if c != tt.want {
			t.Errorf("%+v became %+v, want %+v", tt.in, c, tt.want)
		}
	}

	ok := Config{Host: "smtp.example.com", User: "you@example.com"}
	bad := []struct {
		field string
		edit  func(*Config)
	}{
		{"host", func(c *Config) { c.Host = "  " }},
		{"host", func(c *Config) { c.Host = "smtp.example.com:587" }},
		{"host", func(c *Config) { c.Host = "smtp://smtp.example.com" }},
		{"host", func(c *Config) { c.Host = "smtp example.com" }},
		{"host", func(c *Config) { c.Host = "smtp..example.com" }},
		{"host", func(c *Config) { c.Host = "you@example.com" }},
		{"host", func(c *Config) { c.Host = "smtp.example.com\r\nx" }},
		{"security", func(c *Config) { c.Security = "ssl" }},
		{"port", func(c *Config) { c.Port = -1 }},
		{"port", func(c *Config) { c.Port = 65536 }},
		{"user", func(c *Config) { c.User = " " }},
		{"user", func(c *Config) { c.User = "you@example.com\nBcc: someone@example.com"; c.From = "you@example.com" }},
		{"from", func(c *Config) { c.User = "jsmith" }},
		{"from", func(c *Config) { c.From = "not an address" }},
		{"from", func(c *Config) { c.From = "You <you@example.com>" }},
		{"from", func(c *Config) { c.From = "you@example.com\r\nBcc: someone@example.com" }},
	}
	for _, tt := range bad {
		c := ok
		tt.edit(&c)
		err := c.Check()
		var fe *FieldError
		if !errors.As(err, &fe) {
			t.Errorf("%+v: got %v, want a *FieldError", c, err)
			continue
		}
		if fe.Field != tt.field || fe.Msg == "" || fe.Error() != fe.Msg {
			t.Errorf("%+v: got %+v, want field %q", c, fe, tt.field)
		}
	}

	// Send says the same, as an *Error.
	c := ok
	c.Port = -1
	err := Send(context.Background(), c, testPass, Message{To: testUser, Text: "Hello"})
	var fe *FieldError
	if e := asError(t, err); !errors.As(err, &fe) || fe.Field != "port" || e.Msg != fe.Msg {
		t.Errorf("Send with a bad port: %s", describe(err))
	}
}
