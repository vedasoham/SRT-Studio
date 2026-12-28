// Command smtp-catch is a small SMTP server for the window's end-to-end test. It runs inside the
// test container and is not shipped.
//
// It takes mail over STARTTLS, or over TLS from the start with -tls, accepts one login (-user and
// -pass) and saves each message as DIR/NNN.eml (-out), written to a temporary file first and then
// renamed. At start it makes a fresh certificate authority and a certificate for 127.0.0.1 and
// localhost, and writes the authority to -ca-out so the client can trust it (SSL_CERT_FILE).
// It prints "ready" on stdout once it listens, and logs one line per message on stderr.
//
//	smtp-catch -addr 127.0.0.1:2587 -user you@example.com -pass secret -out /tmp/mail -ca-out /tmp/ca.pem
//
// In STARTTLS mode, AUTH and MAIL are refused (530) until STARTTLS is done; with -user set, MAIL is
// refused (530) until the login is done. Without -user it offers no AUTH and takes mail without one.
package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	maxLine     = 64 << 10         // longest line taken, in commands and in messages
	maxSize     = 10 << 20         // biggest message taken
	maxRcpts    = 100              // recipients per message
	maxConns    = 64               // connections at once
	maxFails    = 3                // failed logins before the connection is dropped
	lineTimeout = 2 * time.Minute  // to send one line
	connTimeout = 10 * time.Minute // for one whole connection
)

func main() {
	addr := flag.String("addr", "127.0.0.1:2587", "`host:port` to listen on")
	implicit := flag.Bool("tls", false, "TLS from the start (like port 465) instead of STARTTLS")
	user := flag.String("user", "", "the only login name accepted (empty: no login offered or needed)")
	pass := flag.String("pass", "", "the password for -user")
	out := flag.String("out", ".", "`dir`ectory to save each message in, as NNN.eml")
	caOut := flag.String("ca-out", "", "`file` to write the certificate authority to, in PEM")
	flag.Parse()
	log.SetPrefix("smtp-catch: ")
	if err := run(*addr, *implicit, *user, *pass, *out, *caOut); err != nil {
		log.Fatal(err)
	}
}

func run(addr string, implicit bool, user, pass, out, caOut string) error {
	if flag.NArg() > 0 {
		return fmt.Errorf("unexpected arguments: %s", strings.Join(flag.Args(), " "))
	}
	if (user == "") != (pass == "") {
		return errors.New("give both -user and -pass, or neither")
	}
	caPEM, cert, err := makeCerts()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	next, err := firstNumber(out)
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	defer ln.Close()
	if caOut != "" {
		if err := writeFile(caOut, caPEM); err != nil {
			return err
		}
	}
	s := &server{
		tls:      &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12},
		implicit: implicit, user: user, pass: pass, out: out, next: next,
	}
	mode := "STARTTLS"
	if implicit {
		mode = "TLS"
	}
	log.Printf("listening on %s (%s), saving to %s", ln.Addr(), mode, out)
	fmt.Println("ready")

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		ln.Close()
	}()
	sem := make(chan struct{}, maxConns)
	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				log.Print("stopped")
				return nil
			}
			log.Printf("accept: %v", err)
			time.Sleep(100 * time.Millisecond)
			continue
		}
		select {
		case sem <- struct{}{}:
			go func() {
				defer func() { <-sem }()
				s.serve(conn)
			}()
		default:
			conn.SetWriteDeadline(time.Now().Add(time.Second))
			io.WriteString(conn, "421 4.7.0 Too many connections, try again later\r\n")
			conn.Close()
		}
	}
}

// ---- certificates and files ----

// makeCerts makes a certificate authority, valid for a week, and a server certificate it signs
// for 127.0.0.1, ::1 and localhost. It returns the authority in PEM.
func makeCerts() ([]byte, tls.Certificate, error) {
	now := time.Now()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, tls.Certificate{}, err
	}
	caTmpl := &x509.Certificate{
		Subject:               pkix.Name{CommonName: "smtp-catch test CA"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(7 * 24 * time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		MaxPathLenZero:        true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		return nil, tls.Certificate{}, err
	}
	ca, err := x509.ParseCertificate(caDER)
	if err != nil {
		return nil, tls.Certificate{}, err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, tls.Certificate{}, err
	}
	tmpl := &x509.Certificate{
		Subject:     pkix.Name{CommonName: "localhost"},
		DNSNames:    []string{"localhost"},
		IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback},
		NotBefore:   now.Add(-time.Hour),
		NotAfter:    now.Add(7 * 24 * time.Hour),
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca, &key.PublicKey, caKey)
	if err != nil {
		return nil, tls.Certificate{}, err
	}
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})
	return caPEM, tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, nil
}

