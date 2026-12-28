// Package mail sends the app's own email, such as the one-time link and code for a forgotten app
// password, from the person's mail account over SMTP.
//
// It never sends without TLS: either TLS from the start (usually port 465) or STARTTLS (usually
// port 587), and the server's certificate must be valid for the server's name and signed by an
// authority this computer trusts. Only then do the login and the message go out. A failure is an
// *Error in plain words with what to do; the password is never put in one.
package mail

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	netmail "net/mail"
	"net/smtp"
	"net/textproto"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const (
	dialTimeout = 15 * time.Second // to open the connection
	sendTimeout = 60 * time.Second // for everything after that
	quitTimeout = 5 * time.Second  // to say goodbye once the message is accepted
)

// The two ways to secure the connection (Config.Security).
const (
	secSTARTTLS = "starttls" // plain at first, then STARTTLS; usually port 587
	secTLS      = "tls"      // TLS from the start; usually port 465
)

// rootCAs are the authorities a server's certificate must chain to. nil means the system's.
var rootCAs *x509.CertPool

// Config is the mail account the app sends from. The password is kept apart, in the keyring.
type Config struct {
	Host     string `json:"host"`     // e.g. smtp.example.com
	Port     int    `json:"port"`     // 587 or 465 usually; 0 means the default for Security
	Security string `json:"security"` // "starttls" (default) or "tls"
	User     string `json:"user"`     // login name, often the address itself
	From     string `json:"from"`     // sender address; empty means User
}

// FieldError is a setting that isn't right. Field is "host", "port", "security", "user" or "from".
type FieldError struct{ Field, Msg string }

func (e *FieldError) Error() string { return e.Msg }

// Check validates and normalises c: it trims the fields, lower-cases the host and fills in the
// defaults (STARTTLS; port 587 for STARTTLS, 465 for TLS). A problem is a *FieldError.
func (c *Config) Check() error {
	c.Host = strings.ToLower(strings.TrimSpace(c.Host))
	c.Security = strings.ToLower(strings.TrimSpace(c.Security))
	c.User = strings.TrimSpace(c.User)
	c.From = strings.TrimSpace(c.From)
	if h := strings.Trim(c.Host, "[]"); h != c.Host && net.ParseIP(h) != nil {
		c.Host = h // [::1]
	}
	c.Host = strings.TrimSuffix(c.Host, ".")
	if msg := hostProblem(c.Host); msg != "" {
		return &FieldError{Field: "host", Msg: msg}
	}
	switch c.Security {
	case "":
		c.Security = secSTARTTLS
	case secSTARTTLS, secTLS:
	default:
		return &FieldError{Field: "security", Msg: "Choose STARTTLS or TLS."}
	}
	if c.Port == 0 {
		c.Port = 587
		if c.Security == secTLS {
			c.Port = 465
		}
	}
	if c.Port < 1 || c.Port > 65535 {
		return &FieldError{Field: "port", Msg: "Enter a port from 1 to 65535. Mail servers usually use 587 for STARTTLS and 465 for TLS."}
	}
	switch {
	case c.User == "":
		return &FieldError{Field: "user", Msg: "Enter the login name of the mail account, usually your email address."}
	case strings.ContainsFunc(c.User, unicode.IsControl):
		return &FieldError{Field: "user", Msg: "The login name can't contain line breaks or other control characters."}
	case c.From == "" && !isAddress(c.User):
		return &FieldError{Field: "from", Msg: "Enter the address to send from: the login name isn't an email address."}
	case c.From != "" && !isAddress(c.From):
		return &FieldError{Field: "from", Msg: "Enter a plain email address, like you@example.com."}
	}
	return nil
}

// hostProblem says what's wrong with a server name, or "" if nothing is.
func hostProblem(h string) string {
	switch {
	case h == "":
		return "Enter the mail server's name, like smtp.example.com."
	case net.ParseIP(h) != nil:
		return ""
	case strings.Contains(h, "/"):
		return "Enter just the server name, like smtp.example.com, without smtp:// or slashes."
	case strings.Contains(h, ":"):
		return "Enter just the server name here. The port has its own box."
	case len(h) > 253:
		return "This server name is too long."
	}
	for label := range strings.SplitSeq(h, ".") {
		bad := strings.ContainsFunc(label, func(r rune) bool {
			return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_')
		})
		if label == "" || len(label) > 63 || bad {
			return "This isn't a server name. Enter one like smtp.example.com."
		}
	}
	return ""
}

// isAddress says s is a bare email address, like you@example.com: no name, no angle brackets.
func isAddress(s string) bool {
	a, err := netmail.ParseAddress(s)
	return err == nil && a.Name == "" && a.Address == s
}

// Message is one email.
type Message struct {
	To      string // one address
	Subject string
	Text    string // plain-text body (required)
	HTML    string // optional HTML alternative
}

// Error is a failure to send, in plain words, with what to do.
type Error struct {
	Msg  string // what went wrong, in plain words
	Hint string // what to do
	Err  error  // underneath, for the log (never contains the password)
}

func (e *Error) Error() string { return e.Msg }
func (e *Error) Unwrap() error { return e.Err }

// Send sends one message. ctx bounds the whole exchange; on top of that, opening the connection
// may take 15 s and everything after it 60 s. Errors are *Error.
func Send(ctx context.Context, c Config, password string, m Message) error {
	if err := c.Check(); err != nil {
		return &Error{Msg: err.Error(), Hint: "Fix it in the mail settings.", Err: err}
	}
	from := c.From
	if from == "" {
		from = c.User
	}
	to, data, e := compose(from, m, time.Now())
	if e != nil {
		return e
	}
	s := &session{ctx: ctx, cfg: c, from: from, to: to, secrets: secrets(c.User, password)}
	if e := s.send(password, data); e != nil {
		e.hide(s.secrets)
		return e
	}
	return nil
}

// ---- the message ----

// compose checks m and writes the whole message: headers, then the body in quoted-printable,
// so it is plain 7-bit text with CRLF line ends.
func compose(from string, m Message, now time.Time) (to string, data []byte, e *Error) {
	switch {
	case strings.ContainsAny(m.To, "\r\n"):
		return "", nil, &Error{Msg: "The recipient address has a line break in it, so nothing was sent.",
			Hint: "Enter the address on one line.", Err: errors.New("CR or LF in the To address")}
	case strings.ContainsAny(m.Subject, "\r\n"):
		return "", nil, &Error{Msg: "The subject has a line break in it, so nothing was sent.",
			Hint: "Keep the subject on one line.", Err: errors.New("CR or LF in the subject")}
	}
	to = strings.TrimSpace(m.To)
	switch {
	case to == "":
		return "", nil, &Error{Msg: "There's no address to send the email to.",
			Hint: "Enter your email address.", Err: errors.New("no To address")}
	case !isAddress(to):
		return "", nil, &Error{Msg: fmt.Sprintf("%s isn't an email address, so nothing was sent.", to),
			Hint: "Enter just the address, like you@example.com.", Err: fmt.Errorf("bad To address %q", to)}
	case strings.TrimSpace(m.Text) == "":
		return "", nil, &Error{Msg: "The email has no text, so nothing was sent.", Err: errors.New("no text")}
	}

	id := make([]byte, 16)
	rand.Read(id)
	var b bytes.Buffer
	fold(&b, "Date", now.Format(time.RFC1123Z))
	fold(&b, "From", from)
	fold(&b, "To", to)
	fold(&b, "Subject", mime.QEncoding.Encode("UTF-8", m.Subject))
	fold(&b, "Message-ID", "<"+hex.EncodeToString(id)+"@"+from[strings.LastIndexByte(from, '@')+1:]+">")
	fold(&b, "MIME-Version", "1.0")
	if m.HTML == "" {
		fold(&b, "Content-Type", "text/plain; charset=UTF-8")
		fold(&b, "Content-Transfer-Encoding", "quoted-printable")
		b.WriteString("\r\n")
		writeQP(&b, m.Text)
		return to, b.Bytes(), nil
	}
	mw := multipart.NewWriter(&b) // writes nothing until the first part
	fold(&b, "Content-Type", mime.FormatMediaType("multipart/alternative", map[string]string{"boundary": mw.Boundary()}))
	b.WriteString("\r\n")
	for _, p := range [...]struct{ typ, body string }{{"text/plain", m.Text}, {"text/html", m.HTML}} {
		w, _ := mw.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {p.typ + "; charset=UTF-8"},
			"Content-Transfer-Encoding": {"quoted-printable"},
		})
		writeQP(w, p.body)
	}
	mw.Close()
	return to, b.Bytes(), nil
}