// writeFile writes a whole file or nothing: a temporary file in the same directory, then a rename.
// The temporary name doesn't end in .eml, so whoever watches the directory never sees half a message.
func writeFile(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(data)
	if err == nil {
		err = f.Chmod(0o644)
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

// firstNumber is one past the highest NNN.eml already in dir, so earlier messages are kept.
func firstNumber(dir string) (int, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, err
	}
	next := 1
	for _, e := range entries {
		num, ok := strings.CutSuffix(e.Name(), ".eml")
		if n, err := strconv.Atoi(num); ok && err == nil && n >= next {
			next = n + 1
		}
	}
	return next, nil
}

// ---- the server ----

// server is what every connection shares.
type server struct {
	tls        *tls.Config
	implicit   bool   // TLS from the start, not STARTTLS
	user, pass string // the one login taken; no user means no login
	out        string

	mu   sync.Mutex
	next int // number of the next message file
}

// save writes a message to the next NNN.eml and returns that name.
func (s *server) save(msg []byte) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	name := fmt.Sprintf("%03d.eml", s.next)
	if err := writeFile(filepath.Join(s.out, name), msg); err != nil {
		return "", err
	}
	s.next++
	return name, nil
}

// session is one client connection.
type session struct {
	s      *server
	conn   net.Conn
	r      *bufio.Reader
	who    string    // the client's address, for the log
	end    time.Time // when the connection is cut, however busy it is
	secure bool      // TLS is on
	hello  bool      // EHLO or HELO came
	authed string    // the login name, once logged in
	fails  int       // failed logins
	inMail bool      // MAIL FROM came
	from   string
	rcpts  []string
}

func (s *server) serve(conn net.Conn) {
	defer conn.Close()
	ss := &session{s: s, conn: conn, who: conn.RemoteAddr().String(), end: time.Now().Add(connTimeout)}
	if s.implicit {
		if !ss.handshake() {
			return
		}
	} else {
		ss.r = bufio.NewReaderSize(conn, maxLine)
	}
	ss.reply(220, "localhost ESMTP smtp-catch")
	for {
		line, err := ss.readLine()
		if err != nil {
			if errors.Is(err, errTooLong) {
				ss.reply(500, "5.5.0 Line too long")
			}
			return
		}
		if !ss.command(line) {
			return
		}
	}
}

// handshake starts TLS on the connection. It logs a failure and says false.
func (ss *session) handshake() bool {
	tc := tls.Server(ss.conn, ss.s.tls)
	ss.conn.SetDeadline(ss.deadline())
	if err := tc.Handshake(); err != nil {
		log.Printf("%s: TLS handshake failed: %v", ss.who, err)
		return false
	}
	ss.conn, ss.r, ss.secure = tc, bufio.NewReaderSize(tc, maxLine), true
	return true
}

// deadline is when the next line must have come.
func (ss *session) deadline() time.Time {
	if d := time.Now().Add(lineTimeout); d.Before(ss.end) {
		return d
	}
	return ss.end
}

var errTooLong = errors.New("line too long")

// readLine reads one line, without its line end.
func (ss *session) readLine() (string, error) {
	ss.conn.SetReadDeadline(ss.deadline())
	b, err := ss.r.ReadSlice('\n')
	if errors.Is(err, bufio.ErrBufferFull) {
		return "", errTooLong
	}
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(strings.TrimSuffix(string(b), "\n"), "\r"), nil
}

// reply sends a reply: the code on every line, with "-" after it on all but the last.
func (ss *session) reply(code int, lines ...string) {
	var b strings.Builder
	for i, l := range lines {
		sep := "-"
		if i == len(lines)-1 {
			sep = " "
		}
		fmt.Fprintf(&b, "%d%s%s\r\n", code, sep, l)
	}
	ss.conn.SetWriteDeadline(time.Now().Add(lineTimeout))
	io.WriteString(ss.conn, b.String())
}

// reset forgets the message being sent.
func (ss *session) reset() { ss.inMail, ss.from, ss.rcpts = false, "", nil }