// fold writes one header field. Long values are broken before spaces, so lines stay within
// 76 characters where they can (RFC 5322 folding; RFC 2047 wants it for encoded words).
func fold(b *bytes.Buffer, name, value string) {
	b.WriteString(name + ":")
	n := len(name) + 1
	for w := range strings.SplitSeq(value, " ") {
		if n+1+len(w) > 76 && w != "" {
			b.WriteString("\r\n")
			n = 0
		}
		b.WriteString(" " + w)
		n += 1 + len(w)
	}
	b.WriteString("\r\n")
}

// writeQP writes s in quoted-printable: 7-bit, lines of at most 76 characters, CRLF line ends.
func writeQP(w io.Writer, s string) {
	q := quotedprintable.NewWriter(w)
	io.WriteString(q, s)
	q.Close()
}

// ---- the exchange ----

// step is how far the exchange got, so a failure can be told in plain words.
type step string

const (
	stepGreeting  step = "greeting"
	stepHello     step = "EHLO"
	stepTLS       step = "TLS"
	stepLogin     step = "AUTH"
	stepSender    step = "MAIL FROM"
	stepRecipient step = "RCPT TO"
	stepMessage   step = "DATA"
)

// early says the step comes before the server has shown it speaks SMTP over the chosen security,
// so a wrong port or security setting is the likely cause of a failure there.
func (st step) early() bool { return st == stepGreeting || st == stepHello || st == stepTLS }

const portHint = "Check the port and security setting: STARTTLS usually uses port 587, and TLS port 465."

// session is one try at sending.
type session struct {
	ctx      context.Context
	cfg      Config
	from, to string
	secrets  []string // see secrets
	loggedIn bool
}

func (s *session) addr() string { return net.JoinHostPort(s.cfg.Host, strconv.Itoa(s.cfg.Port)) }

// send connects, secures the connection, logs in and hands over the message.
func (s *session) send(password string, data []byte) *Error {
	d := net.Dialer{Timeout: dialTimeout}
	raw, err := d.DialContext(s.ctx, "tcp", s.addr())
	if err != nil {
		if errors.Is(s.ctx.Err(), context.Canceled) {
			return &Error{Msg: "Cancelled.", Err: s.ctx.Err()}
		}
		return &Error{Msg: fmt.Sprintf("Couldn't reach the mail server %s.", s.addr()),
			Hint: "Check the server name and port, and the network.", Err: err}
	}
	defer raw.Close()
	stop := context.AfterFunc(s.ctx, func() { raw.Close() })
	defer stop()
	raw.SetDeadline(time.Now().Add(sendTimeout))

	conf := &tls.Config{ServerName: s.cfg.Host, MinVersion: tls.VersionTLS12, RootCAs: rootCAs}
	conn := raw
	if s.cfg.Security == secTLS {
		tc := tls.Client(raw, conf)
		if err := tc.HandshakeContext(s.ctx); err != nil {
			return s.fail(stepTLS, err)
		}
		conn = tc
	}
	c, err := smtp.NewClient(conn, s.cfg.Host)
	if err != nil {
		return s.fail(stepGreeting, err)
	}
	if err := c.Hello("localhost"); err != nil {
		return s.fail(stepHello, err)
	}
	if s.cfg.Security == secSTARTTLS {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return &Error{Msg: "This mail server doesn't offer an encrypted connection (STARTTLS), so nothing was sent.",
				Hint: "Choose TLS with port 465, if your mail provider offers it.",
				Err:  fmt.Errorf("%s: the server doesn't offer STARTTLS", stepHello)}
		}
		if err := c.StartTLS(conf); err != nil {
			return s.fail(stepTLS, err)
		}
	}
	// Nothing below may go over a connection that isn't encrypted.
	if _, ok := c.TLSConnectionState(); !ok {
		return &Error{Msg: "The connection to the mail server isn't encrypted, so nothing was sent.",
			Hint: portHint, Err: errors.New("no TLS before the login")}
	}
	if ok, mechs := c.Extension("AUTH"); ok {
		a := pickAuth(mechs, s.cfg.Host, s.cfg.User, password)
		if a == nil {
			return &Error{Msg: "The mail server doesn't take a password login that SRT Studio can use, so nothing was sent.",
				Hint: "Check the server name and port: use your provider's server for mail apps.",
				Err:  fmt.Errorf("%s: no PLAIN or LOGIN among %q", stepLogin, tidy(mechs))}
		}
		if err := c.Auth(a); err != nil {
			return s.fail(stepLogin, err)
		}
		s.loggedIn = true
	}
	if err := c.Mail(s.from); err != nil {
		return s.fail(stepSender, err)
	}
	if err := c.Rcpt(s.to); err != nil {
		return s.fail(stepRecipient, err)
	}
	w, err := c.Data()
	if err != nil {
		return s.fail(stepMessage, err)
	}
	if _, err := w.Write(data); err != nil {
		return s.fail(stepMessage, err)
	}
	if err := w.Close(); err != nil {
		return s.fail(stepMessage, err)
	}
	// The server has the message now; a goodbye that goes wrong changes nothing.
	raw.SetDeadline(time.Now().Add(quitTimeout))
	c.Quit()
	return nil
}

// pickAuth chooses PLAIN if the server offers it, else LOGIN. nil means it offers neither.
func pickAuth(mechs, host, user, password string) smtp.Auth {
	login := false
	for m := range strings.FieldsSeq(strings.ToUpper(mechs)) {
		switch m {
		case "PLAIN":
			return smtp.PlainAuth("", user, password, host)
		case "LOGIN":
			login = true
		}
	}
	if login {
		return &loginAuth{user: user, pass: password}
	}
	return nil
}

// loginAuth is the LOGIN mechanism: the user name, then the password, each when the server asks.
// Like PLAIN it refuses to run on a connection without TLS.
type loginAuth struct {
	user, pass string
	asked      int
}

func (a *loginAuth) Start(server *smtp.ServerInfo) (string, []byte, error) {
	if !server.TLS {
		return "", nil, errors.New("the connection isn't encrypted")
	}
	return "LOGIN", nil, nil
}

func (a *loginAuth) Next(_ []byte, more bool) ([]byte, error) {
	if !more {
		return nil, nil
	}
	a.asked++
	switch a.asked {
	case 1:
		return []byte(a.user), nil
	case 2:
		return []byte(a.pass), nil
	}
	return nil, errors.New("the server asked for more than a user name and password")
}

// ---- failures ----

// fail puts a failure at step st in plain words.
func (s *session) fail(st step, err error) *Error {
	e := &Error{Err: fmt.Errorf("%s: %w", st, err)}
	var (
		reply  *textproto.Error
		netErr net.Error
		notTLS tls.RecordHeaderError
	)
	switch {
	case s.ctx.Err() != nil:
		e.Err = fmt.Errorf("%s: %w", st, s.ctx.Err())
		if errors.Is(s.ctx.Err(), context.Canceled) {
			e.Msg = "Cancelled."
		} else {
			e.Msg, e.Hint = "The mail server didn't answer in time.", slowHint(st)
		}
	case isCertError(err):
		e.Msg = fmt.Sprintf("The mail server's certificate isn't valid for %s, so nothing was sent.", s.cfg.Host)
		e.Hint = certHint(err)
	case errors.As(err, &reply):
		// The server's words go into the message and the log, so take the password out first.
		reply = &textproto.Error{Code: reply.Code, Msg: scrub(reply.Msg, s.secrets)}
		e.Err = fmt.Errorf("%s: %w", st, reply)
		s.explain(st, reply, e)
	case errors.As(err, &netErr) && netErr.Timeout():
		e.Msg, e.Hint = "The mail server didn't answer in time.", slowHint(st)
	case errors.As(err, &notTLS):
		e.Msg = fmt.Sprintf("%s answered, but not with TLS, so nothing was sent.", s.addr())
		e.Hint = "This port probably wants STARTTLS: choose STARTTLS (usually port 587), or use port 465 for TLS."
	case errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.As(err, new(*net.OpError)):
		e.Msg, e.Hint = "The mail server closed the connection.", "Try again. If it keeps happening, check the mail settings."
		if st.early() {
			e.Hint = portHint
		}
	case st == stepTLS:
		e.Msg = fmt.Sprintf("Couldn't make an encrypted connection to %s, so nothing was sent.", s.addr())
		e.Hint = portHint
	case st == stepGreeting:
		e.Msg, e.Hint = fmt.Sprintf("%s answered, but not as a mail server.", s.addr()), portHint
	default:
		e.Msg, e.Hint = "Sending the email failed.", "Check the mail settings, then try again. The log has the details."
	}
	return e
}