// command handles one command line. It says false when the connection should end.
func (ss *session) command(line string) bool {
	verb, arg, _ := strings.Cut(line, " ")
	switch verb = strings.ToUpper(verb); verb {
	case "EHLO", "HELO":
		ss.greet(verb, strings.TrimSpace(arg))
	case "STARTTLS":
		return ss.starttls(arg)
	case "AUTH":
		return ss.auth(arg)
	case "MAIL":
		ss.mail(arg)
	case "RCPT":
		ss.rcpt(arg)
	case "DATA":
		return ss.data(arg)
	case "RSET":
		ss.reset()
		ss.reply(250, "2.0.0 Ok")
	case "NOOP":
		ss.reply(250, "2.0.0 Ok")
	case "QUIT":
		ss.reply(221, "2.0.0 Bye")
		return false
	default:
		ss.reply(502, "5.5.2 Command not recognized")
	}
	return true
}

func (ss *session) greet(verb, domain string) {
	if domain == "" {
		ss.reply(501, "5.5.4 Syntax: "+verb+" hostname")
		return
	}
	ss.hello = true
	ss.reset()
	if verb == "HELO" {
		ss.reply(250, "localhost")
		return
	}
	ext := []string{"localhost", "SIZE " + strconv.Itoa(maxSize), "8BITMIME", "ENHANCEDSTATUSCODES"}
	if !ss.secure {
		ext = append(ext, "STARTTLS")
	} else if ss.s.user != "" {
		ext = append(ext, "AUTH PLAIN LOGIN")
	}
	ss.reply(250, ext...)
}

func (ss *session) starttls(arg string) bool {
	switch {
	case ss.secure:
		ss.reply(503, "5.5.1 TLS is already on")
		return true
	case arg != "":
		ss.reply(501, "5.5.4 Syntax: STARTTLS")
		return true
	case ss.r.Buffered() > 0:
		// Whatever came after STARTTLS came unencrypted and could be planted: drop the connection.
		ss.reply(554, "5.5.1 Nothing may follow STARTTLS before the handshake")
		return false
	}
	ss.reply(220, "2.0.0 Ready to start TLS")
	if !ss.handshake() {
		return false
	}
	ss.hello, ss.authed = false, "" // the client starts over (RFC 3207)
	ss.reset()
	return true
}

func (ss *session) auth(arg string) bool {
	switch {
	case !ss.secure:
		ss.reply(530, "5.7.0 Must issue a STARTTLS command first")
		return true
	case ss.s.user == "":
		ss.reply(502, "5.5.1 AUTH not available")
		return true
	case !ss.hello:
		ss.reply(503, "5.5.1 Send EHLO first")
		return true
	case ss.authed != "":
		ss.reply(503, "5.5.1 Already logged in")
		return true
	case ss.inMail:
		ss.reply(503, "5.5.1 Not during a mail transaction")
		return true
	}
	mech, initial, _ := strings.Cut(arg, " ")
	var user, pass string
	switch strings.ToUpper(mech) {
	case "PLAIN":
		resp, ok, err := ss.response(initial, "")
		if err != nil {
			return false
		}
		if !ok {
			return true
		}
		// authzid NUL authcid NUL password; authzid must be empty or the same user.
		if p := strings.Split(resp, "\x00"); len(p) == 3 && (p[0] == "" || p[0] == p[1]) {
			user, pass = p[1], p[2]
		}
	case "LOGIN":
		u, ok, err := ss.response(initial, "VXNlcm5hbWU6") // "Username:"
		if err != nil {
			return false
		}
		if !ok {
			return true
		}
		p, ok, err := ss.response("", "UGFzc3dvcmQ6") // "Password:"
		if err != nil {
			return false
		}
		if !ok {
			return true
		}
		user, pass = u, p
	default:
		ss.reply(504, "5.5.4 Unrecognized authentication type")
		return true
	}
	if user == "" || subtle.ConstantTimeCompare([]byte(user), []byte(ss.s.user)) != 1 ||
		subtle.ConstantTimeCompare([]byte(pass), []byte(ss.s.pass)) != 1 {
		ss.fails++
		log.Printf("%s: login refused for %q", ss.who, user)
		if ss.fails >= maxFails {
			ss.reply(421, "4.7.0 Too many failed logins")
			return false
		}
		ss.reply(535, "5.7.8 Authentication credentials invalid")
		return true
	}
	ss.authed = user
	ss.reply(235, "2.7.0 Authentication successful")
	return true
}

// response is the client's answer in an AUTH exchange, decoded: given, if it came with the AUTH
// command, else the line after a 334 challenge. ok is false when the client cancelled or sent bad
// base64 (that is answered here); err means the connection broke.
func (ss *session) response(given, challenge string) (resp string, ok bool, err error) {
	line := given
	if line == "" {
		ss.reply(334, challenge)
		if line, err = ss.readLine(); err != nil {
			return "", false, err
		}
	}
	if line == "*" {
		ss.reply(501, "5.7.0 Authentication cancelled")
		return "", false, nil
	}
	b, derr := base64.StdEncoding.DecodeString(line)
	if derr != nil {
		ss.reply(501, "5.5.2 Cannot decode the response")
		return "", false, nil
	}
	return string(b), true, nil
}

func (ss *session) mail(arg string) {
	switch {
	case !ss.secure:
		ss.reply(530, "5.7.0 Must issue a STARTTLS command first")
		return
	case !ss.hello:
		ss.reply(503, "5.5.1 Send EHLO first")
		return
	case ss.s.user != "" && ss.authed == "":
		ss.reply(530, "5.7.0 Authentication required")
		return
	case ss.inMail:
		ss.reply(503, "5.5.1 Nested MAIL command")
		return
	}
	addr, params, ok := path(arg, "FROM:")
	if !ok {
		ss.reply(501, "5.5.4 Syntax: MAIL FROM:<address>")
		return
	}
	for _, p := range strings.Fields(params) {
		k, v, _ := strings.Cut(p, "=")
		if n, err := strconv.ParseInt(v, 10, 64); strings.EqualFold(k, "SIZE") && err == nil && n > maxSize {
			ss.reply(552, "5.3.4 Message too big")
			return
		}
	}
	ss.inMail, ss.from, ss.rcpts = true, addr, nil
	ss.reply(250, "2.1.0 Ok")
}

func (ss *session) rcpt(arg string) {
	addr, _, ok := path(arg, "TO:")
	switch {
	case !ss.inMail:
		ss.reply(503, "5.5.1 Need MAIL first")
	case !ok || addr == "":
		ss.reply(501, "5.5.4 Syntax: RCPT TO:<address>")
	case len(ss.rcpts) >= maxRcpts:
		ss.reply(452, "4.5.3 Too many recipients")
	default:
		ss.rcpts = append(ss.rcpts, addr)
		ss.reply(250, "2.1.5 Ok")
	}
}

// path takes "FROM:<you@example.com> PARAMS" apart. The keyword is case-insensitive and a space
// may follow the colon.
func path(arg, keyword string) (addr, params string, ok bool) {
	if len(arg) < len(keyword) || !strings.EqualFold(arg[:len(keyword)], keyword) {
		return "", "", false
	}
	rest := strings.TrimLeft(arg[len(keyword):], " ")
	end := strings.IndexByte(rest, '>')
	if !strings.HasPrefix(rest, "<") || end < 0 {
		return "", "", false
	}
	return rest[1:end], strings.TrimSpace(rest[end+1:]), true
}

func (ss *session) data(arg string) bool {
	switch {
	case arg != "":
		ss.reply(501, "5.5.4 Syntax: DATA")
		return true
	case !ss.inMail:
		ss.reply(503, "5.5.1 Need MAIL first")
		return true
	case len(ss.rcpts) == 0:
		ss.reply(503, "5.5.1 Need RCPT first")
		return true
	}
	ss.reply(354, "End data with <CR><LF>.<CR><LF>")
	var msg bytes.Buffer
	big := false
	for {
		line, err := ss.readLine()
		if err != nil {
			if errors.Is(err, errTooLong) {
				ss.reply(500, "5.5.0 Line too long")
			}
			return false
		}
		if line == "." {
			break
		}
		line = strings.TrimPrefix(line, ".") // undo dot-stuffing
		if msg.Len()+len(line)+2 > maxSize {
			big = true // keep reading to the end, then refuse
			continue
		}
		msg.WriteString(line)
		msg.WriteString("\r\n")
	}
	from, rcpts := ss.from, ss.rcpts
	ss.reset()
	if big {
		ss.reply(552, "5.3.4 Message too big")
		return true
	}
	name, err := ss.s.save(msg.Bytes())
	if err != nil {
		log.Printf("%s: couldn't save a message: %v", ss.who, err)
		ss.reply(451, "4.3.0 Couldn't save the message")
		return true
	}
	how := "STARTTLS"
	if ss.s.implicit {
		how = "TLS"
	}
	if ss.authed != "" {
		how += ", login " + ss.authed
	} else {
		how += ", no login"
	}
	log.Printf("saved %s: %d bytes from <%s> to <%s> (%s)", name, msg.Len(), from, strings.Join(rcpts, ">, <"), how)
	ss.reply(250, "2.0.0 Ok: saved as "+name)
	return true
}