// explain puts the server's error reply at step st in plain words.
func (s *session) explain(st step, r *textproto.Error, e *Error) {
	said := tidy(fmt.Sprintf("%03d %s", r.Code, r.Msg))
	later := r.Code >= 400 && r.Code < 500 // the server says it may work later
	switch {
	case r.Code == 421:
		e.Msg, e.Hint = sentence("The mail server closed the connection", said), "Try again in a few minutes."
	case st == stepGreeting:
		e.Msg, e.Hint = sentence("The mail server turned the connection away", said), "Try again later. If it keeps happening, ask your mail provider."
	case st == stepHello:
		e.Msg, e.Hint = sentence("The mail server didn't accept the greeting", said), portHint
	case st == stepTLS:
		e.Msg, e.Hint = "The mail server couldn't start an encrypted connection, so nothing was sent.", "Try again later, or choose TLS with port 465."
	case st == stepLogin && later:
		e.Msg, e.Hint = "The mail server couldn't check the login just now.", "Try again in a few minutes."
	case st == stepLogin:
		e.Msg = fmt.Sprintf("The mail server refused the login for %s.", s.cfg.User)
		e.Hint = "Check the user and password. Gmail and Outlook need an app password here, not your normal password."
	case later:
		e.Msg, e.Hint = sentence("The mail server can't take the message right now", said), "Try again in a few minutes."
	case st == stepSender && r.Code == 530 && !s.loggedIn:
		e.Msg = "The mail server wants a login before it sends mail, but didn't offer one."
		e.Hint = "Check the server name and port: use your provider's server for sending mail."
	case st == stepSender:
		e.Msg, e.Hint = fmt.Sprintf("The mail server won't send mail from %s.", s.from), "Use this mail account's own address as the sender."
	case st == stepRecipient:
		e.Msg, e.Hint = fmt.Sprintf("The mail server refused to send to %s.", s.to), "Check the address."
	default:
		e.Msg, e.Hint = sentence("The mail server refused the message", said), "Check the mail settings, then try again."
	}
}

func slowHint(st step) string {
	if st.early() {
		return portHint
	}
	return "Check the network, then try again."
}

// isCertError says err is about the server's certificate.
func isCertError(err error) bool {
	var (
		verify  *tls.CertificateVerificationError
		name    x509.HostnameError
		unknown x509.UnknownAuthorityError
		invalid x509.CertificateInvalidError
	)
	return errors.As(err, &verify) || errors.As(err, &name) || errors.As(err, &unknown) || errors.As(err, &invalid)
}

func certHint(err error) string {
	var (
		name    x509.HostnameError
		unknown x509.UnknownAuthorityError
		invalid x509.CertificateInvalidError
	)
	switch {
	case errors.As(err, &name):
		return "The certificate is for another name. Check the server name: use exactly the one your mail provider gives."
	case errors.As(err, &unknown):
		return "This computer doesn't trust who issued the certificate. Check the server name; a company server may need its authority installed on this computer."
	case errors.As(err, &invalid) && invalid.Reason == x509.Expired:
		return "The certificate has expired or isn't valid yet. Check this computer's date and time, or ask your mail provider."
	}
	return "Check the server name: use exactly the one your mail provider gives."
}

// tidy makes server text fit to show: one line, no control characters, not too long.
func tidy(s string) string {
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
	if r := []rune(s); len(r) > 200 {
		s = string(r[:200]) + "…"
	}
	return s
}

// sentence joins words and what the server said into one sentence.
func sentence(words, said string) string {
	s := words + ": " + said
	if !strings.HasSuffix(s, ".") {
		s += "."
	}
	return s
}

// secrets are the password and the forms it travels in (PLAIN and LOGIN send it in base64), to
// take out of anything a careless server says back. Longest first.
func secrets(user, password string) []string {
	if password == "" {
		return nil
	}
	b64 := base64.StdEncoding.EncodeToString
	return []string{b64([]byte("\x00" + user + "\x00" + password)), b64([]byte(password)), password}
}

// scrub replaces every secret in s with "***".
func scrub(s string, secrets []string) string {
	for _, x := range secrets {
		if x != "" {
			s = strings.ReplaceAll(s, x, "***")
		}
	}
	return s
}

// hide takes the secrets out of e, also where an error quoted them (as %q and %+q do). The
// server's words are scrubbed before they are used; this is the last check.
func (e *Error) hide(secrets []string) {
	var forms []string
	for _, x := range secrets {
		q, a := strconv.Quote(x), strconv.QuoteToASCII(x)
		forms = append(forms, x, q[1:len(q)-1], a[1:len(a)-1])
	}
	slices.SortFunc(forms, func(a, b string) int { return len(b) - len(a) })
	e.Msg, e.Hint = scrub(e.Msg, forms), scrub(e.Hint, forms)
	if e.Err != nil {
		if s := e.Err.Error(); scrub(s, forms) != s {
			e.Err = errors.New(scrub(s, forms))
		}
	}
}
